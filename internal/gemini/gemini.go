// Package gemini calls Gemini's generateContent over plain net/http, asking
// for JSON following a schema.
package gemini

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// DefaultEndpoint is Gemini's API base.
const DefaultEndpoint = "https://generativelanguage.googleapis.com/v1beta"

// ErrNoAnswer is a call answered without any text: blocked, or no candidate.
var ErrNoAnswer = errors.New("gemini gave no answer")

// Usage is what a call used, as billed.
type Usage struct {
	InputTokens int
	// OutputTokens include the thinking ones.
	OutputTokens int
	// SearchQueries are the Google Search queries a grounded call
	// (Options.Search) ran, billed apart from the tokens.
	SearchQueries int
}

// Add is the usage of both calls.
func (u Usage) Add(o Usage) Usage {
	return Usage{
		InputTokens:   u.InputTokens + o.InputTokens,
		OutputTokens:  u.OutputTokens + o.OutputTokens,
		SearchQueries: u.SearchQueries + o.SearchQueries,
	}
}

// Billed tells the call used anything billed.
func (u Usage) Billed() bool {
	return u.InputTokens > 0 || u.OutputTokens > 0 || u.SearchQueries > 0
}

// Prices are dollars per million tokens and per thousand search queries.
type Prices struct {
	InputPerM, OutputPerM, SearchPerK float64
}

// CostMicros is the usage's cost in millionths of a dollar at the prices.
func (u Usage) CostMicros(p Prices) int64 {
	return int64(math.Round(float64(u.InputTokens)*p.InputPerM + float64(u.OutputTokens)*p.OutputPerM + float64(u.SearchQueries)*p.SearchPerK*1000))
}

// Part is a piece of the prompt: text or inline data (e.g. an image).
type Part struct {
	Text       string      `json:"text,omitempty"`
	InlineData *InlineData `json:"inlineData,omitempty"`
}

type InlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

// Inline is a part of the data, base64 encoded.
func Inline(mimeType string, data []byte) Part {
	return Part{InlineData: &InlineData{MimeType: mimeType, Data: base64.StdEncoding.EncodeToString(data)}}
}

// Client calls a Gemini model.
type Client struct {
	APIKey string
	// ModelID is e.g. gemini-3.8-flash.
	ModelID string
	// ThinkingLevel (MINIMAL, LOW, ...), empty for the model's default.
	ThinkingLevel string
	// Endpoint is the API base, DefaultEndpoint when empty.
	Endpoint string
	HTTP     *http.Client
}

// New is a client of the model, nil without an API key.
func New(apiKey, model, thinkingLevel string) *Client {
	if apiKey == "" {
		return nil
	}
	return &Client{APIKey: apiKey, ModelID: model, ThinkingLevel: thinkingLevel, HTTP: &http.Client{Timeout: 3 * time.Minute}}
}

func (c *Client) Model() string { return c.ModelID }

// Answer is the text of the first candidate (the JSON asked for).
type Answer struct {
	Text         string
	FinishReason string
	// Sources are the web pages a grounded answer (Options.Search) used.
	Sources []Source
	// Searched tells a grounded answer did search the web (some queries
	// ran or pages were used): GenerateGrounded's can answer without,
	// SearchErr telling why (for the caller to log).
	Searched  bool
	SearchErr error
}

// Source is a web page an answer was grounded on.
type Source struct {
	Title string
	URL   string
}

// Options change a call.
type Options struct {
	// Search grounds the answer on Google Search.
	Search bool
}

