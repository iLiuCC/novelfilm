// Package store implements the thread-safe, atomically persisted JSON storage
// layer for NovelFilm. It uses only the Go standard library (zero external
// dependencies) and stores everything under a single data directory:
//
//	<dataDir>/settings.json
//	<dataDir>/projects/<projectID>/project.json
//	<dataDir>/projects/<projectID>/chapters.json
//	<dataDir>/projects/<projectID>/bible.json
//	<dataDir>/projects/<projectID>/episodes.json
//	<dataDir>/projects/<projectID>/shots.json
//	<dataDir>/projects/<projectID>/jobs.json
//	<dataDir>/media/<projectID>/<fileName>
//
// Every write goes through writeFileAtomic: content is written to a temporary
// file in the same directory, flushed, and then renamed over the target so a
// crash can never leave a half-written JSON document behind.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"novelfilm/internal/domain"
)

// Sentinel errors returned by the store. Callers (HTTP handlers) can map these
// onto 404/400 responses with errors.Is.
var (
	// ErrNotFound is returned when a requested entity does not exist on disk.
	ErrNotFound = errors.New("store: not found")
	// ErrInvalidID is returned when an identifier would escape the data directory.
	ErrInvalidID = errors.New("store: invalid identifier")
	// ErrInvalidPath is returned when a media file name would escape its project directory.
	ErrInvalidPath = errors.New("store: invalid path")
)

// maskedSecretMarker is the placeholder inserted by domain.MaskSecret. A value
// containing it is treated as "unchanged" so the UI can round-trip masked keys.
const maskedSecretMarker = "••••"

// FileStore is a thread-safe, file-backed store for all NovelFilm entities.
// A single RWMutex guards the whole data directory; the workload is a
// single-user local studio so coarse locking keeps the implementation simple
// and correct while still allowing concurrent reads.
type FileStore struct {
	mu       sync.RWMutex
	dataDir  string
	mediaDir string
	projDir  string
}

// NewFileStore creates the data directory layout and seeds settings.json with
// domain.DefaultSettings when it does not exist yet.
func NewFileStore(dataDir, defaultBaseURL, defaultAPIKey string) (*FileStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("store: data directory must not be empty")
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("store: resolve data dir: %w", err)
	}

	s := &FileStore{
		dataDir:  abs,
		mediaDir: filepath.Join(abs, "media"),
		projDir:  filepath.Join(abs, "projects"),
	}
	for _, dir := range []string{s.dataDir, s.mediaDir, s.projDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("store: create %s: %w", dir, err)
		}
	}

	if _, err := os.Stat(s.settingsPath()); errors.Is(err, os.ErrNotExist) {
		settings := domain.DefaultSettings(defaultBaseURL, defaultAPIKey)
		settings.UpdatedAt = time.Now().UTC()
		if err := s.writeJSON(s.settingsPath(), settings); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("store: stat settings: %w", err)
	}

	return s, nil
}

// DataDir returns the absolute root directory backing this store.
func (s *FileStore) DataDir() string { return s.dataDir }

// ---------------------------------------------------------------------------
// Low-level helpers
// ---------------------------------------------------------------------------

// NewID generates a collision-resistant identifier such as "proj_3f9a1c2b4d5e6f70".
func NewID(prefix string) string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failing is unrecoverable; fall back to a time-based value
		// so the caller still gets a usable (if less unique) identifier.
		return fmt.Sprintf("%s_%x", prefix, time.Now().UnixNano())
	}
	id := hex.EncodeToString(buf)
	if prefix == "" {
		return id
	}
	return prefix + "_" + id
}

// writeFileAtomic writes data to path via a temp file in the same directory
// followed by an atomic rename.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("store: create dir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("store: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}

	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("store: write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("store: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("store: close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("store: rename temp file: %w", err)
	}
	return nil
}

// writeJSON marshals v as indented JSON and persists it atomically.
func (s *FileStore) writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("store: marshal %s: %w", filepath.Base(path), err)
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

// readJSON loads path into v. It returns ErrNotFound when the file is absent.
func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("store: read %s: %w", filepath.Base(path), err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrNotFound
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("store: decode %s: %w", filepath.Base(path), err)
	}
	return nil
}

