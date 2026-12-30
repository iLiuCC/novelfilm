import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../api'
import type { ArcBeat, ArcChapterRole, Chapter, StageBlock, StoryArc } from '../types'

interface Props {
  projectId: string
  chapters: Chapter[]
  stages: StageBlock[]
  arcs: StoryArc[]
  onReload: () => Promise<void>
  onGeneratedEpisode: (epId: string) => void
  notify: (msg: string, isErr?: boolean) => void
}

const ROLE_CYCLE: string[] = ['core', 'compress', 'skip']

const ROLE_LABEL: Record<string, string> = {
  core: '核心必拍',
  compress: '压缩带过',
  skip: '删减',
}

const ROLE_BADGE: Record<string, string> = {
  core: 'badge badge-teal',
  compress: 'badge badge-amber',
  skip: 'badge badge-danger',
}

function nextRole(role: string): string {
  const idx = ROLE_CYCLE.indexOf(role)
  if (idx < 0) return 'core'
  return ROLE_CYCLE[(idx + 1) % ROLE_CYCLE.length]
}

function severityBadge(sev: string): string {
  if (sev === 'high') return 'badge badge-danger'
  if (sev === 'medium') return 'badge badge-amber'
  return 'badge'
}

export const ArcsTab: React.FC<Props> = ({
  projectId,
  chapters,
  stages,
  arcs,
  onReload,
  onGeneratedEpisode,
  notify,
}) => {
  // ---- 顶部规划表单 ----
  const [startIndex, setStartIndex] = useState<number>(1)
  const [endIndex, setEndIndex] = useState<number>(chapters.length || 30)
  const [targetDuration, setTargetDuration] = useState<number>(120)
  const [extraInstruction, setExtraInstruction] = useState<string>('')
  const [planning, setPlanning] = useState<boolean>(false)

  // ---- 选中大章节 & 编辑草稿 ----
  const [selectedArcId, setSelectedArcId] = useState<string>('')
  const [draft, setDraft] = useState<StoryArc | null>(null)
  const [saving, setSaving] = useState<boolean>(false)
  const [generatingBeatId, setGeneratingBeatId] = useState<string>('')

  const sortedArcs = useMemo(
    () => [...arcs].sort((a, b) => (a.order ?? 0) - (b.order ?? 0)),
    [arcs],
  )

  // 章节号 -> Chapter 映射，用于给分集添加任意原著章号
  const chapterByIndex = useMemo(() => {
    const map = new Map<number, Chapter>()
    chapters.forEach((c) => map.set(c.index, c))
    return map
  }, [chapters])

  // 默认选中第一个大章节
  useEffect(() => {
    if (sortedArcs.length === 0) {
      setSelectedArcId('')
      setDraft(null)
      return
    }
    if (!selectedArcId || !sortedArcs.some((a) => a.id === selectedArcId)) {
      setSelectedArcId(sortedArcs[0].id)
    }
  }, [sortedArcs, selectedArcId])

  // 选中变化 / 数据刷新时同步编辑草稿
  useEffect(() => {
    const found = sortedArcs.find((a) => a.id === selectedArcId)
    setDraft(found ? cloneArc(found) : null)
  }, [sortedArcs, selectedArcId])

  function cloneArc(arc: StoryArc): StoryArc {
    return {
      ...arc,
      chapter_ids: [...(arc.chapter_ids || [])],
      event_threads: [...(arc.event_threads || [])],
      core_characters: [...(arc.core_characters || [])],
      causal_chain: [...(arc.causal_chain || [])],
      validation_issues: [...(arc.validation_issues || [])],
      beats: (arc.beats || []).map((b) => ({
        ...b,
        chapter_roles: (b.chapter_roles || []).map((r) => ({ ...r })),
      })),
    }
  }

  // ---- 规划大章节 ----
  async function handlePlan() {
    if (planning) return
    if (!projectId) return
    if (startIndex < 1 || endIndex < startIndex) {
      notify('章节范围不合法：起始章需 ≥ 1 且不大于结束章', true)
      return
    }
    setPlanning(true)
    try {
      const result = await api.planArcs(projectId, {
        start_index: startIndex,
        end_index: endIndex,
        target_duration_sec: targetDuration,
        extra_instruction: extraInstruction,
      })
      notify(`已规划 ${result.length} 个大章节`)
      await onReload()
    } catch (e) {
      notify(`规划失败：${(e as Error).message}`, true)
    } finally {
      setPlanning(false)
    }
  }

  // ---- 保存 / 删除大章节 ----
  async function handleSave() {
    if (!draft || saving) return
    setSaving(true)
    try {
      await api.updateArc(projectId, draft)
      notify('大章节已保存')
      await onReload()
    } catch (e) {
      notify(`保存失败：${(e as Error).message}`, true)
    } finally {
      setSaving(false)
    }
  }

  async function handleDelete() {
    if (!draft) return
    if (!window.confirm(`确认删除大章节「${draft.title}」？`)) return
    try {
      await api.deleteArc(projectId, draft.id)
      notify('大章节已删除')
      setSelectedArcId('')
      await onReload()
    } catch (e) {
      notify(`删除失败：${(e as Error).message}`, true)
    }
  }

  // ---- 分集角色循环切换 ----
  function cycleRole(beatId: string, chapterId: string) {
    setDraft((prev) => {
      if (!prev) return prev
      return {
        ...prev,
        beats: prev.beats.map((b) =>
          b.id !== beatId
            ? b
            : {
                ...b,
                chapter_roles: b.chapter_roles.map((r) =>
                  r.chapter_id === chapterId ? { ...r, role: nextRole(r.role) } : r,
                ),
              },
        ),
      }
    })
  }

  // ---- 给分集添加任意原著章号 ----
  function addChapterToBeat(beatId: string, chapterIndex: number) {
    if (!Number.isFinite(chapterIndex) || chapterIndex < 1) return
    const ch = chapterByIndex.get(chapterIndex)
    setDraft((prev) => {
      if (!prev) return prev
      return {
        ...prev,
        beats: prev.beats.map((b) => {
          if (b.id !== beatId) return b
          if (b.chapter_roles.some((r) => r.chapter_index === chapterIndex)) return b
          const role: ArcChapterRole = {
            chapter_id: ch ? ch.id : '',
            chapter_index: chapterIndex,
            chapter_title: ch ? ch.title : `第 ${chapterIndex} 章`,
            role: 'core',
          }
          return { ...b, chapter_roles: [...b.chapter_roles, role] }
        }),
      }
    })
  }

  function removeChapterFromBeat(beatId: string, chapterIndex: number) {
    setDraft((prev) => {
      if (!prev) return prev
      return {
        ...prev,
        beats: prev.beats.map((b) =>
          b.id !== beatId
            ? b
            : { ...b, chapter_roles: b.chapter_roles.filter((r) => r.chapter_index !== chapterIndex) },
        ),
      }
    })
  }

  // ---- 按大纲生成第 3 步剧本 ----
  async function handleGenerateEpisode(beat: ArcBeat) {
    if (!draft || generatingBeatId) return
    setGeneratingBeatId(beat.id)
    try {
      const ep = await api.generateEpisodeFromBeat(projectId, draft.id, beat.id)
      notify(`第 ${beat.episode_number} 集剧本已生成`)
      await onReload()
      onGeneratedEpisode(ep.id)
    } catch (e) {
      notify(`生成失败：${(e as Error).message}`, true)
    } finally {
      setGeneratingBeatId('')
    }
  }

  const selectedArc = sortedArcs.find((a) => a.id === selectedArcId)

  return (
    <div className="stack">
      {/* ===== 顶部规划卡片 ===== */}
      <div className="card card-elevated">
        <div className="section-header">
          <div>
            <h3>跨章大事件识别与大章节规划</h3>
            <p className="muted">
              基于第 1 步金字塔索引（共 {chapters.length} 章 / {stages.length} 个阶段块），
              由 AI 识别跨章大事件并切分为可拍摄的分集大纲。
            </p>
          </div>
        </div>

        <div className="grid-3">
          <label>
            <span className="muted">起始章号</span>
            <input
              className="input"
              type="number"
              min={1}
              value={startIndex}
              onChange={(e) => setStartIndex(Number(e.target.value) || 1)}
            />
          </label>
          <label>
            <span className="muted">结束章号</span>
            <input
              className="input"
              type="number"
              min={1}
              value={endIndex}
              onChange={(e) => setEndIndex(Number(e.target.value) || 1)}
            />
          </label>
          <label>
            <span className="muted">单集目标时长（秒）</span>
            <input
              className="input"
              type="number"
              min={15}
              value={targetDuration}
              onChange={(e) => setTargetDuration(Number(e.target.value) || 120)}
            />
          </label>
        </div>

        <label style={{ display: 'block', marginTop: 12 }}>
          <span className="muted">补充指令（可选）</span>
          <textarea
            className="textarea"
            rows={2}
            placeholder="例如：突出主角复仇线，压缩支线感情戏，每集结尾必须留强钩子"
            value={extraInstruction}
            onChange={(e) => setExtraInstruction(e.target.value)}
          />
        </label>

        <div style={{ marginTop: 12 }}>
          <button className="btn btn-primary" onClick={handlePlan} disabled={planning}>
            {planning ? 'AI 规划中…' : 'AI 识别跨章大事件并规划大纲'}
          </button>
        </div>
      </div>

      {/* ===== 下方左右分栏 ===== */}
      <div className="split-pane">
        {/* 左侧：大章节列表 */}
        <div className="card">
          <div className="section-header">
            <h3>大章节列表</h3>
            <span className="badge">{sortedArcs.length}</span>
          </div>

          {sortedArcs.length === 0 ? (
            <div className="empty-state">
              暂无大章节，请先在上方点击「AI 识别跨章大事件并规划大纲」。
            </div>
          ) : (
            <div className="stack">
              {sortedArcs.map((arc) => {
                const issueCount = (arc.validation_issues || []).length
                const active = arc.id === selectedArcId
                return (
                  <div
                    key={arc.id}
                    className={`project-item${active ? ' active' : ''}`}
                    onClick={() => setSelectedArcId(arc.id)}
                    style={{ cursor: 'pointer' }}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                      <strong>
                        {arc.order}. {arc.title || '未命名大章节'}
                      </strong>
                      <span className={arc.status === 'locked' ? 'badge badge-teal' : 'badge badge-amber'}>
                        {arc.status === 'locked' ? '已锁定' : '草稿'}
                      </span>
                    </div>
                    <div className="muted mono">
                      第 {arc.start_chapter_idx} ~ {arc.end_chapter_idx} 章
                    </div>
                    <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginTop: 6 }}>
                      <span className="badge badge-purple">{(arc.beats || []).length} 集</span>
                      {issueCount > 0 && (
                        <span className="badge badge-danger">{issueCount} 条校验提醒</span>
                      )}
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </div>

        {/* 右侧：大章节详情编辑区 */}
        <div className="card">
          {!draft ? (
            <div className="empty-state">请在左侧选择一个大章节进行编辑。</div>
          ) : (
            <div className="stack">
              <div className="section-header">
                <div>
                  <h3>大章节详情</h3>
                  <p className="muted mono">
                    第 {draft.start_chapter_idx} ~ {draft.end_chapter_idx} 章 ·{' '}
                    {draft.chapter_ids?.length || 0} 章原著
                  </p>
                </div>
                <div style={{ display: 'flex', gap: 8 }}>
                  <button
                    className="btn btn-sm"
                    onClick={() =>
                      setDraft((prev) =>
                        prev
                          ? { ...prev, status: prev.status === 'locked' ? 'draft' : 'locked' }
                          : prev,
                      )
                    }
                  >
                    {draft.status === 'locked' ? '解锁为草稿' : '锁定大纲'}
                  </button>
                  <button className="btn btn-primary btn-sm" onClick={handleSave} disabled={saving}>
                    {saving ? '保存中…' : '保存'}
                  </button>
                  <button className="btn btn-danger btn-sm" onClick={handleDelete}>
                    删除
                  </button>
                </div>
              </div>

              <label style={{ display: 'block' }}>
                <span className="muted">标题</span>
                <input
                  className="input"
                  value={draft.title}
                  onChange={(e) => setDraft({ ...draft, title: e.target.value })}
                />
              </label>

              <label style={{ display: 'block' }}>
                <span className="muted">副标题</span>
                <input
                  className="input"
                  value={draft.sub_title || ''}
                  onChange={(e) => setDraft({ ...draft, sub_title: e.target.value })}
                />
              </label>

              <label style={{ display: 'block' }}>
                <span className="muted">概述</span>
                <textarea
                  className="textarea"
                  rows={3}
                  value={draft.summary || ''}
                  onChange={(e) => setDraft({ ...draft, summary: e.target.value })}
                />
              </label>

              <label style={{ display: 'block' }}>
                <span className="muted">因果链（每行一条）</span>
                <textarea
                  className="textarea mono"
                  rows={4}
                  value={(draft.causal_chain || []).join('\n')}
                  onChange={(e) =>
                    setDraft({
                      ...draft,
                      causal_chain: e.target.value
                        .split('\n')
                        .map((s) => s.trim())
                        .filter((s) => s.length > 0),
                    })
                  }
                />
              </label>

              {/* Go 确定性逻辑校验警告 */}
              {(draft.validation_issues || []).length > 0 && (
                <div className="card">
                  <div className="section-header">
                    <h4>逻辑校验提醒</h4>
                    <span className="badge badge-danger">
                      {(draft.validation_issues || []).length}
                    </span>
                  </div>
                  <div className="stack">
                    {(draft.validation_issues || []).map((issue, i) => (
                      <div key={`${issue.code}-${i}`} style={{ display: 'flex', gap: 8 }}>
                        <span className={severityBadge(issue.severity)}>{issue.severity}</span>
                        <span className="mono muted">{issue.code}</span>
                        <span>{issue.message}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {/* 分集大纲卡片列表 */}
              <div className="section-header">
                <h4>分集大纲（{draft.beats.length} 集）</h4>
              </div>

              {draft.beats.length === 0 ? (
                <div className="empty-state">该大章节暂无分集大纲。</div>
              ) : (
                <div className="stack">
                  {draft.beats.map((beat) => (
                    <div key={beat.id} className="card card-elevated">
                      <div className="section-header">
                        <div>
                          <strong>
                            第 {beat.episode_number} 集 · {beat.title || '未命名'}
                          </strong>
                          <div className="muted mono">
                            目标时长 {beat.target_duration_sec}s
                            {beat.time_marker ? ` · 时间节点 ${beat.time_marker}` : ''}
                          </div>
                        </div>
                        <div style={{ display: 'flex', gap: 8 }}>
                          <button
                            className="btn btn-primary btn-sm"
                            onClick={() => handleGenerateEpisode(beat)}
                            disabled={generatingBeatId === beat.id}
                          >
                            {generatingBeatId === beat.id
                              ? '生成中…'
                              : '按大纲+三层记忆生成第3步剧本'}
                          </button>
                          {beat.linked_episode_id && (
                            <button
                              className="btn btn-teal btn-sm"
                              onClick={() => onGeneratedEpisode(beat.linked_episode_id as string)}
                            >
                              查看已生成剧本
                            </button>
                          )}
                        </div>
                      </div>

                      <div className="stack">
                        <div>
                          <span className="badge badge-amber">开场5秒钩子</span>
                          <div>{beat.hook || '—'}</div>
                        </div>
                        <div>
                          <span className="badge badge-danger">核心冲突</span>
                          <div>{beat.core_conflict || '—'}</div>
                        </div>
                        <div>
                          <span className="badge badge-purple">集尾卡点</span>
                          <div>{beat.cliffhanger || '—'}</div>
                        </div>
                        <div>
                          <span className="badge">改编概要</span>
                          <div>{beat.summary || '—'}</div>
                        </div>
                      </div>

                      {/* 原著章节角色 */}
                      <div style={{ marginTop: 10 }}>
                        <div className="muted">原著章节角色（点击循环切换：核心必拍 → 压缩带过 → 删减）</div>
                        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginTop: 6 }}>
                          {beat.chapter_roles.map((r) => (
                            <span
                              key={`${beat.id}-${r.chapter_index}`}
                              className={ROLE_BADGE[r.role] || 'badge'}
                              style={{ cursor: 'pointer' }}
                              title={`第 ${r.chapter_index} 章 ${r.chapter_title}`}
                              onClick={() => cycleRole(beat.id, r.chapter_id || `idx-${r.chapter_index}`)}
                            >
                              第{r.chapter_index}章 · {ROLE_LABEL[r.role] || r.role}
                              <span
                                style={{ marginLeft: 6 }}
                                onClick={(ev) => {
                                  ev.stopPropagation()
                                  removeChapterFromBeat(beat.id, r.chapter_index)
                                }}
                              >
                                ✕
                              </span>
                            </span>
                          ))}
                        </div>

                        {/* 添加任意非连续原著章号 */}
                        <div style={{ marginTop: 8 }}>
                          <select
                            className="select"
                            value=""
                            onChange={(e) => {
                              const v = Number(e.target.value)
                              if (v) addChapterToBeat(beat.id, v)
                            }}
                          >
                            <option value="">+ 添加原著章节…</option>
                            {chapters.map((c) => (
                              <option key={c.id} value={c.index}>
                                第 {c.index} 章 · {c.title}
                              </option>
                            ))}
                          </select>
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}

              {selectedArc && selectedArc.id !== draft.id && (
                <div className="muted">已切换大章节，请重新选择。</div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

export default ArcsTab
