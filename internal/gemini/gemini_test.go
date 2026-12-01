package gemini

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGenerateCountsSearches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"candidates": [{"content": {"parts": [{"text": "{}"}]}, "finishReason": "STOP",
				"groundingMetadata": {"webSearchQueries": ["rent cairo", "rent berlin"],
					"groundingChunks": [{"web": {"uri": "https://example.com", "title": "Example"}}]}}],
			"usageMetadata": {"promptTokenCount": 1000, "candidatesTokenCount": 100, "thoughtsTokenCount": 100}
		}`))
	}))
	defer srv.Close()
	c := &Client{APIKey: "key", ModelID: "m", Endpoint: srv.URL}

	ans, usage, err := c.GenerateWith(context.Background(), []Part{{Text: "hi"}}, map[string]any{}, Options{Search: true})
	if err != nil {
		t.Fatal(err)
	}
	if usage != (Usage{InputTokens: 1000, OutputTokens: 200, SearchQueries: 2}) || len(ans.Sources) != 1 {
		t.Errorf("usage = %+v, sources = %v", usage, ans.Sources)
	}
	// 1000 × 0.75 + 200 × 3.75 + 2 searches at $14 / 1000 (14000 micros each).
	if got := usage.CostMicros(Prices{InputPerM: 0.75, OutputPerM: 3.75, SearchPerK: 14}); got != 1500+28000 {
		t.Errorf("cost = %d", got)
	}
	if !(Usage{SearchQueries: 1}).Billed() || (Usage{}).Billed() {
		t.Error("billed")
	}
}

func TestGenerateGrounded(t *testing.T) {
	var reqs []map[string]any
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		reqs = append(reqs, body)
		_, search := body["tools"]
		if _, told := body["systemInstruction"]; told != search {
			t.Errorf("system instruction %v with search %v", told, search)
		}
		if search {
			if fail {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error": {"message": "search unsupported"}}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"candidates": [{"content": {"parts": [{"text": "Round trip CAI-IST on Dec 8: 9,800 EGP"}]}, "finishReason": "STOP",
					"groundingMetadata": {"webSearchQueries": ["cairo istanbul flights"],
						"groundingChunks": [{"web": {"uri": "https://example.com/flights", "title": "Flights"}}]}}],
				"usageMetadata": {"promptTokenCount": 100, "candidatesTokenCount": 50}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"candidates": [{"content": {"parts": [{"text": "{\"fare\": 9800}"}]}, "finishReason": "STOP"}],
			"usageMetadata": {"promptTokenCount": 200, "candidatesTokenCount": 20}
		}`))
	}))
	defer srv.Close()
	c := &Client{APIKey: "key", ModelID: "m", Endpoint: srv.URL}
	schema := map[string]any{"type": "object"}

	ans, usage, err := c.GenerateGrounded(context.Background(), []Part{{Text: "fare?"}}, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 2 {
		t.Fatalf("%d calls", len(reqs))
	}
	// The research in plain text (JSON stops the search), then the JSON
	// without search, given the findings.
	if gen, _ := reqs[0]["generationConfig"].(map[string]any); gen["responseMimeType"] != nil {
		t.Errorf("the research asked for JSON: %v", gen)
	}
	if _, search := reqs[1]["tools"]; search {
		t.Error("the JSON call searched")
	}
	if gen, _ := reqs[1]["generationConfig"].(map[string]any); gen["responseMimeType"] != "application/json" {
		t.Errorf("the answer isn't JSON: %v", gen)
	}
	if b, _ := json.Marshal(reqs[1]["contents"]); !strings.Contains(string(b), "9,800 EGP") || !strings.Contains(string(b), "Answer with the JSON only") {
		t.Errorf("findings or format not passed on: %s", b)
	}
	if b, _ := json.Marshal(reqs[0]["contents"]); strings.Contains(string(b), "Answer with the JSON") {
		t.Errorf("the research asked for JSON: %s", b)
	}
	if ans.Text != `{"fare": 9800}` || !ans.Searched || ans.SearchErr != nil || len(ans.Sources) != 1 {
		t.Errorf("answer = %+v", ans)
	}
	if usage != (Usage{InputTokens: 300, OutputTokens: 70, SearchQueries: 1}) {
		t.Errorf("usage = %+v", usage)
	}

	// A search refused (unbilled): answered without it, telling why.
	reqs, fail = nil, true
	ans, _, err = c.GenerateGrounded(context.Background(), []Part{{Text: "fare?"}}, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 2 || ans.Searched || ans.SearchErr == nil || !strings.Contains(ans.SearchErr.Error(), "search unsupported") {
		t.Errorf("answer = %+v, calls %d", ans, len(reqs))
	}
}
