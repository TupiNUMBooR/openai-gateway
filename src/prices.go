package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

type priceTable map[string]map[string]map[string]float64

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
		return nil, fmt.Errorf("open price table: %w", err)
	}
	defer f.Close()
	// Pointers distinguish explicit zero rates from null.
	var raw map[string]map[string]map[string]*float64
	dec := json.NewDecoder(f)
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("read price table: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF || len(raw) != len(priceFields) {
		return nil, errors.New("invalid price table sections")
	}
	table := make(priceTable)
	for route, fields := range priceFields {
		models := raw[route]
		if len(models) == 0 {
			return nil, fmt.Errorf("no tariffs for %s", route)
		}
		table[route] = make(map[string]map[string]float64)
		for model, rates := range models {
			if model == "" || len(rates) != len(fields) {
				return nil, fmt.Errorf("invalid tariff for %s %q", route, model)
			}
			table[route][model] = make(map[string]float64)
			for _, field := range fields {
				if rates[field] == nil || *rates[field] < 0 {
					return nil, fmt.Errorf("invalid tariff %s for %s %q", field, route, model)
				}
				table[route][model][field] = *rates[field]
			}
		}
	}
	return table, nil
}

func (p priceTable) has(route, model string) bool {
	_, ok := p[route][model]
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
	Model string `json:"model"`
	Usage *struct {
		Type          string       `json:"type"`
		Seconds       *float64     `json:"seconds"`
		Input         *int64       `json:"input_tokens"`
		Output        *int64       `json:"output_tokens"`
		InputDetails  tokenDetails `json:"input_tokens_details"`
		OutputDetails tokenDetails `json:"output_tokens_details"`
	} `json:"usage"`
}

func (p priceTable) calculate(route, requested string, body []byte) (float64, string, error) {
	var response usageResponse
	dec := json.NewDecoder(bytes.NewReader(body))
	if dec.Decode(&response) != nil {
		return 0, "", errors.New("invalid_usage")
	}
	u := response.Usage
	if u == nil {
		return 0, "", errors.New("missing_usage")
	}
	model := requested
	if route == responses && response.Model != "" {
		model = response.Model
	}
	rate, ok := p[route][model]
	if !ok {
		return 0, "", errors.New("unknown_response_model_price")
	}
	if route == transcriptions {
		if u.Type != "duration" || u.Seconds == nil || *u.Seconds < 0 {
			return 0, "", errors.New("invalid_duration_usage")
		}
		return *u.Seconds * rate[minute] / 60, fmt.Sprintf(" seconds=%g", *u.Seconds), nil
	}
	if u.Input == nil || u.Output == nil || *u.Input < 0 || *u.Output < 0 {
		return 0, "", errors.New("invalid_token_usage")
	}
	input, output := *u.Input, *u.Output
	if route == responses {
		d := u.InputDetails
		short, long := d.WriteDetails.Short, d.WriteDetails.Long
		if d.Cached < 0 || d.Cached > input || d.Written < 0 || d.Written > input-d.Cached ||
			short < 0 || short > d.Written || long != d.Written-short {
			return 0, "", errors.New("invalid_cache_usage")
		}
		regular := input - d.Cached - d.Written
		cost := float64(regular)*rate[in] + float64(d.Cached)*rate[cache] + float64(short)*rate[write30] + float64(long)*rate[write12] + float64(output)*rate[out]
		return cost / 1e6, fmt.Sprintf(" input_tokens=%d cached_tokens=%d output_tokens=%d", input, d.Cached, output), nil
	}
	it, ii, iok := splitTokens(input, u.InputDetails, true)
	ot, oi, ook := splitTokens(output, u.OutputDetails, false)
	if !iok || !ook {
		return 0, "", errors.New("invalid_image_token_usage")
	}
	cost := float64(it)*rate[textIn] + float64(ii)*rate[imageIn] + float64(ot)*rate[textOut] + float64(oi)*rate[imageOut]
	return cost / 1e6, fmt.Sprintf(" text_in=%d image_in=%d text_out=%d image_out=%d", it, ii, ot, oi), nil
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
