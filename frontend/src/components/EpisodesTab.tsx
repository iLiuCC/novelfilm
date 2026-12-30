import React, { useEffect, useMemo, useState } from 'react'
import {
  BookOpenCheck,
  CheckCircle2,
  Clapperboard,
  FileText,
  Gauge,
  RefreshCw,
  Save,
  ShieldAlert,
  Sparkles,
  Trash2,
  Wand2,
} from 'lucide-react'
import { api } from '../api'
import type { Chapter, Episode, StateLedger } from '../types'

interface Props {
  projectId: string
  chapters: Chapter[]
  episodes: Episode[]
  ledger: StateLedger
  selectedEpisodeId: string
  onSelectEpisode: (id: string) => void
  onReload: () => Promise<void>
  onReloadLedger: () => Promise<void>
  onGoStoryboard: (epId: string) => void
  notify: (msg: string, isErr?: boolean) => void
}

export const EpisodesTab: React.FC<Props> = ({
  projectId,
  chapters,
  episodes,
  ledger,
  selectedEpisodeId,
  onSelectEpisode,
  onReload,
  onReloadLedger,
  onGoStoryboard,
  notify,
}) => {
  const [pickedChapterIds, setPickedChapterIds] = useState<string[]>([])
  const [epNum, setEpNum] = useState(episodes.length + 1)
  const [epTitle, setEpTitle] = useState('')
  const [targetDuration, setTargetDuration] = useState(120)
  const [extraInst, setExtraInst] = useState('')
  const [generating, setGenerating] = useState(false)

  const current = episodes.find((e) => e.id === selectedEpisodeId) || episodes[0] || null
  const [scriptText, setScriptText] = useState('')
  const [titleEdit, setTitleEdit] = useState('')
  const [polishInst, setPolishInst] = useState('')
  const [polishing, setPolishing] = useState(false)
  const [reviewing, setReviewing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [linting, setLinting] = useState(false)
  const [syncingLedger, setSyncingLedger] = useState(false)
  const [savingLedger, setSavingLedger] = useState(false)

  useEffect(() => {
    setEpNum(episodes.length + 1)
  }, [episodes.length])

  useEffect(() => {
    if (chapters.length > 0 && pickedChapterIds.length === 0) {
      setPickedChapterIds([chapters[0].id])
    }
  }, [chapters])

  useEffect(() => {
    if (current) {
      onSelectEpisode(current.id)
      setScriptText(current.script_markdown || '')
      setTitleEdit(current.title || '')
    }
  }, [current?.id, current?.updated_at])

  const toggleChapter = (cid: string) => {
    setPickedChapterIds((prev) =>
      prev.includes(cid) ? prev.filter((id) => id !== cid) : [...prev, cid],
    )
  }

  const handleGenerate = async () => {
    if (pickedChapterIds.length === 0) {
      notify('请至少勾选一个原著章节', true)
      return
    }
    setGenerating(true)
    try {
      const ep = await api.generateEpisode(projectId, {
        chapter_ids: pickedChapterIds,
        episode_number: epNum,
        title: epTitle,
        target_duration_sec: targetDuration,
        extra_instruction: extraInst,
      })
      setEpTitle('')
      setExtraInst('')
      await onReload()
      onSelectEpisode(ep.id)
      notify(`第 ${ep.number} 集《${ep.title}》剧本生成成功`)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setGenerating(false)
    }
  }

  const handleSave = async (statusOverride?: string) => {
    if (!current) return
    setSaving(true)
    try {
      await api.updateEpisode(projectId, {
        ...current,
        title: titleEdit,
        script_markdown: scriptText,
        status: statusOverride || current.status,
      })
      await onReload()
      notify(statusOverride === 'approved' ? '分集剧本已定稿通过' : '分集剧本已保存')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSaving(false)
    }
  }

  const handlePolish = async () => {
    if (!current) return
    setPolishing(true)
    try {
      await api.polishEpisode(projectId, current.id, polishInst)
      setPolishInst('')
      await onReload()
      notify('AI 剧本润色完成')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setPolishing(false)
    }
  }

  const handleReview = async () => {
    if (!current) return
    setReviewing(true)
    try {
      const ep = await api.reviewEpisode(projectId, current.id)
      await onReload()
      notify(`防穿帮一致性审稿完成，共检出 ${ep.review_notes?.length || 0} 条建议`)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setReviewing(false)
    }
  }

  /** 零成本 Go 规则预检：不消耗任何大模型 Token */
  const handleLint = async () => {
    if (!current) return
    setLinting(true)
    try {
      const ep = await api.lintEpisode(projectId, current.id)
      await onReload()
      const count = ep.lint_issues?.length || 0
      notify(
        count === 0
          ? `规则秒检通过，预估时长 ${ep.estimated_duration_sec ?? 0} 秒`
          : `规则秒检完成，共 ${count} 条提醒`,
        count > 0,
      )
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setLinting(false)
    }
  }

  /** 从当前集自动滚动更新状态账本 */
  const handleSyncLedger = async () => {
    if (!current) return
    setSyncingLedger(true)
    try {
      await api.updateLedgerFromEpisode(projectId, current.id)
      await onReloadLedger()
      notify(`已根据第 ${current.number} 集滚动更新状态账本`)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSyncingLedger(false)
    }
  }

  /** 勾选切换伏笔 resolved 状态并落库 */
  const handleToggleForeshadow = async (itemId: string) => {
    setSavingLedger(true)
    try {
      const next: StateLedger = {
        ...ledger,
        open_foreshadowing: (ledger.open_foreshadowing || []).map((f) =>
          f.id === itemId
            ? {
                ...f,
                resolved: !f.resolved,
                resolved_at: !f.resolved ? new Date().toISOString() : undefined,
              }
            : f,
        ),
      }
      await api.updateLedger(projectId, next)
      await onReloadLedger()
      notify('伏笔状态已更新')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSavingLedger(false)
    }
  }

  const handleDelete = async (epId: string) => {
    try {
      await api.deleteEpisode(projectId, epId)
      await onReload()
      notify('已删除分集剧本')
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const lintIssues = current?.lint_issues || []
  const estSec = current?.estimated_duration_sec || 0
  const targetSec = current?.target_duration_sec || 0
  const overBudget = targetSec > 0 && estSec > targetSec
  const characterStates = ledger?.character_states || []
  const foreshadowing = ledger?.open_foreshadowing || []
  const openCount = useMemo(() => foreshadowing.filter((f) => !f.resolved).length, [foreshadowing])

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div className="card">
        <div className="section-header">
          <div className="section-title">
            <FileText size={17} color="#f59e0b" />
            AI 分集剧本生成（自动注入 Story Bible 防 OOC）
          </div>
        </div>

        <div style={{ marginBottom: 10 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 6, gap: 8 }}>
            <label className="label" style={{ marginBottom: 0 }}>
              选择本集改编的原著章节（已选 {pickedChapterIds.length} / 共 {chapters.length} 章）
            </label>
            {chapters.length > 10 && (
              <span className="muted" style={{ fontSize: 11.5 }}>可上下滚动勾选目标章节</span>
            )}
          </div>
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', maxHeight: 132, overflowY: 'auto', padding: 4, background: '#0b0e15', borderRadius: 6, border: '1px solid var(--border)' }}>
            {chapters.map((ch) => {
              const checked = pickedChapterIds.includes(ch.id)
              return (
                <button
                  key={ch.id}
                  type="button"
                  className={`btn btn-sm ${checked ? 'btn-primary' : ''}`}
                  onClick={() => toggleChapter(ch.id)}
                >
                  {ch.title}
                </button>
              )
            })}
            {chapters.length === 0 && <span className="muted" style={{ fontSize: 12 }}>请先在“小说与拆章”中导入章节</span>}
          </div>
        </div>

        <div className="grid-2" style={{ marginBottom: 10 }}>
          <div style={{ display: 'flex', gap: 8 }}>
            <div style={{ width: 90 }}>
              <label className="label">集号</label>
              <input
                className="input mono"
                type="number"
                value={epNum}
                onChange={(e) => setEpNum(Number(e.target.value) || 1)}
              />
            </div>
            <div style={{ flex: 1 }}>
              <label className="label">本集标题（留空 AI 自动起名）</label>
              <input
                className="input"
                value={epTitle}
                onChange={(e) => setEpTitle(e.target.value)}
                placeholder="例如：雨夜青铜镜"
              />
            </div>
            <div style={{ width: 110 }}>
              <label className="label">目标时长(秒)</label>
              <input
                className="input mono"
                type="number"
                value={targetDuration}
                onChange={(e) => setTargetDuration(Number(e.target.value) || 120)}
              />
            </div>
          </div>
          <div>
            <label className="label">导演/编剧额外要求（可选）</label>
            <input
              className="input"
              value={extraInst}
              onChange={(e) => setExtraInst(e.target.value)}
              placeholder="例如：前 10 秒强悬疑钩子，压缩旁白，突出冷雨光影对峙"
            />
          </div>
        </div>

        <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
          <button
            className="btn btn-primary"
            onClick={handleGenerate}
            disabled={generating || chapters.length === 0}
          >
            <Wand2 size={14} /> {generating ? '国产大模型编剧中...' : '一键生成标准影视分集剧本'}
          </button>
        </div>
      </div>

      {episodes.length === 0 ? (
        <div className="empty-state">尚未生成分集剧本，勾选上方章节即可一键改编。</div>
      ) : (
        <div className="split-pane">
          <div className="card" style={{ padding: 12 }}>
            <div style={{ fontSize: 12, fontWeight: 700, color: 'var(--text-muted)', marginBottom: 10 }}>
              分集列表（{episodes.length} 集）
            </div>
            {episodes.map((ep) => (
              <div
                key={ep.id}
                onClick={() => onSelectEpisode(ep.id)}
                className={`project-item ${current?.id === ep.id ? 'active' : ''}`}
              >
                <div className="project-item-title">
                  <span>
                    第 {ep.number} 集 · {ep.title}
                  </span>
                  <span
                    className={`badge ${
                      ep.status === 'approved'
                        ? 'badge-teal'
                        : ep.status === 'reviewed'
                        ? 'badge-purple'
                        : 'badge-amber'
                    }`}
                  >
                    {ep.status}
                  </span>
                </div>
                {ep.logline && (
                  <div className="project-item-meta" style={{ color: '#cbd5e1' }}>
                    {ep.logline}
                  </div>
                )}
              </div>
            ))}
          </div>

          {current && (
            <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div className="section-header" style={{ marginBottom: 0 }}>
                <input
                  className="input"
                  style={{ maxWidth: 320, fontWeight: 700 }}
                  value={titleEdit}
                  onChange={(e) => setTitleEdit(e.target.value)}
                />
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  <button className="btn btn-sm" onClick={handleLint} disabled={linting}>
                    <Gauge size={13} /> {linting ? '规则秒检中...' : '规则秒检'}
                  </button>
                  <button className="btn btn-teal btn-sm" onClick={handleReview} disabled={reviewing}>
                    <ShieldAlert size={13} /> {reviewing ? 'Kimi 审稿中...' : 'AI 防穿帮审稿'}
                  </button>
                  <button className="btn btn-sm" onClick={() => handleSave('approved')} disabled={saving}>
                    <CheckCircle2 size={13} /> 标记定稿
                  </button>
                  <button className="btn btn-primary btn-sm" onClick={() => handleSave()} disabled={saving}>
                    <Save size={13} /> 保存
                  </button>
                  <button
                    className="btn btn-primary btn-sm"
                    onClick={() => onGoStoryboard(current.id)}
                  >
                    <Clapperboard size={13} /> 去拆解分镜
                  </button>
                  <button className="btn btn-danger btn-sm" onClick={() => handleDelete(current.id)}>
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>

              {/* 规则预检：预估时长徽章 + lint_issues 列表 */}
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <span className={`badge ${overBudget ? 'badge-danger' : 'badge-teal'}`}>
                  预估时长 {estSec} 秒 / 目标 {targetSec} 秒
                </span>
                {lintIssues.length > 0 ? (
                  <span className="badge badge-amber">规则预检 {lintIssues.length} 条提醒</span>
                ) : (
                  <span className="badge badge-teal">规则预检通过</span>
                )}
                {overBudget && (
                  <span className="muted" style={{ fontSize: 11.5 }}>
                    超出目标时长 {estSec - targetSec} 秒，建议压缩过场或合并场次
                  </span>
                )}
              </div>

              {lintIssues.length > 0 && (
                <div className="card-elevated" style={{ borderColor: 'rgba(245,158,11,0.35)' }}>
                  <div style={{ fontSize: 12.5, fontWeight: 700, color: '#fbbf24', marginBottom: 6 }}>
                    规则预检提醒（零成本本地规则，不消耗 Token）
                  </div>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                    {lintIssues.map((issue, idx) => (
                      <div
                        key={`${issue.code}-${idx}`}
                        style={{ fontSize: 12, padding: '8px 10px', borderRadius: 6, background: '#0b0e15' }}
                      >
                        <span
                          className={`badge ${
                            issue.severity === 'high'
                              ? 'badge-danger'
                              : issue.severity === 'medium'
                              ? 'badge-amber'
                              : 'badge-teal'
                          }`}
                          style={{ marginRight: 8 }}
                        >
                          {issue.severity} · {issue.code}
                        </span>
                        <span>{issue.message}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {/* AI Polish Bar */}
              <div style={{ display: 'flex', gap: 8 }}>
                <input
                  className="input"
                  value={polishInst}
                  onChange={(e) => setPolishInst(e.target.value)}
                  placeholder="输入剧本润色指令（如：加强第二场对峙节奏、增加环境音效描写），留空默认整体精修"
                />
                <button className="btn btn-sm" onClick={handlePolish} disabled={polishing} style={{ whiteSpace: 'nowrap' }}>
                  <Sparkles size={13} /> {polishing ? '润色中...' : 'AI 精修润色'}
                </button>
              </div>

              {/* Continuity Review Report */}
              {(current.review_summary || (current.review_notes && current.review_notes.length > 0)) && (
                <div className="card-elevated" style={{ borderColor: 'rgba(167,139,250,0.35)' }}>
                  <div style={{ fontSize: 12.5, fontWeight: 700, color: '#c4b5fd', marginBottom: 6 }}>
                    防穿帮一致性审稿报告
                  </div>
                  {current.review_summary && (
                    <div style={{ fontSize: 12.5, marginBottom: 8 }}>{current.review_summary}</div>
                  )}
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                    {(current.review_notes || []).map((issue, idx) => (
                      <div key={idx} style={{ fontSize: 12, padding: '8px 10px', borderRadius: 6, background: '#0b0e15' }}>
                        <span
                          className={`badge ${
                            issue.severity === 'high'
                              ? 'badge-danger'
                              : issue.severity === 'medium'
                              ? 'badge-amber'
                              : 'badge-teal'
                          }`}
                          style={{ marginRight: 8 }}
                        >
                          {issue.severity} · {issue.category}
                        </span>
                        <span>{issue.description}</span>
                        <div className="muted" style={{ marginTop: 4 }}>
                          建议：{issue.suggestion}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              <textarea
                className="textarea mono"
                rows={18}
                style={{ fontSize: 13 }}
                value={scriptText}
                onChange={(e) => setScriptText(e.target.value)}
              />
            </div>
          )}
        </div>
      )}

      {/* 滚雪球状态账本（Rolling State Ledger） */}
      <div className="card">
        <div className="section-header">
          <div className="section-title">
            <BookOpenCheck size={17} color="#2dd4bf" />
            滚雪球状态账本（跨集连续性记忆）
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            <span className="badge badge-purple">已推进至第 {ledger?.last_episode_number ?? 0} 集</span>
            <span className="badge badge-amber">未回收伏笔 {openCount}</span>
            <button
              className="btn btn-teal btn-sm"
              onClick={handleSyncLedger}
              disabled={syncingLedger || !current}
            >
              <RefreshCw size={13} /> {syncingLedger ? '账本滚动中...' : '从当前集自动更新状态账本'}
            </button>
          </div>
        </div>

        <div className="card-elevated" style={{ marginBottom: 12 }}>
          <div style={{ fontSize: 12, fontWeight: 700, color: 'var(--text-muted)', marginBottom: 6 }}>
            上集结尾衔接摘要（第 {ledger?.last_episode_number ?? 0} 集）
          </div>
          {ledger?.last_episode_ending ? (
            <div style={{ fontSize: 12.5, lineHeight: 1.7 }}>{ledger.last_episode_ending}</div>
          ) : (
            <div className="muted" style={{ fontSize: 12 }}>
              暂无衔接摘要，生成或更新账本后会自动记录上集结尾状态。
            </div>
          )}
        </div>

        <div className="grid-2">
          {/* 角色状态 */}
          <div>
            <div style={{ fontSize: 12, fontWeight: 700, color: 'var(--text-muted)', marginBottom: 8 }}>
              角色当前状态（{characterStates.length}）
            </div>
            {characterStates.length === 0 ? (
              <div className="empty-state" style={{ padding: 16, fontSize: 12 }}>
                暂无角色状态记录
              </div>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                {characterStates.map((cs, idx) => (
                  <div
                    key={`${cs.name}-${idx}`}
                    style={{ padding: '8px 10px', borderRadius: 6, background: '#0b0e15', border: '1px solid var(--border)' }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4 }}>
                      <span style={{ fontWeight: 700, fontSize: 12.5 }}>{cs.name}</span>
                      {cs.location && <span className="badge badge-teal">{cs.location}</span>}
                      {cs.status && <span className="badge badge-purple">{cs.status}</span>}
                    </div>
                    {cs.costume && (
                      <div className="muted" style={{ fontSize: 11.5 }}>
                        穿着：{cs.costume}
                      </div>
                    )}
                    {cs.inventory && (
                      <div className="muted" style={{ fontSize: 11.5 }}>
                        随身道具：{cs.inventory}
                      </div>
                    )}
                    {cs.relationships && (
                      <div className="muted" style={{ fontSize: 11.5 }}>
                        关系：{cs.relationships}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* 跨章伏笔清单 */}
          <div>
            <div style={{ fontSize: 12, fontWeight: 700, color: 'var(--text-muted)', marginBottom: 8 }}>
              跨章伏笔清单（{foreshadowing.length}，点击勾选标记回收）
            </div>
            {foreshadowing.length === 0 ? (
              <div className="empty-state" style={{ padding: 16, fontSize: 12 }}>
                暂无跨章伏笔记录
              </div>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                {foreshadowing.map((f) => (
                  <label
                    key={f.id}
                    style={{
                      display: 'flex',
                      gap: 8,
                      alignItems: 'flex-start',
                      padding: '8px 10px',
                      borderRadius: 6,
                      background: '#0b0e15',
                      border: '1px solid var(--border)',
                      cursor: savingLedger ? 'not-allowed' : 'pointer',
                      opacity: savingLedger ? 0.6 : 1,
                    }}
                  >
                    <input
                      type="checkbox"
                      checked={!!f.resolved}
                      disabled={savingLedger}
                      onChange={() => handleToggleForeshadow(f.id)}
                      style={{ marginTop: 2 }}
                    />
                    <div style={{ flex: 1 }}>
                      <div
                        style={{
                          fontSize: 12.5,
                          textDecoration: f.resolved ? 'line-through' : 'none',
                          color: f.resolved ? 'var(--text-muted)' : undefined,
                        }}
                      >
                        {f.description}
                      </div>
                      <div style={{ display: 'flex', gap: 6, marginTop: 4, flexWrap: 'wrap' }}>
                        {f.planted_at && <span className="badge badge-amber">埋设于 {f.planted_at}</span>}
                        <span className={`badge ${f.resolved ? 'badge-teal' : 'badge-danger'}`}>
                          {f.resolved ? '已回收' : '待回收'}
                        </span>
                      </div>
                    </div>
                  </label>
                ))}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
