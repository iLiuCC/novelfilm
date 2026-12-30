import React, { useEffect, useState } from 'react'
import {
  AlertTriangle,
  Clapperboard,
  Film,
  Grid,
  Image as ImageIcon,
  List,
  Play,
  Plus,
  RefreshCw,
  Save,
  Scissors,
  Trash2,
  Upload,
  Volume2,
  Wand2,
  X,
} from 'lucide-react'
import { api } from '../api'
import type { Episode, MediaKind, Shot, StoryBible } from '../types'
import { AnimaticPlayerModal } from './AnimaticPlayerModal'

interface Props {
  projectId: string
  episodes: Episode[]
  bible: StoryBible
  selectedEpisodeId: string
  onSelectEpisode: (id: string) => void
  shots: Shot[]
  onReloadShots: () => Promise<void>
  notify: (msg: string, isErr?: boolean) => void
}

function isPlayableVideo(url?: string): boolean {
  if (!url) return false
  const clean = url.split('?')[0].split('#')[0].toLowerCase()
  return clean.endsWith('.mp4') || clean.endsWith('.webm')
}

export const StoryboardTab: React.FC<Props> = ({
  projectId,
  episodes,
  bible,
  selectedEpisodeId,
  onSelectEpisode,
  shots,
  onReloadShots,
  notify,
}) => {
  const [viewMode, setViewMode] = useState<'cards' | 'table'>('cards')
  const [byScene, setByScene] = useState(true)
  const [shotCountHint, setShotCountHint] = useState(8)
  const [shotsPerScene, setShotsPerScene] = useState(5)
  const [extraInst, setExtraInst] = useState('')
  const [generating, setGenerating] = useState(false)
  const [adapterOverride, setAdapterOverride] = useState('')
  const [rerollingId, setRerollingId] = useState('')
  const [splittingId, setSplittingId] = useState('')
  const [uploadingId, setUploadingId] = useState('')
  const [editingShot, setEditingShot] = useState<Shot | null>(null)
  const [savingEdit, setSavingEdit] = useState(false)
  const [animaticOpen, setAnimaticOpen] = useState(false)

  const currentEp = episodes.find((e) => e.id === selectedEpisodeId) || episodes[0] || null

  useEffect(() => {
    if (currentEp && currentEp.id !== selectedEpisodeId) {
      onSelectEpisode(currentEp.id)
    }
  }, [currentEp?.id])

  const charNameMap = new Map(bible.characters.map((c) => [c.id, c.name]))
  const locNameMap = new Map(bible.locations.map((l) => [l.id, l.name]))
  const allLooks = bible.characters.flatMap((c) =>
    (c.looks || []).map((lk) => ({ ...lk, charName: c.name })),
  )
  const lookNameMap = new Map(allLooks.map((lk) => [lk.id, `${lk.charName}·${lk.name}`]))

  const handleGenerateStoryboard = async () => {
    if (!currentEp) return
    setGenerating(true)
    try {
      const list = await api.generateStoryboard(
        projectId,
        currentEp.id,
        shotCountHint,
        extraInst,
        byScene,
        shotsPerScene,
      )
      await onReloadShots()
      notify(
        `已为第 ${currentEp.number} 集生成 ${list.length} 个专业分镜镜头（${byScene ? '按场次逐场拆镜' : '整集拆镜'}）`,
      )
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setGenerating(false)
    }
  }

  const handleAddBlankShot = async () => {
    if (!currentEp) return
    try {
      const order = shots.length + 1
      await api.createShot(projectId, currentEp.id, {
        order,
        shot_code: `E${String(currentEp.number).padStart(2, '0')}-S${String(order).padStart(2, '0')}`,
        shot_size: '中景',
        camera_angle: '平视',
        camera_movement: '推镜',
        duration_sec: 4,
        visual_desc: '请填写该镜头画面描述',
        image_prompt: 'Cinematic film still, dramatic lighting',
        video_prompt: 'Smooth slow push-in camera movement',
      })
      await onReloadShots()
      notify('已新增空白分镜')
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const handleRenderShot = async (
    shot: Shot,
    kind: MediaKind,
    params?: Record<string, unknown>,
  ) => {
    try {
      // Respect Windows TTS when user selects windows_tts or leaves adapter default for TTS
      let effAdapter = adapterOverride || undefined
      if (kind === 'image' && effAdapter === 'windows_tts') effAdapter = undefined
      if (kind === 'video' && effAdapter === 'windows_tts') effAdapter = undefined
      await api.submitJob(projectId, {
        target_type: 'shot',
        target_id: shot.id,
        kind,
        adapter: effAdapter,
        params,
      })
      notify(
        `已提交分镜 ${shot.shot_code}${params?.frame === 'end' ? '(尾帧)' : ''} 的 ${kind.toUpperCase()} 异步渲染任务`,
      )
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const handleBatchRender = async (kind: MediaKind) => {
    if (!currentEp) return
    try {
      let effAdapter = adapterOverride || undefined
      if (kind !== 'tts' && effAdapter === 'windows_tts') effAdapter = undefined
      const res = await api.submitBatchJobs(projectId, currentEp.id, kind, effAdapter)
      if (res.count === 0) {
        notify(`本集所有需要生成的 ${kind.toUpperCase()} 镜头均已就绪`)
      } else {
        notify(`已批量提交 ${res.count} 个 ${kind.toUpperCase()} 异步渲染任务`)
      }
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const handleReroll = async (shot: Shot) => {
    setRerollingId(shot.id)
    try {
      await api.rerollShot(projectId, shot.id, '升级视觉张力、运镜构图与中英文生图/视频 Prompt')
      await onReloadShots()
      notify(`分镜 ${shot.shot_code} 已完成 AI 重新设计`)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setRerollingId('')
    }
  }

  const handleSplitShot = async (shot: Shot) => {
    setSplittingId(shot.id)
    try {
      const list = await api.splitShot(
        projectId,
        shot.id,
        2,
        '将过载的动作与台词拆分为 2 个 3~5 秒、单镜单动作的紧凑电影镜头',
      )
      await onReloadShots()
      notify(`分镜 ${shot.shot_code} 已智能拆分为 2 镜，当前全集共 ${list.length} 镜`)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSplittingId('')
    }
  }

  const handleUploadAsset = async (
    shot: Shot,
    e: React.ChangeEvent<HTMLInputElement>,
    forceSlot?: 'image' | 'end_frame' | 'video' | 'audio',
  ) => {
    const file = e.target.files?.[0]
    if (!file) return
    e.target.value = ''
    let slot: 'image' | 'end_frame' | 'video' | 'audio' = forceSlot || 'image'
    if (!forceSlot) {
      if (file.type.startsWith('video/') || /\.(mp4|webm|mov)$/i.test(file.name)) {
        slot = 'video'
      } else if (file.type.startsWith('audio/') || /\.(mp3|wav|ogg|m4a)$/i.test(file.name)) {
        slot = 'audio'
      } else {
        slot = 'image'
      }
    }
    setUploadingId(shot.id)
    try {
      await api.uploadShotAsset(projectId, shot.id, file, slot)
      await onReloadShots()
      notify(`已为分镜 ${shot.shot_code} 上传本地 ${slot === 'video' ? 'MP4 视频' : slot === 'audio' ? '音频' : slot === 'end_frame' ? '尾帧图' : '分镜图'}`)
    } catch (err) {
      notify((err as Error).message, true)
    } finally {
      setUploadingId('')
    }
  }

  const handleSelectAssetVersion = async (shot: Shot, assetId: string, url: string) => {
    try {
      await api.updateShot(projectId, {
        ...shot,
        selected_asset_id: assetId,
        selected_image_url: url,
      })
      await onReloadShots()
      notify(`分镜 ${shot.shot_code} 已切换主封面版本`)
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const handleSaveEdit = async () => {
    if (!editingShot) return
    setSavingEdit(true)
    try {
      await api.updateShot(projectId, editingShot)
      setEditingShot(null)
      await onReloadShots()
      notify('分镜详情已保存')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSavingEdit(false)
    }
  }

  const handleDeleteShot = async (shotId: string) => {
    try {
      await api.deleteShot(projectId, shotId)
      await onReloadShots()
      notify('已删除分镜')
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const toggleEditLook = (lookId: string) => {
    if (!editingShot) return
    const cur = editingShot.character_look_ids || []
    const next = cur.includes(lookId) ? cur.filter((id) => id !== lookId) : [...cur, lookId]
    setEditingShot({ ...editingShot, character_look_ids: next })
  }

  const totalSec = shots.reduce((acc, s) => acc + (s.duration_sec || 0), 0)
  const overloadedCount = shots.filter((s) => (s.timing_warnings || []).length > 0).length

  if (!currentEp) {
    return <div className="empty-state">请先在「3. 小章节剧本与账本」中生成至少一集剧本，再进入分镜看板拆解镜头。</div>
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div className="card">
        <div className="section-header">
          <div className="section-title">
            <Clapperboard size={17} color="#f59e0b" />
            分镜看板（Storyboard）
            <select
              className="select"
              style={{ width: 220, marginLeft: 8, padding: '6px 10px' }}
              value={currentEp.id}
              onChange={(e) => onSelectEpisode(e.target.value)}
            >
              {episodes.map((ep) => (
                <option key={ep.id} value={ep.id}>
                  第 {ep.number} 集 · {ep.title}
                </option>
              ))}
            </select>
            <span className="badge badge-amber mono">
              {shots.length} 镜 · 总计 {totalSec.toFixed(1)}s
            </span>
            {overloadedCount > 0 && (
              <span className="badge badge-danger">
                <AlertTriangle size={11} /> {overloadedCount} 镜节奏超载建议拆镜
              </span>
            )}
          </div>

          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            {shots.length > 0 && (
              <button className="btn btn-primary btn-sm" onClick={() => setAnimaticOpen(true)}>
                <Play size={13} /> 全集动态连播预览（Animatic）
              </button>
            )}
            <button
              className={`btn btn-sm ${viewMode === 'cards' ? 'btn-teal' : ''}`}
              onClick={() => setViewMode('cards')}
            >
              <Grid size={13} /> 卡片
            </button>
            <button
              className={`btn btn-sm ${viewMode === 'table' ? 'btn-teal' : ''}`}
              onClick={() => setViewMode('table')}
            >
              <List size={13} /> 表格
            </button>
            <button className="btn btn-sm" onClick={handleAddBlankShot}>
              <Plus size={13} /> 手动加镜
            </button>
          </div>
        </div>

        <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'center', marginBottom: 12 }}>
          <label
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 6,
              fontSize: 12.5,
              cursor: 'pointer',
              padding: '5px 10px',
              borderRadius: 6,
              background: byScene ? 'var(--teal-soft)' : 'var(--bg-elevated)',
              border: '1px solid var(--border)',
              color: byScene ? '#5eead4' : 'var(--text-muted)',
            }}
          >
            <input type="checkbox" checked={byScene} onChange={(e) => setByScene(e.target.checked)} />
            按场次逐场拆镜（凑足完整时长，推荐）
          </label>
          {byScene ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12.5 }}>
              <span className="muted">每场镜数</span>
              <input
                className="input mono"
                type="number"
                style={{ width: 64, padding: '5px 8px' }}
                value={shotsPerScene}
                onChange={(e) => setShotsPerScene(Number(e.target.value) || 5)}
              />
            </div>
          ) : (
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12.5 }}>
              <span className="muted">整集镜数</span>
              <input
                className="input mono"
                type="number"
                style={{ width: 64, padding: '5px 8px' }}
                value={shotCountHint}
                onChange={(e) => setShotCountHint(Number(e.target.value) || 8)}
              />
            </div>
          )}
          <input
            className="input"
            style={{ flex: 1, minWidth: 200 }}
            value={extraInst}
            onChange={(e) => setExtraInst(e.target.value)}
            placeholder="导演分镜要求（可选，例如：多用特写与低角度仰拍增强悬疑压迫感）"
          />
          <button className="btn btn-primary" onClick={handleGenerateStoryboard} disabled={generating}>
            <Wand2 size={14} /> {generating ? 'AI 拆解分镜中...' : 'AI 一键拆解分镜表'}
          </button>
        </div>

        {/* Batch Render Toolbar */}
        {shots.length > 0 && (
          <div
            className="card-elevated"
            style={{ display: 'flex', gap: 10, alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap' }}
          >
            <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
              <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--text-muted)' }}>渲染适配器：</span>
              <select
                className="select"
                style={{ width: 255, padding: '5px 10px', fontSize: 12 }}
                value={adapterOverride}
                onChange={(e) => setAdapterOverride(e.target.value)}
              >
                <option value="">跟随系统默认（配音已默认 Windows 真中文人声）</option>
                <option value="windows_tts">Windows 本机中文语音（免费真实人声配音）</option>
                <option value="mock">本地电影级 Mock（零成本秒出分镜卡）</option>
                <option value="openai_compat">OpenAI 兼容生图（硅基流动/智谱/SuperCoding）</option>
                <option value="webhook">外部 Webhook（即梦/可灵/ComfyUI）</option>
              </select>
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button className="btn btn-teal btn-sm" onClick={() => handleBatchRender('image')}>
                <ImageIcon size={13} /> 批量生成分镜图
              </button>
              <button className="btn btn-sm" onClick={() => handleBatchRender('tts')}>
                <Volume2 size={13} /> 批量生成真实中文配音
              </button>
              <button className="btn btn-sm" onClick={() => handleBatchRender('video')}>
                <Film size={13} /> 批量提交视频任务
              </button>
            </div>
          </div>
        )}
      </div>

      {shots.length === 0 ? (
        <div className="empty-state">本集尚未拆解分镜，点击上方「AI 一键拆解分镜表」即可自动生成景别、运镜与中英文视觉 Prompt。</div>
      ) : viewMode === 'cards' ? (
        <div className="grid-3">
          {shots.map((shot) => {
            const imgVersions = (shot.asset_history || []).filter((a) => a.kind === 'image')
            const hasMP4 = isPlayableVideo(shot.video_url)
            const warnings = shot.timing_warnings || []
            return (
              <div key={shot.id} className="shot-card">
                <div className="shot-preview">
                  {hasMP4 ? (
                    <video
                      controls
                      src={shot.video_url}
                      poster={shot.selected_image_url}
                      style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                    />
                  ) : shot.selected_image_url ? (
                    <img src={shot.selected_image_url} alt={shot.shot_code} />
                  ) : (
                    <div className="muted" style={{ fontSize: 12, textAlign: 'center', padding: 16 }}>
                      尚未生成分镜画面（可点击下方生图或上传本地图/MP4）
                    </div>
                  )}
                  <span className="shot-code-chip">
                    {shot.shot_code} · {shot.duration_sec}s
                  </span>
                  <span
                    className={`badge ${
                      shot.status === 'ready'
                        ? 'badge-teal'
                        : shot.status === 'rendering'
                        ? 'badge-amber'
                        : shot.status === 'failed'
                        ? 'badge-danger'
                        : ''
                    }`}
                    style={{ position: 'absolute', top: 8, right: 8 }}
                  >
                    {hasMP4 ? 'MP4就绪' : shot.status}
                  </span>
                </div>

                <div style={{ padding: 13, display: 'flex', flexDirection: 'column', gap: 8, flex: 1 }}>
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                    <span className="badge badge-amber">{shot.shot_size}</span>
                    <span className="badge badge-purple">{shot.camera_angle}</span>
                    <span className="badge badge-teal">{shot.camera_movement}</span>
                    {shot.estimated_speech_sec ? (
                      <span className="badge mono">口播约 {shot.estimated_speech_sec}s</span>
                    ) : null}
                    {shot.location_id && locNameMap.get(shot.location_id) && (
                      <span className="badge">场景：{locNameMap.get(shot.location_id)}</span>
                    )}
                  </div>

                  {/* ShotTimingEngine Warning Banner + 1-Click Split */}
                  {warnings.length > 0 && (
                    <div
                      className="card-elevated"
                      style={{
                        padding: '8px 10px',
                        borderColor: 'rgba(239, 68, 68, 0.45)',
                        background: 'rgba(239, 68, 68, 0.08)',
                        fontSize: 11.5,
                        color: '#fecaca',
                      }}
                    >
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6, marginBottom: 4 }}>
                        <strong style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                          <AlertTriangle size={12} /> 节奏红灯校验
                        </strong>
                        <button
                          className="btn btn-primary btn-sm"
                          style={{ padding: '2px 8px', fontSize: 11 }}
                          onClick={() => handleSplitShot(shot)}
                          disabled={splittingId === shot.id}
                        >
                          <Scissors size={11} /> {splittingId === shot.id ? '拆镜中...' : '智能 1 拆 2'}
                        </button>
                      </div>
                      {warnings.map((w, i) => (
                        <div key={i} style={{ lineHeight: 1.45 }}>• {w}</div>
                      ))}
                    </div>
                  )}

                  <div style={{ fontSize: 13, lineHeight: 1.55 }}>{shot.visual_desc}</div>

                  {((shot.character_ids || []).length > 0 || (shot.character_look_ids || []).length > 0) && (
                    <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
                      {(shot.character_ids || []).map((cid) => (
                        <span key={cid} className="badge">
                          角色：{charNameMap.get(cid) || cid}
                        </span>
                      ))}
                      {(shot.character_look_ids || []).map((lid) => (
                        <span key={lid} className="badge badge-amber">
                          造型：{lookNameMap.get(lid) || lid}
                        </span>
                      ))}
                    </div>
                  )}

                  {(shot.dialogue || shot.voiceover) && (
                    <div className="card-elevated" style={{ padding: '8px 10px', fontSize: 12 }}>
                      {shot.dialogue && <div>💬 {shot.dialogue}</div>}
                      {shot.voiceover && <div className="muted">🎙️ {shot.voiceover}</div>}
                    </div>
                  )}

                  {/* End Frame Preview */}
                  {(shot.end_frame_prompt || shot.end_frame_url) && (
                    <div className="card-elevated" style={{ padding: '7px 9px', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                      <div style={{ fontSize: 11.5, color: '#cbd5e1', minWidth: 0 }}>
                        <strong>尾帧控制：</strong>
                        {shot.end_frame_url ? (
                          <a href={shot.end_frame_url} target="_blank" rel="noreferrer" style={{ color: '#5eead4' }}>
                            已生成（点击查看）
                          </a>
                        ) : (
                          <span className="muted">已配置尾帧 Prompt</span>
                        )}
                      </div>
                      <button
                        className="btn btn-sm"
                        style={{ padding: '2px 8px', fontSize: 11 }}
                        onClick={() => handleRenderShot(shot, 'image', { frame: 'end' })}
                      >
                        生成尾帧
                      </button>
                    </div>
                  )}

                  {shot.audio_url && (
                    <audio controls src={shot.audio_url} style={{ width: '100%', height: 30 }} />
                  )}

                  {imgVersions.length > 1 && (
                    <div style={{ display: 'flex', gap: 6, alignItems: 'center', flexWrap: 'wrap' }}>
                      <span className="muted" style={{ fontSize: 11 }}>抽卡版本：</span>
                      {imgVersions.slice(0, 5).map((v, i) => (
                        <button
                          key={v.id}
                          className={`btn btn-sm ${shot.selected_asset_id === v.id ? 'btn-primary' : ''}`}
                          style={{ padding: '2px 7px', fontSize: 11 }}
                          onClick={() => handleSelectAssetVersion(shot, v.id, v.url)}
                        >
                          V{imgVersions.length - i}
                        </button>
                      ))}
                    </div>
                  )}

                  <div style={{ marginTop: 'auto', paddingTop: 8, borderTop: '1px solid var(--border)', display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                    <button className="btn btn-teal btn-sm" onClick={() => handleRenderShot(shot, 'image')}>
                      <ImageIcon size={12} /> 生图
                    </button>
                    <button className="btn btn-sm" onClick={() => handleRenderShot(shot, 'tts')}>
                      <Volume2 size={12} /> 配音
                    </button>
                    <label className="btn btn-sm" style={{ cursor: 'pointer' }}>
                      <Upload size={12} /> {uploadingId === shot.id ? '上传中...' : '上传图/MP4'}
                      <input
                        type="file"
                        accept="image/*,video/mp4,video/webm,audio/*"
                        hidden
                        onChange={(e) => handleUploadAsset(shot, e)}
                      />
                    </label>
                    <button
                      className="btn btn-sm"
                      onClick={() => handleSplitShot(shot)}
                      disabled={splittingId === shot.id}
                      title="将该镜智能拆分为 2 个短镜头"
                    >
                      <Scissors size={12} /> 拆镜
                    </button>
                    <button
                      className="btn btn-sm"
                      onClick={() => handleReroll(shot)}
                      disabled={rerollingId === shot.id}
                    >
                      <RefreshCw size={12} className={rerollingId === shot.id ? 'spin' : ''} /> 重设计
                    </button>
                    <button className="btn btn-sm" onClick={() => setEditingShot(shot)}>
                      编辑
                    </button>
                    <button className="btn btn-danger btn-sm" onClick={() => handleDeleteShot(shot.id)}>
                      <Trash2 size={12} />
                    </button>
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      ) : (
        <div className="table-wrap">
          <table className="studio-table">
            <thead>
              <tr>
                <th>镜号</th>
                <th>预览</th>
                <th>景别/运镜</th>
                <th>时长 & 校验</th>
                <th>画面描述 & 台词</th>
                <th>生图 / 视频 Prompt</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {shots.map((shot) => (
                <tr key={shot.id}>
                  <td className="mono" style={{ fontWeight: 700, color: '#fbbf24', whiteSpace: 'nowrap' }}>
                    {shot.shot_code}
                  </td>
                  <td style={{ width: 130 }}>
                    {shot.selected_image_url ? (
                      <img
                        src={shot.selected_image_url}
                        alt={shot.shot_code}
                        style={{ width: 120, height: 68, objectFit: 'cover', borderRadius: 4 }}
                      />
                    ) : (
                      <span className="muted">未生成</span>
                    )}
                  </td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    <div>{shot.shot_size} / {shot.camera_angle}</div>
                    <div className="muted">{shot.camera_movement}</div>
                  </td>
                  <td className="mono">
                    <div>{shot.duration_sec}s</div>
                    {(shot.timing_warnings || []).length > 0 && (
                      <span className="badge badge-danger">超载</span>
                    )}
                  </td>
                  <td style={{ minWidth: 220 }}>
                    <div>{shot.visual_desc}</div>
                    {shot.dialogue && <div className="muted" style={{ marginTop: 4 }}>台词：{shot.dialogue}</div>}
                  </td>
                  <td className="mono" style={{ fontSize: 11, color: '#cbd5e1', minWidth: 260 }}>
                    <div>IMG: {shot.image_prompt}</div>
                    <div className="muted" style={{ marginTop: 4 }}>VID: {shot.video_prompt}</div>
                  </td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    <div style={{ display: 'flex', gap: 5 }}>
                      <button className="btn btn-teal btn-sm" onClick={() => handleRenderShot(shot, 'image')}>
                        生图
                      </button>
                      <button className="btn btn-sm" onClick={() => handleSplitShot(shot)}>
                        拆镜
                      </button>
                      <button className="btn btn-sm" onClick={() => setEditingShot(shot)}>
                        编辑
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Shot Editor Modal */}
      {editingShot && (
        <div className="modal-backdrop" onClick={() => setEditingShot(null)}>
          <div className="modal-box" onClick={(e) => e.stopPropagation()}>
            <div className="section-header">
              <div className="section-title">编辑分镜 · {editingShot.shot_code}</div>
              <button className="btn btn-sm" onClick={() => setEditingShot(null)}>
                <X size={14} /> 关闭
              </button>
            </div>
            <div className="grid-2" style={{ marginBottom: 12 }}>
              <div>
                <label className="label">景别</label>
                <input
                  className="input"
                  value={editingShot.shot_size}
                  onChange={(e) => setEditingShot({ ...editingShot, shot_size: e.target.value })}
                />
              </div>
              <div>
                <label className="label">视角 / 运镜 / 时长(秒)</label>
                <div style={{ display: 'flex', gap: 6 }}>
                  <input
                    className="input"
                    value={editingShot.camera_angle}
                    onChange={(e) => setEditingShot({ ...editingShot, camera_angle: e.target.value })}
                  />
                  <input
                    className="input"
                    value={editingShot.camera_movement}
                    onChange={(e) => setEditingShot({ ...editingShot, camera_movement: e.target.value })}
                  />
                  <input
                    className="input mono"
                    type="number"
                    style={{ width: 80 }}
                    value={editingShot.duration_sec}
                    onChange={(e) =>
                      setEditingShot({ ...editingShot, duration_sec: Number(e.target.value) || 4 })
                    }
                  />
                </div>
              </div>
            </div>

            {allLooks.length > 0 && (
              <div style={{ marginBottom: 10 }}>
                <label className="label">绑定角色造型变体（防换装穿帮）</label>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                  {allLooks.map((lk) => {
                    const checked = (editingShot.character_look_ids || []).includes(lk.id)
                    return (
                      <button
                        key={lk.id}
                        type="button"
                        className={`btn btn-sm ${checked ? 'btn-primary' : ''}`}
                        onClick={() => toggleEditLook(lk.id)}
                      >
                        {lk.charName} · {lk.name}
                      </button>
                    )
                  })}
                </div>
              </div>
            )}

            <div style={{ marginBottom: 10 }}>
              <label className="label">中文画面描述</label>
              <textarea
                className="textarea"
                rows={3}
                value={editingShot.visual_desc}
                onChange={(e) => setEditingShot({ ...editingShot, visual_desc: e.target.value })}
              />
            </div>
            <div className="grid-2" style={{ marginBottom: 10 }}>
              <div>
                <label className="label">台词</label>
                <input
                  className="input"
                  value={editingShot.dialogue || ''}
                  onChange={(e) => setEditingShot({ ...editingShot, dialogue: e.target.value })}
                />
              </div>
              <div>
                <label className="label">音效 / BGM</label>
                <input
                  className="input"
                  value={editingShot.audio_sfx || ''}
                  onChange={(e) => setEditingShot({ ...editingShot, audio_sfx: e.target.value })}
                />
              </div>
            </div>
            <div style={{ marginBottom: 10 }}>
              <label className="label">首帧生图提示词 (Start Frame Image Prompt)</label>
              <textarea
                className="textarea mono"
                rows={3}
                value={editingShot.image_prompt}
                onChange={(e) => setEditingShot({ ...editingShot, image_prompt: e.target.value })}
              />
            </div>
            <div style={{ marginBottom: 10 }}>
              <label className="label">尾帧提示词 (End Frame Prompt，大幅动作/转场可选)</label>
              <textarea
                className="textarea mono"
                rows={2}
                value={editingShot.end_frame_prompt || ''}
                onChange={(e) => setEditingShot({ ...editingShot, end_frame_prompt: e.target.value })}
                placeholder="留空则仅生成单帧；填写后可单独生成尾帧供首尾帧视频模型控制"
              />
            </div>
            <div style={{ marginBottom: 14 }}>
              <label className="label">纯动态图生视频提示词 (Motion-Only Video Prompt)</label>
              <textarea
                className="textarea mono"
                rows={2}
                value={editingShot.video_prompt}
                onChange={(e) => setEditingShot({ ...editingShot, video_prompt: e.target.value })}
              />
            </div>
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
              <button className="btn" onClick={() => setEditingShot(null)}>
                取消
              </button>
              <button className="btn btn-primary" onClick={handleSaveEdit} disabled={savingEdit}>
                <Save size={14} /> {savingEdit ? '保存中...' : '保存修改'}
              </button>
            </div>
          </div>
        </div>
      )}

      <AnimaticPlayerModal
        open={animaticOpen}
        episodeTitle={`第 ${currentEp.number} 集 · ${currentEp.title}`}
        shots={shots}
        onClose={() => setAnimaticOpen(false)}
      />
    </div>
  )
}
