package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"novelfilm/internal/domain"
)

// testSettings builds AppSettings pointing at a test server.
func testSettings(baseURL string) domain.AppSettings {
	s := domain.DefaultSettings(baseURL, "sk-test-key")
	return s
}

// newTestClient returns a Client with a negligible backoff so retry tests are fast.
func newTestClient() *Client {
	c := NewClient()
	c.backoff = time.Millisecond
	return c
}

func TestNewClientTimeout(t *testing.T) {
	c := NewClient()
	if c.httpClient == nil {
		t.Fatal("httpClient is nil")
	}
	if c.httpClient.Timeout != 180*time.Second {
		t.Fatalf("timeout = %v, want 180s", c.httpClient.Timeout)
	}
}

func TestChatSuccess(t *testing.T) {
	var gotPath, gotAuth, gotMethod string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotMethod = r.Method
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"model": "kimi-k3.1-pro",
			"choices": [{"index":0,"message":{"role":"assistant","content":"你好，世界"}}],
			"usage": {"prompt_tokens": 12, "completion_tokens": 34, "total_tokens": 46}
		}`))
	}))
	defer srv.Close()

	c := newTestClient()
	res, err := c.Chat(context.Background(), testSettings(srv.URL), ChatOptions{
		Model:       "kimi-k3.1-pro",
		Messages:    []Message{{Role: "user", Content: "hi"}},
		Temperature: 0.7,
		MaxTokens:   256,
	})
	if err != nil {
		t.Fatalf("Chat error: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Errorf("method = %s, want POST", gotMethod)
	}
	if gotPath != "/chat/completions" {
		t.Errorf("path = %s, want /chat/completions", gotPath)
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotBody["model"] != "kimi-k3.1-pro" {
		t.Errorf("request model = %v", gotBody["model"])
	}
	if gotBody["max_tokens"] != float64(256) {
		t.Errorf("request max_tokens = %v", gotBody["max_tokens"])
	}
	if _, ok := gotBody["response_format"]; ok {
		t.Errorf("response_format should be absent when JSONMode=false")
	}

	if res.Content != "你好，世界" {
		t.Errorf("content = %q", res.Content)
	}
	if res.Model != "kimi-k3.1-pro" {
		t.Errorf("model = %q", res.Model)
	}
	if res.PromptTokens != 12 || res.CompletionTokens != 34 {
		t.Errorf("usage = %d/%d, want 12/34", res.PromptTokens, res.CompletionTokens)
	}
}

func TestChatDefaultsModelFromRouting(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	if _, err := c.Chat(context.Background(), testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
	}); err != nil {
		t.Fatalf("Chat error: %v", err)
	}
	if gotBody["model"] != "deepseek-v4.1-flash" {
		t.Errorf("model = %v, want routing fast model", gotBody["model"])
	}
}

func TestChatRequiresMessages(t *testing.T) {
	c := newTestClient()
	if _, err := c.Chat(context.Background(), testSettings("http://127.0.0.1:1"), ChatOptions{}); err == nil {
		t.Fatal("expected error for empty messages")
	}
}

func TestChatRetriesOnRetryableStatus(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"message":"overloaded"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"recovered"}}]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	res, err := c.Chat(context.Background(), testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Chat error: %v", err)
	}
	if res.Content != "recovered" {
		t.Errorf("content = %q", res.Content)
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Errorf("attempts = %d, want 3", got)
	}
}

func TestChatRetriesOn429ThenGivesUp(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer srv.Close()

	c := newTestClient()
	_, err := c.Chat(context.Background(), testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if got := atomic.LoadInt32(&attempts); got != maxAttempts {
		t.Errorf("attempts = %d, want %d", got, maxAttempts)
	}
	if !strings.Contains(err.Error(), "429") {
		t.Errorf("error should mention 429: %v", err)
	}
}

func TestChatRetriesOnNetworkEOF(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			// Hijack and close the connection to simulate an EOF.
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("hijack unsupported")
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"after-eof"}}]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	res, err := c.Chat(context.Background(), testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Chat error: %v", err)
	}
	if res.Content != "after-eof" {
		t.Errorf("content = %q", res.Content)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Errorf("attempts = %d, want 2", got)
	}
}

func TestChatDoesNotRetryOn400(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"bad request"}}`))
	}))
	defer srv.Close()

	c := newTestClient()
	_, err := c.Chat(context.Background(), testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Errorf("attempts = %d, want 1", got)
	}
}

