import React, { useState } from 'react'
import { BookOpen, FileUp, Sparkles, Trash2, Save, Wand2 } from 'lucide-react'
import { api } from '../api'
import type { Chapter } from '../types'

interface Props {
  projectId: string
  chapters: Chapter[]
  onReload: () => Promise<void>
  onGoBible: () => void
  notify: (msg: string, isErr?: boolean) => void
}

export const NovelTab: React.FC<Props> = ({ projectId, chapters, onReload, onGoBible, notify }) => {
  const [rawText, setRawText] = useState('')
  const [autoSplit, setAutoSplit] = useState(true)
  const [maxChars, setMaxChars] = useState(3500)
  const [importing, setImporting] = useState(false)
  const [selectedId, setSelectedId] = useState<string>('')
  const [summarizingId, setSummarizingId] = useState<string>('')
  const [saving, setSaving] = useState(false)
  const [extracting, setExtracting] = useState(false)

  const selected = chapters.find((c) => c.id === selectedId) || chapters[0] || null
  const [editTitle, setEditTitle] = useState('')
  const [editContent, setEditContent] = useState('')

  React.useEffect(() => {
    if (selected) {
      setSelectedId(selected.id)
      setEditTitle(selected.title)
      setEditContent(selected.content)
    }
  }, [selected?.id])

  const handleFileUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    const text = await file.text()
    setRawText(text)
    notify(`已载入文件 ${file.name}（${text.length} 字），点击“智能拆章导入”即可入库`)
  }

  const handleImport = async () => {
    if (!rawText.trim()) {
      notify('请先粘贴或上传小说正文', true)
      return
    }
    setImporting(true)
    try {
      const list = await api.importChapters(projectId, rawText, autoSplit, maxChars)
      setRawText('')
      await onReload()
      if (list[0]) setSelectedId(list[0].id)
      notify(`成功切分并导入 ${list.length} 个章节`)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setImporting(false)
    }
  }

  const handleSaveChapter = async () => {
    if (!selected) return
    setSaving(true)
    try {
      await api.updateChapter(projectId, {
        ...selected,
        title: editTitle,
        content: editContent,
      })
      await onReload()
      notify('章节正文已保存')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSaving(false)
    }
  }

  const handleSummarize = async (cid: string) => {
    setSummarizingId(cid)
    try {
      await api.summarizeChapter(projectId, cid)
      await onReload()
      notify('AI 章节摘要与人物要点已生成')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSummarizingId('')
    }
  }

  const handleDelete = async (cid: string) => {
    try {
      await api.deleteChapter(projectId, cid)
      await onReload()
      notify('已删除章节')
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const handleExtractAll = async () => {
    setExtracting(true)
    try {
      await api.extractBible(projectId, [])
      await onReload()
      notify('Story Bible（世界观/角色/场景/道具）已抽取完成')
      onGoBible()
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setExtracting(false)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div className="card">
        <div className="section-header">
          <div className="section-title">
            <BookOpen size={17} color="#f59e0b" />
            小说导入与智能拆章
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            <label className="btn btn-sm" style={{ cursor: 'pointer' }}>
              <FileUp size={14} /> 上传 .txt / .md
              <input type="file" accept=".txt,.md" hidden onChange={handleFileUpload} />
            </label>
            {chapters.length > 0 && (
              <button className="btn btn-primary btn-sm" onClick={handleExtractAll} disabled={extracting}>
                <Wand2 size={14} /> {extracting ? '国产大模型拆书中...' : '下一步：一键提取 Story Bible'}
              </button>
            )}
          </div>
        </div>

        <textarea
          className="textarea"
          rows={5}
          value={rawText}
          onChange={(e) => setRawText(e.target.value)}
          placeholder="在此粘贴整本或节选小说文本（支持自动识别“第一章 / 第二回 / Chapter 1 / # 标题”或按字数段落切分）..."
        />

        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 10, gap: 12, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 16, fontSize: 12.5, color: 'var(--text-muted)' }}>
            <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
              <input type="checkbox" checked={autoSplit} onChange={(e) => setAutoSplit(e.target.checked)} />
              按章节标题正则自动切分
            </label>
            <label style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              单章上限字数
              <input
                className="input mono"
                type="number"
                style={{ width: 88, padding: '4px 8px' }}
                value={maxChars}
                onChange={(e) => setMaxChars(Number(e.target.value) || 3500)}
              />
            </label>
          </div>
          <button className="btn btn-primary" onClick={handleImport} disabled={importing || !rawText.trim()}>
            <Sparkles size={14} /> {importing ? '正在拆章入库...' : '智能拆章导入'}
          </button>
        </div>
      </div>

      {chapters.length === 0 ? (
        <div className="empty-state">
          尚未导入小说章节。你可以在上方粘贴正文、上传 TXT/MD 文件，或在左侧边栏点击「一键体验示例小说」。
        </div>
      ) : (
        <div className="split-pane">
          <div className="card" style={{ padding: 12 }}>
            <div style={{ fontSize: 12, fontWeight: 700, color: 'var(--text-muted)', marginBottom: 10 }}>
              已导入章节（{chapters.length} 章）
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6, maxHeight: 540, overflowY: 'auto' }}>
              {chapters.map((ch) => (
                <div
                  key={ch.id}
                  onClick={() => setSelectedId(ch.id)}
                  className={`project-item ${selected?.id === ch.id ? 'active' : ''}`}
                >
                  <div className="project-item-title">
                    <span>{ch.title}</span>
                    <span className="badge mono">{ch.word_count}字</span>
                  </div>
                  {ch.summary && (
                    <div className="project-item-meta" style={{ marginTop: 6, color: '#cbd5e1', lineHeight: 1.45 }}>
                      {ch.summary}
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>

          {selected && (
            <div className="card">
              <div className="section-header">
                <input
                  className="input"
                  style={{ maxWidth: 360, fontWeight: 700 }}
                  value={editTitle}
                  onChange={(e) => setEditTitle(e.target.value)}
                />
                <div style={{ display: 'flex', gap: 8 }}>
                  <button
                    className="btn btn-teal btn-sm"
                    onClick={() => handleSummarize(selected.id)}
                    disabled={summarizingId === selected.id}
                  >
                    <Sparkles size={13} /> {summarizingId === selected.id ? '摘要中...' : 'AI 生成摘要'}
                  </button>
                  <button className="btn btn-primary btn-sm" onClick={handleSaveChapter} disabled={saving}>
                    <Save size={13} /> 保存
                  </button>
                  <button className="btn btn-danger btn-sm" onClick={() => handleDelete(selected.id)}>
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>

              {(selected.summary || (selected.key_events && selected.key_events.length > 0)) && (
                <div className="card-elevated" style={{ marginBottom: 12 }}>
                  <div style={{ fontSize: 12, fontWeight: 700, color: '#f59e0b', marginBottom: 6 }}>AI 章节结构化摘要</div>
                  <div style={{ fontSize: 13, lineHeight: 1.6, marginBottom: 8 }}>{selected.summary}</div>
                  {selected.key_events && selected.key_events.length > 0 && (
                    <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginBottom: 6 }}>
                      {selected.key_events.map((ev, i) => (
                        <span key={i} className="badge badge-amber">
                          事件 {i + 1}: {ev}
                        </span>
                      ))}
                    </div>
                  )}
                  {selected.characters_mentioned && selected.characters_mentioned.length > 0 && (
                    <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                      {selected.characters_mentioned.map((c, i) => (
                        <span key={i} className="badge badge-teal">
                          出场: {c}
                        </span>
                      ))}
                    </div>
                  )}
                </div>
              )}

              <textarea
                className="textarea"
                rows={16}
                value={editContent}
                onChange={(e) => setEditContent(e.target.value)}
              />
            </div>
          )}
        </div>
      )}
    </div>
  )
}
