import React, { useCallback, useEffect, useState } from 'react'
import {
  BookOpen,
  Clapperboard,
  Cpu,
  Download,
  FileText,
  Film,
  Layers,
  Plus,
  Sparkles,
  Trash2,
  Users,
  X,
} from 'lucide-react'
import { api, subscribeStudioEvents } from './api'
import type {
  AppSettings,
  Chapter,
  Episode,
  MediaJob,
  Project,
  Shot,
  StageBlock,
  StateLedger,
  StoryArc,
  StoryBible,
} from './types'
import { SettingsModal } from './components/SettingsModal'
import { NovelTab } from './components/NovelTab'
import { ArcsTab } from './components/ArcsTab'
import { BibleTab } from './components/BibleTab'
import { EpisodesTab } from './components/EpisodesTab'
import { StoryboardTab } from './components/StoryboardTab'
import { JobsExportTab } from './components/JobsExportTab'

/** 5 步法顶部导航：小说理解 → 大章节大纲 → 小章节剧本 → 设定定妆 → 分镜渲染导出 */
type TabKey = 'novel' | 'arcs' | 'episodes' | 'bible' | 'storyboard'

/** 第 5 步内部的两个子视图 */
type Step5SubTab = 'storyboard' | 'jobs'

const emptyBible: StoryBible = {
  project_id: '',
  worldview: '',
  tone_and_style: '',
  characters: [],
  locations: [],
  props: [],
  timeline: [],
}

const emptyLedger: StateLedger = {
  project_id: '',
  last_episode_number: 0,
  last_chapter_idx: 0,
  last_episode_ending: '',
  character_states: [],
  open_foreshadowing: [],
}