// safeSegment validates a single path segment (project ID, file name, ...) so
// it can never traverse outside its parent directory.
func safeSegment(segment string) error {
	if segment == "" {
		return ErrInvalidID
	}
	if segment == "." || segment == ".." {
		return ErrInvalidID
	}
	if strings.ContainsAny(segment, `/\`) {
		return ErrInvalidID
	}
	if strings.ContainsRune(segment, 0) {
		return ErrInvalidID
	}
	if filepath.IsAbs(segment) || filepath.VolumeName(segment) != "" {
		return ErrInvalidID
	}
	return nil
}

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

func (s *FileStore) settingsPath() string { return filepath.Join(s.dataDir, "settings.json") }

// GetSettings returns the persisted application settings. When settings.json is
// missing or unreadable it falls back to domain defaults.
func (s *FileStore) GetSettings() domain.AppSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var settings domain.AppSettings
	if err := readJSON(s.settingsPath(), &settings); err != nil {
		return domain.DefaultSettings("", "")
	}
	if settings.Models == nil {
		settings.Models = []string{}
	}
	return settings
}

// SaveSettings persists settings, preserving previously stored secrets when the
// incoming value is empty or still masked (contains "••••").
func (s *FileStore) SaveSettings(in domain.AppSettings) (domain.AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var existing domain.AppSettings
	if err := readJSON(s.settingsPath(), &existing); err != nil {
		existing = domain.DefaultSettings("", "")
	}

	out := in
	out.APIKey = keepSecret(in.APIKey, existing.APIKey)
	out.Media.ImageAPIKey = keepSecret(in.Media.ImageAPIKey, existing.Media.ImageAPIKey)
	out.Media.VideoAPIKey = keepSecret(in.Media.VideoAPIKey, existing.Media.VideoAPIKey)
	out.Media.TTSAPIKey = keepSecret(in.Media.TTSAPIKey, existing.Media.TTSAPIKey)

	if out.BaseURL == "" {
		out.BaseURL = existing.BaseURL
	}
	if out.BaseURL == "" {
		out.BaseURL = domain.DefaultSettings("", "").BaseURL
	}
	if out.ProviderName == "" {
		out.ProviderName = existing.ProviderName
	}
	if out.Models == nil {
		out.Models = existing.Models
	}
	if out.Models == nil {
		out.Models = []string{}
	}
	out.Routing = fillRouting(out.Routing, existing.Routing)
	out.Media = fillMediaAdapters(out.Media, existing.Media)

	out.UpdatedAt = time.Now().UTC()
	out.HasAPIKey = out.APIKey != ""
	out.APIKeyMasked = domain.MaskSecret(out.APIKey)

	if err := s.writeJSON(s.settingsPath(), out); err != nil {
		return domain.AppSettings{}, err
	}
	return out, nil
}

// keepSecret returns incoming when it carries a real value, otherwise the
// previously stored secret.
func keepSecret(incoming, existing string) string {
	trimmed := strings.TrimSpace(incoming)
	if trimmed == "" || strings.Contains(trimmed, maskedSecretMarker) {
		return existing
	}
	return trimmed
}

func fillRouting(in, existing domain.ModelRouting) domain.ModelRouting {
	defaults := domain.DefaultSettings("", "").Routing
	out := in
	if out.BibleModel == "" {
		out.BibleModel = firstNonEmpty(existing.BibleModel, defaults.BibleModel)
	}
	if out.ScriptModel == "" {
		out.ScriptModel = firstNonEmpty(existing.ScriptModel, defaults.ScriptModel)
	}
	if out.StoryboardModel == "" {
		out.StoryboardModel = firstNonEmpty(existing.StoryboardModel, defaults.StoryboardModel)
	}
	if out.ReviewModel == "" {
		out.ReviewModel = firstNonEmpty(existing.ReviewModel, defaults.ReviewModel)
	}
	if out.FastModel == "" {
		out.FastModel = firstNonEmpty(existing.FastModel, defaults.FastModel)
	}
	if out.ImageModel == "" {
		out.ImageModel = firstNonEmpty(existing.ImageModel, defaults.ImageModel)
	}
	return out
}

func fillMediaAdapters(in, existing domain.MediaAdapterConfig) domain.MediaAdapterConfig {
	defaults := domain.DefaultSettings("", "").Media
	out := in
	if out.ImageAdapter == "" {
		out.ImageAdapter = firstNonEmpty(existing.ImageAdapter, defaults.ImageAdapter)
	}
	if out.VideoAdapter == "" {
		out.VideoAdapter = firstNonEmpty(existing.VideoAdapter, defaults.VideoAdapter)
	}
	if out.TTSAdapter == "" {
		out.TTSAdapter = firstNonEmpty(existing.TTSAdapter, defaults.TTSAdapter)
	}
	if out.TTSVoice == "" {
		out.TTSVoice = firstNonEmpty(existing.TTSVoice, defaults.TTSVoice)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Projects
// ---------------------------------------------------------------------------

func (s *FileStore) projectDir(projectID string) (string, error) {
	if err := safeSegment(projectID); err != nil {
		return "", err
	}
	return filepath.Join(s.projDir, projectID), nil
}

func (s *FileStore) projectFile(projectID, name string) (string, error) {
	dir, err := s.projectDir(projectID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// ListProjects returns all projects sorted by UpdatedAt descending.
func (s *FileStore) ListProjects() ([]domain.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := []domain.Project{}
	entries, err := os.ReadDir(s.projDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		var p domain.Project
		if err := readJSON(filepath.Join(s.projDir, entry.Name(), "project.json"), &p); err != nil {
			// Skip unreadable/incomplete project folders rather than failing the list.
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

// GetProject loads a single project by ID.
func (s *FileStore) GetProject(id string) (domain.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	path, err := s.projectFile(id, "project.json")
	if err != nil {
		return domain.Project{}, err
	}
	var p domain.Project
	if err := readJSON(path, &p); err != nil {
		return domain.Project{}, err
	}
	return p, nil
}

// SaveProject creates or updates a project, assigning an ID and timestamps as needed.
func (s *FileStore) SaveProject(p domain.Project) (domain.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(p.ID) == "" {
		p.ID = NewID("proj")
	}
	path, err := s.projectFile(p.ID, "project.json")
	if err != nil {
		return domain.Project{}, err
	}

	now := time.Now().UTC()
	var existing domain.Project
	if err := readJSON(path, &existing); err == nil {
		if p.CreatedAt.IsZero() {
			p.CreatedAt = existing.CreatedAt
		}
	} else if !errors.Is(err, ErrNotFound) {
		return domain.Project{}, err
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now

	if err := s.writeJSON(path, p); err != nil {
		return domain.Project{}, err
	}
	return p, nil
}

// DeleteProject removes the project document and all of its media files.
func (s *FileStore) DeleteProject(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	dir, err := s.projectDir(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("store: stat project: %w", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("store: remove project: %w", err)
	}
	if err := os.RemoveAll(filepath.Join(s.mediaDir, id)); err != nil {
		return fmt.Errorf("store: remove project media: %w", err)
	}
	return nil
}

// RefreshProjectStats recomputes the denormalized counters on a project and saves it.
func (s *FileStore) RefreshProjectStats(projectID string) (domain.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, err := s.projectFile(projectID, "project.json")
	if err != nil {
		return domain.Project{}, err
	}
	var p domain.Project
	if err := readJSON(path, &p); err != nil {
		return domain.Project{}, err
	}

	chapters, err := s.readChaptersMetaLocked(projectID)
	if err != nil {
		return domain.Project{}, err
	}
	indexedCount := 0
	for _, ch := range chapters {
		if ch.Indexed || strings.TrimSpace(ch.Summary) != "" {
			indexedCount++
		}
	}
	arcs, err := s.readArcsLocked(projectID)
	if err != nil {
		return domain.Project{}, err
	}
	bible, err := s.readBibleLocked(projectID)
	if err != nil {
		return domain.Project{}, err
	}
	episodes, err := s.readEpisodesLocked(projectID)
	if err != nil {
		return domain.Project{}, err
	}
	shots, err := s.readShotsLocked(projectID)
	if err != nil {
		return domain.Project{}, err
	}

	p.ChapterCount = len(chapters)
	p.IndexedChapterCount = indexedCount
	p.ArcCount = len(arcs)
	p.CharacterCount = len(bible.Characters)
	p.LocationCount = len(bible.Locations)
	p.EpisodeCount = len(episodes)
	p.ShotCount = len(shots)
	p.UpdatedAt = time.Now().UTC()

	if err := s.writeJSON(path, p); err != nil {
		return domain.Project{}, err
	}
	return p, nil
}

// ---------------------------------------------------------------------------
// Chapters (Per-chapter .txt body files + lightweight chapters_index.json)
// ---------------------------------------------------------------------------

func (s *FileStore) chapterBodyPath(projectID, chapterID string) (string, error) {
	if err := safeSegment(chapterID); err != nil {
		return "", err
	}
	dir, err := s.projectDir(projectID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "chapters", chapterID+".txt"), nil
}

func (s *FileStore) readChaptersMetaLocked(projectID string) ([]domain.Chapter, error) {
	indexPath, err := s.projectFile(projectID, "chapters_index.json")
	if err != nil {
		return nil, err
	}
	var chapters []domain.Chapter
	if err := readJSON(indexPath, &chapters); err != nil {
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		// Transparent fallback to legacy monolithic chapters.json
		legacyPath, lErr := s.projectFile(projectID, "chapters.json")
		if lErr != nil {
			return nil, lErr
		}
		if err2 := readJSON(legacyPath, &chapters); err2 != nil {
			if errors.Is(err2, ErrNotFound) {
				return []domain.Chapter{}, nil
			}
			return nil, err2
		}
	}
	if chapters == nil {
		chapters = []domain.Chapter{}
	}
	sort.SliceStable(chapters, func(i, j int) bool {
		if chapters[i].Index == chapters[j].Index {
			return chapters[i].ID < chapters[j].ID
		}
		return chapters[i].Index < chapters[j].Index
	})
	return chapters, nil
}

func (s *FileStore) readChapterBodyLocked(projectID, chapterID, fallback string) string {
	bodyPath, err := s.chapterBodyPath(projectID, chapterID)
	if err != nil {
		return fallback
	}
	raw, err := os.ReadFile(bodyPath)
	if err != nil {
		return fallback
	}
	return string(raw)
}

func (s *FileStore) writeChaptersSplitLocked(projectID string, chapters []domain.Chapter) error {
	dir, err := s.projectDir(projectID)
	if err != nil {
		return err
	}
	chDir := filepath.Join(dir, "chapters")
	if err := os.MkdirAll(chDir, 0o755); err != nil {
		return err
	}

	metaList := make([]domain.Chapter, 0, len(chapters))
	for _, ch := range chapters {
		if bodyPath, pErr := s.chapterBodyPath(projectID, ch.ID); pErr == nil {
			if err := writeFileAtomic(bodyPath, []byte(ch.Content)); err != nil {
				return err
			}
		}
		meta := ch
		meta.Content = ""
		metaList = append(metaList, meta)
	}

	indexPath, err := s.projectFile(projectID, "chapters_index.json")
	if err != nil {
		return err
	}
	if err := s.writeJSON(indexPath, metaList); err != nil {
		return err
	}
	// Clean up legacy monolithic file once migrated.
	if legacyPath, err := s.projectFile(projectID, "chapters.json"); err == nil {
		_ = os.Remove(legacyPath)
	}
	return nil
}

// ListChaptersMeta returns lightweight chapter metadata & L1 cards without reading full chapter texts.
func (s *FileStore) ListChaptersMeta(projectID string) ([]domain.Chapter, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list, err := s.readChaptersMetaLocked(projectID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Chapter, len(list))
	for i, ch := range list {
		ch.Content = ""
		out[i] = ch
	}
	return out, nil
}

// ListChapters returns the chapters of a project ordered by Index ascending (with Content hydrated).
func (s *FileStore) ListChapters(projectID string) ([]domain.Chapter, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list, err := s.readChaptersMetaLocked(projectID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Content = s.readChapterBodyLocked(projectID, list[i].ID, list[i].Content)
	}
	return list, nil
}

// SaveChapters replaces the full chapter list of a project, writing each chapter's body independently.
func (s *FileStore) SaveChapters(projectID string, chapters []domain.Chapter) ([]domain.Chapter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if dir, err := s.projectDir(projectID); err == nil {
		_ = os.RemoveAll(filepath.Join(dir, "chapters"))
	}

	now := time.Now().UTC()
	out := make([]domain.Chapter, 0, len(chapters))
	for i, ch := range chapters {
		if strings.TrimSpace(ch.ID) == "" {
			ch.ID = NewID("chap")
		}
		ch.ProjectID = projectID
		if ch.Index == 0 {
			ch.Index = i + 1
		}
		if ch.CreatedAt.IsZero() {
			ch.CreatedAt = now
		}
		ch.UpdatedAt = now
		out = append(out, ch)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Index == out[j].Index {
			return out[i].ID < out[j].ID
		}
		return out[i].Index < out[j].Index
	})
	if err := s.writeChaptersSplitLocked(projectID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetChapter loads a single chapter (including its independent .txt content) of a project.
func (s *FileStore) GetChapter(projectID, chapterID string) (domain.Chapter, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	chapters, err := s.readChaptersMetaLocked(projectID)
	if err != nil {
		return domain.Chapter{}, err
	}
	for _, ch := range chapters {
		if ch.ID == chapterID {
			ch.Content = s.readChapterBodyLocked(projectID, ch.ID, ch.Content)
			return ch, nil
		}
	}
	return domain.Chapter{}, ErrNotFound
}

// UpsertChapter inserts or updates a single chapter and persists its body file + index atomically.
func (s *FileStore) UpsertChapter(projectID string, ch domain.Chapter) (domain.Chapter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	chapters, err := s.readChaptersMetaLocked(projectID)
	if err != nil {
		return domain.Chapter{}, err
	}

	now := time.Now().UTC()
	if strings.TrimSpace(ch.ID) == "" {
		ch.ID = NewID("chap")
	}
	ch.ProjectID = projectID
	if ch.Index == 0 {
		ch.Index = len(chapters) + 1
	}

	// Preserve existing content if caller only updated L1 metadata with empty Content.
	replaced := false
	for i := range chapters {
		if chapters[i].ID == ch.ID {
			if ch.CreatedAt.IsZero() {
				ch.CreatedAt = chapters[i].CreatedAt
			}
			if ch.Content == "" {
				ch.Content = s.readChapterBodyLocked(projectID, ch.ID, chapters[i].Content)
			}
			chapters[i] = ch
			replaced = true
			break
		}
	}
	if !replaced {
		chapters = append(chapters, ch)
	}
	if ch.CreatedAt.IsZero() {
		ch.CreatedAt = now
	}
	ch.UpdatedAt = now
	for i := range chapters {
		if chapters[i].ID == ch.ID {
			chapters[i] = ch
		}
	}

	sort.SliceStable(chapters, func(i, j int) bool {
		if chapters[i].Index == chapters[j].Index {
			return chapters[i].ID < chapters[j].ID
		}
		return chapters[i].Index < chapters[j].Index
	})

	// Write only this chapter's .txt body + lightweight chapters_index.json (fast even for 1200 chapters!)
	dir, err := s.projectDir(projectID)
	if err != nil {
		return domain.Chapter{}, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "chapters"), 0o755); err != nil {
		return domain.Chapter{}, err
	}
	if bodyPath, pErr := s.chapterBodyPath(projectID, ch.ID); pErr == nil {
		if err := writeFileAtomic(bodyPath, []byte(ch.Content)); err != nil {
			return domain.Chapter{}, err
		}
	}

	// Migrate any legacy chapters that still hold inline content into .txt files once.
	metaList := make([]domain.Chapter, 0, len(chapters))
	for _, item := range chapters {
		if item.ID != ch.ID && item.Content != "" {
			if bp, pErr := s.chapterBodyPath(projectID, item.ID); pErr == nil {
				_ = writeFileAtomic(bp, []byte(item.Content))
			}
		}
		m := item
		m.Content = ""
		metaList = append(metaList, m)
	}
	indexPath, err := s.projectFile(projectID, "chapters_index.json")
	if err != nil {
		return domain.Chapter{}, err
	}
	if err := s.writeJSON(indexPath, metaList); err != nil {
		return domain.Chapter{}, err
	}
	if legacyPath, err := s.projectFile(projectID, "chapters.json"); err == nil {
		_ = os.Remove(legacyPath)
	}
	return ch, nil
}

// DeleteChapter removes a chapter and its body file from a project.
func (s *FileStore) DeleteChapter(projectID, chapterID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	chapters, err := s.readChaptersMetaLocked(projectID)
	if err != nil {
		return err
	}
	out := make([]domain.Chapter, 0, len(chapters))
	found := false
	for _, ch := range chapters {
		if ch.ID == chapterID {
			found = true
			continue
		}
		ch.Content = ""
		out = append(out, ch)
	}
	if !found {
		return ErrNotFound
	}
	if bodyPath, pErr := s.chapterBodyPath(projectID, chapterID); pErr == nil {
		_ = os.Remove(bodyPath)
	}
	indexPath, err := s.projectFile(projectID, "chapters_index.json")
	if err != nil {
		return err
	}
	return s.writeJSON(indexPath, out)
}

// ---------------------------------------------------------------------------
// L2 Stage Blocks, Step 2 StoryArcs, and Step 3 Rolling State Ledger
// ---------------------------------------------------------------------------

// ListStages returns persisted L2 stage overview blocks ordered by Order ascending.
func (s *FileStore) ListStages(projectID string) ([]domain.StageBlock, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	path, err := s.projectFile(projectID, "stages.json")
	if err != nil {
		return nil, err
	}
	var list []domain.StageBlock
	if err := readJSON(path, &list); err != nil {
		if errors.Is(err, ErrNotFound) {
			return []domain.StageBlock{}, nil
		}
		return nil, err
	}
	if list == nil {
		return []domain.StageBlock{}, nil
	}
	return list, nil
}

// SaveStages replaces L2 stage blocks for a project.
func (s *FileStore) SaveStages(projectID string, stages []domain.StageBlock) ([]domain.StageBlock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.projectFile(projectID, "stages.json")
	if err != nil {
		return nil, err
	}
	if stages == nil {
		stages = []domain.StageBlock{}
	}
	if err := s.writeJSON(path, stages); err != nil {
		return nil, err
	}
	return stages, nil
}

func (s *FileStore) readArcsLocked(projectID string) ([]domain.StoryArc, error) {
	path, err := s.projectFile(projectID, "arcs.json")
	if err != nil {
		return nil, err
	}
	var list []domain.StoryArc
	if err := readJSON(path, &list); err != nil {
		if errors.Is(err, ErrNotFound) {
			return []domain.StoryArc{}, nil
		}
		return nil, err
	}
	if list == nil {
		list = []domain.StoryArc{}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Order == list[j].Order {
			return list[i].StartChapterIdx < list[j].StartChapterIdx
		}
		return list[i].Order < list[j].Order
	})
	return list, nil
}

// ListArcs returns Step 2 macro story arcs ordered by Order ascending.
func (s *FileStore) ListArcs(projectID string) ([]domain.StoryArc, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readArcsLocked(projectID)
}

// SaveArcs replaces all story arcs of a project.
func (s *FileStore) SaveArcs(projectID string, arcs []domain.StoryArc) ([]domain.StoryArc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.projectFile(projectID, "arcs.json")
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]domain.StoryArc, 0, len(arcs))
	for i, a := range arcs {
		if strings.TrimSpace(a.ID) == "" {
			a.ID = NewID("arc")
		}
		a.ProjectID = projectID
		if a.Order <= 0 {
			a.Order = i + 1
		}
		if a.Status == "" {
			a.Status = "draft"
		}
		if a.ChapterIDs == nil {
			a.ChapterIDs = []string{}
		}
		if a.EventThreads == nil {
			a.EventThreads = []string{}
		}
		if a.CoreCharacters == nil {
			a.CoreCharacters = []string{}
		}
		if a.CausalChain == nil {
			a.CausalChain = []string{}
		}
		if a.Beats == nil {
			a.Beats = []domain.ArcBeat{}
		}
		a.UpdatedAt = now
		out = append(out, a)
	}
	if err := s.writeJSON(path, out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpsertArc inserts or updates a single StoryArc.
func (s *FileStore) UpsertArc(projectID string, arc domain.StoryArc) (domain.StoryArc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.projectFile(projectID, "arcs.json")
	if err != nil {
		return domain.StoryArc{}, err
	}
	list, err := s.readArcsLocked(projectID)
	if err != nil {
		return domain.StoryArc{}, err
	}
	if strings.TrimSpace(arc.ID) == "" {
		arc.ID = NewID("arc")
	}
	arc.ProjectID = projectID
	if arc.Order <= 0 {
		arc.Order = len(list) + 1
	}
	if arc.Status == "" {
		arc.Status = "draft"
	}
	arc.UpdatedAt = time.Now().UTC()
	replaced := false
	for i := range list {
		if list[i].ID == arc.ID {
			list[i] = arc
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, arc)
	}
	if err := s.writeJSON(path, list); err != nil {
		return domain.StoryArc{}, err
	}
	return arc, nil
}

// DeleteArc removes a StoryArc by ID.
func (s *FileStore) DeleteArc(projectID, arcID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.projectFile(projectID, "arcs.json")
	if err != nil {
		return err
	}
	list, err := s.readArcsLocked(projectID)
	if err != nil {
		return err
	}
	out := make([]domain.StoryArc, 0, len(list))
	found := false
	for _, a := range list {
		if a.ID == arcID {
			found = true
			continue
		}
		out = append(out, a)
	}
	if !found {
		return ErrNotFound
	}
	return s.writeJSON(path, out)
}

// GetLedger returns the project's rolling continuity StateLedger.
func (s *FileStore) GetLedger(projectID string) (domain.StateLedger, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	path, err := s.projectFile(projectID, "ledger.json")
	if err != nil {
		return domain.StateLedger{}, err
	}
	var ledger domain.StateLedger
	if err := readJSON(path, &ledger); err != nil {
		if errors.Is(err, ErrNotFound) {
			return domain.StateLedger{
				ProjectID:         projectID,
				CharacterStates:   []domain.CharacterLedgerState{},
				OpenForeshadowing: []domain.ForeshadowItem{},
			}, nil
		}
		return domain.StateLedger{}, err
	}
	ledger.ProjectID = projectID
	if ledger.CharacterStates == nil {
		ledger.CharacterStates = []domain.CharacterLedgerState{}
	}
	if ledger.OpenForeshadowing == nil {
		ledger.OpenForeshadowing = []domain.ForeshadowItem{}
	}
	return ledger, nil
}

// SaveLedger persists the rolling continuity StateLedger.
func (s *FileStore) SaveLedger(projectID string, ledger domain.StateLedger) (domain.StateLedger, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.projectFile(projectID, "ledger.json")
	if err != nil {
		return domain.StateLedger{}, err
	}
	ledger.ProjectID = projectID
	if ledger.CharacterStates == nil {
		ledger.CharacterStates = []domain.CharacterLedgerState{}
	}
	if ledger.OpenForeshadowing == nil {
		ledger.OpenForeshadowing = []domain.ForeshadowItem{}
	}
	ledger.UpdatedAt = time.Now().UTC()
	if err := s.writeJSON(path, ledger); err != nil {
		return domain.StateLedger{}, err
	}
	return ledger, nil
}

// ---------------------------------------------------------------------------
// Story Bible
// ---------------------------------------------------------------------------

func (s *FileStore) readBibleLocked(projectID string) (domain.StoryBible, error) {
	path, err := s.projectFile(projectID, "bible.json")
	if err != nil {
		return domain.StoryBible{}, err
	}
	var bible domain.StoryBible
	if err := readJSON(path, &bible); err != nil {
		if errors.Is(err, ErrNotFound) {
			return emptyBible(projectID), nil
		}
		return domain.StoryBible{}, err
	}
	return normalizeBible(bible, projectID), nil
}

func emptyBible(projectID string) domain.StoryBible {
	return domain.StoryBible{
		ProjectID:  projectID,
		Characters: []domain.CharacterCard{},
		Locations:  []domain.LocationCard{},
		Props:      []domain.PropCard{},
		Timeline:   []domain.TimelineEvent{},
	}
}

func normalizeBible(bible domain.StoryBible, projectID string) domain.StoryBible {
	bible.ProjectID = projectID
	if bible.Characters == nil {
		bible.Characters = []domain.CharacterCard{}
	}
	if bible.Locations == nil {
		bible.Locations = []domain.LocationCard{}
	}
	if bible.Props == nil {
		bible.Props = []domain.PropCard{}
	}
	if bible.Timeline == nil {
		bible.Timeline = []domain.TimelineEvent{}
	}
	return bible
}

// GetBible returns the StoryBible of a project, or an initialized empty one.
func (s *FileStore) GetBible(projectID string) (domain.StoryBible, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readBibleLocked(projectID)
}

// SaveBible persists the StoryBible of a project.
func (s *FileStore) SaveBible(projectID string, bible domain.StoryBible) (domain.StoryBible, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, err := s.projectFile(projectID, "bible.json")
	if err != nil {
		return domain.StoryBible{}, err
	}
	out := normalizeBible(bible, projectID)
	out.UpdatedAt = time.Now().UTC()
	if err := s.writeJSON(path, out); err != nil {
		return domain.StoryBible{}, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Episodes
// ---------------------------------------------------------------------------

func (s *FileStore) readEpisodesLocked(projectID string) ([]domain.Episode, error) {
	path, err := s.projectFile(projectID, "episodes.json")
	if err != nil {
		return nil, err
	}
	var episodes []domain.Episode
	if err := readJSON(path, &episodes); err != nil {
		if errors.Is(err, ErrNotFound) {
			return []domain.Episode{}, nil
		}
		return nil, err
	}
	if episodes == nil {
		episodes = []domain.Episode{}
	}
	sort.SliceStable(episodes, func(i, j int) bool {
		if episodes[i].Number == episodes[j].Number {
			return episodes[i].ID < episodes[j].ID
		}
		return episodes[i].Number < episodes[j].Number
	})
	return episodes, nil
}

// ListEpisodes returns the episodes of a project ordered by Number ascending.
func (s *FileStore) ListEpisodes(projectID string) ([]domain.Episode, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readEpisodesLocked(projectID)
}

// GetEpisode loads a single episode of a project.
func (s *FileStore) GetEpisode(projectID, epID string) (domain.Episode, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	episodes, err := s.readEpisodesLocked(projectID)
	if err != nil {
		return domain.Episode{}, err
	}
	for _, ep := range episodes {
		if ep.ID == epID {
			return ep, nil
		}
	}
	return domain.Episode{}, ErrNotFound
}

// UpsertEpisode inserts or updates a single episode and returns the stored copy.
func (s *FileStore) UpsertEpisode(projectID string, ep domain.Episode) (domain.Episode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, err := s.projectFile(projectID, "episodes.json")
	if err != nil {
		return domain.Episode{}, err
	}
	episodes, err := s.readEpisodesLocked(projectID)
	if err != nil {
		return domain.Episode{}, err
	}

	now := time.Now().UTC()
	if strings.TrimSpace(ep.ID) == "" {
		ep.ID = NewID("ep")
	}
	ep.ProjectID = projectID
	if ep.Number == 0 {
		ep.Number = len(episodes) + 1
	}
	if ep.Status == "" {
		ep.Status = "draft"
	}

	replaced := false
	for i := range episodes {
		if episodes[i].ID == ep.ID {
			if ep.CreatedAt.IsZero() {
				ep.CreatedAt = episodes[i].CreatedAt
			}
			episodes[i] = ep
			replaced = true
			break
		}
	}
	if !replaced {
		episodes = append(episodes, ep)
	}
	if ep.CreatedAt.IsZero() {
		ep.CreatedAt = now
	}
	ep.UpdatedAt = now
	for i := range episodes {
		if episodes[i].ID == ep.ID {
			episodes[i] = ep
		}
	}

	sort.SliceStable(episodes, func(i, j int) bool {
		if episodes[i].Number == episodes[j].Number {
			return episodes[i].ID < episodes[j].ID
		}
		return episodes[i].Number < episodes[j].Number
	})
	if err := s.writeJSON(path, episodes); err != nil {
		return domain.Episode{}, err
	}
	return ep, nil
}

// DeleteEpisode removes an episode and all shots belonging to it.
func (s *FileStore) DeleteEpisode(projectID, epID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, err := s.projectFile(projectID, "episodes.json")
	if err != nil {
		return err
	}
	episodes, err := s.readEpisodesLocked(projectID)
	if err != nil {
		return err
	}
	out := make([]domain.Episode, 0, len(episodes))
	found := false
	for _, ep := range episodes {
		if ep.ID == epID {
			found = true
			continue
		}
		out = append(out, ep)
	}
	if !found {
		return ErrNotFound
	}
	if err := s.writeJSON(path, out); err != nil {
		return err
	}

	// Cascade: drop the shots that belonged to the deleted episode.
	shots, err := s.readShotsLocked(projectID)
	if err != nil {
		return err
	}
	kept := make([]domain.Shot, 0, len(shots))
	for _, sh := range shots {
		if sh.EpisodeID == epID {
			continue
		}
		kept = append(kept, sh)
	}
	if len(kept) != len(shots) {
		shotsPath, err := s.projectFile(projectID, "shots.json")
		if err != nil {
			return err
		}
		if err := s.writeJSON(shotsPath, kept); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Shots
// ---------------------------------------------------------------------------

func (s *FileStore) readShotsLocked(projectID string) ([]domain.Shot, error) {
	path, err := s.projectFile(projectID, "shots.json")
	if err != nil {
		return nil, err
	}
	var shots []domain.Shot
	if err := readJSON(path, &shots); err != nil {
		if errors.Is(err, ErrNotFound) {
			return []domain.Shot{}, nil
		}
		return nil, err
	}
	if shots == nil {
		shots = []domain.Shot{}
	}
	sortShots(shots)
	return shots, nil
}

func sortShots(shots []domain.Shot) {
	sort.SliceStable(shots, func(i, j int) bool {
		if shots[i].Order == shots[j].Order {
			if shots[i].EpisodeID == shots[j].EpisodeID {
				return shots[i].ID < shots[j].ID
			}
			return shots[i].EpisodeID < shots[j].EpisodeID
		}
		return shots[i].Order < shots[j].Order
	})
}

// ListShots returns shots ordered by Order ascending. When episodeID is empty
// every shot of the project is returned.
func (s *FileStore) ListShots(projectID, episodeID string) ([]domain.Shot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	shots, err := s.readShotsLocked(projectID)
	if err != nil {
		return nil, err
	}
	if episodeID == "" {
		return shots, nil
	}
	out := make([]domain.Shot, 0, len(shots))
	for _, sh := range shots {
		if sh.EpisodeID == episodeID {
			out = append(out, sh)
		}
	}
	return out, nil
}

// SaveEpisodeShots replaces the shots of one episode while preserving the shots
// of every other episode in the project.
func (s *FileStore) SaveEpisodeShots(projectID, episodeID string, shots []domain.Shot) ([]domain.Shot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, err := s.projectFile(projectID, "shots.json")
	if err != nil {
		return nil, err
	}
	existing, err := s.readShotsLocked(projectID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	incoming := make([]domain.Shot, 0, len(shots))
	for i, sh := range shots {
		if strings.TrimSpace(sh.ID) == "" {
			sh.ID = NewID("shot")
		}
		sh.ProjectID = projectID
		if sh.EpisodeID == "" {
			sh.EpisodeID = episodeID
		}
		if sh.Order == 0 {
			sh.Order = i + 1
		}
		if sh.Status == "" {
			sh.Status = "draft"
		}
		sh.UpdatedAt = now
		incoming = append(incoming, sh)
	}

	merged := make([]domain.Shot, 0, len(existing)+len(incoming))
	for _, sh := range existing {
		if sh.EpisodeID == episodeID {
			continue
		}
		merged = append(merged, sh)
	}
	merged = append(merged, incoming...)
	sortShots(merged)

	if err := s.writeJSON(path, merged); err != nil {
		return nil, err
	}

	out := make([]domain.Shot, 0, len(incoming))
	for _, sh := range merged {
		if sh.EpisodeID == episodeID {
			out = append(out, sh)
		}
	}
	return out, nil
}

// GetShot loads a single shot of a project.
func (s *FileStore) GetShot(projectID, shotID string) (domain.Shot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	shots, err := s.readShotsLocked(projectID)
	if err != nil {
		return domain.Shot{}, err
	}
	for _, sh := range shots {
		if sh.ID == shotID {
			return sh, nil
		}
	}
	return domain.Shot{}, ErrNotFound
}

// UpsertShot inserts or updates a single shot and returns the stored copy.
func (s *FileStore) UpsertShot(projectID string, shot domain.Shot) (domain.Shot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, err := s.projectFile(projectID, "shots.json")
	if err != nil {
		return domain.Shot{}, err
	}
	shots, err := s.readShotsLocked(projectID)
	if err != nil {
		return domain.Shot{}, err
	}

	if strings.TrimSpace(shot.ID) == "" {
		shot.ID = NewID("shot")
	}
	shot.ProjectID = projectID
	if shot.Status == "" {
		shot.Status = "draft"
	}
	if shot.Order == 0 {
		maxOrder := 0
		for _, sh := range shots {
			if sh.EpisodeID == shot.EpisodeID && sh.Order > maxOrder {
				maxOrder = sh.Order
			}
		}
		shot.Order = maxOrder + 1
	}
	shot.UpdatedAt = time.Now().UTC()

	replaced := false
	for i := range shots {
		if shots[i].ID == shot.ID {
			shots[i] = shot
			replaced = true
			break
		}
	}
	if !replaced {
		shots = append(shots, shot)
	}
	sortShots(shots)

	if err := s.writeJSON(path, shots); err != nil {
		return domain.Shot{}, err
	}
	return shot, nil
}

// DeleteShot removes a single shot from a project.
func (s *FileStore) DeleteShot(projectID, shotID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, err := s.projectFile(projectID, "shots.json")
	if err != nil {
		return err
	}
	shots, err := s.readShotsLocked(projectID)
	if err != nil {
		return err
	}
	out := make([]domain.Shot, 0, len(shots))
	found := false
	for _, sh := range shots {
		if sh.ID == shotID {
			found = true
			continue
		}
		out = append(out, sh)
	}
	if !found {
		return ErrNotFound
	}
	return s.writeJSON(path, out)
}

// ---------------------------------------------------------------------------
// Jobs
// ---------------------------------------------------------------------------

func (s *FileStore) readJobsLocked(projectID string) ([]domain.MediaJob, error) {
	path, err := s.projectFile(projectID, "jobs.json")
	if err != nil {
		return nil, err
	}
	var jobs []domain.MediaJob
	if err := readJSON(path, &jobs); err != nil {
		if errors.Is(err, ErrNotFound) {
			return []domain.MediaJob{}, nil
		}
		return nil, err
	}
	if jobs == nil {
		jobs = []domain.MediaJob{}
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].CreatedAt.Equal(jobs[j].CreatedAt) {
			return jobs[i].ID < jobs[j].ID
		}
		return jobs[i].CreatedAt.After(jobs[j].CreatedAt)
	})
	return jobs, nil
}

// ListJobs returns the media jobs of a project ordered by CreatedAt descending.
func (s *FileStore) ListJobs(projectID string) ([]domain.MediaJob, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readJobsLocked(projectID)
}

// GetJob loads a single media job of a project.
func (s *FileStore) GetJob(projectID, jobID string) (domain.MediaJob, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	jobs, err := s.readJobsLocked(projectID)
	if err != nil {
		return domain.MediaJob{}, err
	}
	for _, j := range jobs {
		if j.ID == jobID {
			return j, nil
		}
	}
	return domain.MediaJob{}, ErrNotFound
}

// UpsertJob inserts or updates a single media job and returns the stored copy.
func (s *FileStore) UpsertJob(projectID string, job domain.MediaJob) (domain.MediaJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, err := s.projectFile(projectID, "jobs.json")
	if err != nil {
		return domain.MediaJob{}, err
	}
	jobs, err := s.readJobsLocked(projectID)
	if err != nil {
		return domain.MediaJob{}, err
	}

	now := time.Now().UTC()
	if strings.TrimSpace(job.ID) == "" {
		job.ID = NewID("job")
	}
	job.ProjectID = projectID
	if job.Status == "" {
		job.Status = domain.JobQueued
	}
	if job.CreatedAt.IsZero() {
		job.CreatedAt = now
	}
	job.UpdatedAt = now

	replaced := false
	for i := range jobs {
		if jobs[i].ID == job.ID {
			jobs[i] = job
			replaced = true
			break
		}
	}
	if !replaced {
		jobs = append(jobs, job)
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].CreatedAt.Equal(jobs[j].CreatedAt) {
			return jobs[i].ID < jobs[j].ID
		}
		return jobs[i].CreatedAt.After(jobs[j].CreatedAt)
	})

	if err := s.writeJSON(path, jobs); err != nil {
		return domain.MediaJob{}, err
	}
	return job, nil
}

// ---------------------------------------------------------------------------
// Media files
// ---------------------------------------------------------------------------

// MediaDir returns the absolute directory holding the media files of a project.
func (s *FileStore) MediaDir(projectID string) string {
	if err := safeSegment(projectID); err != nil {
		return ""
	}
	return filepath.Join(s.mediaDir, projectID)
}

// SaveMediaFile writes a binary media asset under data/media/<projectID>/ and
// returns its absolute path plus the public URL served by the HTTP layer.
func (s *FileStore) SaveMediaFile(projectID, fileName string, data []byte) (string, string, error) {
	if err := safeSegment(projectID); err != nil {
		return "", "", err
	}
	if err := validateMediaFileName(fileName); err != nil {
		return "", "", err
	}

	dir := filepath.Join(s.mediaDir, projectID)
	absPath := filepath.Join(dir, fileName)
	if err := writeFileAtomic(absPath, data); err != nil {
		return "", "", err
	}
	publicURL := "/media/" + projectID + "/" + fileName
	return absPath, publicURL, nil
}

// ResolveMediaPath maps a project media file name to an absolute path, refusing
// any name that would escape the project's media directory.
func (s *FileStore) ResolveMediaPath(projectID, fileName string) (string, error) {
	if err := safeSegment(projectID); err != nil {
		return "", err
	}
	if err := validateMediaFileName(fileName); err != nil {
		return "", err
	}

	base := filepath.Join(s.mediaDir, projectID)
	absPath := filepath.Join(base, fileName)

	rel, err := filepath.Rel(base, absPath)
	if err != nil {
		return "", ErrInvalidPath
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", ErrInvalidPath
	}
	return absPath, nil
}

// validateMediaFileName rejects empty names, separators, and traversal segments.
func validateMediaFileName(fileName string) error {
	if err := safeSegment(fileName); err != nil {
		return ErrInvalidPath
	}
	if strings.Contains(fileName, "..") {
		return ErrInvalidPath
	}
	return nil
}
