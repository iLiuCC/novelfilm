# NovelFilm Wave 1 已实现包导出签名速查（Wave 2 开发者直接复用，无需通读千行实现）

## `novelfilm/internal/store`
```go
var (
    ErrNotFound    = errors.New("store: not found")
    ErrInvalidID   = errors.New("store: invalid identifier")
    ErrInvalidPath = errors.New("store: invalid path")
)
func NewID(prefix string) string
func NewFileStore(dataDir, defaultBaseURL, defaultAPIKey string) (*FileStore, error)
func (s *FileStore) DataDir() string
func (s *FileStore) GetSettings() domain.AppSettings
func (s *FileStore) SaveSettings(in domain.AppSettings) (domain.AppSettings, error)
func (s *FileStore) ListProjects() ([]domain.Project, error)
func (s *FileStore) GetProject(id string) (domain.Project, error)
func (s *FileStore) SaveProject(p domain.Project) (domain.Project, error)
func (s *FileStore) DeleteProject(id string) error
func (s *FileStore) RefreshProjectStats(projectID string) (domain.Project, error)
func (s *FileStore) ListChapters(projectID string) ([]domain.Chapter, error)
func (s *FileStore) SaveChapters(projectID string, chapters []domain.Chapter) ([]domain.Chapter, error)
func (s *FileStore) GetChapter(projectID, chapterID string) (domain.Chapter, error)
func (s *FileStore) UpsertChapter(projectID string, ch domain.Chapter) (domain.Chapter, error)
func (s *FileStore) DeleteChapter(projectID, chapterID string) error
func (s *FileStore) GetBible(projectID string) (domain.StoryBible, error)
func (s *FileStore) SaveBible(projectID string, bible domain.StoryBible) (domain.StoryBible, error)
func (s *FileStore) ListEpisodes(projectID string) ([]domain.Episode, error)
func (s *FileStore) GetEpisode(projectID, epID string) (domain.Episode, error)
func (s *FileStore) UpsertEpisode(projectID string, ep domain.Episode) (domain.Episode, error)
func (s *FileStore) DeleteEpisode(projectID, epID string) error
func (s *FileStore) ListShots(projectID, episodeID string) ([]domain.Shot, error)
func (s *FileStore) SaveEpisodeShots(projectID, episodeID string, shots []domain.Shot) ([]domain.Shot, error)
func (s *FileStore) GetShot(projectID, shotID string) (domain.Shot, error)
func (s *FileStore) UpsertShot(projectID string, shot domain.Shot) (domain.Shot, error)
func (s *FileStore) DeleteShot(projectID, shotID string) error
func (s *FileStore) ListJobs(projectID string) ([]domain.MediaJob, error)
func (s *FileStore) GetJob(projectID, jobID string) (domain.MediaJob, error)
func (s *FileStore) UpsertJob(projectID string, job domain.MediaJob) (domain.MediaJob, error)
func (s *FileStore) MediaDir(projectID string) string
func (s *FileStore) SaveMediaFile(projectID, fileName string, data []byte) (absPath string, publicURL string, err error)
func (s *FileStore) ResolveMediaPath(projectID, fileName string) (string, error)
```

## `novelfilm/internal/llm`
```go
type Message struct { Role string `json:"role"`; Content string `json:"content"` }
type ChatOptions struct { Model string; Messages []Message; Temperature float64; MaxTokens int; JSONMode bool }
type ChatResult struct { Content string; Model string; PromptTokens int; CompletionTokens int }
type ImageResult struct { Data []byte; MimeType string; RevisedPrompt string; Model string }
func NewClient() *Client
func (c *Client) Chat(ctx context.Context, settings domain.AppSettings, opts ChatOptions) (ChatResult, error)
func (c *Client) ChatJSON(ctx context.Context, settings domain.AppSettings, opts ChatOptions, dest any) (ChatResult, error)
func (c *Client) FetchModels(ctx context.Context, settings domain.AppSettings) ([]string, error)
func (c *Client) TestConnection(ctx context.Context, settings domain.AppSettings) (string, error)
func (c *Client) GenerateImage(ctx context.Context, settings domain.AppSettings, model, prompt, size string) (ImageResult, error)
func ExtractJSON(raw string) string
```

