// Package llm implements a zero-dependency OpenAI-compatible client used to talk to
// domestic LLM gateways (SuperCoding, Kimi, Qwen, GLM, DeepSeek, ...).
//
// It covers Chat Completions (with JSON mode + tolerant JSON extraction), model
// discovery, connectivity testing and image generation. Only the Go standard
// library is used.
package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"novelfilm/internal/domain"
)

const (
	// defaultTimeout is the total budget for a single request (chat or image).
	defaultTimeout = 180 * time.Second
	// maxAttempts is the total number of tries for retryable failures (1 + 3 retries).
	maxAttempts = 4
	// baseBackoff is the initial exponential backoff delay.
	baseBackoff = 500 * time.Millisecond
	// maxBackoff caps the exponential backoff delay.
	maxBackoff = 8 * time.Second
	// maxErrorBodyBytes limits how much of an error response body we read.
	maxErrorBodyBytes = 8 << 10
	// maxImageBytes caps downloaded image payloads (64 MiB).
	maxImageBytes = 64 << 20
)

// Message is a single chat message in an OpenAI-compatible conversation.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatOptions describes one chat completion request.
type ChatOptions struct {
	Model       string
	Messages    []Message
	Temperature float64
	MaxTokens   int
	JSONMode    bool
}

// ChatResult is the normalized outcome of a chat completion call.
type ChatResult struct {
	Content          string
	Model            string
	PromptTokens     int
	CompletionTokens int
}

// ImageResult is the normalized outcome of an image generation call.
type ImageResult struct {
	Data          []byte
	MimeType      string
	RevisedPrompt string
	Model         string
}

// Client is an OpenAI-compatible HTTP client. It is safe for concurrent use.
type Client struct {
	httpClient *http.Client
	// backoff is the initial retry delay; tests may shorten it.
	backoff time.Duration
}

// NewClient returns a Client with a 180s request timeout.
func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: defaultTimeout},
		backoff:    baseBackoff,
	}
}

// ---------------------------------------------------------------------------
// Chat Completions
// ---------------------------------------------------------------------------

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []Message       `json:"messages"`
	Temperature    *float64        `json:"temperature,omitempty"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	Stream         bool            `json:"stream"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Index   int     `json:"index"`
		Message Message `json:"message"`
		Text    string  `json:"text"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *apiError `json:"error"`
}

type apiError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    any    `json:"code"`
	Param   any    `json:"param"`
}

func (e *apiError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("api error (code=%v type=%s)", e.Code, e.Type)
}

// Chat performs an OpenAI-compatible chat completion request.
//
// Retryable failures (HTTP 429/500/502/503/504 and network errors such as EOF or
// connection resets) are retried with exponential backoff, up to 3 retries.
// When opts.JSONMode is set, response_format={"type":"json_object"} is attached;
// if the gateway rejects it with HTTP 400 the request is transparently downgraded
// (response_format removed) and retried once.
func (c *Client) Chat(ctx context.Context, settings domain.AppSettings, opts ChatOptions) (ChatResult, error) {
	if len(opts.Messages) == 0 {
		return ChatResult{}, errors.New("llm: chat requires at least one message")
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = strings.TrimSpace(settings.Routing.FastModel)
	}
	if model == "" {
		return ChatResult{}, errors.New("llm: chat requires a model")
	}

	payload := chatRequest{
		Model:    model,
		Messages: opts.Messages,
	}
	if opts.Temperature > 0 {
		t := opts.Temperature
		payload.Temperature = &t
	}
	if opts.MaxTokens > 0 {
		payload.MaxTokens = opts.MaxTokens
	}
	jsonMode := opts.JSONMode
	if jsonMode {
		payload.ResponseFormat = &responseFormat{Type: "json_object"}
	}

	url := joinURL(settings.BaseURL, "/chat/completions")

	for {
		body, err := json.Marshal(payload)
		if err != nil {
			return ChatResult{}, fmt.Errorf("llm: encode chat request: %w", err)
		}

		raw, status, err := c.doWithRetry(ctx, http.MethodPost, url, settings.APIKey, body)
		if err != nil {
			return ChatResult{}, err
		}

		if status == http.StatusBadRequest && jsonMode && payload.ResponseFormat != nil {
			// Gateway does not support response_format: drop it and retry once.
			payload.ResponseFormat = nil
			jsonMode = false
			continue
		}

		if status < 200 || status >= 300 {
			return ChatResult{}, newHTTPError(status, raw)
		}

		var parsed chatResponse
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return ChatResult{}, fmt.Errorf("llm: decode chat response: %w", err)
		}
		if parsed.Error != nil {
			return ChatResult{}, fmt.Errorf("llm: %w", parsed.Error)
		}
		if len(parsed.Choices) == 0 {
			return ChatResult{}, errors.New("llm: chat response contained no choices")
		}

		content := parsed.Choices[0].Message.Content
		if content == "" {
			content = parsed.Choices[0].Text
		}
		resModel := parsed.Model
		if resModel == "" {
			resModel = model
		}
		return ChatResult{
			Content:          content,
			Model:            resModel,
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
		}, nil
	}
}

// ChatJSON calls Chat and decodes the (possibly wrapped) JSON payload into dest.
func (c *Client) ChatJSON(ctx context.Context, settings domain.AppSettings, opts ChatOptions, dest any) (ChatResult, error) {
	opts.JSONMode = true
	res, err := c.Chat(ctx, settings, opts)
	if err != nil {
		return res, err
	}
	extracted := ExtractJSON(res.Content)
	if extracted == "" {
		return res, fmt.Errorf("llm: no JSON found in model output: %s", truncate(res.Content, 200))
	}
	if err := json.Unmarshal([]byte(extracted), dest); err != nil {
		return res, fmt.Errorf("llm: decode JSON payload: %w", err)
	}
	return res, nil
}

// ---------------------------------------------------------------------------
// Model discovery & connectivity
// ---------------------------------------------------------------------------

type modelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
	Models []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"models"`
	Error *apiError `json:"error"`
}

