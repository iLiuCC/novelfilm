export interface ModelRouting {
  bible_model: string
  script_model: string
  storyboard_model: string
  review_model: string
  fast_model: string
  image_model: string
}

export interface MediaAdapterConfig {
  image_adapter: string
  image_endpoint?: string
  image_api_key?: string
  video_adapter: string
  video_endpoint?: string
  video_api_key?: string
  tts_adapter: string
  tts_endpoint?: string
  tts_api_key?: string
  tts_voice?: string
}

export interface AppSettings {
  provider_name: string
  base_url: string
  api_key?: string
  has_api_key: boolean
  api_key_masked?: string
  models?: string[]
  routing: ModelRouting
  media: MediaAdapterConfig
  updated_at?: string
}

export interface Project {
  id: string
  title: string
  author?: string
  genre?: string
  visual_style?: string
  aspect_ratio?: string
  synopsis?: string
  chapter_count: number
  indexed_chapter_count?: number
  arc_count?: number
  character_count: number
  location_count: number
  episode_count: number
  shot_count: number
  created_at: string
  updated_at: string
}

export interface Chapter {
  id: string
  project_id: string
  index: number
  title: string
  content: string
  word_count: number
  summary?: string
  key_events?: string[]
  characters_mentioned?: string[]
  time_span?: string
  locations?: string[]
  character_states?: string[]
  event_threads?: string[]
  foreshadowing?: string[]
  payoffs?: string[]
  indexed?: boolean
  created_at?: string
  updated_at?: string
}

export interface StageBlock {
  id: string
  order: number
  start_chapter_idx: number
  end_chapter_idx: number
  chapter_ids: string[]
  title: string
  summary: string
  major_events: string[]
  event_threads: string[]
  key_characters: string[]
  updated_at?: string
}

export interface ArcChapterRole {
  chapter_id: string
  chapter_index: number
  chapter_title: string
  role: 'core' | 'compress' | 'skip' | string
}

export interface ArcBeat {
  id: string
  episode_number: number
  title: string
  target_duration_sec: number
  chapter_roles: ArcChapterRole[]
  hook: string
  core_conflict: string
  cliffhanger: string
  time_marker?: string
  summary: string
  linked_episode_id?: string
}

export interface ArcValidationIssue {
  severity: 'high' | 'medium' | 'low' | string
  code: string
  message: string
}

export interface StoryArc {
  id: string
  project_id: string
  order: number
  title: string
  sub_title?: string
  start_chapter_idx: number
  end_chapter_idx: number
  chapter_ids: string[]
  event_threads: string[]
  core_characters: string[]
  summary: string
  causal_chain: string[]
  beats: ArcBeat[]
  validation_issues?: ArcValidationIssue[]
  status: 'draft' | 'locked' | string
  updated_at?: string
}

export interface CharacterLedgerState {
  name: string
  location?: string
  status?: string
  costume?: string
  relationships?: string
  inventory?: string
}

export interface ForeshadowItem {
  id: string
  description: string
  planted_at?: string
  resolved: boolean
  resolved_at?: string
}

export interface StateLedger {
  project_id: string
  last_episode_number: number
  last_chapter_idx: number
  last_episode_ending?: string
  character_states: CharacterLedgerState[]
  open_foreshadowing: ForeshadowItem[]
  updated_at?: string
}

export interface ScriptLintIssue {
  severity: 'high' | 'medium' | 'low' | string
  code: string
  message: string
}

export interface TimelineEvent {
  id: string
  order: number
  time_marker: string
  location?: string
  description: string
  chapter_ref?: string
}

export interface CharacterLook {
  id: string
  name: string
  costume?: string
  visual_prompt?: string
  portrait_asset_id?: string
  portrait_url?: string
  locked: boolean
}

export interface CharacterCard {
  id: string
  name: string
  aliases?: string[]
  role?: string
  age?: string
  gender?: string
  personality?: string
  background?: string
  appearance?: string
  costume?: string
  visual_prompt?: string
  voice_profile?: string
  portrait_asset_id?: string
  portrait_url?: string
  looks?: CharacterLook[]
  locked: boolean
}

export interface AssetDiffResult {
  missing_characters: string[]
  missing_locations: string[]
  total_episodes: number
}

export interface LocationCard {
  id: string
  name: string
  category?: string
  atmosphere?: string
  lighting?: string
  description?: string
  visual_prompt?: string
  reference_asset_id?: string
  reference_url?: string
  locked: boolean
}

export interface PropCard {
  id: string
  name: string
  owner?: string
  description?: string
  visual_prompt?: string
  locked: boolean
}

export interface StoryBible {
  project_id: string
  worldview: string
  tone_and_style: string
  characters: CharacterCard[]
  locations: LocationCard[]
  props: PropCard[]
  timeline: TimelineEvent[]
  updated_at?: string
}

export interface DialogueLine {
  character: string
  emotion?: string
  line: string
}

export interface ScriptScene {
  scene_no: number
  heading: string
  location?: string
  characters?: string[]
  action: string
  dialogues?: DialogueLine[]
  sound_notes?: string
}

export interface ConsistencyIssue {
  severity: 'high' | 'medium' | 'low' | string
  category: string
  description: string
  suggestion: string
}

export interface Episode {
  id: string
  project_id: string
  arc_id?: string
  beat_id?: string
  number: number
  title: string
  source_chapter_ids?: string[]
  logline?: string
  target_duration_sec?: number
  estimated_duration_sec?: number
  script_markdown: string
  scenes?: ScriptScene[]
  lint_issues?: ScriptLintIssue[]
  review_notes?: ConsistencyIssue[]
  review_summary?: string
  status: 'draft' | 'reviewed' | 'approved' | string
  created_at?: string
  updated_at?: string
}

export type MediaKind = 'image' | 'video' | 'tts'

export interface MediaAsset {
  id: string
  project_id: string
  kind: MediaKind
  adapter: string
  model?: string
  prompt?: string
  mime_type: string
  file_name: string
  url: string
  size?: number
  created_at: string
}

export interface Shot {
  id: string
  project_id: string
  episode_id: string
  order: number
  shot_code: string
  scene_heading: string
  shot_size: string
  camera_angle: string
  camera_movement: string
  duration_sec: number
  visual_desc: string
  character_ids?: string[]
  character_look_ids?: string[]
  location_id?: string
  dialogue?: string
  voiceover?: string
  audio_sfx?: string
  image_prompt: string
  end_frame_prompt?: string
  negative_prompt?: string
  video_prompt: string
  selected_asset_id?: string
  selected_image_url?: string
  end_frame_asset_id?: string
  end_frame_url?: string
  video_asset_id?: string
  video_url?: string
  audio_asset_id?: string
  audio_url?: string
  estimated_speech_sec?: number
  timing_warnings?: string[]
  asset_history?: MediaAsset[]
  status: 'draft' | 'rendering' | 'ready' | 'failed' | string
  updated_at?: string
}

export interface MediaJob {
  id: string
  project_id: string
  target_type: 'character' | 'location' | 'shot' | string
  target_id: string
  target_label?: string
  kind: MediaKind
  adapter: string
  model?: string
  prompt: string
  negative_prompt?: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled' | string
  progress: number
  message?: string
  result_asset_id?: string
  result_url?: string
  error?: string
  attempts: number
  created_at: string
  started_at?: string
  finished_at?: string
  updated_at: string
}

export interface StudioEvent {
  type: string
  project_id?: string
  message?: string
  data?: Record<string, unknown>
  timestamp: string
}