export default function App() {
  const [settings, setSettings] = useState<AppSettings | null>(null)
  const [projects, setProjects] = useState<Project[]>([])
  const [activeProjectId, setActiveProjectId] = useState<string>('')
  const [tab, setTab] = useState<TabKey>('novel')
  const [step5SubTab, setStep5SubTab] = useState<Step5SubTab>('storyboard')

  const [chapters, setChapters] = useState<Chapter[]>([])
  const [stages, setStages] = useState<StageBlock[]>([])
  const [arcs, setArcs] = useState<StoryArc[]>([])
  const [bible, setBible] = useState<StoryBible>(emptyBible)
  const [episodes, setEpisodes] = useState<Episode[]>([])
  const [ledger, setLedger] = useState<StateLedger>(emptyLedger)
  const [selectedEpId, setSelectedEpId] = useState<string>('')
  const [shots, setShots] = useState<Shot[]>([])
  const [jobs, setJobs] = useState<MediaJob[]>([])

  const [settingsOpen, setSettingsOpen] = useState(false)
  const [newProjOpen, setNewProjOpen] = useState(false)
  const [newTitle, setNewTitle] = useState('')
  const [newGenre, setNewGenre] = useState('悬疑 / 电影感剧情')
  const [newStyle, setNewStyle] = useState('东方电影写实风格，35mm胶片质感，高对比光影')
  const [newRatio, setNewRatio] = useState('16:9')
  const [creatingSample, setCreatingSample] = useState(false)

  const [banner, setBanner] = useState<{ text: string; isErr?: boolean } | null>(null)

  const notify = useCallback((text: string, isErr = false) => {
    setBanner({ text, isErr })
  }, [])

  const loadProjects = useCallback(async () => {
    const list = await api.listProjects()
    setProjects(list)
    setActiveProjectId((prev) => {
      if (prev && list.some((p) => p.id === prev)) return prev
      return list[0]?.id || ''
    })
  }, [])

  /** 并行拉取整个项目工作区（章节 meta / 阶段块 / 大章节 / 设定库 / 分集 / 状态账本 / 渲染任务） */
  const loadProjectWorkspace = useCallback(async (pid: string) => {
    if (!pid) return
    const [chs, stg, arcList, b, eps, ldg, jbs] = await Promise.all([
      api.listChapters(pid, true),
      api.listStages(pid),
      api.listArcs(pid),
      api.getBible(pid),
      api.listEpisodes(pid),
      api.getLedger(pid),
      api.listJobs(pid),
    ])
    setChapters(chs)
    setStages(stg)
    setArcs(arcList)
    setBible(b)
    setEpisodes(eps)
    setLedger(ldg)
    setJobs(jbs)
    setSelectedEpId((prev) => {
      if (prev && eps.some((e) => e.id === prev)) return prev
      return eps[0]?.id || ''
    })
  }, [])

  const loadShots = useCallback(async (pid: string, epId: string) => {
    if (!pid || !epId) {
      setShots([])
      return
    }
    const list = await api.listShots(pid, epId)
    setShots(list)
  }, [])

  const reloadLedger = useCallback(async () => {
    if (!activeProjectId) return
    const ldg = await api.getLedger(activeProjectId)
    setLedger(ldg)
  }, [activeProjectId])

  useEffect(() => {
    api.getSettings().then(setSettings).catch(() => {})
    loadProjects().catch((e) => notify(String(e), true))
  }, [loadProjects, notify])

  useEffect(() => {
    if (activeProjectId) {
      loadProjectWorkspace(activeProjectId).catch((e) => notify(String(e), true))
    }
  }, [activeProjectId, loadProjectWorkspace, notify])

  useEffect(() => {
    if (activeProjectId && selectedEpId) {
      loadShots(activeProjectId, selectedEpId).catch(() => {})
    } else {
      setShots([])
    }
  }, [activeProjectId, selectedEpId, loadShots])

  // Real-time SSE updates from Go backend
  useEffect(() => {
    if (!activeProjectId) return
    const unsub = subscribeStudioEvents(activeProjectId, (ev) => {
      if (ev.message) {
        setBanner({ text: `[实时] ${ev.message}`, isErr: false })
      }
      if (ev.type === 'job.updated') {
        api.listJobs(activeProjectId).then(setJobs).catch(() => {})
      }
      if (ev.type === 'bible.updated') {
        api.getBible(activeProjectId).then(setBible).catch(() => {})
        loadProjects().catch(() => {})
      }
      if (ev.type === 'episode.updated') {
        api.listEpisodes(activeProjectId).then(setEpisodes).catch(() => {})
        api.getLedger(activeProjectId).then(setLedger).catch(() => {})
        loadProjects().catch(() => {})
      }
      if (ev.type === 'storyboard.updated' && selectedEpId) {
        api.listShots(activeProjectId, selectedEpId).then(setShots).catch(() => {})
        loadProjects().catch(() => {})
      }
      if (ev.type === 'pipeline.progress') {
        // 流水线推进：同步刷新阶段块、大章节、账本与章节索引 meta
        api.listChapters(activeProjectId, true).then(setChapters).catch(() => {})
        api.listStages(activeProjectId).then(setStages).catch(() => {})
        api.listArcs(activeProjectId).then(setArcs).catch(() => {})
        api.getLedger(activeProjectId).then(setLedger).catch(() => {})
        loadProjects().catch(() => {})
      }
    })
    return unsub
  }, [activeProjectId, selectedEpId, loadProjects])

  const activeProject = projects.find((p) => p.id === activeProjectId) || null

  const handleCreateSample = async () => {
    setCreatingSample(true)
    try {
      const res = await api.createSampleProject()
      await loadProjects()
      setActiveProjectId(res.project.id)
      setTab('novel')
      notify(`已创建示例小说项目《${res.project.title}》（含 ${res.chapters.length} 章），可直接点击“一键提取 Story Bible”体验全链路！`)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setCreatingSample(false)
    }
  }

  const handleCreateProject = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newTitle.trim()) return
    try {
      const p = await api.createProject({
        title: newTitle.trim(),
        genre: newGenre,
        visual_style: newStyle,
        aspect_ratio: newRatio,
      })
      setNewTitle('')
      setNewProjOpen(false)
      await loadProjects()
      setActiveProjectId(p.id)
      setTab('novel')
      notify(`项目《${p.title}》已创建`)
    } catch (err) {
      notify((err as Error).message, true)
    }
  }

  const handleDeleteProject = async (pid: string, title: string) => {
    if (!window.confirm(`确认删除项目《${title}》及其全部剧本、分镜和素材？`)) return
    try {
      await api.deleteProject(pid)
      await loadProjects()
      notify(`已删除项目《${title}》`)
    } catch (err) {
      notify((err as Error).message, true)
    }
  }

  const reloadAll = async () => {
    await loadProjects()
    if (activeProjectId) {
      await loadProjectWorkspace(activeProjectId)
      if (selectedEpId) await loadShots(activeProjectId, selectedEpId)
    }
  }

  const runningJobsCount = jobs.filter((j) => j.status === 'queued' || j.status === 'running').length
  const indexedCount = chapters.filter((c) => c.indexed).length
  const bibleCount = bible.characters.length + bible.locations.length

  return (
    <div className="studio-shell">
      {/* Sidebar */}
      <aside className="sidebar">
        <div className="brand-bar">
          <div className="brand-logo">
            <Film size={20} />
          </div>
          <div>
            <div className="brand-title">NovelFilm Studio</div>
            <div className="brand-sub">全链路小说改影视工作台</div>
          </div>
        </div>

        <div className="sidebar-section">
          <div className="sidebar-heading">
            <span>影视改编项目 ({projects.length})</span>
            <button
              className="btn btn-sm"
              style={{ padding: '2px 7px' }}
              onClick={() => setNewProjOpen(true)}
            >
              <Plus size={12} /> 新建
            </button>
          </div>

          {projects.map((p) => (
            <div
              key={p.id}
              onClick={() => setActiveProjectId(p.id)}
              className={`project-item ${p.id === activeProjectId ? 'active' : ''}`}
            >
              <div className="project-item-title">
                <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                  {p.title}
                </span>
                <button
                  className="btn btn-sm"
                  style={{ padding: '2px 5px', border: 'none', background: 'transparent' }}
                  title="删除项目"
                  onClick={(e) => {
                    e.stopPropagation()
                    handleDeleteProject(p.id, p.title)
                  }}
                >
                  <Trash2 size={12} color="#94a3b8" />
                </button>
              </div>
              <div className="project-item-meta">
                <span>{p.chapter_count}章</span>
                <span>{p.character_count}角色</span>
                <span>{p.episode_count}集</span>
                <span>{p.shot_count}镜</span>
              </div>
            </div>
          ))}

          {projects.length === 0 && (
            <div className="muted" style={{ fontSize: 12, padding: '14px 8px', lineHeight: 1.6 }}>
              还没有项目。点击下方按钮一键体验《长安雨夜：青铜镜》全链路示例，或新建自己的小说改编项目。
            </div>
          )}
        </div>

        <div className="sidebar-footer">
          <button
            className="btn btn-primary"
            onClick={handleCreateSample}
            disabled={creatingSample}
          >
            <Sparkles size={14} /> {creatingSample ? '创建示例中...' : '一键体验示例小说'}
          </button>
          <button className="btn" onClick={() => setSettingsOpen(true)}>
            <Cpu size={14} /> 国产大模型与适配器配置
          </button>
          {settings && (
            <div style={{ fontSize: 11, color: 'var(--text-dim)', padding: '2px 4px', lineHeight: 1.5 }}>
              <div>网关：{settings.base_url}</div>
              <div className="mono">
                {settings.routing.bible_model} / {settings.routing.script_model}
              </div>
            </div>
          )}
        </div>
      </aside>

      {/* Main Workspace */}
      <main className="main-area">
        <header className="topbar">
          <div className="topbar-left">
            <div className="topbar-title">
              {activeProject ? activeProject.title : '欢迎进入 NovelFilm 影视改编工作室'}
            </div>
            {activeProject && (
              <>
                <span className="badge badge-amber">{activeProject.aspect_ratio || '16:9'}</span>
                {activeProject.genre && <span className="badge">{activeProject.genre}</span>}
              </>
            )}
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            {settings?.has_api_key ? (
              <span className="badge badge-teal">国产大模型网关已就绪</span>
            ) : (
              <span className="badge badge-danger">未配置 API Key</span>
            )}
            <button className="btn btn-sm" onClick={() => setSettingsOpen(true)}>
              <Cpu size={13} /> 模型路由
            </button>
          </div>
        </header>

        {banner && (
          <div
            className="live-banner"
            style={
              banner.isErr
                ? { background: 'var(--danger-soft)', borderColor: 'rgba(239,68,68,0.4)', color: '#fecaca' }
                : undefined
            }
          >
            <span>{banner.text}</span>
            <button
              style={{ background: 'transparent', border: 'none', color: 'inherit', cursor: 'pointer' }}
              onClick={() => setBanner(null)}
            >
              <X size={14} />
            </button>
          </div>
        )}

        {activeProject ? (
          <>
            <nav className="tab-strip">
              <button
                className={`tab-btn ${tab === 'novel' ? 'active' : ''}`}
                onClick={() => setTab('novel')}
              >
                <BookOpen size={15} /> 1. 小说理解与索引
                <span className="tab-count">
                  {indexedCount}/{chapters.length}
                </span>
              </button>
              <button
                className={`tab-btn ${tab === 'arcs' ? 'active' : ''}`}
                onClick={() => setTab('arcs')}
              >
                <Layers size={15} /> 2. 大章节与剧本大纲
                <span className="tab-count">{arcs.length}</span>
              </button>
              <button
                className={`tab-btn ${tab === 'episodes' ? 'active' : ''}`}
                onClick={() => setTab('episodes')}
              >
                <FileText size={15} /> 3. 小章节剧本与账本
                <span className="tab-count">{episodes.length}</span>
              </button>
              <button
                className={`tab-btn ${tab === 'bible' ? 'active' : ''}`}
                onClick={() => setTab('bible')}
              >
                <Users size={15} /> 4. 镜头人物与美术定妆
                <span className="tab-count">{bibleCount}</span>
              </button>
              <button
                className={`tab-btn ${tab === 'storyboard' ? 'active' : ''}`}
                onClick={() => setTab('storyboard')}
              >
                <Clapperboard size={15} /> 5. 分镜设计与渲染导出
                <span className="tab-count">{shots.length}</span>
              </button>
            </nav>

            {tab === 'storyboard' && (
              <div
                style={{
                  display: 'flex',
                  gap: 8,
                  alignItems: 'center',
                  padding: '10px 18px 0',
                  flexWrap: 'wrap',
                }}
              >
                <button
                  className={`btn btn-sm ${step5SubTab === 'storyboard' ? 'btn-teal' : ''}`}
                  onClick={() => setStep5SubTab('storyboard')}
                >
                  <Clapperboard size={13} /> 分镜看板 Storyboard
                </button>
                <button
                  className={`btn btn-sm ${step5SubTab === 'jobs' ? 'btn-teal' : ''}`}
                  onClick={() => setStep5SubTab('jobs')}
                >
                  <Download size={13} /> 异步渲染队列 &amp; 5格式导出
                </button>
                {runningJobsCount > 0 && (
                  <span className="badge badge-amber">{runningJobsCount} 个任务运行中</span>
                )}
                {runningJobsCount === 0 && jobs.length > 0 && (
                  <span className="badge badge-teal">队列空闲 · 共 {jobs.length} 个任务</span>
                )}
              </div>
            )}

            <section className="workspace-body">
              {tab === 'novel' && (
                <NovelTab
                  projectId={activeProject.id}
                  chapters={chapters}
                  stages={stages}
                  onReload={reloadAll}
                  onGoBible={() => setTab('bible')}
                  onGoArcs={() => setTab('arcs')}
                  notify={notify}
                />
              )}
              {tab === 'arcs' && (
                <ArcsTab
                  projectId={activeProject.id}
                  chapters={chapters}
                  stages={stages}
                  arcs={arcs}
                  onReload={reloadAll}
                  onGeneratedEpisode={(epId) => {
                    setSelectedEpId(epId)
                    setTab('episodes')
                  }}
                  notify={notify}
                />
              )}
              {tab === 'episodes' && (
                <EpisodesTab
                  projectId={activeProject.id}
                  chapters={chapters}
                  episodes={episodes}
                  ledger={ledger}
                  selectedEpisodeId={selectedEpId}
                  onSelectEpisode={setSelectedEpId}
                  onReload={reloadAll}
                  onReloadLedger={reloadLedger}
                  onGoStoryboard={(epId) => {
                    setSelectedEpId(epId)
                    setStep5SubTab('storyboard')
                    setTab('storyboard')
                  }}
                  notify={notify}
                />
              )}
              {tab === 'bible' && (
                <BibleTab
                  projectId={activeProject.id}
                  bible={bible}
                  onReload={reloadAll}
                  notify={notify}
                />
              )}
              {tab === 'storyboard' && step5SubTab === 'storyboard' && (
                <StoryboardTab
                  projectId={activeProject.id}
                  episodes={episodes}
                  bible={bible}
                  selectedEpisodeId={selectedEpId}
                  onSelectEpisode={setSelectedEpId}
                  shots={shots}
                  onReloadShots={() => loadShots(activeProject.id, selectedEpId)}
                  notify={notify}
                />
              )}
              {tab === 'storyboard' && step5SubTab === 'jobs' && (
                <JobsExportTab
                  projectId={activeProject.id}
                  episodes={episodes}
                  jobs={jobs}
                  onReloadJobs={() => api.listJobs(activeProject.id).then(setJobs)}
                  notify={notify}
                />
              )}
            </section>
          </>
        ) : (
          <section className="workspace-body" style={{ display: 'grid', placeItems: 'center' }}>
            <div className="card" style={{ maxWidth: 560, textAlign: 'center', padding: 34 }}>
              <Film size={40} color="#f59e0b" style={{ marginBottom: 12 }} />
              <h2 style={{ margin: '0 0 10px' }}>NovelFilm 全链路小说改编影视工作台</h2>
              <p className="muted" style={{ fontSize: 13.5, lineHeight: 1.7, marginBottom: 22 }}>
                已内置对接 SuperCoding 国产大模型网关（Kimi-K3.1-Pro / GLM-5.3-Flash / DeepSeek-V4.1-Flash / 生图），支持小说拆章 → 大章节大纲 → 小章节剧本与状态账本 → Story Bible 防穿帮设定库 → 分镜看板与运镜 Prompt → 异步多模态渲染队列 → 多格式专业导出。
              </p>
              <div style={{ display: 'flex', gap: 12, justifyContent: 'center', flexWrap: 'wrap' }}>
                <button className="btn btn-primary" onClick={handleCreateSample} disabled={creatingSample}>
                  <Sparkles size={15} /> {creatingSample ? '创建中...' : '一键创建《长安雨夜》示例项目'}
                </button>
                <button className="btn" onClick={() => setNewProjOpen(true)}>
                  <Plus size={15} /> 新建空白改编项目
                </button>
              </div>
            </div>
          </section>
        )}
      </main>

      {/* New Project Modal */}
      {newProjOpen && (
        <div className="modal-backdrop" onClick={() => setNewProjOpen(false)}>
          <form className="modal-box" style={{ maxWidth: 520 }} onClick={(e) => e.stopPropagation()} onSubmit={handleCreateProject}>
            <div className="section-header">
              <div className="section-title">新建小说改编影视项目</div>
              <button type="button" className="btn btn-sm" onClick={() => setNewProjOpen(false)}>
                <X size={14} />
              </button>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div>
                <label className="label">项目名称 *</label>
                <input
                  className="input"
                  required
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                  placeholder="例如：诡秘之夜：第一季"
                />
              </div>
              <div className="grid-2">
                <div>
                  <label className="label">题材类型</label>
                  <input className="input" value={newGenre} onChange={(e) => setNewGenre(e.target.value)} />
                </div>
                <div>
                  <label className="label">画幅比例</label>
                  <select className="select mono" value={newRatio} onChange={(e) => setNewRatio(e.target.value)}>
                    <option value="16:9">16:9 横屏电影/剧集</option>
                    <option value="9:16">9:16 竖屏短剧/漫剧</option>
                    <option value="2.39:1">2.39:1 宽银幕电影</option>
                  </select>
                </div>
              </div>
              <div>
                <label className="label">目标视觉画风（自动注入角色与分镜生图 Prompt）</label>
                <textarea
                  className="textarea"
                  rows={2}
                  value={newStyle}
                  onChange={(e) => setNewStyle(e.target.value)}
                />
              </div>
              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 6 }}>
                <button type="button" className="btn" onClick={() => setNewProjOpen(false)}>
                  取消
                </button>
                <button type="submit" className="btn btn-primary">
                  创建项目
                </button>
              </div>
            </div>
          </form>
        </div>
      )}

      <SettingsModal open={settingsOpen} onClose={() => setSettingsOpen(false)} onSaved={setSettings} />
    </div>
  )
}
