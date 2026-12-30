import React, { useMemo, useRef, useState } from 'react'
import {
  BookOpen,
  FileUp,
  Search,
  Sparkles,
  Trash2,
  Save,
  Wand2,
  Layers,
  ArrowRight,
  Loader2,
} from 'lucide-react'
import { api } from '../api'
import type { Chapter, StageBlock } from '../types'

interface Props {
  projectId: string
  chapters: Chapter[]
  stages: StageBlock[]
  onReload: () => Promise<void>
  onGoBible: () => void
  onGoArcs: () => void
  notify: (msg: string, isErr?: boolean) => void
}

type EncodingChoice = 'auto' | 'utf-8' | 'gb18030' | 'utf-16le' | 'utf-16be'

function decodeNovelBuffer(
  buf: ArrayBuffer,
  choice: EncodingChoice,
): { text: string; detected: string } {
  const bytes = new Uint8Array(buf)

  if (choice !== 'auto') {
    const text = new TextDecoder(choice, { fatal: false }).decode(bytes)
    return { text: text.replace(/^\uFEFF/, ''), detected: choice.toUpperCase() }
  }

  // 1. Check BOM markers first
  if (bytes.length >= 3 && bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf) {
    return {
      text: new TextDecoder('utf-8').decode(bytes.subarray(3)),
      detected: 'UTF-8 (BOM)',
    }
  }
  if (bytes.length >= 2 && bytes[0] === 0xff && bytes[1] === 0xfe) {
    return {
      text: new TextDecoder('utf-16le').decode(bytes.subarray(2)),
      detected: 'UTF-16LE',
    }
  }
  if (bytes.length >= 2 && bytes[0] === 0xfe && bytes[1] === 0xff) {
    return {
      text: new TextDecoder('utf-16be').decode(bytes.subarray(2)),
      detected: 'UTF-16BE',
    }
  }

  // 2. Strict UTF-8 check (sample first 256KB + full buffer to detect any invalid UTF-8 sequences)
  try {
    const strictUtf8 = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
    return { text: strictUtf8, detected: 'UTF-8' }
  } catch {
    // 3. Fallback to GB18030 (superset of GBK / GB2312 — standard for Chinese .txt novels)
    try {
      const gbText = new TextDecoder('gb18030', { fatal: false }).decode(bytes)
      return { text: gbText, detected: 'GB18030 / GBK' }
    } catch {
      const fallback = new TextDecoder('utf-8', { fatal: false }).decode(bytes)
      return { text: fallback, detected: 'UTF-8 (fallback)' }
    }
  }
}

/** 紧凑展示一组 L1 事件卡字段（空数组不渲染） */
const L1Field: React.FC<{ label: string; items?: string[]; badgeClass: string }> = ({
  label,
  items,
  badgeClass,
}) => {
  if (!items || items.length === 0) return null
  return (
    <div style={{ marginBottom: 6 }}>
      <div style={{ fontSize: 11.5, fontWeight: 700, color: 'var(--text-muted)', marginBottom: 4 }}>
        {label}
      </div>
      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
        {items.map((it, i) => (
          <span key={i} className={`badge ${badgeClass}`}>
            {it}
          </span>
        ))}
      </div>
    </div>
  )
}

