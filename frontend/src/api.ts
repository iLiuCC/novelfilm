import type {
  AppSettings,
  AssetDiffResult,
  Chapter,
  Episode,
  MediaJob,
  MediaKind,
  Project,
  Shot,
  StageBlock,
  StateLedger,
  StoryArc,
  StoryBible,
  StudioEvent,
} from './types'

async function req<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers || {}),
    },
  })
  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = { error: text }
    }
  }
  if (!res.ok) {
    const errMsg =
      data && typeof data === 'object' && 'error' in data
        ? String((data as { error: unknown }).error)
        : `HTTP ${res.status}`
    throw new Error(errMsg)
  }
  return data as T
}

export const api = {
  // Settings
  getSettings: () => req<AppSettings>('/api/settings'),
  updateSettings: (payload: AppSettings) =>
    req<AppSettings>('/api/settings', { method: 'PUT', body: JSON.stringify(payload) }),
  testSettings: () => req<{ ok: boolean; message: string }>('/api/settings/test', { method: 'POST' }),
  fetchModels: () =>
    req<{ models: string[]; settings: AppSettings }>('/api/settings/models', { method: 'POST' }),

  // Projects
  listProjects: async () => (await req<{ projects: Project[] }>('/api/projects')).projects || [],
  createProject: (payload: Partial<Project>) =>
    req<Project>('/api/projects', { method: 'POST', body: JSON.stringify(payload) }),
  createSampleProject: () =>
    req<{ project: Project; chapters: Chapter[] }>('/api/projects/sample', { method: 'POST' }),
  updateProject: (id: string, payload: Partial<Project>) =>
    req<Project>(`/api/projects/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteProject: (id: string) =>
    req<{ deleted: boolean }>(`/api/projects/${id}`, { method: 'DELETE' }),

  // Chapters & L1/L2 Pyramid
  listChapters: async (pid: string, metaOnly = true) =>
    (
      await req<{ chapters: Chapter[] }>(
        `/api/projects/${pid}/chapters${metaOnly ? '?meta_only=1' : ''}`,
      )
    ).chapters || [],
  getChapter: (pid: string, cid: string) => req<Chapter>(`/api/projects/${pid}/chapters/${cid}`),
  importChapters: async (pid: string, rawText: string, autoSplit = true, maxChars = 3500) =>
    (
      await req<{ chapters: Chapter[] }>(`/api/projects/${pid}/chapters/import`, {
        method: 'POST',
        body: JSON.stringify({
          raw_text: rawText,
          auto_split: autoSplit,
          max_chars_per_chapter: maxChars,
        }),
      })
    ).chapters || [],
  batchIndexChapters: (
    pid: string,
    payload: { start_index: number; end_index: number; only_unindexed: boolean; concurrency?: number },
  ) =>
    req<{ total_targeted: number; indexed_now: number; skipped: number; failed: number }>(
      `/api/projects/${pid}/chapters/batch-index`,
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  updateChapter: (pid: string, ch: Chapter) =>
    req<Chapter>(`/api/projects/${pid}/chapters/${ch.id}`, {
      method: 'PUT',
      body: JSON.stringify(ch),
    }),
  deleteChapter: (pid: string, cid: string) =>
    req<{ deleted: boolean }>(`/api/projects/${pid}/chapters/${cid}`, { method: 'DELETE' }),
  summarizeChapter: (pid: string, cid: string) =>
    req<Chapter>(`/api/projects/${pid}/chapters/${cid}/summarize`, { method: 'POST' }),
  listStages: async (pid: string) =>
    (await req<{ stages: StageBlock[] }>(`/api/projects/${pid}/stages`)).stages || [],
  buildStages: async (pid: string, blockSize = 15) =>
    (
      await req<{ stages: StageBlock[] }>(`/api/projects/${pid}/stages/build`, {
        method: 'POST',
        body: JSON.stringify({ block_size: blockSize }),
      })
    ).stages || [],

  // Step 2: Cross-Chapter Mega-Arcs
  listArcs: async (pid: string) =>
    (await req<{ arcs: StoryArc[] }>(`/api/projects/${pid}/arcs`)).arcs || [],
  planArcs: async (
    pid: string,
    payload: {
      start_index: number
      end_index: number
      target_duration_sec?: number
      extra_instruction?: string
    },
  ) =>
    (
      await req<{ arcs: StoryArc[] }>(`/api/projects/${pid}/arcs/plan`, {
        method: 'POST',
        body: JSON.stringify(payload),
      })
    ).arcs || [],
  updateArc: (pid: string, arc: StoryArc) =>
    req<StoryArc>(`/api/projects/${pid}/arcs/${arc.id}`, {
      method: 'PUT',
      body: JSON.stringify(arc),
    }),
  deleteArc: (pid: string, arcId: string) =>
    req<{ deleted: boolean }>(`/api/projects/${pid}/arcs/${arcId}`, { method: 'DELETE' }),
  generateEpisodeFromBeat: (
    pid: string,
    arcId: string,
    beatId: string,
    extraInstruction = '',
  ) =>
    req<Episode>(`/api/projects/${pid}/arcs/${arcId}/beats/${beatId}/generate-episode`, {
      method: 'POST',
      body: JSON.stringify({ extra_instruction: extraInstruction }),
    }),

  // Step 3: Rolling State Ledger & Script Linter
  getLedger: (pid: string) => req<StateLedger>(`/api/projects/${pid}/ledger`),
  updateLedger: (pid: string, ledger: StateLedger) =>
    req<StateLedger>(`/api/projects/${pid}/ledger`, {
      method: 'PUT',
      body: JSON.stringify(ledger),
    }),
  updateLedgerFromEpisode: (pid: string, epId: string) =>
    req<StateLedger>(`/api/projects/${pid}/episodes/${epId}/update-ledger`, { method: 'POST' }),
  lintEpisode: (pid: string, epId: string) =>
    req<Episode>(`/api/projects/${pid}/episodes/${epId}/lint`, { method: 'POST' }),

  // Story Bible
  getBible: (pid: string) => req<StoryBible>(`/api/projects/${pid}/bible`),
  updateBible: (pid: string, bible: StoryBible) =>
    req<StoryBible>(`/api/projects/${pid}/bible`, { method: 'PUT', body: JSON.stringify(bible) }),
  extractBible: (pid: string, chapterIds?: string[]) =>
    req<StoryBible>(`/api/projects/${pid}/bible/extract`, {
      method: 'POST',
      body: JSON.stringify({ chapter_ids: chapterIds || [] }),
    }),
  getBibleDiff: (pid: string) => req<AssetDiffResult>(`/api/projects/${pid}/bible/diff`),
  uploadBibleAsset: async (
    pid: string,
    targetType: 'character' | 'location',
    targetId: string,
    file: File,
    lookId?: string,
  ): Promise<{ url: string; bible: StoryBible }> => {
    const fd = new FormData()
    fd.append('target_type', targetType)
    fd.append('target_id', targetId)
    if (lookId) fd.append('look_id', lookId)
    fd.append('file', file)
    const res = await fetch(`/api/projects/${pid}/bible/upload`, { method: 'POST', body: fd })
    if (!res.ok) throw new Error(await res.text())
    return res.json()
  },

  // Episodes
  listEpisodes: async (pid: string) =>
    (await req<{ episodes: Episode[] }>(`/api/projects/${pid}/episodes`)).episodes || [],
  generateEpisode: (
    pid: string,
    payload: {
      chapter_ids: string[]
      episode_number: number
      title?: string
      target_duration_sec?: number
      extra_instruction?: string
    },
  ) =>
    req<Episode>(`/api/projects/${pid}/episodes/generate`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateEpisode: (pid: string, ep: Episode) =>
    req<Episode>(`/api/projects/${pid}/episodes/${ep.id}`, {
      method: 'PUT',
      body: JSON.stringify(ep),
    }),
  deleteEpisode: (pid: string, epId: string) =>
    req<{ deleted: boolean }>(`/api/projects/${pid}/episodes/${epId}`, { method: 'DELETE' }),
  polishEpisode: (pid: string, epId: string, instruction: string) =>
    req<Episode>(`/api/projects/${pid}/episodes/${epId}/polish`, {
      method: 'POST',
      body: JSON.stringify({ instruction }),
    }),
  reviewEpisode: (pid: string, epId: string) =>
    req<Episode>(`/api/projects/${pid}/episodes/${epId}/review`, { method: 'POST' }),

  // Storyboard Shots
  listShots: async (pid: string, epId: string) =>
    (await req<{ shots: Shot[] }>(`/api/projects/${pid}/episodes/${epId}/shots`)).shots || [],
  generateStoryboard: async (
    pid: string,
    epId: string,
    shotCountHint = 8,
    extraInstruction = '',
    byScene = false,
    shotsPerScene = 5,
  ) =>
    (
      await req<{ shots: Shot[] }>(`/api/projects/${pid}/episodes/${epId}/shots/generate`, {
        method: 'POST',
        body: JSON.stringify({
          shot_count_hint: shotCountHint,
          by_scene: byScene,
          shots_per_scene: shotsPerScene,
          extra_instruction: extraInstruction,
        }),
      })
    ).shots || [],
  splitShot: async (pid: string, shotId: string, parts = 2, instruction = '') =>
    (
      await req<{ shots: Shot[] }>(`/api/projects/${pid}/shots/${shotId}/split`, {
        method: 'POST',
        body: JSON.stringify({ parts, instruction }),
      })
    ).shots || [],
  uploadShotAsset: async (
    pid: string,
    shotId: string,
    file: File,
    slot: 'image' | 'end_frame' | 'video' | 'audio' = 'image',
  ): Promise<Shot> => {
    const fd = new FormData()
    fd.append('slot', slot)
    fd.append('file', file)
    const res = await fetch(`/api/projects/${pid}/shots/${shotId}/upload`, {
      method: 'POST',
      body: fd,
    })
    if (!res.ok) throw new Error(await res.text())
    return res.json()
  },
  createShot: (pid: string, epId: string, shot: Partial<Shot>) =>
    req<Shot>(`/api/projects/${pid}/episodes/${epId}/shots`, {
      method: 'POST',
      body: JSON.stringify(shot),
    }),
  updateShot: (pid: string, shot: Shot) =>
    req<Shot>(`/api/projects/${pid}/shots/${shot.id}`, {
      method: 'PUT',
      body: JSON.stringify(shot),
    }),
  deleteShot: (pid: string, shotId: string) =>
    req<{ deleted: boolean }>(`/api/projects/${pid}/shots/${shotId}`, { method: 'DELETE' }),
  rerollShot: (pid: string, shotId: string, instruction: string) =>
    req<Shot>(`/api/projects/${pid}/shots/${shotId}/reroll`, {
      method: 'POST',
      body: JSON.stringify({ instruction }),
    }),

  // Media Jobs
  listJobs: async (pid: string) =>
    (await req<{ jobs: MediaJob[] }>(`/api/projects/${pid}/jobs`)).jobs || [],
  submitJob: (
    pid: string,
    payload: {
      target_type: 'character' | 'location' | 'shot'
      target_id: string
      kind: MediaKind
      adapter?: string
      prompt?: string
      negative_prompt?: string
      params?: Record<string, unknown>
    },
  ) =>
    req<MediaJob>(`/api/projects/${pid}/jobs`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  submitBatchJobs: (pid: string, epId: string, kind: MediaKind, adapter?: string) =>
    req<{ jobs: MediaJob[]; count: number }>(
      `/api/projects/${pid}/episodes/${epId}/jobs/batch`,
      {
        method: 'POST',
        body: JSON.stringify({ kind, adapter: adapter || '' }),
      },
    ),
  retryJob: (pid: string, jobId: string) =>
    req<MediaJob>(`/api/projects/${pid}/jobs/${jobId}/retry`, { method: 'POST' }),
  cancelJob: (pid: string, jobId: string) =>
    req<MediaJob>(`/api/projects/${pid}/jobs/${jobId}/cancel`, { method: 'POST' }),

  // Export URL
  exportURL: (
    pid: string,
    format: 'script_md' | 'storyboard_json' | 'storyboard_csv' | 'prompts_txt' | 'timeline_json',
    episodeId?: string,
  ) => {
    const q = new URLSearchParams({ format })
    if (episodeId) q.set('episode_id', episodeId)
    return `/api/projects/${pid}/export?${q.toString()}`
  },
}

export function subscribeStudioEvents(
  projectId: string | undefined,
  onEvent: (ev: StudioEvent) => void,
): () => void {
  const url = projectId ? `/api/events?project_id=${encodeURIComponent(projectId)}` : '/api/events'
  const es = new EventSource(url)
  const types = [
    'job.updated',
    'bible.updated',
    'episode.updated',
    'storyboard.updated',
    'pipeline.progress',
  ]
  const handler = (e: MessageEvent) => {
    try {
      const parsed = JSON.parse(e.data) as StudioEvent
      onEvent(parsed)
    } catch {
      // ignore malformed event
    }
  }
  types.forEach((t) => es.addEventListener(t, handler))
  return () => {
    types.forEach((t) => es.removeEventListener(t, handler))
    es.close()
  }
}