func TestChatJSONModeDowngradeOn400(t *testing.T) {
	var attempts int32
	var sawResponseFormat []bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		_, has := body["response_format"]
		sawResponseFormat = append(sawResponseFormat, has)

		if has {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format is not supported by this model"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"ok\":true}"}}]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	res, err := c.Chat(context.Background(), testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
		JSONMode: true,
	})
	if err != nil {
		t.Fatalf("Chat error: %v", err)
	}
	if res.Content != `{"ok":true}` {
		t.Errorf("content = %q", res.Content)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Errorf("attempts = %d, want 2", got)
	}
	if len(sawResponseFormat) != 2 || !sawResponseFormat[0] || sawResponseFormat[1] {
		t.Errorf("response_format presence = %v, want [true false]", sawResponseFormat)
	}
}

func TestChatJSONModeAttachesResponseFormat(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"a\":1}"}}]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	if _, err := c.Chat(context.Background(), testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
		JSONMode: true,
	}); err != nil {
		t.Fatalf("Chat error: %v", err)
	}

	rf, ok := gotBody["response_format"].(map[string]any)
	if !ok {
		t.Fatalf("response_format missing: %v", gotBody["response_format"])
	}
	if rf["type"] != "json_object" {
		t.Errorf("response_format.type = %v, want json_object", rf["type"])
	}
}

func TestChatJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := "好的，以下是结果：\n```json\n{\"title\":\"长夜\",\"episodes\":[{\"no\":1}]}\n```\n希望有帮助。"
		payload, _ := json.Marshal(map[string]any{
			"model": "qwen4-max",
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": content}},
			},
			"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 7},
		})
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	type episode struct {
		No int `json:"no"`
	}
	type script struct {
		Title    string    `json:"title"`
		Episodes []episode `json:"episodes"`
	}

	var dest script
	c := newTestClient()
	res, err := c.ChatJSON(context.Background(), testSettings(srv.URL), ChatOptions{
		Model:    "qwen4-max",
		Messages: []Message{{Role: "user", Content: "写剧本"}},
	}, &dest)
	if err != nil {
		t.Fatalf("ChatJSON error: %v", err)
	}
	if dest.Title != "长夜" {
		t.Errorf("title = %q", dest.Title)
	}
	if len(dest.Episodes) != 1 || dest.Episodes[0].No != 1 {
		t.Errorf("episodes = %+v", dest.Episodes)
	}
	if res.PromptTokens != 5 || res.CompletionTokens != 7 {
		t.Errorf("usage = %d/%d", res.PromptTokens, res.CompletionTokens)
	}
}

func TestChatJSONNoJSONInOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"抱歉，我无法完成。"}}]}`))
	}))
	defer srv.Close()

	var dest map[string]any
	c := newTestClient()
	if _, err := c.ChatJSON(context.Background(), testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, &dest); err == nil {
		t.Fatal("expected error when no JSON present")
	}
}

func TestExtractJSON(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "plain object",
			in:   `{"a":1}`,
			want: `{"a":1}`,
		},
		{
			name: "json fenced block",
			in:   "```json\n{\"a\": 1, \"b\": [2,3]}\n```",
			want: `{"a": 1, "b": [2,3]}`,
		},
		{
			name: "bare fenced block",
			in:   "```\n[1, 2, 3]\n```",
			want: `[1, 2, 3]`,
		},
		{
			name: "prose around object",
			in:   `好的，结果如下：{"name":"林夏","age":24} 希望有帮助。`,
			want: `{"name":"林夏","age":24}`,
		},
		{
			name: "prose around array",
			in:   "Here you go: [{\"id\":1},{\"id\":2}] done.",
			want: `[{"id":1},{"id":2}]`,
		},
		{
			name: "nested braces",
			in:   `prefix {"a":{"b":{"c":1}},"d":2} suffix`,
			want: `{"a":{"b":{"c":1}},"d":2}`,
		},
		{
			name: "braces inside strings",
			in:   `{"text":"a } b { c","ok":true}`,
			want: `{"text":"a } b { c","ok":true}`,
		},
		{
			name: "escaped quotes inside strings",
			in:   `{"text":"say \"hi\" }","ok":true}`,
			want: `{"text":"say \"hi\" }","ok":true}`,
		},
		{
			name: "fenced block with prose outside",
			in:   "分析如下：\n```json\n{\"x\":1}\n```\n以上。",
			want: `{"x":1}`,
		},
		{
			name: "invalid json in fence falls back to prose",
			in:   "```json\nnot json\n```\n结果：{\"y\":2}",
			want: `{"y":2}`,
		},
		{
			name: "no json",
			in:   "抱歉，我无法完成这个请求。",
			want: "",
		},
		{
			name: "empty",
			in:   "   ",
			want: "",
		},
		{
			name: "unbalanced braces",
			in:   `{"a": 1`,
			want: "",
		},
		{
			name: "unterminated fence",
			in:   "```json\n{\"z\":9}",
			want: `{"z":9}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractJSON(tc.in); got != tc.want {
				t.Errorf("ExtractJSON(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestFetchModels(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[
			{"id":"qwen4-max"},
			{"id":"kimi-k3.1-pro"},
			{"id":"qwen4-max"},
			{"id":"glm-5.3"}
		]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	models, err := c.FetchModels(context.Background(), testSettings(srv.URL))
	if err != nil {
		t.Fatalf("FetchModels error: %v", err)
	}
	if gotPath != "/models" {
		t.Errorf("path = %s, want /models", gotPath)
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	want := []string{"glm-5.3", "kimi-k3.1-pro", "qwen4-max"}
	if len(models) != len(want) {
		t.Fatalf("models = %v, want %v", models, want)
	}
	for i := range want {
		if models[i] != want[i] {
			t.Errorf("models[%d] = %q, want %q", i, models[i], want[i])
		}
	}
}

func TestFetchModelsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer srv.Close()

	c := newTestClient()
	if _, err := c.FetchModels(context.Background(), testSettings(srv.URL)); err == nil {
		t.Fatal("expected error for 401")
	}
}

func TestTestConnectionViaModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a"},{"id":"b"}]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	msg, err := c.TestConnection(context.Background(), testSettings(srv.URL))
	if err != nil {
		t.Fatalf("TestConnection error: %v", err)
	}
	if !strings.Contains(msg, "2") {
		t.Errorf("message = %q, want model count", msg)
	}
}

func TestTestConnectionFallsBackToChat(t *testing.T) {
	var chatCalled int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"not found"}}`))
		case "/chat/completions":
			atomic.AddInt32(&chatCalled, 1)
			_, _ = w.Write([]byte(`{"model":"deepseek-v4.1-flash","choices":[{"message":{"role":"assistant","content":"pong"}}]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := newTestClient()
	msg, err := c.TestConnection(context.Background(), testSettings(srv.URL))
	if err != nil {
		t.Fatalf("TestConnection error: %v", err)
	}
	if atomic.LoadInt32(&chatCalled) != 1 {
		t.Errorf("chat fallback not called")
	}
	if !strings.Contains(msg, "deepseek-v4.1-flash") {
		t.Errorf("message = %q", msg)
	}
}

func TestGenerateImageB64JSON(t *testing.T) {
	// Minimal PNG magic bytes.
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	encoded := base64.StdEncoding.EncodeToString(png)

	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		payload, _ := json.Marshal(map[string]any{
			"created": 123,
			"model":   "gpt-image-2.6",
			"data": []map[string]any{
				{"b64_json": encoded, "revised_prompt": "a cinematic portrait"},
			},
		})
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	c := newTestClient()
	res, err := c.GenerateImage(context.Background(), testSettings(srv.URL), "gpt-image-2.6", "林夏定妆照", "1024x1024")
	if err != nil {
		t.Fatalf("GenerateImage error: %v", err)
	}
	if gotPath != "/images/generations" {
		t.Errorf("path = %s", gotPath)
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotBody["prompt"] != "林夏定妆照" || gotBody["size"] != "1024x1024" || gotBody["model"] != "gpt-image-2.6" {
		t.Errorf("request body = %v", gotBody)
	}
	if string(res.Data) != string(png) {
		t.Errorf("image bytes mismatch")
	}
	if res.MimeType != "image/png" {
		t.Errorf("mime = %q, want image/png", res.MimeType)
	}
	if res.RevisedPrompt != "a cinematic portrait" {
		t.Errorf("revised prompt = %q", res.RevisedPrompt)
	}
	if res.Model != "gpt-image-2.6" {
		t.Errorf("model = %q", res.Model)
	}
}

func TestGenerateImageURL(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}

	var imageServed int32
	mux := http.NewServeMux()
	mux.HandleFunc("/images/generations", func(w http.ResponseWriter, r *http.Request) {
		payload, _ := json.Marshal(map[string]any{
			"data": []map[string]any{{"url": "http://" + r.Host + "/files/shot.jpg"}},
		})
		_, _ = w.Write(payload)
	})
	mux.HandleFunc("/files/shot.jpg", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&imageServed, 1)
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(jpeg)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := newTestClient()
	res, err := c.GenerateImage(context.Background(), testSettings(srv.URL), "gpt-image-2.6", "分镜图", "1536x1024")
	if err != nil {
		t.Fatalf("GenerateImage error: %v", err)
	}
	if atomic.LoadInt32(&imageServed) != 1 {
		t.Errorf("image URL not downloaded")
	}
	if string(res.Data) != string(jpeg) {
		t.Errorf("image bytes mismatch")
	}
	if res.MimeType != "image/jpeg" {
		t.Errorf("mime = %q, want image/jpeg", res.MimeType)
	}
	if res.Model != "gpt-image-2.6" {
		t.Errorf("model = %q, want fallback to requested model", res.Model)
	}
}

func TestGenerateImageDefaultsModelFromRouting(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) + `"}]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	if _, err := c.GenerateImage(context.Background(), testSettings(srv.URL), "", "prompt", ""); err != nil {
		t.Fatalf("GenerateImage error: %v", err)
	}
	if gotBody["model"] != "gpt-image-2.6" {
		t.Errorf("model = %v, want routing image model", gotBody["model"])
	}
	if _, ok := gotBody["size"]; ok {
		t.Errorf("size should be omitted when empty")
	}
}

