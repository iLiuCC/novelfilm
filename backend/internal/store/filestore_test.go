package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"novelfilm/internal/domain"
)

// newTestStore builds a FileStore rooted in a throwaway temp directory.
func newTestStore(t *testing.T) *FileStore {
	t.Helper()
	s, err := NewFileStore(t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	return s
}

func TestNewFileStoreSeedsSettings(t *testing.T) {
	dir := t.TempDir()
	s, err := NewFileStore(dir, "https://example.test/v1", "sk-seed-key-123456")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}

	// Directory layout must exist.
	for _, sub := range []string{"projects", "media"} {
		if _, err := os.Stat(filepath.Join(dir, sub)); err != nil {
			t.Fatalf("expected %s dir: %v", sub, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err != nil {
		t.Fatalf("expected settings.json: %v", err)
	}

	got := s.GetSettings()
	if got.BaseURL != "https://example.test/v1" {
		t.Errorf("BaseURL = %q, want seeded value", got.BaseURL)
	}
	if got.APIKey != "sk-seed-key-123456" {
		t.Errorf("APIKey = %q, want seeded value", got.APIKey)
	}
	if len(got.Models) == 0 {
		t.Error("expected default model list to be populated")
	}
	if got.Routing.BibleModel == "" || got.Media.ImageAdapter == "" {
		t.Error("expected default routing and media adapters")
	}
}

func TestNewFileStoreRejectsEmptyDir(t *testing.T) {
	if _, err := NewFileStore("   ", "", ""); err == nil {
		t.Fatal("expected error for empty data dir")
	}
}

func TestNewFileStoreKeepsExistingSettings(t *testing.T) {
	dir := t.TempDir()
	first, err := NewFileStore(dir, "", "")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	saved, err := first.SaveSettings(domain.AppSettings{
		ProviderName: "custom",
		BaseURL:      "https://custom.test/v1",
		APIKey:       "sk-persisted-key-abcdef",
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	// Re-opening the same directory must not clobber the persisted settings.
	second, err := NewFileStore(dir, "https://other.test/v1", "sk-other-key-zzzzzz")
	if err != nil {
		t.Fatalf("NewFileStore reopen: %v", err)
	}
	got := second.GetSettings()
	if got.APIKey != saved.APIKey {
		t.Errorf("APIKey = %q, want %q", got.APIKey, saved.APIKey)
	}
	if got.BaseURL != "https://custom.test/v1" {
		t.Errorf("BaseURL = %q, want persisted value", got.BaseURL)
	}
}

func TestNewIDUnique(t *testing.T) {
	seen := make(map[string]struct{}, 500)
	for i := 0; i < 500; i++ {
		id := NewID("proj")
		if !strings.HasPrefix(id, "proj_") {
			t.Fatalf("id %q missing prefix", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate id generated: %q", id)
		}
		seen[id] = struct{}{}
	}
	if id := NewID(""); strings.HasPrefix(id, "_") || id == "" {
		t.Errorf("empty prefix produced %q", id)
	}
}

func TestSaveSettingsPreservesMaskedSecrets(t *testing.T) {
	s := newTestStore(t)

	initial := domain.DefaultSettings("", "")
	initial.APIKey = "sk-main-secret-123456"
	initial.Media.ImageAPIKey = "sk-image-secret-123456"
	initial.Media.VideoAPIKey = "sk-video-secret-123456"
	initial.Media.TTSAPIKey = "sk-tts-secret-123456"
	if _, err := s.SaveSettings(initial); err != nil {
		t.Fatalf("SaveSettings initial: %v", err)
	}

	// Simulate the UI round-tripping the sanitized (masked) settings back.
	sanitized := s.GetSettings().Sanitized()
	if sanitized.APIKey != "" {
		t.Fatalf("Sanitized() must clear the raw API key, got %q", sanitized.APIKey)
	}
	if !strings.Contains(sanitized.Media.ImageAPIKey, maskedSecretMarker) {
		t.Fatalf("expected masked image key, got %q", sanitized.Media.ImageAPIKey)
	}

	updated, err := s.SaveSettings(sanitized)
	if err != nil {
		t.Fatalf("SaveSettings masked: %v", err)
	}
	if updated.APIKey != "sk-main-secret-123456" {
		t.Errorf("APIKey = %q, want preserved secret", updated.APIKey)
	}
	if updated.Media.ImageAPIKey != "sk-image-secret-123456" {
		t.Errorf("ImageAPIKey = %q, want preserved secret", updated.Media.ImageAPIKey)
	}
	if updated.Media.VideoAPIKey != "sk-video-secret-123456" {
		t.Errorf("VideoAPIKey = %q, want preserved secret", updated.Media.VideoAPIKey)
	}
	if updated.Media.TTSAPIKey != "sk-tts-secret-123456" {
		t.Errorf("TTSAPIKey = %q, want preserved secret", updated.Media.TTSAPIKey)
	}
	if !updated.HasAPIKey {
		t.Error("HasAPIKey should be true after preserving the secret")
	}
	if updated.APIKeyMasked == "" || strings.Contains(updated.APIKeyMasked, "secret") {
		t.Errorf("APIKeyMasked = %q, want a masked representation", updated.APIKeyMasked)
	}

	// Empty values must also preserve the stored secrets.
	cleared, err := s.SaveSettings(domain.AppSettings{ProviderName: "renamed"})
	if err != nil {
		t.Fatalf("SaveSettings empty: %v", err)
	}
	if cleared.APIKey != "sk-main-secret-123456" {
		t.Errorf("APIKey = %q, want preserved secret on empty input", cleared.APIKey)
	}
	if cleared.Media.TTSAPIKey != "sk-tts-secret-123456" {
		t.Errorf("TTSAPIKey = %q, want preserved secret on empty input", cleared.Media.TTSAPIKey)
	}
	if cleared.ProviderName != "renamed" {
		t.Errorf("ProviderName = %q, want renamed", cleared.ProviderName)
	}
	if cleared.BaseURL == "" {
		t.Error("BaseURL should fall back to the stored/default value")
	}

	// A brand new secret must overwrite the stored one.
	rotated, err := s.SaveSettings(domain.AppSettings{APIKey: "sk-rotated-key-999999"})
	if err != nil {
		t.Fatalf("SaveSettings rotate: %v", err)
	}
	if rotated.APIKey != "sk-rotated-key-999999" {
		t.Errorf("APIKey = %q, want rotated secret", rotated.APIKey)
	}

	// Persisted state must match what was returned.
	if got := s.GetSettings(); got.APIKey != "sk-rotated-key-999999" {
		t.Errorf("persisted APIKey = %q, want rotated secret", got.APIKey)
	}
}

func TestProjectCRUD(t *testing.T) {
	s := newTestStore(t)

	empty, err := s.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	first, err := s.SaveProject(domain.Project{Title: "第一部"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}
	if first.ID == "" {
		t.Fatal("expected generated project ID")
	}
	if first.CreatedAt.IsZero() || first.UpdatedAt.IsZero() {
		t.Error("expected timestamps to be set")
	}

	time.Sleep(2 * time.Millisecond)
	second, err := s.SaveProject(domain.Project{Title: "第二部"})
	if err != nil {
		t.Fatalf("SaveProject second: %v", err)
	}

	list, err := s.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("len(ListProjects) = %d, want 2", len(list))
	}
	if list[0].ID != second.ID {
		t.Errorf("expected newest project first, got %q then %q", list[0].ID, list[1].ID)
	}

	got, err := s.GetProject(first.ID)
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if got.Title != "第一部" {
		t.Errorf("Title = %q, want 第一部", got.Title)
	}

	// Update keeps CreatedAt and refreshes UpdatedAt.
	got.Title = "第一部（修订）"
	updated, err := s.SaveProject(got)
	if err != nil {
		t.Fatalf("SaveProject update: %v", err)
	}
	if updated.Title != "第一部（修订）" {
		t.Errorf("Title = %q, want updated title", updated.Title)
	}
	if !updated.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("CreatedAt changed: %v -> %v", first.CreatedAt, updated.CreatedAt)
	}

	if _, err := s.GetProject("does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetProject missing: err = %v, want ErrNotFound", err)
	}

	// Deleting removes both the project document and its media directory.
	if _, _, err := s.SaveMediaFile(first.ID, "poster.png", []byte("png")); err != nil {
		t.Fatalf("SaveMediaFile: %v", err)
	}
	if err := s.DeleteProject(first.ID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if _, err := s.GetProject(first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetProject after delete: err = %v, want ErrNotFound", err)
	}
	if _, err := os.Stat(s.MediaDir(first.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected media dir to be removed, stat err = %v", err)
	}
	if err := s.DeleteProject(first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteProject twice: err = %v, want ErrNotFound", err)
	}
}

func TestProjectIDTraversalRejected(t *testing.T) {
	s := newTestStore(t)
	for _, id := range []string{"../escape", "a/b", "..", "", "a\\b"} {
		if _, err := s.GetProject(id); err == nil {
			t.Errorf("GetProject(%q) should fail", id)
		}
		if id != "" {
			if _, err := s.SaveProject(domain.Project{ID: id, Title: "x"}); err == nil {
				t.Errorf("SaveProject(%q) should fail", id)
			}
		}
		if err := s.DeleteProject(id); err == nil {
			t.Errorf("DeleteProject(%q) should fail", id)
		}
	}
}

func TestChapterCRUD(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "章节测试"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	empty, err := s.ListChapters(p.ID)
	if err != nil {
		t.Fatalf("ListChapters: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	saved, err := s.SaveChapters(p.ID, []domain.Chapter{
		{Index: 2, Title: "第二章", Content: "b"},
		{Index: 1, Title: "第一章", Content: "a"},
	})
	if err != nil {
		t.Fatalf("SaveChapters: %v", err)
	}
	if len(saved) != 2 {
		t.Fatalf("len(saved) = %d, want 2", len(saved))
	}
	if saved[0].Index != 1 || saved[1].Index != 2 {
		t.Errorf("chapters not sorted by index: %d, %d", saved[0].Index, saved[1].Index)
	}
	for _, ch := range saved {
		if ch.ID == "" {
			t.Error("expected generated chapter ID")
		}
		if ch.ProjectID != p.ID {
			t.Errorf("ProjectID = %q, want %q", ch.ProjectID, p.ID)
		}
	}

	got, err := s.GetChapter(p.ID, saved[0].ID)
	if err != nil {
		t.Fatalf("GetChapter: %v", err)
	}
	if got.Title != "第一章" {
		t.Errorf("Title = %q, want 第一章", got.Title)
	}
	if _, err := s.GetChapter(p.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetChapter missing: err = %v, want ErrNotFound", err)
	}

	upserted, err := s.UpsertChapter(p.ID, domain.Chapter{ID: saved[0].ID, Index: 1, Title: "第一章（改）"})
	if err != nil {
		t.Fatalf("UpsertChapter: %v", err)
	}
	if upserted.Title != "第一章（改）" {
		t.Errorf("Title = %q, want updated title", upserted.Title)
	}
	if upserted.CreatedAt.IsZero() {
		t.Error("expected CreatedAt to be preserved on upsert")
	}

	added, err := s.UpsertChapter(p.ID, domain.Chapter{Title: "第三章"})
	if err != nil {
		t.Fatalf("UpsertChapter new: %v", err)
	}
	if added.ID == "" || added.Index != 3 {
		t.Errorf("new chapter = %+v, want generated ID and index 3", added)
	}

	list, err := s.ListChapters(p.ID)
	if err != nil {
		t.Fatalf("ListChapters: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("len(ListChapters) = %d, want 3", len(list))
	}

	if err := s.DeleteChapter(p.ID, added.ID); err != nil {
		t.Fatalf("DeleteChapter: %v", err)
	}
	if err := s.DeleteChapter(p.ID, added.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteChapter twice: err = %v, want ErrNotFound", err)
	}
	list, _ = s.ListChapters(p.ID)
	if len(list) != 2 {
		t.Errorf("len(ListChapters) after delete = %d, want 2", len(list))
	}
}

func TestStoryBible(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "设定集"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	bible, err := s.GetBible(p.ID)
	if err != nil {
		t.Fatalf("GetBible: %v", err)
	}
	if bible.ProjectID != p.ID {
		t.Errorf("ProjectID = %q, want %q", bible.ProjectID, p.ID)
	}
	if bible.Characters == nil || bible.Locations == nil || bible.Props == nil || bible.Timeline == nil {
		t.Error("expected initialized empty slices for a missing bible")
	}

	saved, err := s.SaveBible(p.ID, domain.StoryBible{
		Worldview:    "蒸汽朋克",
		ToneAndStyle: "冷峻",
		Characters:   []domain.CharacterCard{{ID: "c1", Name: "林砚"}},
		Locations:    []domain.LocationCard{{ID: "l1", Name: "破旧茶馆"}},
		Props:        []domain.PropCard{{ID: "pr1", Name: "铜制怀表"}},
		Timeline:     []domain.TimelineEvent{{ID: "t1", Order: 1, Description: "开场"}},
	})
	if err != nil {
		t.Fatalf("SaveBible: %v", err)
	}
	if saved.UpdatedAt.IsZero() {
		t.Error("expected UpdatedAt to be set")
	}

	reloaded, err := s.GetBible(p.ID)
	if err != nil {
		t.Fatalf("GetBible reload: %v", err)
	}
	if reloaded.Worldview != "蒸汽朋克" || len(reloaded.Characters) != 1 || len(reloaded.Locations) != 1 {
		t.Errorf("bible round-trip mismatch: %+v", reloaded)
	}
	if len(reloaded.Props) != 1 || len(reloaded.Timeline) != 1 {
		t.Errorf("props/timeline round-trip mismatch: %+v", reloaded)
	}
}

func TestEpisodeCRUD(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "剧集"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	empty, err := s.ListEpisodes(p.ID)
	if err != nil {
		t.Fatalf("ListEpisodes: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	ep1, err := s.UpsertEpisode(p.ID, domain.Episode{Number: 1, Title: "第一集", ScriptMarkdown: "# 剧本"})
	if err != nil {
		t.Fatalf("UpsertEpisode: %v", err)
	}
	if ep1.ID == "" || ep1.Status != "draft" {
		t.Errorf("episode = %+v, want generated ID and draft status", ep1)
	}
	ep2, err := s.UpsertEpisode(p.ID, domain.Episode{Number: 2, Title: "第二集"})
	if err != nil {
		t.Fatalf("UpsertEpisode second: %v", err)
	}

	got, err := s.GetEpisode(p.ID, ep1.ID)
	if err != nil {
		t.Fatalf("GetEpisode: %v", err)
	}
	if got.Title != "第一集" {
		t.Errorf("Title = %q, want 第一集", got.Title)
	}
	if _, err := s.GetEpisode(p.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetEpisode missing: err = %v, want ErrNotFound", err)
	}

	got.Status = "approved"
	updated, err := s.UpsertEpisode(p.ID, got)
	if err != nil {
		t.Fatalf("UpsertEpisode update: %v", err)
	}
	if updated.Status != "approved" {
		t.Errorf("Status = %q, want approved", updated.Status)
	}
	if !updated.CreatedAt.Equal(ep1.CreatedAt) {
		t.Errorf("CreatedAt changed on update: %v -> %v", ep1.CreatedAt, updated.CreatedAt)
	}

	list, err := s.ListEpisodes(p.ID)
	if err != nil {
		t.Fatalf("ListEpisodes: %v", err)
	}
	if len(list) != 2 || list[0].Number != 1 || list[1].Number != 2 {
		t.Errorf("episodes not sorted by number: %+v", list)
	}

	// Deleting an episode cascades to its shots but keeps other episodes' shots.
	if _, err := s.SaveEpisodeShots(p.ID, ep1.ID, []domain.Shot{{ShotCode: "E01-S01"}}); err != nil {
		t.Fatalf("SaveEpisodeShots ep1: %v", err)
	}
	if _, err := s.SaveEpisodeShots(p.ID, ep2.ID, []domain.Shot{{ShotCode: "E02-S01"}}); err != nil {
		t.Fatalf("SaveEpisodeShots ep2: %v", err)
	}
	if err := s.DeleteEpisode(p.ID, ep1.ID); err != nil {
		t.Fatalf("DeleteEpisode: %v", err)
	}
	if err := s.DeleteEpisode(p.ID, ep1.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteEpisode twice: err = %v, want ErrNotFound", err)
	}
	remaining, err := s.ListShots(p.ID, "")
	if err != nil {
		t.Fatalf("ListShots: %v", err)
	}
	if len(remaining) != 1 || remaining[0].EpisodeID != ep2.ID {
		t.Errorf("expected only ep2 shots to remain, got %+v", remaining)
	}
}

func TestShotCRUDAndEpisodeScoping(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "分镜"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	empty, err := s.ListShots(p.ID, "")
	if err != nil {
		t.Fatalf("ListShots: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	epA, err := s.SaveEpisodeShots(p.ID, "epA", []domain.Shot{
		{ShotCode: "A-2", Order: 2},
		{ShotCode: "A-1", Order: 1},
	})
	if err != nil {
		t.Fatalf("SaveEpisodeShots epA: %v", err)
	}
	if len(epA) != 2 || epA[0].Order != 1 || epA[1].Order != 2 {
		t.Errorf("epA shots not sorted by order: %+v", epA)
	}
	for _, sh := range epA {
		if sh.ID == "" || sh.ProjectID != p.ID || sh.EpisodeID != "epA" {
			t.Errorf("shot not normalized: %+v", sh)
		}
	}

	if _, err := s.SaveEpisodeShots(p.ID, "epB", []domain.Shot{{ShotCode: "B-1"}}); err != nil {
		t.Fatalf("SaveEpisodeShots epB: %v", err)
	}

	// Replacing epA must not touch epB.
	replaced, err := s.SaveEpisodeShots(p.ID, "epA", []domain.Shot{{ShotCode: "A-9", Order: 1}})
	if err != nil {
		t.Fatalf("SaveEpisodeShots replace: %v", err)
	}
	if len(replaced) != 1 || replaced[0].ShotCode != "A-9" {
		t.Errorf("replaced epA shots = %+v", replaced)
	}

	all, err := s.ListShots(p.ID, "")
	if err != nil {
		t.Fatalf("ListShots all: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("len(all shots) = %d, want 2", len(all))
	}
	onlyB, err := s.ListShots(p.ID, "epB")
	if err != nil {
		t.Fatalf("ListShots epB: %v", err)
	}
	if len(onlyB) != 1 || onlyB[0].ShotCode != "B-1" {
		t.Errorf("epB shots = %+v", onlyB)
	}

	got, err := s.GetShot(p.ID, replaced[0].ID)
	if err != nil {
		t.Fatalf("GetShot: %v", err)
	}
	if got.ShotCode != "A-9" {
		t.Errorf("ShotCode = %q, want A-9", got.ShotCode)
	}
	if _, err := s.GetShot(p.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetShot missing: err = %v, want ErrNotFound", err)
	}

	upserted, err := s.UpsertShot(p.ID, domain.Shot{EpisodeID: "epA", ShotCode: "A-10"})
	if err != nil {
		t.Fatalf("UpsertShot: %v", err)
	}
	if upserted.ID == "" || upserted.Order != 2 {
		t.Errorf("upserted shot = %+v, want generated ID and order 2", upserted)
	}
	if upserted.Status != "draft" {
		t.Errorf("Status = %q, want draft", upserted.Status)
	}

	upserted.ShotCode = "A-10b"
	if _, err := s.UpsertShot(p.ID, upserted); err != nil {
		t.Fatalf("UpsertShot update: %v", err)
	}
	all, _ = s.ListShots(p.ID, "")
	if len(all) != 3 {
		t.Errorf("len(all shots) after upsert = %d, want 3", len(all))
	}

	if err := s.DeleteShot(p.ID, upserted.ID); err != nil {
		t.Fatalf("DeleteShot: %v", err)
	}
	if err := s.DeleteShot(p.ID, upserted.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteShot twice: err = %v, want ErrNotFound", err)
	}
	all, _ = s.ListShots(p.ID, "")
	if len(all) != 2 {
		t.Errorf("len(all shots) after delete = %d, want 2", len(all))
	}
}

func TestJobCRUD(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "任务"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	empty, err := s.ListJobs(p.ID)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	older, err := s.UpsertJob(p.ID, domain.MediaJob{
		TargetType: "shot",
		TargetID:   "shot_1",
		Kind:       domain.MediaKindImage,
		Adapter:    "openai_compat",
		Prompt:     "雨夜茶馆",
		CreatedAt:  time.Now().UTC().Add(-time.Hour),
	})
	if err != nil {
		t.Fatalf("UpsertJob: %v", err)
	}
	if older.ID == "" || older.Status != domain.JobQueued {
		t.Errorf("job = %+v, want generated ID and queued status", older)
	}

	newer, err := s.UpsertJob(p.ID, domain.MediaJob{
		TargetType: "character",
		TargetID:   "char_1",
		Kind:       domain.MediaKindTTS,
		Adapter:    "mock",
		Prompt:     "旁白",
	})
	if err != nil {
		t.Fatalf("UpsertJob second: %v", err)
	}

	list, err := s.ListJobs(p.ID)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("len(ListJobs) = %d, want 2", len(list))
	}
	if list[0].ID != newer.ID {
		t.Errorf("expected newest job first, got %q then %q", list[0].ID, list[1].ID)
	}

	got, err := s.GetJob(p.ID, older.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Prompt != "雨夜茶馆" {
		t.Errorf("Prompt = %q, want 雨夜茶馆", got.Prompt)
	}
	if _, err := s.GetJob(p.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetJob missing: err = %v, want ErrNotFound", err)
	}

	got.Status = domain.JobSucceeded
	got.Progress = 100
	got.ResultURL = "/media/" + p.ID + "/shot_1.png"
	updated, err := s.UpsertJob(p.ID, got)
	if err != nil {
		t.Fatalf("UpsertJob update: %v", err)
	}
	if updated.Status != domain.JobSucceeded || updated.Progress != 100 {
		t.Errorf("job not updated: %+v", updated)
	}
	if !updated.CreatedAt.Equal(older.CreatedAt) {
		t.Errorf("CreatedAt changed on update: %v -> %v", older.CreatedAt, updated.CreatedAt)
	}

	list, _ = s.ListJobs(p.ID)
	if len(list) != 2 {
		t.Errorf("len(ListJobs) after update = %d, want 2", len(list))
	}
}

func TestRefreshProjectStats(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "统计"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	if _, err := s.SaveChapters(p.ID, []domain.Chapter{
		{Index: 1, Title: "一"},
		{Index: 2, Title: "二"},
		{Index: 3, Title: "三"},
	}); err != nil {
		t.Fatalf("SaveChapters: %v", err)
	}
	if _, err := s.SaveBible(p.ID, domain.StoryBible{
		Characters: []domain.CharacterCard{{ID: "c1"}, {ID: "c2"}},
		Locations:  []domain.LocationCard{{ID: "l1"}},
	}); err != nil {
		t.Fatalf("SaveBible: %v", err)
	}
	ep, err := s.UpsertEpisode(p.ID, domain.Episode{Number: 1, Title: "第一集"})
	if err != nil {
		t.Fatalf("UpsertEpisode: %v", err)
	}
	if _, err := s.SaveEpisodeShots(p.ID, ep.ID, []domain.Shot{
		{ShotCode: "S1"}, {ShotCode: "S2"}, {ShotCode: "S3"}, {ShotCode: "S4"},
	}); err != nil {
		t.Fatalf("SaveEpisodeShots: %v", err)
	}

	refreshed, err := s.RefreshProjectStats(p.ID)
	if err != nil {
		t.Fatalf("RefreshProjectStats: %v", err)
	}
	if refreshed.ChapterCount != 3 {
		t.Errorf("ChapterCount = %d, want 3", refreshed.ChapterCount)
	}
	if refreshed.CharacterCount != 2 {
		t.Errorf("CharacterCount = %d, want 2", refreshed.CharacterCount)
	}
	if refreshed.LocationCount != 1 {
		t.Errorf("LocationCount = %d, want 1", refreshed.LocationCount)
	}
	if refreshed.EpisodeCount != 1 {
		t.Errorf("EpisodeCount = %d, want 1", refreshed.EpisodeCount)
	}
	if refreshed.ShotCount != 4 {
		t.Errorf("ShotCount = %d, want 4", refreshed.ShotCount)
	}

	persisted, err := s.GetProject(p.ID)
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if persisted.ShotCount != 4 || persisted.ChapterCount != 3 {
		t.Errorf("stats not persisted: %+v", persisted)
	}

	if _, err := s.RefreshProjectStats("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("RefreshProjectStats missing: err = %v, want ErrNotFound", err)
	}
}

func TestMediaFiles(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "媒体"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	absPath, publicURL, err := s.SaveMediaFile(p.ID, "shot_1.png", []byte("binary-payload"))
	if err != nil {
		t.Fatalf("SaveMediaFile: %v", err)
	}
	if publicURL != "/media/"+p.ID+"/shot_1.png" {
		t.Errorf("publicURL = %q, want /media/%s/shot_1.png", publicURL, p.ID)
	}
	if want := filepath.Join(s.MediaDir(p.ID), "shot_1.png"); absPath != want {
		t.Errorf("absPath = %q, want %q", absPath, want)
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		t.Fatalf("read saved media: %v", err)
	}
	if string(data) != "binary-payload" {
		t.Errorf("saved content = %q, want binary-payload", data)
	}

	resolved, err := s.ResolveMediaPath(p.ID, "shot_1.png")
	if err != nil {
		t.Fatalf("ResolveMediaPath: %v", err)
	}
	if resolved != absPath {
		t.Errorf("resolved = %q, want %q", resolved, absPath)
	}

	// Overwriting an existing file must succeed atomically.
	if _, _, err := s.SaveMediaFile(p.ID, "shot_1.png", []byte("v2")); err != nil {
		t.Fatalf("SaveMediaFile overwrite: %v", err)
	}
	data, _ = os.ReadFile(absPath)
	if string(data) != "v2" {
		t.Errorf("overwritten content = %q, want v2", data)
	}

	// No temp files may be left behind.
	entries, err := os.ReadDir(s.MediaDir(p.ID))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("leftover temp file: %s", e.Name())
		}
	}
}

func TestMediaPathTraversalRejected(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "越界"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	badNames := []string{
		"../escape.png",
		"../../etc/passwd",
		"sub/dir/file.png",
		"..",
		".",
		"",
		"a\\b.png",
		"..%2Fescape.png",
		"file..png",
	}
	for _, name := range badNames {
		if _, _, err := s.SaveMediaFile(p.ID, name, []byte("x")); err == nil {
			t.Errorf("SaveMediaFile(%q) should fail", name)
		}
		if _, err := s.ResolveMediaPath(p.ID, name); err == nil {
			t.Errorf("ResolveMediaPath(%q) should fail", name)
		}
	}

	badProjects := []string{"../other", "a/b", "..", ""}
	for _, pid := range badProjects {
		if _, _, err := s.SaveMediaFile(pid, "ok.png", []byte("x")); err == nil {
			t.Errorf("SaveMediaFile(project=%q) should fail", pid)
		}
		if _, err := s.ResolveMediaPath(pid, "ok.png"); err == nil {
			t.Errorf("ResolveMediaPath(project=%q) should fail", pid)
		}
		if dir := s.MediaDir(pid); dir != "" {
			t.Errorf("MediaDir(%q) = %q, want empty string", pid, dir)
		}
	}

	// Nothing may have been written outside the project media directory.
	if _, err := os.Stat(filepath.Join(s.dataDir, "escape.png")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("traversal wrote outside media dir: %v", err)
	}
}

func TestAtomicWriteLeavesNoPartialFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "nested", "doc.json")

	if err := writeFileAtomic(target, []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != `{"ok":true}` {
		t.Errorf("content = %q", data)
	}

	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "doc.json" {
		t.Errorf("unexpected directory contents: %+v", entries)
	}
}

func TestConcurrentAccessIsSafe(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "并发"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	var wg sync.WaitGroup
	const workers = 8
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if _, err := s.UpsertShot(p.ID, domain.Shot{
					EpisodeID: "ep1",
					ShotCode:  "S",
					Order:     n*10 + j + 1,
				}); err != nil {
					t.Errorf("UpsertShot: %v", err)
					return
				}
				if _, err := s.ListShots(p.ID, "ep1"); err != nil {
					t.Errorf("ListShots: %v", err)
					return
				}
				if _, err := s.UpsertJob(p.ID, domain.MediaJob{
					TargetType: "shot",
					TargetID:   NewID("shot"),
					Kind:       domain.MediaKindImage,
					Adapter:    "mock",
					Prompt:     "p",
				}); err != nil {
					t.Errorf("UpsertJob: %v", err)
					return
				}
				if _, _, err := s.SaveMediaFile(p.ID, NewID("asset")+".png", []byte("x")); err != nil {
					t.Errorf("SaveMediaFile: %v", err)
					return
				}
			}
		}(i)
	}
	wg.Wait()

	shots, err := s.ListShots(p.ID, "ep1")
	if err != nil {
		t.Fatalf("ListShots: %v", err)
	}
	if len(shots) != workers*10 {
		t.Errorf("len(shots) = %d, want %d", len(shots), workers*10)
	}
	jobs, err := s.ListJobs(p.ID)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	if len(jobs) != workers*10 {
		t.Errorf("len(jobs) = %d, want %d", len(jobs), workers*10)
	}
}

func TestPersistedJSONIsValid(t *testing.T) {
	s := newTestStore(t)
	p, err := s.SaveProject(domain.Project{Title: "JSON"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}
	if _, err := s.SaveChapters(p.ID, []domain.Chapter{{Index: 1, Title: "一"}}); err != nil {
		t.Fatalf("SaveChapters: %v", err)
	}

	path := filepath.Join(s.DataDir(), "projects", p.ID, "chapters_index.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read chapters_index.json: %v", err)
	}
	var decoded []domain.Chapter
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("chapters_index.json is not valid JSON: %v", err)
	}
	if len(decoded) != 1 {
		t.Errorf("decoded %d chapters, want 1", len(decoded))
	}
}
