package domain

import "time"

// ModelRouting maps each novel-to-film production stage to a specific domestic LLM model ID.
type ModelRouting struct {
	BibleModel      string `json:"bible_model"`      // 长文本拆书与 Story Bible 抽取（默认 kimi-k3.1-pro）
	ScriptModel     string `json:"script_model"`     // 分集剧本创作（默认 qwen4-max）
	StoryboardModel string `json:"storyboard_model"` // 分镜拆解与运镜 Prompt（默认 glm-5.3）
	ReviewModel     string `json:"review_model"`     // 连续性与防穿帮审稿（默认 kimi-k3.1-pro）
	FastModel       string `json:"fast_model"`       // 章节摘要与轻量任务（默认 deepseek-v4.1-flash）
	ImageModel      string `json:"image_model"`      // 角色定妆照与分镜图（默认 gpt-image-2.6）
}

// MediaAdapterConfig configures pluggable image/video/tts generation backends.
type MediaAdapterConfig struct {
	ImageAdapter  string `json:"image_adapter"`            // openai_compat | mock | webhook
	ImageEndpoint string `json:"image_endpoint,omitempty"` // Optional override URL for webhook/custom image API
	ImageAPIKey   string `json:"image_api_key,omitempty"`
	VideoAdapter  string `json:"video_adapter"`            // mock | webhook
	VideoEndpoint string `json:"video_endpoint,omitempty"` // Pluggable Kling/Jimeng/ComfyUI webhook endpoint
	VideoAPIKey   string `json:"video_api_key,omitempty"`
	TTSAdapter    string `json:"tts_adapter"`              // mock | openai_compat | webhook
	TTSEndpoint   string `json:"tts_endpoint,omitempty"`
	TTSAPIKey     string `json:"tts_api_key,omitempty"`
	TTSVoice      string `json:"tts_voice,omitempty"`
}

// AppSettings stores the LLM gateway, model routing, and pluggable media adapter settings.
type AppSettings struct {
	ProviderName string             `json:"provider_name"`
	BaseURL      string             `json:"base_url"`
	APIKey       string             `json:"api_key,omitempty"`
	HasAPIKey    bool               `json:"has_api_key"`
	APIKeyMasked string             `json:"api_key_masked,omitempty"`
	Models       []string           `json:"models,omitempty"`
	Routing      ModelRouting       `json:"routing"`
	Media        MediaAdapterConfig `json:"media"`
	UpdatedAt    time.Time          `json:"updated_at"`
}

// Sanitized returns a client-safe copy with raw secrets masked.
func (s AppSettings) Sanitized() AppSettings {
	out := s
	out.HasAPIKey = s.APIKey != ""
	out.APIKeyMasked = MaskSecret(s.APIKey)
	out.APIKey = ""
	if out.Media.ImageAPIKey != "" {
		out.Media.ImageAPIKey = MaskSecret(out.Media.ImageAPIKey)
	}
	if out.Media.VideoAPIKey != "" {
		out.Media.VideoAPIKey = MaskSecret(out.Media.VideoAPIKey)
	}
	if out.Media.TTSAPIKey != "" {
		out.Media.TTSAPIKey = MaskSecret(out.Media.TTSAPIKey)
	}
	return out
}

// MaskSecret hides the middle of an API key for UI display.
func MaskSecret(secret string) string {
	if secret == "" {
		return ""
	}
	if len(secret) <= 8 {
		return "****"
	}
	return secret[:4] + "••••" + secret[len(secret)-4:]
}

// DefaultSettings returns default domestic LLM routing for SuperCoding gateway.
func DefaultSettings(baseURL, apiKey string) AppSettings {
	if baseURL == "" {
		baseURL = "https://supercoding.me/v1"
	}
	return AppSettings{
		ProviderName: "SuperCoding 国产大模型网关",
		BaseURL:      baseURL,
		APIKey:       apiKey,
		Models: []string{
			"kimi-k3.1-pro",
			"qwen4-max",
			"glm-5.3",
			"deepseek-v4.1-flash",
			"glm-5.3-flash",
			"qwen3.8-flash",
			"minimax-m4",
			"gpt-image-2.6",
		},
		Routing: ModelRouting{
			BibleModel:      "deepseek-v4.1-flash",
			ScriptModel:     "deepseek-v4.1-flash",
			StoryboardModel: "deepseek-v4.1-flash",
			ReviewModel:     "deepseek-v4.1-flash",
			FastModel:       "deepseek-v4.1-flash",
			ImageModel:      "gpt-image-2.6",
		},
		Media: MediaAdapterConfig{
			ImageAdapter: "openai_compat",
			VideoAdapter: "mock",
			TTSAdapter:   "windows_tts",
			TTSVoice:     "zh-CN",
		},
		UpdatedAt: time.Now().UTC(),
	}
}

