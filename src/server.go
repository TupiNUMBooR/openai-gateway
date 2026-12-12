package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tupinumboor/go-logger"
)

const (
	responses      = "/v1/responses"
	transcriptions = "/v1/audio/transcriptions"
	files          = "/v1/files"
	images         = "/v1/images/generations"
)

var errLimit = errors.New("body too large")
var imageSize = regexp.MustCompile(`^[1-9][0-9]*x[1-9][0-9]*$`)

type gateway struct {
	base, key                                       string
	textModel, audioModel, imageModel, imageQuality string
	client                                          *http.Client
	prices                                          priceTable
}

func (g *gateway) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	for _, path := range []string{responses, transcriptions, files, images} {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			g.forward(w, r, path)
		})
	}
	return mux
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func fail(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

type requestData struct {
	body                        []byte
	contentType, model, details string
	imageToolModel              string
	webSearch                   bool
}

func jsonString(object map[string]json.RawMessage, key string) string {
	var s string
	_ = json.Unmarshal(object[key], &s)
	return s
}

func defaultField(object map[string]json.RawMessage, key, fallback string) (string, bool) {
	if _, present := object[key]; !present {
		object[key], _ = json.Marshal(fallback)
	}
	value := jsonString(object, key)
	return value, strings.TrimSpace(value) != ""
}

func (g *gateway) prepare(r *http.Request, path string, body []byte) (requestData, string) {
	p := requestData{body: body, contentType: r.Header.Get("Content-Type")}
	media, params, err := mime.ParseMediaType(p.contentType)
	if err != nil {
		return p, "invalid_content_type"
	}
	if path == files || path == transcriptions {
		if media != "multipart/form-data" || params["boundary"] == "" {
			return p, "invalid_content_type"
		}
		return g.prepareMultipart(path, p, params["boundary"])
	}
	if media != "application/json" {
		return p, "invalid_content_type"
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields == nil {
		return p, "invalid_json"
	}
	if stream, exists := fields["stream"]; exists && strings.TrimSpace(string(stream)) != "false" {
		return p, "unsupported_stream"
	}
	originalFieldCount := len(fields)
	toolsChanged := false
	var ok bool
	switch path {
	case responses:
		if _, exists := fields["tools"]; exists {
			var tools []json.RawMessage
			if json.Unmarshal(fields["tools"], &tools) != nil || tools == nil {
				return p, "invalid_tools"
			}
			for i, item := range tools {
				var tool map[string]json.RawMessage
				if json.Unmarshal(item, &tool) != nil || jsonString(tool, "type") == "" {
					return p, "invalid_tools"
				}
				switch jsonString(tool, "type") {
				case "web_search":
					p.webSearch = true
				case "image_generation":
					if p.imageToolModel != "" {
						return p, "invalid_tools"
					}
					fieldCount := len(tool)
					model, modelOK := defaultField(tool, "model", g.imageModel)
					_, qualityOK := defaultField(tool, "quality", g.imageQuality)
					if !modelOK || !qualityOK {
						return p, "invalid_image_tool"
					}
					p.imageToolModel = model
					if len(tool) != fieldCount {
						tools[i], _ = json.Marshal(tool)
						toolsChanged = true
					}
				default:
					return p, "unsupported_tool"
				}
			}
			if toolsChanged {
				fields["tools"], _ = json.Marshal(tools)
			}
		}
		if background, exists := fields["background"]; exists && strings.TrimSpace(string(background)) != "false" {
			return p, "unsupported_background"
		}
		if _, exists := fields["service_tier"]; exists && jsonString(fields, "service_tier") != "default" {
			return p, "unsupported_service_tier"
		}
		p.model, ok = defaultField(fields, "model", g.textModel)
	case images:
		size := jsonString(fields, "size")
		if !imageSize.MatchString(size) {
			return p, "invalid_image_size"
		}
		quality, valid := defaultField(fields, "quality", g.imageQuality)
		if !valid {
			return p, "invalid_image_quality"
		}
		p.details = fmt.Sprintf(" size=%q quality=%q", size, quality)
		p.model, ok = defaultField(fields, "model", g.imageModel)
	}
	if !ok {
		return p, "invalid_model"
	}
	if len(fields) != originalFieldCount || toolsChanged {
		p.body, _ = json.Marshal(fields)
	}
	return p, ""
}

func (g *gateway) prepareMultipart(path string, p requestData, boundary string) (requestData, string) {
	reader := multipart.NewReader(bytes.NewReader(p.body), boundary)
	var output bytes.Buffer
	writer := multipart.NewWriter(&output)
	if err := writer.SetBoundary(boundary); err != nil {
		return p, "invalid_multipart"
	}
	fileSeen, modelSeen, formatSeen := false, false, false
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return p, "invalid_multipart"
		}
		value, err := io.ReadAll(part)
		if err != nil {
			return p, "invalid_multipart"
		}
		switch part.FormName() {
		case "file":
			if fileSeen || part.FileName() == "" || len(value) == 0 {
				return p, "invalid_file"
			}
			fileSeen = true
			p.details = fmt.Sprintf(" file_bytes=%d", len(value))
		case "model":
			if path == transcriptions {
				if modelSeen || strings.TrimSpace(string(value)) == "" {
					return p, "invalid_model"
				}
				modelSeen = true
				p.model = string(value)
			}
		case "response_format":
			if path == transcriptions {
				if formatSeen || string(value) != "json" {
					return p, "unsupported_response_format"
				}
				formatSeen = true
			}
		case "stream":
			if path == transcriptions && string(value) != "false" {
				return p, "unsupported_stream"
			}
		}
		if path == transcriptions {
			dst, err := writer.CreatePart(part.Header)
			if err != nil {
				return p, "invalid_multipart"
			}
			_, _ = dst.Write(value)
		}
	}
	if !fileSeen {
		return p, "file_required"
	}
	if path == transcriptions {
		if !modelSeen {
			p.model = g.audioModel
			_ = writer.WriteField("model", p.model)
		}
		if !formatSeen {
			_ = writer.WriteField("response_format", "json")
		}
		_ = writer.Close()
		if !modelSeen || !formatSeen {
			p.body = output.Bytes()
		}
	}
	return p, ""
}

