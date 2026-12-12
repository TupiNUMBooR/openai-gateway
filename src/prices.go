package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

type priceTable struct {
	models    map[string]map[string]map[string]float64
	webSearch *float64
}

const webSearchRateField = "web_search_usd_per_request"

const (
	in       = "input_usd_per_million_tokens"
	out      = "output_usd_per_million_tokens"
	cache    = "cached_input_usd_per_million_tokens"
	write30  = "cache_write_30m_usd_per_million_tokens"
	write12  = "cache_write_12h_usd_per_million_tokens"
	textIn   = "text_input_usd_per_million_tokens"
	textOut  = "text_output_usd_per_million_tokens"
	imageIn  = "image_input_usd_per_million_tokens"
	imageOut = "image_output_usd_per_million_tokens"
	minute   = "usd_per_minute"
)

var priceFields = map[string][]string{
	responses:      {in, out, cache, write30, write12},
	images:         {textIn, textOut, imageIn, imageOut},
	transcriptions: {minute},
}

func loadPrices(path string) (priceTable, error) {
	f, err := os.Open(path)
	if err != nil {
		return priceTable{}, fmt.Errorf("open price table: %w", err)
	}
	defer f.Close()
	// Pointers distinguish explicit zero rates from null.
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(f)
	if err := dec.Decode(&raw); err != nil {
		return priceTable{}, fmt.Errorf("read price table: %w", err)
	}
	table := priceTable{models: make(map[string]map[string]map[string]float64)}
	if value, ok := raw[webSearchRateField]; ok {
		if json.Unmarshal(value, &table.webSearch) != nil || table.webSearch == nil || *table.webSearch < 0 {
			return priceTable{}, errors.New("invalid " + webSearchRateField)
		}
		delete(raw, webSearchRateField)
	}
	if dec.Decode(new(any)) != io.EOF || len(raw) != len(priceFields) {
		return priceTable{}, errors.New("invalid price table sections")
	}
	for route, fields := range priceFields {
		var models map[string]map[string]*float64
		if json.Unmarshal(raw[route], &models) != nil || len(models) == 0 {
			return priceTable{}, fmt.Errorf("no tariffs for %s", route)
		}
		table.models[route] = make(map[string]map[string]float64)
		for model, rates := range models {
			if model == "" || len(rates) != len(fields) {
				return priceTable{}, fmt.Errorf("invalid tariff for %s %q", route, model)
			}
			table.models[route][model] = make(map[string]float64)
			for _, field := range fields {
				if rates[field] == nil || *rates[field] < 0 {
					return priceTable{}, fmt.Errorf("invalid tariff %s for %s %q", field, route, model)
				}
				table.models[route][model][field] = *rates[field]
			}
		}
	}
	return table, nil
}

func (p priceTable) has(route, model string) bool {
	_, ok := p.models[route][model]
	return ok
}

type tokenDetails struct {
	Text         *int64 `json:"text_tokens"`
	Image        *int64 `json:"image_tokens"`
	Cached       int64  `json:"cached_tokens"`
	Written      int64  `json:"cache_write_tokens"`
	WriteDetails struct {
		Short int64 `json:"ttl_30m_tokens"`
		Long  int64 `json:"ttl_12h_tokens"`
	} `json:"cache_write_tokens_details"`
}

type usageResponse struct {
	Model  string `json:"model"`
	Status string `json:"status"`
	Output []struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Annotations []struct {
				Type string `json:"type"`
			} `json:"annotations"`
		} `json:"content"`
	} `json:"output"`
	Usage *struct {
		Type          string       `json:"type"`
		Seconds       *float64     `json:"seconds"`
		Input         *int64       `json:"input_tokens"`
		Output        *int64       `json:"output_tokens"`
		InputDetails  tokenDetails `json:"input_tokens_details"`
		OutputDetails tokenDetails `json:"output_tokens_details"`
	} `json:"usage"`
	ToolUsage struct {
		WebSearch struct {
			Requests *int64 `json:"num_requests"`
		} `json:"web_search"`
	} `json:"tool_usage"`
}

