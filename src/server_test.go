package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGatewayRoutes(t *testing.T) {
	cases := []struct {
		name, path, body, upstream, cost string
		multipart                        bool
		status                           int
		rejected                         string
	}{
		{"responses", responses, `{"input":"hi","tools":[]}`, `{"model":"gpt-6-luna","extra":{"keep":true},"usage":{"input_tokens":100,"output_tokens":10,"input_tokens_details":{"cached_tokens":20}}}`, "0.0000132", false, 200, ""},
		{"images", images, `{"prompt":"cat","size":"1088x1920"}`, `{"data":[{"b64_json":"AA=="}],"usage":{"input_tokens":12,"output_tokens":20,"input_tokens_details":{"image_tokens":2}}}`, "0.000666", false, 200, ""},
		{"transcription", transcriptions, "", `{"text":"hi","usage":{"type":"duration","seconds":30}}`, "0.00225", true, 200, ""},
		{"upload", files, "", `{"id":"file-1"}`, "", true, 200, ""},
		{"missing usage", responses, `{"input":"hi"}`, `{"output":[]}`, "null", false, 200, ""},
		{"unknown tool", responses, `{"tools":[{"type":"web_search"},{"type":"file_search"}]}`, "", "", false, 400, "unsupported_tool"},
		{"paid searches", responses, `{"tools":[{"type":"web_search"}],"tool_choice":"auto"}`, `{"output":[{"type":"web_search_call"}],"usage":{"input_tokens":18,"output_tokens":43},"tool_usage":{"web_search":{"num_requests":3}}}`, "0.0300233", false, 200, ""},
		{"search not used", responses, `{"tools":[{"type":"web_search"}]}`, `{"usage":{"input_tokens":18,"output_tokens":43},"tool_usage":{"web_search":{"num_requests":0}}}`, "0.0000233", false, 200, ""},
		{"ordinary answer without tool usage", responses, `{"tools":[{"type":"web_search"}],"tool_choice":"auto"}`, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":18,"output_tokens":43}}`, "0.0000233", false, 200, ""},
		{"search call without tool usage", responses, `{"tools":[{"type":"web_search"}]}`, `{"status":"completed","output":[{"type":"web_search_call"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":18,"output_tokens":43}}`, "null", false, 200, ""},
		{"citations without tool usage", responses, `{"tools":[{"type":"web_search"}]}`, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello","annotations":[{"type":"url_citation","url":"https://example.com"}]}]}],"usage":{"input_tokens":18,"output_tokens":43}}`, "null", false, 200, ""},
		{"search usage missing", responses, `{"tools":[{"type":"web_search"}]}`, `{"output":[],"usage":{"input_tokens":18,"output_tokens":43}}`, "null", false, 200, ""},
		{"malformed tool", responses, `{"tools":[null]}`, "", "", false, 400, "invalid_tools"},
		{"malformed tools", responses, `{"tools":{}}`, "", "", false, 400, "invalid_tools"},
		{"generated image", responses, `{"tools":[{"type":"web_search"},{"type":"image_generation"}]}`, `{"status":"completed","output":[{"type":"image_generation_call","result":"AA=="}],"usage":{"input_tokens":18,"output_tokens":43},"tool_usage":{"image_gen":{"input_tokens":30,"output_tokens":200,"input_tokens_details":{"text_tokens":20,"image_tokens":10},"cached_tokens":8,"cached_tokens_details":{"cached_text_tokens":5,"cached_image_tokens":3}}}}`, "0.00616655", false, 200, ""},
		{"image without usage", responses, `{"tools":[{"type":"image_generation","model":"gpt-image-2.5-flare","quality":"medium"}]}`, `{"status":"completed","output":[{"type":"image_generation_call","result":"AA=="}],"usage":{"input_tokens":18,"output_tokens":43}}`, "null", false, 200, ""},
		{"image tool unused", responses, `{"tools":[{"type":"image_generation"}]}`, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":18,"output_tokens":43}}`, "0.0000233", false, 200, ""},
		{"unknown image tool model", responses, `{"tools":[{"type":"image_generation","model":"unknown"}]}`, "", "", false, 400, "unknown_image_model_price"},
		{"missing size", images, `{"prompt":"cat"}`, "", "", false, 400, "invalid_image_size"},
		{"unknown tariff", responses, `{"model":"unknown"}`, "", "", false, 400, "unknown_model_price"},
		{"upstream 429", responses, `{"input":"hi"}`, `{"error":{"message":"limited"}}`, "", false, 429, ""},
	}
	prices, err := loadPrices("model-prices.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader = strings.NewReader(tc.body)
			contentType := "application/json"
			if tc.multipart {
				var encoded bytes.Buffer
				writer := multipart.NewWriter(&encoded)
				part, err := writer.CreateFormFile("file", "sample.bin")
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.WriteString(part, "example bytes")
				_ = writer.Close()
				body, contentType = &encoded, writer.FormDataContentType()
			}
			calls := 0
			g := gateway{
				base: "https://upstream.invalid", key: "test-key", prices: prices,
				textModel: "gpt-6-luna", audioModel: "gpt-transcribe", imageModel: "gpt-image-2.5-sunburst", imageQuality: "low",
				client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					if r.URL.Path != tc.path || r.Header.Get("Authorization") != "Bearer test-key" {
						t.Error("unexpected upstream request")
					}
					if tc.multipart {
						if err := r.ParseMultipartForm(1024); err != nil {
							t.Fatal(err)
						}
						part, _, err := r.FormFile("file")
						if err != nil {
							t.Fatal(err)
						}
						content, _ := io.ReadAll(part)
						_ = part.Close()
						if string(content) != "example bytes" {
							t.Error("file content changed")
						}
						if tc.path == transcriptions && (r.FormValue("model") != "gpt-transcribe" || r.FormValue("response_format") != "json") {
							t.Error("missing transcription defaults")
						}
					} else {
						var input map[string]any
						if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
							t.Fatal(err)
						}
						var original struct {
							Tools []map[string]any
						}
						if err := json.Unmarshal([]byte(tc.body), &original); err != nil {
							t.Fatal(err)
						}
						forwarded, _ := input["tools"].([]any)
						if len(forwarded) != len(original.Tools) {
							t.Fatal("the gateway changed the number of tools")
						}
						for i, requested := range original.Tools {
							tool, ok := forwarded[i].(map[string]any)
							if !ok || tool["type"] != requested["type"] {
								t.Fatal("the gateway changed a tool's type")
							}
							if requested["type"] == "image_generation" {
								model, quality := "gpt-image-2.5-sunburst", "low"
								if value, exists := requested["model"].(string); exists {
									model = value
								}
								if value, exists := requested["quality"].(string); exists {
									quality = value
								}
								if tool["model"] != model || tool["quality"] != quality {
									t.Errorf("unexpected image tool settings: %v", tool)
								}
							}
						}
						if tc.path == images && (input["model"] != "gpt-image-2.5-sunburst" || input["quality"] != "low") {
							t.Error("missing image defaults")
						}
					}
					return &http.Response{
						StatusCode: tc.status, Header: http.Header{"X-Request-Id": {"req_test"}, "Content-Type": {"application/json"}},
						Body: io.NopCloser(strings.NewReader(tc.upstream)),
					}, nil
				})},
			}
			request := httptest.NewRequest("POST", tc.path, body)
			request.Header.Set("Content-Type", contentType)
			recorder := httptest.NewRecorder()
			g.routes().ServeHTTP(recorder, request)
			if recorder.Code != tc.status {
				t.Fatalf("status %d, body %s", recorder.Code, recorder.Body)
			}
			if tc.rejected != "" {
				if calls != 0 || !strings.Contains(recorder.Body.String(), tc.rejected) {
					t.Fatalf("unexpected rejection: %s, upstream calls: %d", recorder.Body, calls)
				}
				return
			}
			if calls != 1 || recorder.Header().Get("X-Request-Id") != "req_test" {
				t.Fatal("upstream call or request ID missing")
			}
			if tc.status >= 400 {
				if recorder.Body.String() != tc.upstream {
					t.Fatal("upstream error body changed")
				}
				return
			}
			var result map[string]json.RawMessage
			if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if string(result["response"]) != tc.upstream {
				t.Fatal("upstream response changed")
			}
			var breakdownKey string
			var breakdownUSD float64
			switch tc.name {
			case "paid searches":
				breakdownKey, breakdownUSD = "web_search", 0.03
			case "generated image":
				breakdownKey, breakdownUSD = "image_generation", 0.00614325
			}
			if breakdownKey != "" {
				var breakdown map[string]float64
				if err := json.Unmarshal(result["cost_breakdown_usd"], &breakdown); err != nil || breakdown[breakdownKey] != breakdownUSD {
					t.Fatalf("unexpected cost breakdown: %s", result["cost_breakdown_usd"])
				}
			} else if _, exists := result["cost_breakdown_usd"]; exists {
				t.Fatalf("unexpected cost breakdown: %s", result["cost_breakdown_usd"])
			}
			if tc.cost == "" || tc.cost == "null" {
				if string(result["cost_usd"]) != tc.cost {
					t.Fatalf("unexpected cost: %s", result["cost_usd"])
				}
				return
			}
			var got, want float64
			if json.Unmarshal(result["cost_usd"], &got) != nil || json.Unmarshal([]byte(tc.cost), &want) != nil || got-want > 1e-12 || want-got > 1e-12 {
				t.Fatalf("expected %s, got %s", tc.cost, result["cost_usd"])
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGatewayTimeout(t *testing.T) {
	prices, err := loadPrices("model-prices.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
	}))
	defer server.Close()
	g := gateway{base: server.URL, textModel: "gpt-6-luna", prices: prices, client: &http.Client{Timeout: 10 * time.Millisecond}}
	r := httptest.NewRequest("POST", responses, strings.NewReader(`{"input":"hi"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	g.routes().ServeHTTP(w, r)
	if w.Code != 504 {
		t.Fatalf("status %d, body %s", w.Code, w.Body)
	}
}
