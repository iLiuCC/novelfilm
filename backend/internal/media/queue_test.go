package media

import (
	"context"
	"strings"
	"testing"
	"time"

	"novelfilm/internal/domain"
	"novelfilm/internal/llm"
	"novelfilm/internal/store"
)

func TestMediaQueueMockImageVideoTTSAndBinding(t *testing.T) {
	st, err := store.NewFileStore(t.TempDir(), "http://127.0.0.1:0", "")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	proj, err := st.SaveProject(domain.Project{Title: "媒体测试", AspectRatio: "16:9", VisualStyle: "国风电影"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}
	_, err = st.SaveBible(proj.ID, domain.StoryBible{
		ProjectID: proj.ID,
		Characters: []domain.CharacterCard{
			{ID: "char-1", Name: "沈清秋", VisualPrompt: "young female investigator in dark cloak"},
		},
		Locations: []domain.LocationCard{
			{ID: "loc-1", Name: "听雨轩", VisualPrompt: "ancient Tang dynasty pawnshop in rain"},
		},
	})
	if err != nil {
		t.Fatalf("SaveBible: %v", err)
	}
	ep, err := st.UpsertEpisode(proj.ID, domain.Episode{Number: 1, Title: "第一集", Status: "draft"})
	if err != nil {
		t.Fatalf("UpsertEpisode: %v", err)
	}
	shot, err := st.UpsertShot(proj.ID, domain.Shot{
		EpisodeID:      ep.ID,
		Order:          1,
		ShotCode:       "E01-S01",
		ShotSize:       "特写",
		CameraMovement: "推镜",
		Dialogue:       "这不是典当，是还债。",
		ImagePrompt:    "Close-up in rain",
		VideoPrompt:    "Slow push-in",
	})
	if err != nil {
		t.Fatalf("UpsertShot: %v", err)
	}

	bus := NewEventBus()
	ch, unsub := bus.Subscribe()
	defer unsub()

	q := NewQueue(st, llm.NewClient(), 2, bus)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Start(ctx)
	defer q.Stop()

	jChar, err := q.Submit(SubmitJobRequest{ProjectID: proj.ID, TargetType: "character", TargetID: "char-1", Kind: domain.MediaKindImage, Adapter: "mock"})
	if err != nil {
		t.Fatalf("submit character image: %v", err)
	}
	jShotImg, err := q.Submit(SubmitJobRequest{ProjectID: proj.ID, TargetType: "shot", TargetID: shot.ID, Kind: domain.MediaKindImage, Adapter: "mock"})
	if err != nil {
		t.Fatalf("submit shot image: %v", err)
	}
	jShotVid, err := q.Submit(SubmitJobRequest{ProjectID: proj.ID, TargetType: "shot", TargetID: shot.ID, Kind: domain.MediaKindVideo, Adapter: "mock"})
	if err != nil {
		t.Fatalf("submit shot video: %v", err)
	}
	jShotTTS, err := q.Submit(SubmitJobRequest{ProjectID: proj.ID, TargetType: "shot", TargetID: shot.ID, Kind: domain.MediaKindTTS, Adapter: "mock"})
	if err != nil {
		t.Fatalf("submit shot tts: %v", err)
	}

	waitJob := func(jobID string) domain.MediaJob {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			j, err := st.GetJob(proj.ID, jobID)
			if err == nil && (j.Status == domain.JobSucceeded || j.Status == domain.JobFailed) {
				return j
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("timeout waiting for job %s", jobID)
		return domain.MediaJob{}
	}

	for _, id := range []string{jChar.ID, jShotImg.ID, jShotVid.ID, jShotTTS.ID} {
		done := waitJob(id)
		if done.Status != domain.JobSucceeded || !strings.HasPrefix(done.ResultURL, "/media/") {
			t.Fatalf("job %s failed or missing URL: %+v", id, done)
		}
	}

	bible, _ := st.GetBible(proj.ID)
	if bible.Characters[0].PortraitURL == "" {
		t.Fatalf("expected character PortraitURL to be populated")
	}
	updatedShot, _ := st.GetShot(proj.ID, shot.ID)
	if updatedShot.SelectedImageURL == "" || updatedShot.VideoURL == "" || updatedShot.AudioURL == "" {
		t.Fatalf("expected shot image/video/audio URLs populated: %+v", updatedShot)
	}
	if len(updatedShot.AssetHistory) < 3 {
		t.Fatalf("expected at least 3 assets in history, got %d", len(updatedShot.AssetHistory))
	}

	// Verify at least one event reached EventBus subscriber.
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatalf("expected EventBus to emit job events")
	}
}