func (r usageResponse) completedWithoutSearch() bool {
	if r.Status != "completed" {
		return false
	}
	answered := false
	for _, item := range r.Output {
		if item.Type == "web_search_call" {
			return false
		}
		if item.Type == "message" && item.Role == "assistant" && len(item.Content) != 0 {
			answered = true
		}
		for _, part := range item.Content {
			for _, annotation := range part.Annotations {
				if annotation.Type == "url_citation" {
					return false
				}
			}
		}
	}
	return answered
}

type priceEstimate struct {
	total     float64
	stats     string
	breakdown map[string]float64
}

func (p priceTable) calculate(route, requested string, body []byte, webSearchEnabled bool) (priceEstimate, error) {
	var response usageResponse
	dec := json.NewDecoder(bytes.NewReader(body))
	if dec.Decode(&response) != nil {
		return priceEstimate{}, errors.New("invalid_usage")
	}
	u := response.Usage
	if u == nil {
		return priceEstimate{}, errors.New("missing_usage")
	}
	model := requested
	if route == responses && response.Model != "" {
		model = response.Model
	}
	rate, ok := p.models[route][model]
	if !ok {
		return priceEstimate{}, errors.New("unknown_response_model_price")
	}
	if route == transcriptions {
		if u.Type != "duration" || u.Seconds == nil || *u.Seconds < 0 {
			return priceEstimate{}, errors.New("invalid_duration_usage")
		}
		return priceEstimate{total: *u.Seconds * rate[minute] / 60, stats: fmt.Sprintf(" seconds=%g", *u.Seconds)}, nil
	}
	if u.Input == nil || u.Output == nil || *u.Input < 0 || *u.Output < 0 {
		return priceEstimate{}, errors.New("invalid_token_usage")
	}
	input, output := *u.Input, *u.Output
	if route == responses {
		d := u.InputDetails
		short, long := d.WriteDetails.Short, d.WriteDetails.Long
		if d.Cached < 0 || d.Cached > input || d.Written < 0 || d.Written > input-d.Cached ||
			short < 0 || short > d.Written || long != d.Written-short {
			return priceEstimate{}, errors.New("invalid_cache_usage")
		}
		regular := input - d.Cached - d.Written
		cost := float64(regular)*rate[in] + float64(d.Cached)*rate[cache] + float64(short)*rate[write30] + float64(long)*rate[write12] + float64(output)*rate[out]
		cost /= 1e6
		estimate := priceEstimate{
			total: cost,
			stats: fmt.Sprintf(" input_tokens=%d cached_tokens=%d output_tokens=%d", input, d.Cached, output),
		}
		requests := response.ToolUsage.WebSearch.Requests
		if requests == nil && webSearchEnabled && response.completedWithoutSearch() {
			return estimate, nil
		}
		if webSearchEnabled || (requests != nil && *requests != 0) {
			if requests == nil || *requests < 0 {
				return priceEstimate{}, errors.New("invalid_web_search_usage")
			}
			if p.webSearch == nil {
				return priceEstimate{}, errors.New("missing_web_search_price")
			}
			fee := float64(*requests) * *p.webSearch
			estimate.total += fee
			estimate.stats += fmt.Sprintf(" web_search_requests=%d", *requests)
			if *requests > 0 {
				estimate.breakdown = map[string]float64{"web_search": fee}
			}
		}
		return estimate, nil
	}
	it, ii, iok := splitTokens(input, u.InputDetails, true)
	ot, oi, ook := splitTokens(output, u.OutputDetails, false)
	if !iok || !ook {
		return priceEstimate{}, errors.New("invalid_image_token_usage")
	}
	cost := float64(it)*rate[textIn] + float64(ii)*rate[imageIn] + float64(ot)*rate[textOut] + float64(oi)*rate[imageOut]
	return priceEstimate{
		total: cost / 1e6,
		stats: fmt.Sprintf(" text_in=%d image_in=%d text_out=%d image_out=%d", it, ii, ot, oi),
	}, nil
}

func splitTokens(total int64, details tokenDetails, preferText bool) (text, image int64, ok bool) {
	if preferText {
		text = total
	} else {
		image = total
	}
	if details.Text != nil {
		text = *details.Text
		image = total - text
	}
	if details.Image != nil {
		image = *details.Image
		if details.Text == nil {
			text = total - image
		}
	}
	return text, image, text >= 0 && text <= total && image == total-text
}