// FetchModels lists the gateway model IDs, sorted and de-duplicated.
func (c *Client) FetchModels(ctx context.Context, settings domain.AppSettings) ([]string, error) {
	url := joinURL(settings.BaseURL, "/models")
	raw, status, err := c.doWithRetry(ctx, http.MethodGet, url, settings.APIKey, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, newHTTPError(status, raw)
	}

	var parsed modelsResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("llm: decode models response: %w", err)
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("llm: %w", parsed.Error)
	}

	seen := make(map[string]struct{}, len(parsed.Data)+len(parsed.Models))
	out := make([]string, 0, len(parsed.Data)+len(parsed.Models))
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, m := range parsed.Data {
		add(m.ID)
	}
	for _, m := range parsed.Models {
		if m.ID != "" {
			add(m.ID)
		} else {
			add(m.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// TestConnection verifies gateway connectivity. It prefers the cheap /models
// endpoint and falls back to a minimal chat completion when /models is missing.
// The returned string is a short human-readable summary for the UI.
func (c *Client) TestConnection(ctx context.Context, settings domain.AppSettings) (string, error) {
	models, err := c.FetchModels(ctx, settings)
	if err == nil {
		return fmt.Sprintf("连接成功，发现 %d 个可用模型", len(models)), nil
	}
	if !isStatus(err, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented) {
		return "", err
	}

	model := strings.TrimSpace(settings.Routing.FastModel)
	if model == "" && len(settings.Models) > 0 {
		model = settings.Models[0]
	}
	res, chatErr := c.Chat(ctx, settings, ChatOptions{
		Model:     model,
		Messages:  []Message{{Role: "user", Content: "ping"}},
		MaxTokens: 8,
	})
	if chatErr != nil {
		return "", chatErr
	}
	return fmt.Sprintf("连接成功，模型 %s 已响应", res.Model), nil
}

// ---------------------------------------------------------------------------
// Image generation
// ---------------------------------------------------------------------------

type imageRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Size   string `json:"size,omitempty"`
	N      int    `json:"n"`
}

type imageResponse struct {
	Created int64 `json:"created"`
	Data    []struct {
		B64JSON       string `json:"b64_json"`
		URL           string `json:"url"`
		RevisedPrompt string `json:"revised_prompt"`
	} `json:"data"`
	Model string    `json:"model"`
	Error *apiError `json:"error"`
}

// GenerateImage calls POST <base_url>/images/generations and returns the raw
// image bytes. Both `b64_json` and `url` response shapes are supported; when a
// URL is returned the image is downloaded and its MIME type sniffed.
func (c *Client) GenerateImage(ctx context.Context, settings domain.AppSettings, model, prompt, size string) (ImageResult, error) {
	if strings.TrimSpace(prompt) == "" {
		return ImageResult{}, errors.New("llm: image generation requires a prompt")
	}
	if strings.TrimSpace(model) == "" {
		model = strings.TrimSpace(settings.Routing.ImageModel)
	}
	if strings.TrimSpace(model) == "" {
		return ImageResult{}, errors.New("llm: image generation requires a model")
	}

	payload := imageRequest{Model: model, Prompt: prompt, Size: strings.TrimSpace(size), N: 1}
	body, err := json.Marshal(payload)
	if err != nil {
		return ImageResult{}, fmt.Errorf("llm: encode image request: %w", err)
	}

	url := joinURL(settings.BaseURL, "/images/generations")
	raw, status, err := c.doWithRetry(ctx, http.MethodPost, url, settings.APIKey, body)
	if err != nil {
		return ImageResult{}, err
	}
	if status < 200 || status >= 300 {
		return ImageResult{}, newHTTPError(status, raw)
	}

	var parsed imageResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ImageResult{}, fmt.Errorf("llm: decode image response: %w", err)
	}
	if parsed.Error != nil {
		return ImageResult{}, fmt.Errorf("llm: %w", parsed.Error)
	}
	if len(parsed.Data) == 0 {
		return ImageResult{}, errors.New("llm: image response contained no data")
	}

	item := parsed.Data[0]
	resModel := parsed.Model
	if resModel == "" {
		resModel = model
	}
	result := ImageResult{RevisedPrompt: item.RevisedPrompt, Model: resModel}

	switch {
	case strings.TrimSpace(item.B64JSON) != "":
		data, err := decodeBase64Image(item.B64JSON)
		if err != nil {
			return ImageResult{}, err
		}
		result.Data = data
		result.MimeType = sniffImageMime(data)
	case strings.TrimSpace(item.URL) != "":
		data, mime, err := c.downloadImage(ctx, item.URL)
		if err != nil {
			return ImageResult{}, err
		}
		result.Data = data
		result.MimeType = mime
	default:
		return ImageResult{}, errors.New("llm: image response has neither b64_json nor url")
	}
	return result, nil
}

// downloadImage fetches a remote image, sniffing its MIME type from the bytes.
func (c *Client) downloadImage(ctx context.Context, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("llm: build image download request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("llm: download image: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		return nil, "", newHTTPError(resp.StatusCode, body)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes))
	if err != nil {
		return nil, "", fmt.Errorf("llm: read image body: %w", err)
	}
	if len(data) == 0 {
		return nil, "", errors.New("llm: downloaded image is empty")
	}
	mime := sniffImageMime(data)
	if mime == "" {
		mime = strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	}
	if mime == "" {
		mime = "application/octet-stream"
	}
	return data, mime, nil
}