func TestGenerateImageErrors(t *testing.T) {
	c := newTestClient()

	if _, err := c.GenerateImage(context.Background(), testSettings("http://127.0.0.1:1"), "m", "", ""); err == nil {
		t.Error("expected error for empty prompt")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()
	if _, err := c.GenerateImage(context.Background(), testSettings(srv.URL), "m", "p", ""); err == nil {
		t.Error("expected error for empty data array")
	}

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{}]}`))
	}))
	defer srv2.Close()
	if _, err := c.GenerateImage(context.Background(), testSettings(srv2.URL), "m", "p", ""); err == nil {
		t.Error("expected error when neither b64_json nor url present")
	}
}

func TestGenerateImageRetriesOn503(t *testing.T) {
	var attempts int32
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream down"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(png) + `"}]}`))
	}))
	defer srv.Close()

	c := newTestClient()
	res, err := c.GenerateImage(context.Background(), testSettings(srv.URL), "m", "p", "")
	if err != nil {
		t.Fatalf("GenerateImage error: %v", err)
	}
	if atomic.LoadInt32(&attempts) != 2 {
		t.Errorf("attempts = %d, want 2", attempts)
	}
	if res.MimeType != "image/png" {
		t.Errorf("mime = %q", res.MimeType)
	}
}

func TestContextCancellationStopsRetries(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := NewClient()
	c.backoff = 50 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	if _, err := c.Chat(ctx, testSettings(srv.URL), ChatOptions{
		Messages: []Message{{Role: "user", Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error on cancelled context")
	}
	if got := atomic.LoadInt32(&attempts); got > 2 {
		t.Errorf("attempts = %d, want retries to stop early", got)
	}
}

func TestJoinURL(t *testing.T) {
	cases := []struct{ base, path, want string }{
		{"https://supercoding.me/v1", "/chat/completions", "https://supercoding.me/v1/chat/completions"},
		{"https://supercoding.me/v1/", "/chat/completions", "https://supercoding.me/v1/chat/completions"},
		{"https://supercoding.me/v1", "chat/completions", "https://supercoding.me/v1/chat/completions"},
		{"", "/models", "https://supercoding.me/v1/models"},
	}
	for _, tc := range cases {
		if got := joinURL(tc.base, tc.path); got != tc.want {
			t.Errorf("joinURL(%q,%q) = %q, want %q", tc.base, tc.path, got, tc.want)
		}
	}
}

func TestSniffImageMime(t *testing.T) {
	if got := sniffImageMime([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}); got != "image/png" {
		t.Errorf("png sniff = %q", got)
	}
	if got := sniffImageMime([]byte{0xff, 0xd8, 0xff, 0xe0}); got != "image/jpeg" {
		t.Errorf("jpeg sniff = %q", got)
	}
	webp := append([]byte("RIFF"), 0, 0, 0, 0)
	webp = append(webp, []byte("WEBP")...)
	if got := sniffImageMime(webp); got != "image/webp" {
		t.Errorf("webp sniff = %q", got)
	}
	if got := sniffImageMime(nil); got != "" {
		t.Errorf("empty sniff = %q", got)
	}
}

func TestDecodeBase64ImageDataURI(t *testing.T) {
	raw := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	got, err := decodeBase64Image(uri)
	if err != nil {
		t.Fatalf("decodeBase64Image error: %v", err)
	}
	if string(got) != string(raw) {
		t.Errorf("decoded bytes mismatch")
	}
}