export const NovelTab: React.FC<Props> = ({
  projectId,
  chapters,
  stages,
  onReload,
  onGoBible,
  onGoArcs,
  notify,
}) => {
  const [rawText, setRawText] = useState('')
  const uploadedBufRef = useRef<ArrayBuffer | null>(null)
  const uploadedFullTextRef = useRef<string>('')
  const [uploadedFileMeta, setUploadedFileMeta] = useState<{
    name: string
    encoding: string
    totalChars: number
    isLarge: boolean
  } | null>(null)
  const [encodingChoice, setEncodingChoice] = useState<EncodingChoice>('auto')
  const [importScopeChars, setImportScopeChars] = useState<number>(0) // 0 = full book, e.g. 60000 = first ~60k chars

  const [autoSplit, setAutoSplit] = useState(true)
  const [maxChars, setMaxChars] = useState(3500)
  const [importing, setImporting] = useState(false)
  const [selectedId, setSelectedId] = useState<string>('')
  const [chapterQuery, setChapterQuery] = useState('')
  const [chapterPage, setChapterPage] = useState(1)
  const pageSize = 40

  const [summarizingId, setSummarizingId] = useState<string>('')
  const [saving, setSaving] = useState(false)
  const [extracting, setExtracting] = useState(false)

  // L1/L2 金字塔索引控制条状态
  const [startIdx, setStartIdx] = useState<number>(1)
  const [endIdx, setEndIdx] = useState<number>(0) // 0 = 自动取最后一章
  const [onlyUnindexed, setOnlyUnindexed] = useState(true)
  const [indexing, setIndexing] = useState(false)
  const [buildingStages, setBuildingStages] = useState(false)

  // 按需懒加载正文
  const [loadingContent, setLoadingContent] = useState(false)

  const selected = chapters.find((c) => c.id === selectedId) || chapters[0] || null
  const [editTitle, setEditTitle] = useState('')
  const [editContent, setEditContent] = useState('')

  const lastChapterIdx = useMemo(
    () => chapters.reduce((max, c) => Math.max(max, c.index), 0),
    [chapters],
  )
  const indexedCount = useMemo(() => chapters.filter((c) => c.indexed).length, [chapters])

  React.useEffect(() => {
    if (selected) {
      setSelectedId(selected.id)
      setEditTitle(selected.title)
      setEditContent(selected.content)
    }
  }, [selected?.id])

  // 懒加载：listChapters 默认 meta_only=1，正文为空时按需拉取完整正文
  React.useEffect(() => {
    if (!selected) return
    if (selected.content && selected.content.length > 0) return
    let cancelled = false
    setLoadingContent(true)
    api
      .getChapter(projectId, selected.id)
      .then((full) => {
        if (cancelled) return
        setEditContent(full.content || '')
      })
      .catch((e) => {
        if (cancelled) return
        notify((e as Error).message, true)
      })
      .finally(() => {
        if (!cancelled) setLoadingContent(false)
      })
    return () => {
      cancelled = true
    }
  }, [projectId, selected?.id])

  const filteredChapters = useMemo(() => {
    const q = chapterQuery.trim().toLowerCase()
    if (!q) return chapters
    return chapters.filter(
      (c) =>
        c.title.toLowerCase().includes(q) ||
        (c.summary || '').toLowerCase().includes(q) ||
        String(c.index).includes(q),
    )
  }, [chapters, chapterQuery])

  const totalPages = Math.max(1, Math.ceil(filteredChapters.length / pageSize))
  const safePage = Math.min(chapterPage, totalPages)
  const pagedChapters = filteredChapters.slice((safePage - 1) * pageSize, safePage * pageSize)

  const applyDecodedBuffer = (buf: ArrayBuffer, fileName: string, choice: EncodingChoice) => {
    const { text, detected } = decodeNovelBuffer(buf, choice)
    const isLarge = text.length > 80_000
    uploadedFullTextRef.current = text
    setUploadedFileMeta({
      name: fileName,
      encoding: detected,
      totalChars: text.length,
      isLarge,
    })
    if (isLarge) {
      setRawText(text.slice(0, 2000) + '\n\n...（大文件仅预览前 2,000 字防止浏览器卡顿，点击“智能拆章导入”将按所选范围完整导入）')
      setImportScopeChars((prev) => (prev === 0 && text.length > 300_000 ? 60000 : prev))
    } else {
      setRawText(text)
      setImportScopeChars(0)
    }
    notify(`已载入《${fileName}》（识别编码：${detected}，共 ${text.length.toLocaleString()} 字）`)
  }

  const handleFileUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    const buf = await file.arrayBuffer()
    uploadedBufRef.current = buf
    applyDecodedBuffer(buf, file.name, encodingChoice)
    e.target.value = ''
  }

  const handleEncodingChange = (next: EncodingChoice) => {
    setEncodingChoice(next)
    if (uploadedBufRef.current && uploadedFileMeta) {
      applyDecodedBuffer(uploadedBufRef.current, uploadedFileMeta.name, next)
    }
  }

  const handleImport = async () => {
    const sourceText = uploadedFileMeta?.isLarge ? uploadedFullTextRef.current : rawText
    if (!sourceText.trim()) {
      notify('请先粘贴或上传小说正文', true)
      return
    }
    const textToImport =
      importScopeChars > 0 && sourceText.length > importScopeChars
        ? sourceText.slice(0, importScopeChars)
        : sourceText

    setImporting(true)
    try {
      const list = await api.importChapters(projectId, textToImport, autoSplit, maxChars)
      setRawText('')
      uploadedBufRef.current = null
      uploadedFullTextRef.current = ''
      setUploadedFileMeta(null)
      setChapterPage(1)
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
      const indexedIds = chapters
        .filter((c) => c.indexed || (c.summary && c.summary.trim() !== ''))
        .map((c) => c.id)
      const ids = indexedIds.length > 0 ? indexedIds : chapters.slice(0, 5).map((c) => c.id)
      await api.extractBible(projectId, ids)
      await onReload()
      notify(`Story Bible 已基于 ${ids.length} 个${indexedIds.length > 0 ? '已索引' : '首批'}章节抽取完成`)
      onGoBible()
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setExtracting(false)
    }
  }

  // L1：批量构建章节事件卡（支持断点续跑）
  const handleBatchIndex = async () => {
    const safeStart = Math.max(1, Math.min(startIdx || 1, lastChapterIdx || 1))
    const safeEnd = Math.max(safeStart, Math.min(endIdx || lastChapterIdx || safeStart, lastChapterIdx || safeStart))
    setIndexing(true)
    try {
      const res = await api.batchIndexChapters(projectId, {
        start_index: safeStart,
        end_index: safeEnd,
        only_unindexed: onlyUnindexed,
      })
      await onReload()
      notify(
        `L1 索引完成：目标 ${res.total_targeted} 章，新建 ${res.indexed_now} 章，跳过 ${res.skipped} 章，失败 ${res.failed} 章`,
        res.failed > 0,
      )
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setIndexing(false)
    }
  }

  // L2：聚合阶段鸟瞰卡
  const handleBuildStages = async () => {
    setBuildingStages(true)
    try {
      const list = await api.buildStages(projectId)
      await onReload()
      notify(`L2 阶段鸟瞰卡已聚合，共 ${list.length} 个阶段`)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setBuildingStages(false)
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
            <select
              className="select"
              style={{ width: 168, padding: '5px 8px', fontSize: 12 }}
              value={encodingChoice}
              onChange={(e) => handleEncodingChange(e.target.value as EncodingChoice)}
              title="中文网文 TXT 通常为 GB18030 / GBK，默认自动识别"
            >
              <option value="auto">编码：自动识别 (UTF-8/GBK)</option>
              <option value="gb18030">编码：GB18030 / GBK</option>
              <option value="utf-8">编码：UTF-8</option>
              <option value="utf-16le">编码：UTF-16LE</option>
              <option value="utf-16be">编码：UTF-16BE</option>
            </select>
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

        {uploadedFileMeta && (
          <div
            className="card-elevated"
            style={{
              marginBottom: 10,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 10,
              flexWrap: 'wrap',
              borderColor: 'rgba(20,184,166,0.35)',
            }}
          >
            <div style={{ fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span className="badge badge-teal">{uploadedFileMeta.encoding}</span>
              <strong>{uploadedFileMeta.name}</strong>
              <span className="muted">共 {uploadedFileMeta.totalChars.toLocaleString()} 字</span>
              {uploadedFileMeta.isLarge && (
                <span className="badge badge-amber">大文件预览模式（下方仅展示前 2000 字）</span>
              )}
            </div>
            {uploadedFileMeta.totalChars > 60_000 && (
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12 }}>
                <span className="muted">导入范围：</span>
                <select
                  className="select"
                  style={{ width: 210, padding: '4px 8px', fontSize: 12 }}
                  value={importScopeChars}
                  onChange={(e) => setImportScopeChars(Number(e.target.value))}
                >
                  <option value={60000}>前 6 万字（约 15~20 章，推荐先试拍第一季）</option>
                  <option value={200000}>前 20 万字（约 50~70 章）</option>
                  <option value={0}>导入全书（{uploadedFileMeta.totalChars.toLocaleString()} 字）</option>
                </select>
              </div>
            )}
          </div>
        )}

        <textarea
          className="textarea"
          rows={6}
          value={rawText}
          readOnly={Boolean(uploadedFileMeta?.isLarge)}
          onChange={(e) => {
            setUploadedFileMeta(null)
            uploadedBufRef.current = null
            uploadedFullTextRef.current = ''
            setRawText(e.target.value)
          }}
          placeholder="在此粘贴小说文本，或点击右上角上传 .txt / .md（自动兼容 UTF-8 与 GBK/GB18030 中文网文编码）..."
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
          <button
            className="btn btn-primary"
            onClick={handleImport}
            disabled={importing || (!rawText.trim() && !uploadedFullTextRef.current.trim())}
          >
            <Sparkles size={14} /> {importing ? '正在拆章入库...' : '智能拆章导入'}
          </button>
        </div>
      </div>

      {chapters.length === 0 ? (
        <div className="empty-state">
          尚未导入小说章节。你可以在上方粘贴正文、上传 TXT/MD 文件，或在左侧边栏点击「一键体验示例小说」。
        </div>
      ) : (
        <>
          {/* 四层金字塔 L1/L2 索引控制条 */}
          <div className="card">
            <div className="section-header">
              <div className="section-title">
                <Layers size={17} color="#14b8a6" />
                四层金字塔索引 · L1 章节事件卡 / L2 阶段鸟瞰卡
              </div>
              <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                <span className="badge badge-teal">
                  已索引 {indexedCount} / {chapters.length} 章
                </span>
                <span className="badge badge-purple">L2 阶段 {stages.length} 个</span>
                <button className="btn btn-teal btn-sm" onClick={onGoArcs}>
                  <ArrowRight size={14} /> 下一步：第 2 步大章节大纲
                </button>
              </div>
            </div>

            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 12,
                flexWrap: 'wrap',
                fontSize: 12.5,
                color: 'var(--text-muted)',
              }}
            >
              <label style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                起始章号
                <input
                  className="input mono"
                  type="number"
                  min={1}
                  max={lastChapterIdx || 1}
                  style={{ width: 84, padding: '4px 8px' }}
                  value={startIdx}
                  onChange={(e) => setStartIdx(Number(e.target.value) || 1)}
                />
              </label>
              <label style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                结束章号
                <input
                  className="input mono"
                  type="number"
                  min={1}
                  max={lastChapterIdx || 1}
                  style={{ width: 84, padding: '4px 8px' }}
                  value={endIdx || lastChapterIdx}
                  onChange={(e) => setEndIdx(Number(e.target.value) || 0)}
                />
              </label>
              <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
                <input
                  type="checkbox"
                  checked={onlyUnindexed}
                  onChange={(e) => setOnlyUnindexed(e.target.checked)}
                />
                仅索引未建卡章节（断点续跑）
              </label>
              <button className="btn btn-primary btn-sm" onClick={handleBatchIndex} disabled={indexing}>
                {indexing ? <Loader2 size={14} /> : <Sparkles size={14} />}
                {indexing ? 'L1 事件卡构建中...' : '批量构建 L1 章节事件卡'}
              </button>
              <button className="btn btn-teal btn-sm" onClick={handleBuildStages} disabled={buildingStages}>
                {buildingStages ? <Loader2 size={14} /> : <Layers size={14} />}
                {buildingStages ? 'L2 聚合中...' : '聚合 L2 阶段鸟瞰卡'}
              </button>
            </div>
          </div>

          {/* L2 阶段鸟瞰卡横排网格 */}
          {stages.length > 0 && (
            <div className="card">
              <div className="section-header">
                <div className="section-title">
                  <Layers size={16} color="#a855f7" />
                  L2 阶段鸟瞰卡（共 {stages.length} 个阶段）
                </div>
              </div>
              <div className="grid-3">
                {stages.map((st) => (
                  <div key={st.id} className="card-elevated" style={{ padding: 12 }}>
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 8,
                        marginBottom: 6,
                      }}
                    >
                      <strong style={{ fontSize: 13.5 }}>{st.title}</strong>
                      <span className="badge badge-purple mono">
                        第{st.start_chapter_idx}~{st.end_chapter_idx}章
                      </span>
                    </div>
                    {st.summary && (
                      <div style={{ fontSize: 12.5, lineHeight: 1.55, color: '#cbd5e1', marginBottom: 8 }}>
                        {st.summary}
                      </div>
                    )}
                    {st.event_threads && st.event_threads.length > 0 && (
                      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                        {st.event_threads.map((t, i) => (
                          <span key={i} className="badge badge-teal">
                            {t}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}

          <div className="split-pane">
            <div className="card" style={{ padding: 12 }}>
              <div style={{ fontSize: 12, fontWeight: 700, color: 'var(--text-muted)', marginBottom: 8 }}>
                已导入章节（共 {chapters.length} 章）
              </div>
              <div style={{ position: 'relative', marginBottom: 8 }}>
                <Search
                  size={13}
                  style={{ position: 'absolute', left: 9, top: 10, color: 'var(--text-dim)' }}
                />
                <input
                  className="input"
                  style={{ paddingLeft: 28, fontSize: 12 }}
                  value={chapterQuery}
                  onChange={(e) => {
                    setChapterQuery(e.target.value)
                    setChapterPage(1)
                  }}
                  placeholder="搜索章节标题或编号..."
                />
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6, maxHeight: 480, overflowY: 'auto' }}>
                {pagedChapters.map((ch) => (
                  <div
                    key={ch.id}
                    onClick={() => setSelectedId(ch.id)}
                    className={`project-item ${selected?.id === ch.id ? 'active' : ''}`}
                  >
                    <div className="project-item-title">
                      <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        {ch.title}
                      </span>
                      <span style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                        {ch.indexed && <span className="badge badge-teal">L1</span>}
                        <span className="badge mono">{ch.word_count}字</span>
                      </span>
                    </div>
                    {ch.summary && (
                      <div className="project-item-meta" style={{ marginTop: 6, color: '#cbd5e1', lineHeight: 1.45 }}>
                        {ch.summary}
                      </div>
                    )}
                  </div>
                ))}
              </div>
              {totalPages > 1 && (
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 10, fontSize: 12 }}>
                  <button
                    className="btn btn-sm"
                    disabled={safePage <= 1}
                    onClick={() => setChapterPage((p) => Math.max(1, p - 1))}
                  >
                    上一页
                  </button>
                  <span className="muted mono">
                    {safePage} / {totalPages}
                  </span>
                  <button
                    className="btn btn-sm"
                    disabled={safePage >= totalPages}
                    onClick={() => setChapterPage((p) => Math.min(totalPages, p + 1))}
                  >
                    下一页
                  </button>
                </div>
              )}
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

                {/* L1 章节事件卡完整字段 */}
                {(selected.indexed ||
                  selected.time_span ||
                  (selected.locations && selected.locations.length > 0) ||
                  (selected.event_threads && selected.event_threads.length > 0) ||
                  (selected.character_states && selected.character_states.length > 0) ||
                  (selected.foreshadowing && selected.foreshadowing.length > 0) ||
                  (selected.payoffs && selected.payoffs.length > 0)) && (
                  <div className="card-elevated" style={{ marginBottom: 12 }}>
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 8,
                        marginBottom: 8,
                      }}
                    >
                      <span style={{ fontSize: 12, fontWeight: 700, color: '#14b8a6' }}>
                        L1 章节事件卡
                      </span>
                      {selected.indexed && <span className="badge badge-teal">已索引</span>}
                      {selected.time_span && (
                        <span className="badge badge-purple mono">时间：{selected.time_span}</span>
                      )}
                    </div>
                    <L1Field label="地点 locations" items={selected.locations} badgeClass="badge" />
                    <L1Field label="事件线 event_threads" items={selected.event_threads} badgeClass="badge-teal" />
                    <L1Field
                      label="人物状态 character_states"
                      items={selected.character_states}
                      badgeClass="badge-purple"
                    />
                    <L1Field label="埋设伏笔 foreshadowing" items={selected.foreshadowing} badgeClass="badge-amber" />
                    <L1Field label="回收伏笔 payoffs" items={selected.payoffs} badgeClass="badge-danger" />
                  </div>
                )}

                {loadingContent && (
                  <div className="muted" style={{ fontSize: 12, marginBottom: 8 }}>
                    正在按需加载本章完整正文...
                  </div>
                )}

                <textarea
                  className="textarea"
                  rows={16}
                  value={editContent}
                  onChange={(e) => setEditContent(e.target.value)}
                  placeholder={loadingContent ? '正文加载中...' : '本章正文（按需懒加载）'}
                />
              </div>
            )}
          </div>
        </>
      )}
    </div>
  )
}