// decodeBase64Image decodes a b64_json payload, tolerating data-URI prefixes.
func decodeBase64Image(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if idx := strings.Index(raw, "base64,"); idx >= 0 {
		raw = raw[idx+len("base64,"):]
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		// Some gateways emit URL-safe or unpadded base64.
		if alt, altErr := base64.RawStdEncoding.DecodeString(strings.TrimRight(raw, "=")); altErr == nil {
			return alt, nil
		}
		return nil, fmt.Errorf("llm: decode b64_json: %w", err)
	}
	return data, nil
}

// sniffImageMime detects common image formats from magic bytes.
func sniffImageMime(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	detected := http.DetectContentType(data)
	if strings.HasPrefix(detected, "image/") {
		return detected
	}
	// http.DetectContentType does not know WebP.
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	return detected
}

// ---------------------------------------------------------------------------
// JSON extraction
// ---------------------------------------------------------------------------

// ExtractJSON pulls the first valid JSON value out of a model response.
//
// It tolerates the shapes domestic gateways commonly emit:
//
//	```json
//	{"a": 1}
//	```
//
//	```
//	[1, 2, 3]
//	```
//
//	好的，结果如下：{"a": 1} 希望有帮助。
//
// It returns "" when no valid JSON object or array can be found.
func ExtractJSON(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}

	// 1. Fenced code blocks (```json ... ``` or ``` ... ```).
	for _, block := range fencedBlocks(text) {
		if candidate := firstJSONValue(block); candidate != "" {
			return candidate
		}
	}

	// 2. Bare JSON, possibly surrounded by prose.
	if candidate := firstJSONValue(text); candidate != "" {
		return candidate
	}

	// 3. Whole payload is already valid JSON (e.g. a quoted string or number).
	if json.Valid([]byte(text)) {
		return text
	}
	return ""
}