## `novelfilm/internal/exporter`
```go
type ExportResult struct { FileName string; ContentType string; Data []byte }
func ExportScriptMarkdown(proj domain.Project, bible domain.StoryBible, episodes []domain.Episode) ExportResult
func ExportStoryboardJSON(proj domain.Project, episodes []domain.Episode, shots []domain.Shot) ExportResult
func ExportStoryboardCSV(proj domain.Project, episodes []domain.Episode, shots []domain.Shot) ExportResult
func ExportPromptsText(proj domain.Project, bible domain.StoryBible, shots []domain.Shot) ExportResult
func ExportTimelineJSON(proj domain.Project, episodes []domain.Episode, shots []domain.Shot) ExportResult
```

## Wave 2 跨包契约（task-pipeline / task-media / task-server 严格对齐）

### `novelfilm/internal/pipeline`
```go
type EventPublisher func(ev domain.StudioEvent)
type GenerateEpisodeRequest struct {
    ChapterIDs        []string `json:"chapter_ids"`
    EpisodeNumber     int      `json:"episode_number"`
    Title             string   `json:"title"`
    TargetDurationSec int      `json:"target_duration_sec"`
    ExtraInstruction  string   `json:"extra_instruction"`
}
func NewService(st *store.FileStore, llmClient *llm.Client, publish EventPublisher) *Service
func SplitChapters(rawText string, autoSplit bool, maxChars int) []domain.Chapter
func (s *Service) ImportChapters(projectID, rawText string, autoSplit bool, maxChars int) ([]domain.Chapter, error)
func (s *Service) SummarizeChapter(ctx context.Context, projectID, chapterID string) (domain.Chapter, error)
func (s *Service) ExtractStoryBible(ctx context.Context, projectID string, chapterIDs []string) (domain.StoryBible, error)
func (s *Service) GenerateEpisode(ctx context.Context, projectID string, req GenerateEpisodeRequest) (domain.Episode, error)
func (s *Service) PolishEpisode(ctx context.Context, projectID, epID, instruction string) (domain.Episode, error)
func (s *Service) ReviewEpisode(ctx context.Context, projectID, epID string) (domain.Episode, error)
func (s *Service) GenerateStoryboard(ctx context.Context, projectID, epID string, shotCountHint int, extraInstruction string) ([]domain.Shot, error)
func (s *Service) RerollShot(ctx context.Context, projectID, shotID, instruction string) (domain.Shot, error)
func (s *Service) CreateSampleProject() (domain.Project, []domain.Chapter, error)
```

### `novelfilm/internal/media`
```go
type EventBus struct { ... }
func NewEventBus() *EventBus
func (b *EventBus) Subscribe() (<-chan domain.StudioEvent, func())
func (b *EventBus) Publish(ev domain.StudioEvent)

type SubmitJobRequest struct {
    ProjectID      string           `json:"project_id"`
    TargetType     string           `json:"target_type"` // character | location | shot
    TargetID       string           `json:"target_id"`
    Kind           domain.MediaKind `json:"kind"`        // image | video | tts
    Adapter        string           `json:"adapter"`
    Prompt         string           `json:"prompt"`
    NegativePrompt string           `json:"negative_prompt"`
    Params         map[string]any   `json:"params,omitempty"`
}
func NewQueue(st *store.FileStore, llmClient *llm.Client, workers int, bus *EventBus) *Queue
func (q *Queue) Start(ctx context.Context)
func (q *Queue) Stop()
func (q *Queue) Submit(req SubmitJobRequest) (domain.MediaJob, error)
func (q *Queue) SubmitEpisodeBatch(projectID, epID string, kind domain.MediaKind, adapter string) ([]domain.MediaJob, error)
func (q *Queue) Retry(projectID, jobID string) (domain.MediaJob, error)
func (q *Queue) Cancel(projectID, jobID string) (domain.MediaJob, error)
```