type generateResponse struct {
	Candidates []struct {
		Content struct {
			Parts []Part `json:"parts"`
		} `json:"content"`
		FinishReason      string `json:"finishReason"`
		GroundingMetadata struct {
			WebSearchQueries []string `json:"webSearchQueries"`
			GroundingChunks  []struct {
				Web *struct {
					URI   string `json:"uri"`
					Title string `json:"title"`
				} `json:"web"`
			} `json:"groundingChunks"`
		} `json:"groundingMetadata"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Generate asks the model for JSON following schema. The usage is returned
// even on errors when the call was billed.
func (c *Client) Generate(ctx context.Context, parts []Part, schema map[string]any) (*Answer, Usage, error) {
	return c.GenerateWith(ctx, parts, schema, Options{})
}

// GenerateWith is Generate with options.
func (c *Client) GenerateWith(ctx context.Context, parts []Part, schema map[string]any, opts Options) (*Answer, Usage, error) {
	// A nil schema asks for plain text (a grounded search's findings).
	gen := map[string]any{}
	if schema != nil {
		gen["responseMimeType"] = "application/json"
		gen["responseJsonSchema"] = schema
	}
	if c.ThinkingLevel != "" {
		gen["thinkingConfig"] = map[string]any{"thinkingLevel": c.ThinkingLevel}
	}
	payload := map[string]any{
		"contents":         []map[string]any{{"role": "user", "parts": parts}},
		"generationConfig": gen,
	}
	if opts.Search {
		payload["tools"] = []map[string]any{{"google_search": map[string]any{}}}
		// The model decides whether to search: told to, with today's date
		// (else it answers from what it knows).
		payload["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": searchInstruction(time.Now())}}}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, Usage{}, err
	}

	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/models/%s:generateContent", endpoint, c.ModelID), bytes.NewReader(body))
	if err != nil {
		return nil, Usage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.APIKey)

	httpc := c.HTTP
	if httpc == nil {
		httpc = http.DefaultClient
	}
	res, err := httpc.Do(req)
	if err != nil {
		return nil, Usage{}, fmt.Errorf("calling gemini: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, Usage{}, fmt.Errorf("reading gemini's answer: %w", err)
	}

	var gr generateResponse
	if err := json.Unmarshal(raw, &gr); err != nil {
		return nil, Usage{}, fmt.Errorf("gemini answered %d: %s", res.StatusCode, truncate(string(raw), 300))
	}
	usage := Usage{
		InputTokens:  gr.UsageMetadata.PromptTokenCount,
		OutputTokens: gr.UsageMetadata.CandidatesTokenCount + gr.UsageMetadata.ThoughtsTokenCount,
	}
	for _, c := range gr.Candidates {
		usage.SearchQueries += len(c.GroundingMetadata.WebSearchQueries)
	}
	if res.StatusCode != http.StatusOK {
		msg := res.Status
		if gr.Error != nil && gr.Error.Message != "" {
			msg = gr.Error.Message
		}
		return nil, usage, fmt.Errorf("gemini answered %d: %s", res.StatusCode, msg)
	}
	if gr.PromptFeedback.BlockReason != "" {
		return nil, usage, fmt.Errorf("%w (blocked: %s)", ErrNoAnswer, gr.PromptFeedback.BlockReason)
	}
	if len(gr.Candidates) == 0 {
		return nil, usage, ErrNoAnswer
	}
	var text strings.Builder
	for _, p := range gr.Candidates[0].Content.Parts {
		text.WriteString(p.Text)
	}
	ans := &Answer{Text: text.String(), FinishReason: gr.Candidates[0].FinishReason}
	for _, ch := range gr.Candidates[0].GroundingMetadata.GroundingChunks {
		if ch.Web != nil && ch.Web.URI != "" {
			ans.Sources = append(ans.Sources, Source{Title: ch.Web.Title, URL: ch.Web.URI})
		}
	}
	ans.Searched = usage.SearchQueries > 0 || len(ans.Sources) > 0
	return ans, usage, nil
}

// searchInstruction tells a grounded call's model to search first.
func searchInstruction(now time.Time) string {
	return "You have Google Search enabled. Always use Google Search to look up real-time, current information before answering, " +
		"even when you think you know: prices, fees and rates change. Today's date is " + now.UTC().Format("2006-01-02") + "."
}

// researchIntro starts a grounded call's search: the question to research,
// its findings reported as text (a call asking for JSON never searches).
const researchIntro = "First, research the question below with Google Search: run the searches it needs and report what you find, " +
	"the figures with their sources, in plain text. Don't answer in JSON and don't make figures up: say what you couldn't find.\n\n---\n\n"

// findingsIntro joins a search's findings to the question for the JSON.
const findingsIntro = "\n\n---\n\nA Google Search for the above found the following. Use its figures (converted to the currencies asked for) and estimate only what it doesn't cover:\n\n"

// jsonOnly ends a grounded call's JSON one: the question (asked plain to
// the research) gets its answer format there only.
const jsonOnly = "\n\nAnswer with the JSON only."

// GenerateGrounded asks the model for JSON following schema, grounded on
// Google Search, in two calls: a model asked for JSON doesn't search, so
// the question (parts: without any answer format, which would keep it from
// searching) is researched in plain text first (search on), then its
// findings turned into the JSON (search off). When the research fails
// unbilled it answers without: Answer.Searched false, SearchErr why (for
// the caller to log). The usage is both calls'.
func (c *Client) GenerateGrounded(ctx context.Context, parts []Part, schema map[string]any) (*Answer, Usage, error) {
	unsearched := func(usage Usage, why error) (*Answer, Usage, error) {
		ans, again, err := c.Generate(ctx, append(append([]Part{}, parts...), Part{Text: jsonOnly}), schema)
		if ans != nil {
			ans.SearchErr = why
		}
		return ans, usage.Add(again), err
	}
	research := append([]Part{{Text: researchIntro}}, parts...)
	found, usage, err := c.GenerateWith(ctx, research, nil, Options{Search: true})
	switch {
	case err != nil && (usage.Billed() || ctx.Err() != nil):
		return nil, usage, err
	case err != nil:
		return unsearched(usage, err)
	case strings.TrimSpace(found.Text) == "":
		return unsearched(usage, fmt.Errorf("%w (finish reason %s)", ErrNoAnswer, found.FinishReason))
	}
	structure := append(append([]Part{}, parts...), Part{Text: findingsIntro + found.Text + jsonOnly})
	ans, again, err := c.Generate(ctx, structure, schema)
	usage = usage.Add(again)
	if err != nil {
		return nil, usage, err
	}
	ans.Sources, ans.Searched = found.Sources, found.Searched
	if !found.Searched {
		ans.SearchErr = errors.New("the model ran no search")
	}
	return ans, usage, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