// Project represents a novel-to-film adaptation workspace.
type Project struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Author         string    `json:"author,omitempty"`
	Genre          string    `json:"genre,omitempty"`
	VisualStyle    string    `json:"visual_style,omitempty"`
	AspectRatio    string    `json:"aspect_ratio,omitempty"` // 16:9 | 9:16 | 2.39:1
	Synopsis       string    `json:"synopsis,omitempty"`
	ChapterCount        int       `json:"chapter_count"`
	IndexedChapterCount int       `json:"indexed_chapter_count,omitempty"`
	ArcCount            int       `json:"arc_count,omitempty"`
	CharacterCount      int       `json:"character_count"`
	LocationCount       int       `json:"location_count"`
	EpisodeCount        int       `json:"episode_count"`
	ShotCount           int       `json:"shot_count"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Chapter is a single segmented chapter imported from source novel text,
// enriched with L1 pyramid summary & cross-chapter event thread metadata.
type Chapter struct {
	ID                  string    `json:"id"`
	ProjectID           string    `json:"project_id"`
	Index               int       `json:"index"`
	Title               string    `json:"title"`
	Content             string    `json:"content"`
	WordCount           int       `json:"word_count"`
	Summary             string    `json:"summary,omitempty"`
	KeyEvents           []string  `json:"key_events,omitempty"`
	CharactersMentioned []string  `json:"characters_mentioned,omitempty"`
	TimeSpan            string    `json:"time_span,omitempty"`
	Locations           []string  `json:"locations,omitempty"`
	CharacterStates     []string  `json:"character_states,omitempty"`
	EventThreads        []string  `json:"event_threads,omitempty"`
	Foreshadowing       []string  `json:"foreshadowing,omitempty"`
	Payoffs             []string  `json:"payoffs,omitempty"`
	Indexed             bool      `json:"indexed,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// StageBlock is an L2 macro overview card aggregating 15~20 L1 chapters.
