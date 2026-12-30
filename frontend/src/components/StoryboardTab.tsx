import React, { useEffect, useState } from 'react'
import {
  Clapperboard,
  Film,
  Grid,
  Image as ImageIcon,
  List,
  Plus,
  RefreshCw,
  Save,
  Trash2,
  Volume2,
  Wand2,
  X,
} from 'lucide-react'
import { api } from '../api'
import type { Episode, MediaKind, Shot, StoryBible } from '../types'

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
  const [shotCountHint, setShotCountHint] = useState(8)
  const [extraInst, setExtraInst] = useState('')
  const [generating, setGenerating] = useState(false)
  const [adapterOverride, setAdapterOverride] = useState('')
  const [rerollingId, setRerollingId] = useState('')
  const [editingShot, setEditingShot] = useState<Shot | null>(null)
  const [savingEdit, setSavingEdit] = useState(false)

  const currentEp = episodes.find((e) => e.id === selectedEpisodeId) || episodes[0] || null

  useEffect(() => {
    if (currentEp && currentEp.id !== selectedEpisodeId) {
      onSelectEpisode(currentEp.id)
    }
  }, [currentEp?.id])

  const charNameMap = new Map(bible.characters.map((c) => [c.id, c.name]))
  const locNameMap = new Map(bible.locations.map((l) => [l.id, l.name]))

  const handleGenerateStoryboard = async () => {
    if (!currentEp) return
    setGenerating(true)
    try {
      const list = await api.generateStoryboard(projectId, currentEp.id, shotCountHint, extraInst)
      await onReloadShots()
      notify(`已为第 ${currentEp.number} 集生成 ${list.length} 个专业分镜镜头`)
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

  const handleRenderShot = async (shot: Shot, kind: MediaKind) => {
    try {
      await api.submitJob(projectId, {
        target_type: 'shot',
        target_id: shot.id,
        kind,
        adapter: adapterOverride || undefined,
      })
      notify(`已提交分镜 ${shot.shot_code} 的 ${kind.toUpperCase()} 异步渲染任务`)
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const handleBatchRender = async (kind: MediaKind) => {
    if (!currentEp) return
    try {
      const res = await api.submitBatchJobs(projectId, currentEp.id, kind, adapterOverride || undefined)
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

  const totalSec = shots.reduce((acc, s) => acc + (s.duration_sec || 0), 0)

  if (!currentEp) {
    return <div className="empty-state">请先在「分集剧本」中生成至少一集剧本，再进入分镜看板拆解镜头。</div>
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
              style={{ width: 230, marginLeft: 8, padding: '6px 10px' }}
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
          </div>

          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button
              className={`btn btn-sm ${viewMode === 'cards' ? 'btn-primary' : ''}`}
              onClick={() => setViewMode('cards')}
            >
              <Grid size={13} /> 卡片视图
            </button>
            <button
              className={`btn btn-sm ${viewMode === 'table' ? 'btn-primary' : ''}`}
              onClick={() => setViewMode('table')}
            >
              <List size={13} /> 表格视图
            </button>
            <button className="btn btn-sm" onClick={handleAddBlankShot}>
              <Plus size={13} /> 手动加镜
            </button>
          </div>
        </div>

        <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'center', marginBottom: 12 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12.5 }}>
            <span className="muted">目标镜数</span>
            <input
              className="input mono"
              type="number"
              style={{ width: 68, padding: '5px 8px' }}
              value={shotCountHint}
              onChange={(e) => setShotCountHint(Number(e.target.value) || 8)}
            />
          </div>
          <input
            className="input"
            style={{ flex: 1, minWidth: 220 }}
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
                style={{ width: 220, padding: '5px 10px', fontSize: 12 }}
                value={adapterOverride}
                onChange={(e) => setAdapterOverride(e.target.value)}
              >
                <option value="">跟随系统默认配置</option>
                <option value="mock">本地电影级 Mock（零成本秒出预览）</option>
                <option value="openai_compat">SuperCoding / OpenAI 实时生成</option>
                <option value="webhook">外部 Webhook 适配器</option>
              </select>
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button className="btn btn-teal btn-sm" onClick={() => handleBatchRender('image')}>
                <ImageIcon size={13} /> 批量生成整集分镜图
              </button>
              <button className="btn btn-sm" onClick={() => handleBatchRender('video')}>
                <Film size={13} /> 批量生成动态视频预览
              </button>
              <button className="btn btn-sm" onClick={() => handleBatchRender('tts')}>
                <Volume2 size={13} /> 批量生成台词配音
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
            return (
              <div key={shot.id} className="shot-card">
                <div className="shot-preview">
                  {shot.selected_image_url ? (
                    <img src={shot.selected_image_url} alt={shot.shot_code} />
                  ) : (
                    <div className="muted" style={{ fontSize: 12, textAlign: 'center', padding: 16 }}>
                      尚未生成分镜画面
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
                    {shot.status}
                  </span>
                </div>

                <div style={{ padding: 13, display: 'flex', flexDirection: 'column', gap: 8, flex: 1 }}>
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                    <span className="badge badge-amber">{shot.shot_size}</span>
                    <span className="badge badge-purple">{shot.camera_angle}</span>
                    <span className="badge badge-teal">{shot.camera_movement}</span>
                    {shot.location_id && locNameMap.get(shot.location_id) && (
                      <span className="badge">场景：{locNameMap.get(shot.location_id)}</span>
                    )}
                  </div>

                  <div style={{ fontSize: 13, lineHeight: 1.55 }}>{shot.visual_desc}</div>

                  {(shot.character_ids || []).length > 0 && (
                    <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
                      {(shot.character_ids || []).map((cid) => (
                        <span key={cid} className="badge">
                          角色：{charNameMap.get(cid) || cid}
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

                  {shot.audio_url && (
                    <audio controls src={shot.audio_url} style={{ width: '100%', height: 30 }} />
                  )}

                  {shot.video_url && (
                    <div style={{ fontSize: 11.5, color: '#5eead4' }}>
                      🎬 已生成视频预览：
                      <a href={shot.video_url} target="_blank" rel="noreferrer" style={{ color: '#fbbf24', marginLeft: 4 }}>
                        新窗口查看
                      </a>
                    </div>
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
                    <button className="btn btn-sm" onClick={() => handleRenderShot(shot, 'video')}>
                      <Film size={12} /> 视频
                    </button>
                    <button className="btn btn-sm" onClick={() => handleRenderShot(shot, 'tts')}>
                      <Volume2 size={12} /> 配音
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
                <th>时长</th>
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
                  <td className="mono">{shot.duration_sec}s</td>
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
              <label className="label">生图提示词 (Image Prompt)</label>
              <textarea
                className="textarea mono"
                rows={3}
                value={editingShot.image_prompt}
                onChange={(e) => setEditingShot({ ...editingShot, image_prompt: e.target.value })}
              />
            </div>
            <div style={{ marginBottom: 14 }}>
              <label className="label">图生视频运镜提示词 (Video Prompt)</label>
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
    </div>
  )
}