// fencedBlocks returns the contents of every ``` fenced block in text.
func fencedBlocks(text string) []string {
	var blocks []string
	rest := text
	for {
		start := strings.Index(rest, "```")
		if start < 0 {
			break
		}
		after := rest[start+3:]
		// Skip an optional language tag on the opening fence line.
		if nl := strings.IndexByte(after, '\n'); nl >= 0 {
			line := strings.TrimSpace(after[:nl])
			if !strings.ContainsAny(line, "{}[]") {
				after = after[nl+1:]
			}
		}
		end := strings.Index(after, "```")
		if end < 0 {
			// Unterminated fence: treat the remainder as the block body.
			blocks = append(blocks, after)
			break
		}
		blocks = append(blocks, after[:end])
		rest = after[end+3:]
	}
	return blocks
}

// firstJSONValue scans text for the first balanced {...} or [...] span that
// parses as valid JSON. String literals and escapes are respected so braces
// inside strings do not confuse the scanner.
func firstJSONValue(text string) string {
	for i := 0; i < len(text); i++ {
		if text[i] != '{' && text[i] != '[' {
			continue
		}
		if end := balancedEnd(text, i); end > i {
			candidate := text[i : end+1]
			if json.Valid([]byte(candidate)) {
				return candidate
			}
		}
	}
	return ""
}

// balancedEnd returns the index of the bracket that closes the one at start,
// or -1 when the span is unbalanced.
func balancedEnd(text string, start int) int {
	depth := 0
	inString := false
	escaped := false

	for i := start; i < len(text); i++ {
		ch := text[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case ch == '\\':
				escaped = true
			case ch == '"':
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return i
			}
			if depth < 0 {
				return -1
			}
		}
	}
	return -1
}

// ---------------------------------------------------------------------------
// Transport helpers
// ---------------------------------------------------------------------------

// doWithRetry performs the request, retrying retryable statuses and transient
// network failures with exponential backoff. It returns the final body and
// status code; non-2xx responses are returned (not errored) so callers can
// inspect them.
func (c *Client) doWithRetry(ctx context.Context, method, url, apiKey string, body []byte) ([]byte, int, error) {
	delay := c.backoff
	if delay <= 0 {
		delay = baseBackoff
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		raw, status, err := c.do(ctx, method, url, apiKey, body)
		if err == nil && !isRetryableStatus(status) {
			return raw, status, nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			if !isRetryableNetErr(err) {
				return nil, 0, err
			}
			lastErr = err
		} else {
			lastErr = newHTTPError(status, raw)
		}

		if attempt == maxAttempts {
			break
		}
		if err := sleepCtx(ctx, delay); err != nil {
			return nil, 0, err
		}
		delay *= 2
		if delay > maxBackoff {
			delay = maxBackoff
		}
	}
	return nil, 0, fmt.Errorf("llm: request failed after %d attempts: %w", maxAttempts, lastErr)
}

// do executes a single HTTP request and returns the response body and status.
func (c *Client) do(ctx context.Context, method, url, apiKey string, body []byte) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, 0, fmt.Errorf("llm: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key := strings.TrimSpace(apiKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("llm: %s %s: %w", method, url, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("llm: read response body: %w", err)
	}
	return raw, resp.StatusCode, nil
}

// isRetryableStatus reports whether an HTTP status warrants a retry.
func isRetryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	}
	return false
}

// isRetryableNetErr reports whether a transport error is transient (EOF, reset,
// timeout, ...). Context cancellation is never retried.
func isRetryableNetErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"eof", "connection reset", "broken pipe", "timeout",
		"temporarily unavailable", "connection refused", "server closed",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// sleepCtx waits for d or until ctx is done.
func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// httpError carries an HTTP status plus a trimmed response body.
type httpError struct {
	Status int
	Body   string
}

func (e *httpError) Error() string {
	body := strings.TrimSpace(e.Body)
	if body == "" {
		return fmt.Sprintf("llm: gateway returned HTTP %d", e.Status)
	}
	return fmt.Sprintf("llm: gateway returned HTTP %d: %s", e.Status, truncate(body, 400))
}

func newHTTPError(status int, body []byte) *httpError {
	return &httpError{Status: status, Body: string(body)}
}

// isStatus reports whether err is an *httpError with one of the given statuses.
func isStatus(err error, statuses ...int) bool {
	var he *httpError
	if !errors.As(err, &he) {
		return false
	}
	for _, s := range statuses {
		if he.Status == s {
			return true
		}
	}
	return false
}

// joinURL concatenates a base URL and an absolute path, tolerating trailing
// slashes on the base and missing leading slashes on the path.
func joinURL(base, path string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "https://supercoding.me/v1"
	}
	base = strings.TrimRight(base, "/")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return base + path
}

// truncate shortens s to at most n runes, appending an ellipsis when cut.
func truncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}