type StageBlock struct {
	ID              string    `json:"id"`
	Order           int       `json:"order"`
	StartChapterIdx int       `json:"start_chapter_idx"`
	EndChapterIdx   int       `json:"end_chapter_idx"`
	ChapterIDs      []string  `json:"chapter_ids"`
	Title           string    `json:"title"`
	Summary         string    `json:"summary"`
	MajorEvents     []string  `json:"major_events"`
	EventThreads    []string  `json:"event_threads"`
	KeyCharacters   []string  `json:"key_characters"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ArcChapterRole classifies how a source chapter contributes to an episode beat.
type ArcChapterRole struct {
	ChapterID    string `json:"chapter_id"`
	ChapterIndex int    `json:"chapter_index"`
	ChapterTitle string `json:"chapter_title"`
	Role         string `json:"role"` // core (核心必拍) | compress (压缩带过) | skip (删减)
}

// ArcBeat is a single episode outline inside a larger StoryArc.
type ArcBeat struct {
	ID                string           `json:"id"`
	EpisodeNumber     int              `json:"episode_number"`
	Title             string           `json:"title"`
	TargetDurationSec int              `json:"target_duration_sec"`
	ChapterRoles      []ArcChapterRole `json:"chapter_roles"`
	Hook              string           `json:"hook"`
	CoreConflict      string           `json:"core_conflict"`
	Cliffhanger       string           `json:"cliffhanger"`
	TimeMarker        string           `json:"time_marker,omitempty"`
	Summary           string           `json:"summary"`
	LinkedEpisodeID   string           `json:"linked_episode_id,omitempty"`
}

// ArcValidationIssue reports a deterministic Go logic/timeline check finding on a StoryArc.
type ArcValidationIssue struct {
	Severity string `json:"severity"` // high | medium | low
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// StoryArc represents a macro plot arc (mega-event) that can span dozens or 100+ chapters.
type StoryArc struct {
	ID               string               `json:"id"`
	ProjectID        string               `json:"project_id"`
	Order            int                  `json:"order"`
	Title            string               `json:"title"`
	SubTitle         string               `json:"sub_title,omitempty"`
	StartChapterIdx  int                  `json:"start_chapter_idx"`
	EndChapterIdx    int                  `json:"end_chapter_idx"`
	ChapterIDs       []string             `json:"chapter_ids"`
	EventThreads     []string             `json:"event_threads"`
	CoreCharacters   []string             `json:"core_characters"`
	Summary          string               `json:"summary"`
	CausalChain      []string             `json:"causal_chain"`
	Beats            []ArcBeat            `json:"beats"`
	ValidationIssues []ArcValidationIssue `json:"validation_issues,omitempty"`
	Status           string               `json:"status"` // draft | locked
	UpdatedAt        time.Time            `json:"updated_at"`
}

// CharacterLedgerState tracks a character's live state as the adaptation progresses across arcs.
type CharacterLedgerState struct {
	Name          string `json:"name"`
	Location      string `json:"location,omitempty"`
	Status        string `json:"status,omitempty"`
	Costume       string `json:"costume,omitempty"`
	Relationships string `json:"relationships,omitempty"`
	Inventory     string `json:"inventory,omitempty"`
}

// ForeshadowItem tracks a planted plot hook across dozens of chapters until resolved.
type ForeshadowItem struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	PlantedAt   string `json:"planted_at,omitempty"`
	Resolved    bool   `json:"resolved"`
	ResolvedAt  string `json:"resolved_at,omitempty"`
}

// StateLedger is the O(1) rolling continuity memory passed into Step 3 episode generation.
type StateLedger struct {
	ProjectID         string                 `json:"project_id"`
	LastEpisodeNumber int                    `json:"last_episode_number"`
	LastChapterIdx    int                    `json:"last_chapter_idx"`
	LastEpisodeEnding string                 `json:"last_episode_ending,omitempty"`
	CharacterStates   []CharacterLedgerState `json:"character_states"`
	OpenForeshadowing []ForeshadowItem       `json:"open_foreshadowing"`
	UpdatedAt         time.Time              `json:"updated_at"`
}

// ScriptLintIssue is a zero-cost deterministic lint warning produced by ScriptLinter.
type ScriptLintIssue struct {
	Severity string `json:"severity"` // high | medium | low
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// TimelineEvent records a chronological story beat for continuity checking.
type TimelineEvent struct {
	ID          string `json:"id"`
	Order       int    `json:"order"`
	TimeMarker  string `json:"time_marker"`
	Location    string `json:"location,omitempty"`
	Description string `json:"description"`
	ChapterRef  string `json:"chapter_ref,omitempty"`
}

// CharacterLook represents a specific costume/era/injury look variant of a CharacterCard
// (e.g. modern business suit vs. Ming dynasty robe vs. battle-damaged armor).
type CharacterLook struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Costume         string `json:"costume,omitempty"`
	VisualPrompt    string `json:"visual_prompt,omitempty"`
	PortraitAssetID string `json:"portrait_asset_id,omitempty"`
	PortraitURL     string `json:"portrait_url,omitempty"`
	Locked          bool   `json:"locked"`
}

// CharacterCard defines a persistent character profile with visual consistency prompt and look variants.
type CharacterCard struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Aliases         []string        `json:"aliases,omitempty"`
	Role            string          `json:"role,omitempty"` // protagonist | antagonist | supporting
	Age             string          `json:"age,omitempty"`
	Gender          string          `json:"gender,omitempty"`
	Personality     string          `json:"personality,omitempty"`
	Background      string          `json:"background,omitempty"`
	Appearance      string          `json:"appearance,omitempty"`
	Costume         string          `json:"costume,omitempty"`
	VisualPrompt    string          `json:"visual_prompt,omitempty"`
	VoiceProfile    string          `json:"voice_profile,omitempty"`
	PortraitAssetID string          `json:"portrait_asset_id,omitempty"`
	PortraitURL     string          `json:"portrait_url,omitempty"`
	Looks           []CharacterLook `json:"looks,omitempty"`
	Locked          bool            `json:"locked"`
}

// AssetDiffResult lists characters and locations appearing in episodes that are missing from StoryBible.
type AssetDiffResult struct {
	MissingCharacters []string `json:"missing_characters"`
	MissingLocations  []string `json:"missing_locations"`
	TotalEpisodes     int      `json:"total_episodes"`
}

// LocationCard defines a recurring scene/environment with consistent visual art direction.
type LocationCard struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Category         string `json:"category,omitempty"` // interior | exterior | mixed
	Atmosphere       string `json:"atmosphere,omitempty"`
	Lighting         string `json:"lighting,omitempty"`
	Description      string `json:"description,omitempty"`
	VisualPrompt     string `json:"visual_prompt,omitempty"`
	ReferenceAssetID string `json:"reference_asset_id,omitempty"`
	ReferenceURL     string `json:"reference_url,omitempty"`
	Locked           bool   `json:"locked"`
}

// PropCard defines an important narrative item to keep consistent across shots.
type PropCard struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Owner        string `json:"owner,omitempty"`
	Description  string `json:"description,omitempty"`
	VisualPrompt string `json:"visual_prompt,omitempty"`
	Locked       bool   `json:"locked"`
}

// StoryBible aggregates worldview, characters, locations, props, and timeline to prevent OOC/continuity errors.
type StoryBible struct {
	ProjectID    string          `json:"project_id"`
	Worldview    string          `json:"worldview"`
	ToneAndStyle string          `json:"tone_and_style"`
	Characters   []CharacterCard `json:"characters"`
	Locations    []LocationCard  `json:"locations"`
	Props        []PropCard      `json:"props"`
	Timeline     []TimelineEvent `json:"timeline"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// DialogueLine represents a spoken line in a screenplay scene.
type DialogueLine struct {
	Character string `json:"character"`
	Emotion   string `json:"emotion,omitempty"`
	Line      string `json:"line"`
}

// ScriptScene is a structured scene unit inside an episode screenplay.
type ScriptScene struct {
	SceneNo    int            `json:"scene_no"`
	Heading    string         `json:"heading"` // e.g. 第1场 内景 破旧茶馆 夜
	Location   string         `json:"location,omitempty"`
	Characters []string       `json:"characters,omitempty"`
	Action     string         `json:"action"`
	Dialogues  []DialogueLine `json:"dialogues,omitempty"`
	SoundNotes string         `json:"sound_notes,omitempty"`
}

// ConsistencyIssue records a continuity or OOC finding from AI script review.
type ConsistencyIssue struct {
	Severity    string `json:"severity"` // high | medium | low
	Category    string `json:"category"` // ooc | timeline | location | prop | continuity
	Description string `json:"description"`
	Suggestion  string `json:"suggestion"`
}

// Episode represents an adapted TV/short-drama episode script.
type Episode struct {
	ID                   string             `json:"id"`
	ProjectID            string             `json:"project_id"`
	ArcID                string             `json:"arc_id,omitempty"`
	BeatID               string             `json:"beat_id,omitempty"`
	Number               int                `json:"number"`
	Title                string             `json:"title"`
	SourceChapterIDs     []string           `json:"source_chapter_ids,omitempty"`
	Logline              string             `json:"logline,omitempty"`
	TargetDuration       int                `json:"target_duration_sec,omitempty"`
	EstimatedDurationSec int                `json:"estimated_duration_sec,omitempty"`
	ScriptMarkdown       string             `json:"script_markdown"`
	Scenes               []ScriptScene      `json:"scenes,omitempty"`
	LintIssues           []ScriptLintIssue  `json:"lint_issues,omitempty"`
	ReviewNotes          []ConsistencyIssue `json:"review_notes,omitempty"`
	ReviewSummary        string             `json:"review_summary,omitempty"`
	Status               string             `json:"status"` // draft | reviewed | approved
	CreatedAt            time.Time          `json:"created_at"`
	UpdatedAt            time.Time          `json:"updated_at"`
}

// MediaKind identifies the type of generated multimedia asset.
type MediaKind string

const (
	MediaKindImage MediaKind = "image"
	MediaKindVideo MediaKind = "video"
	MediaKindTTS   MediaKind = "tts"
)

// MediaAsset records a generated image, video clip, or TTS audio artifact saved on disk.
type MediaAsset struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Kind      MediaKind `json:"kind"`
	Adapter   string    `json:"adapter"`
	Model     string    `json:"model,omitempty"`
	Prompt    string    `json:"prompt,omitempty"`
	MimeType  string    `json:"mime_type"`
	FileName  string    `json:"file_name"`
	URL       string    `json:"url"`
	Size      int64     `json:"size,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Shot is an individual storyboard shot belonging to an Episode.
type Shot struct {
	ID               string       `json:"id"`
	ProjectID        string       `json:"project_id"`
	EpisodeID        string       `json:"episode_id"`
	Order            int          `json:"order"`
	ShotCode         string       `json:"shot_code"`       // e.g. E01-S01
	SceneHeading     string       `json:"scene_heading"`
	ShotSize         string       `json:"shot_size"`       // 特写 | 近景 | 中景 | 全景 | 大远景
	CameraAngle      string       `json:"camera_angle"`    // 平视 | 仰拍 | 俯拍 | 过肩 | 主观POV
	CameraMovement   string       `json:"camera_movement"` // 固定 | 推镜 | 拉镜 | 摇镜 | 跟拍 | 环绕
	DurationSec      float64      `json:"duration_sec"`
	VisualDesc         string       `json:"visual_desc"`
	CharacterIDs       []string     `json:"character_ids,omitempty"`
	CharacterLookIDs   []string     `json:"character_look_ids,omitempty"`
	LocationID         string       `json:"location_id,omitempty"`
	Dialogue           string       `json:"dialogue,omitempty"`
	Voiceover          string       `json:"voiceover,omitempty"`
	AudioSFX           string       `json:"audio_sfx,omitempty"`
	ImagePrompt        string       `json:"image_prompt"`
	EndFramePrompt     string       `json:"end_frame_prompt,omitempty"`
	NegativePrompt     string       `json:"negative_prompt,omitempty"`
	VideoPrompt        string       `json:"video_prompt"`
	SelectedAssetID    string       `json:"selected_asset_id,omitempty"`
	SelectedImageURL   string       `json:"selected_image_url,omitempty"`
	EndFrameAssetID    string       `json:"end_frame_asset_id,omitempty"`
	EndFrameURL        string       `json:"end_frame_url,omitempty"`
	VideoAssetID       string       `json:"video_asset_id,omitempty"`
	VideoURL           string       `json:"video_url,omitempty"`
	AudioAssetID       string       `json:"audio_asset_id,omitempty"`
	AudioURL           string       `json:"audio_url,omitempty"`
	EstimatedSpeechSec float64      `json:"estimated_speech_sec,omitempty"`
	TimingWarnings     []string     `json:"timing_warnings,omitempty"`
	AssetHistory       []MediaAsset `json:"asset_history,omitempty"`
	Status           string       `json:"status"` // draft | rendering | ready | failed
	UpdatedAt        time.Time    `json:"updated_at"`
}

// JobStatus tracks asynchronous media generation jobs.
type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
	JobCanceled  JobStatus = "canceled"
)

// MediaJob represents an asynchronous image, video, or TTS generation task.
type MediaJob struct {
	ID             string         `json:"id"`
	ProjectID      string         `json:"project_id"`
	TargetType     string         `json:"target_type"` // character | location | shot
	TargetID       string         `json:"target_id"`
	TargetLabel    string         `json:"target_label,omitempty"`
	Kind           MediaKind      `json:"kind"`
	Adapter        string         `json:"adapter"`
	Model          string         `json:"model,omitempty"`
	Prompt         string         `json:"prompt"`
	NegativePrompt string         `json:"negative_prompt,omitempty"`
	Params         map[string]any `json:"params,omitempty"`
	Status         JobStatus      `json:"status"`
	Progress       int            `json:"progress"`
	Message        string         `json:"message,omitempty"`
	ResultAssetID  string         `json:"result_asset_id,omitempty"`
	ResultURL      string         `json:"result_url,omitempty"`
	Error          string         `json:"error,omitempty"`
	Attempts       int            `json:"attempts"`
	CreatedAt      time.Time      `json:"created_at"`
	StartedAt      *time.Time     `json:"started_at,omitempty"`
	FinishedAt     *time.Time     `json:"finished_at,omitempty"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// StudioEvent is broadcast over SSE to keep the React studio UI synchronized in real time.
type StudioEvent struct {
	Type      string         `json:"type"` // job.updated | bible.updated | episode.updated | storyboard.updated | pipeline.progress
	ProjectID string         `json:"project_id,omitempty"`
	Message   string         `json:"message,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	Timestamp time.Time      `json:"timestamp"`
}