func boundedRead(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(body)) > limit {
		return nil, errLimit
	}
	return body, err
}

func (g *gateway) forward(w http.ResponseWriter, r *http.Request, path string) {
	start := time.Now()
	target := g.base + path
	elapsed := func() time.Duration { return time.Since(start).Round(time.Millisecond) }
	reject := func(status int, code string) {
		logger.Error("APP -> GATEWAY | %s %s -> HTTP %d (%s) reason=%s", r.Method, path, status, elapsed(), code)
		fail(w, status, code)
	}
	limit := int64(64 << 20)
	if path == responses || path == images {
		limit = 16 << 20
	}
	body, err := boundedRead(r.Body, limit)
	if errors.Is(err, errLimit) {
		reject(413, "request_too_large")
		return
	}
	if err != nil {
		reject(400, "invalid_body")
		return
	}
	p, code := g.prepare(r, path, body)
	if code != "" {
		reject(400, code)
		return
	}
	if path != files && !g.prices.has(path, p.model) {
		reject(400, "unknown_model_price")
		return
	}
	if p.imageToolModel != "" && !g.prices.has(images, p.imageToolModel) {
		reject(400, "unknown_image_model_price")
		return
	}
	if p.webSearch && g.prices.webSearch == nil {
		reject(400, "missing_web_search_price")
		return
	}
	request, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(p.body))
	if err != nil {
		fail(w, 502, "upstream_request_failed")
		return
	}
	request.Header.Set("Authorization", "Bearer "+g.key)
	request.Header.Set("Content-Type", p.contentType)
	response, err := g.client.Do(request)
	if err != nil {
		upstreamError(w, r.Method, target, elapsed(), err)
		return
	}
	defer response.Body.Close()
	requestID := response.Header.Get("x-request-id")
	for _, name := range []string{"x-request-id", "Retry-After"} {
		if value := response.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	body, err = boundedRead(response.Body, 64<<20)
	if err != nil {
		upstreamError(w, r.Method, target, elapsed(), err)
		return
	}
	status := response.StatusCode
	if status < 200 || status >= 300 {
		logger.Error("%s %s -> HTTP %d (%s) request_id=%q%s", r.Method, target, status, elapsed(), requestID, upstreamErrorDetails(body))
		if contentType := response.Header.Get("Content-Type"); contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
		return
	}
	if len(bytes.TrimSpace(body)) == 0 || bytes.TrimSpace(body)[0] != '{' || !json.Valid(body) {
		logger.Error("%s %s -> invalid JSON (%s) request_id=%q", r.Method, target, elapsed(), requestID)
		fail(w, 502, "invalid_upstream_response")
		return
	}
	result := map[string]any{"response": json.RawMessage(body)}
	costDetail := ""
	if path != files {
		result["cost_usd"] = nil
		estimate, priceErr := g.prices.calculate(path, p, body)
		if priceErr != nil {
			logger.Error("%s %s -> HTTP %d (%s) model=%q cost=unavailable reason=%s request_id=%q", r.Method, target, status, elapsed(), p.model, priceErr, requestID)
			writeJSON(w, status, result)
			return
		}
		result["cost_usd"] = estimate.total
		if len(estimate.breakdown) != 0 {
			result["cost_breakdown_usd"] = estimate.breakdown
		}
		costDetail = " model=" + strconv.Quote(p.model) + " cost=$" + logCost(estimate.total) + estimate.stats
	}
	logger.Debug("%s %s -> HTTP %d (%s)%s%s request_id=%q", r.Method, target, status, elapsed(), p.details, costDetail, requestID)
	writeJSON(w, status, result)
}

func upstreamError(w http.ResponseWriter, method, target string, elapsed time.Duration, err error) {
	outcome := httpOutcome(0, err)
	logger.Error("%s %s -> %s (%s)", method, target, outcome, elapsed)
	if outcome == "timeout" {
		fail(w, 504, "upstream_timeout")
		return
	}
	fail(w, 502, "upstream_request_failed")
}
