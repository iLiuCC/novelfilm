import React, { useEffect, useState } from 'react'
import { CheckCircle2, Clapperboard, FileText, Save, ShieldAlert, Sparkles, Trash2, Wand2 } from 'lucide-react'
import { api } from '../api'
import type { Chapter, Episode } from '../types'

interface Props {
  projectId: string
  chapters: Chapter[]
  episodes: Episode[]
  selectedEpisodeId: string
  onSelectEpisode: (id: string) => void
  onReload: () => Promise<void>
  onGoStoryboard: (epId: string) => void
  notify: (msg: string, isErr?: boolean) => void
}

export const EpisodesTab: React.FC<Props> = ({
  projectId,
  chapters,
  episodes,
  selectedEpisodeId,
  onSelectEpisode,
  onReload,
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

  const handleDelete = async (epId: string) => {
    try {
      await api.deleteEpisode(projectId, epId)
      await onReload()
      notify('已删除分集剧本')
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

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
    </div>
  )
}
