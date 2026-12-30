package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"novelfilm/internal/config"
	"novelfilm/internal/domain"
	"novelfilm/internal/llm"
	"novelfilm/internal/media"
	"novelfilm/internal/pipeline"
	"novelfilm/internal/store"
)

func TestServerEndToEndEndpoints(t *testing.T) {
	cfg := config.Config{
		Addr:           "127.0.0.1:0",
		DataDir:        t.TempDir(),
		DefaultBaseURL: "https://supercoding.me/v1",
		DefaultAPIKey:  "sk-secret-1234567890",
	}
	st, err := store.NewFileStore(cfg.DataDir, cfg.DefaultBaseURL, cfg.DefaultAPIKey)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	llmClient := llm.NewClient()
	bus := media.NewEventBus()
	pipe := pipeline.NewService(st, llmClient, bus.Publish)
	queue := media.NewQueue(st, llmClient, 2, bus)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue.Start(ctx)
	defer queue.Stop()

	srv := New(cfg, st, llmClient, pipe, queue, bus)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Health check
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("health check failed: %v", err)
	}
	resp.Body.Close()

	// 2. Settings sanitized
	resp, err = http.Get(ts.URL + "/api/settings")
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	var settings domain.AppSettings
	_ = json.NewDecoder(resp.Body).Decode(&settings)
	resp.Body.Close()
	if !settings.HasAPIKey || settings.APIKey != "" || !strings.Contains(settings.APIKeyMasked, "••••") {
		t.Fatalf("settings not sanitized properly: %+v", settings)
	}

	// 3. Create sample project
	resp, err = http.Post(ts.URL+"/api/projects/sample", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("sample project failed: status=%v err=%v", resp.StatusCode, err)
	}
	var sampleOut struct {
		Project  domain.Project   `json:"project"`
		Chapters []domain.Chapter `json:"chapters"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&sampleOut)
	resp.Body.Close()
	if sampleOut.Project.ID == "" || len(sampleOut.Chapters) != 3 {
		t.Fatalf("unexpected sample project: %+v", sampleOut)
	}

	// 4. Create episode & shot manually, submit mock image job, fetch static /media asset
	epBody, _ := json.Marshal(domain.Episode{Number: 1, Title: "试播集", ScriptMarkdown: "# 第1集\n雨夜"})
	resp, _ = http.Post(ts.URL+"/api/projects/"+sampleOut.Project.ID+"/episodes", "application/json", bytes.NewReader(epBody))
	var ep domain.Episode
	_ = json.NewDecoder(resp.Body).Decode(&ep)
	resp.Body.Close()

	shotBody, _ := json.Marshal(domain.Shot{Order: 1, ShotCode: "E01-S01", ShotSize: "全景", CameraMovement: "推镜", VisualDesc: "雨夜长安街景", ImagePrompt: "Tang dynasty street in heavy rain"})
	resp, _ = http.Post(ts.URL+"/api/projects/"+sampleOut.Project.ID+"/episodes/"+ep.ID+"/shots", "application/json", bytes.NewReader(shotBody))
	var shot domain.Shot
	_ = json.NewDecoder(resp.Body).Decode(&shot)
	resp.Body.Close()

	jobBody, _ := json.Marshal(map[string]any{"target_type": "shot", "target_id": shot.ID, "kind": "image", "adapter": "mock"})
	resp, err = http.Post(ts.URL+"/api/projects/"+sampleOut.Project.ID+"/jobs", "application/json", bytes.NewReader(jobBody))
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("submit job failed: %v", err)
	}
	var job domain.MediaJob
	_ = json.NewDecoder(resp.Body).Decode(&job)
	resp.Body.Close()

	// Wait for mock job to finish and fetch its static media file.
	var mediaURL string
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		r2, _ := http.Get(ts.URL + "/api/projects/" + sampleOut.Project.ID + "/jobs")
		var list struct {
			Jobs []domain.MediaJob `json:"jobs"`
		}
		_ = json.NewDecoder(r2.Body).Decode(&list)
		r2.Body.Close()
		if len(list.Jobs) > 0 && list.Jobs[0].Status == domain.JobSucceeded {
			mediaURL = list.Jobs[0].ResultURL
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if mediaURL == "" {
		t.Fatalf("mock media job did not complete in time")
	}

	mResp, err := http.Get(ts.URL + mediaURL)
	if err != nil || mResp.StatusCode != http.StatusOK {
		t.Fatalf("static media fetch failed: status=%v err=%v", mResp.StatusCode, err)
	}
	mResp.Body.Close()

	// 5. Verify all 5 export formats
	for _, f := range []string{"script_md", "storyboard_json", "storyboard_csv", "prompts_txt", "timeline_json"} {
		eResp, err := http.Get(ts.URL + "/api/projects/" + sampleOut.Project.ID + "/export?format=" + f)
		if err != nil || eResp.StatusCode != http.StatusOK {
			t.Fatalf("export format %s failed: status=%v err=%v", f, eResp.StatusCode, err)
		}
		eResp.Body.Close()
	}
}
