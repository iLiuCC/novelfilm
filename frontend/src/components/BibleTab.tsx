import React, { useEffect, useRef, useState } from 'react'
import {
  AlertTriangle,
  Image as ImageIcon,
  Lock,
  MapPin,
  Plus,
  Save,
  ScanSearch,
  Sparkles,
  Trash2,
  Unlock,
  Upload,
  Users,
  Wand2,
} from 'lucide-react'
import { api } from '../api'
import type { AssetDiffResult, CharacterCard, CharacterLook, LocationCard, StoryBible } from '../types'

interface Props {
  projectId: string
  bible: StoryBible
  onReload: () => Promise<void>
  notify: (msg: string, isErr?: boolean) => void
}

export const BibleTab: React.FC<Props> = ({ projectId, bible, onReload, notify }) => {
  const [draft, setDraft] = useState<StoryBible>(bible)
  const [extracting, setExtracting] = useState(false)
  const [saving, setSaving] = useState(false)
  const [imgAdapter, setImgAdapter] = useState<string>('')
  const [diff, setDiff] = useState<AssetDiffResult | null>(null)
  const [scanning, setScanning] = useState(false)
  const [uploadingKey, setUploadingKey] = useState<string>('')
  const [dirty, setDirty] = useState(false)

  // 本地文件选择器：记录当前上传目标（角色主图 / 场景主图 / 角色造型图）
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const uploadTargetRef = useRef<{
    targetType: 'character' | 'location'
    targetId: string
    lookId?: string
  } | null>(null)

  useEffect(() => {
    setDraft(bible)
    setDirty(false)
  }, [bible])

  const patchDraft = (patch: Partial<StoryBible>) => {
    setDraft((prev) => ({ ...prev, ...patch }))
    setDirty(true)
  }

  const handleExtract = async () => {
    setExtracting(true)
    try {
      const updated = await api.extractBible(projectId, [])
      setDraft(updated)
      setDirty(false)
      await onReload()
      notify('Story Bible 已重新抽取合并（所有锁定卡片已原样保留）')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setExtracting(false)
    }
  }

  const handleSave = async () => {
    setSaving(true)
    try {
      const saved = await api.updateBible(projectId, draft)
      setDraft(saved)
      setDirty(false)
      await onReload()
      notify('Story Bible 设定库已保存')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSaving(false)
    }
  }

  /** 扫描剧本（已生成分集）中尚未入库的角色 / 场景 */
  const handleScanDiff = async () => {
    setScanning(true)
    try {
      const res = await api.getBibleDiff(projectId)
      setDiff(res)
      const total = (res.missing_characters?.length || 0) + (res.missing_locations?.length || 0)
      if (total === 0) {
        notify(`已扫描 ${res.total_episodes} 集剧本，未发现缺失的角色或场景`)
      } else {
        notify(
          `已扫描 ${res.total_episodes} 集剧本：缺失 ${res.missing_characters?.length || 0} 个角色、${
            res.missing_locations?.length || 0
          } 个场景`,
        )
      }
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setScanning(false)
    }
  }

  const handleRenderTarget = async (targetType: 'character' | 'location', targetId: string, prompt?: string) => {
    try {
      await api.submitJob(projectId, {
        target_type: targetType,
        target_id: targetId,
        kind: 'image',
        adapter: imgAdapter || undefined,
        prompt,
      })
      notify(`已提交${targetType === 'character' ? '角色定妆照' : '场景概念图'}异步渲染任务`)
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  /** 提交单个造型（Look）的定妆图渲染任务 */
  const handleRenderLook = async (ch: CharacterCard, lk: CharacterLook) => {
    try {
      await api.submitJob(projectId, {
        target_type: 'character',
        target_id: ch.id,
        kind: 'image',
        adapter: imgAdapter || undefined,
        prompt: lk.visual_prompt || ch.visual_prompt || '',
        params: { look_id: lk.id },
      })
      notify(`已提交「${ch.name} · ${lk.name || '造型'}」定妆图渲染任务`)
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  /** 打开本地文件选择器（角色主图 / 场景主图 / 造型图共用） */
  const pickLocalFile = (
    targetType: 'character' | 'location',
    targetId: string,
    lookId?: string,
  ) => {
    uploadTargetRef.current = { targetType, targetId, lookId }
    if (fileInputRef.current) {
      fileInputRef.current.value = ''
      fileInputRef.current.click()
    }
  }

  const handleFilePicked = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    const target = uploadTargetRef.current
    if (!file || !target) return
    const key = `${target.targetType}:${target.targetId}:${target.lookId || 'main'}`
    setUploadingKey(key)
    try {
      const res = await api.uploadBibleAsset(
        projectId,
        target.targetType,
        target.targetId,
        file,
        target.lookId,
      )
      if (res.bible) {
        setDraft(res.bible)
        setDirty(false)
      }
      await onReload()
      notify(
        target.lookId
          ? '造型定妆图已上传并绑定'
          : `${target.targetType === 'character' ? '角色定妆照' : '场景概念图'}已上传并绑定`,
      )
    } catch (err) {
      notify((err as Error).message, true)
    } finally {
      setUploadingKey('')
      uploadTargetRef.current = null
    }
  }

  const updateChar = (idx: number, patch: Partial<CharacterCard>) => {
    const next = [...draft.characters]
    next[idx] = { ...next[idx], ...patch }
    patchDraft({ characters: next })
  }

  const updateLoc = (idx: number, patch: Partial<LocationCard>) => {
    const next = [...draft.locations]
    next[idx] = { ...next[idx], ...patch }
    patchDraft({ locations: next })
  }

  const addCharacter = () => {
    patchDraft({
      characters: [
        ...draft.characters,
        {
          id: `char_${Date.now()}`,
          name: '新角色',
          role: 'supporting',
          personality: '',
          appearance: '',
          costume: '',
          visual_prompt: '',
          looks: [],
          locked: false,
        },
      ],
    })
  }

  const addLocation = () => {
    patchDraft({
      locations: [
        ...draft.locations,
        {
          id: `loc_${Date.now()}`,
          name: '新场景',
          category: 'interior',
          atmosphere: '',
          lighting: '',
          description: '',
          visual_prompt: '',
          locked: false,
        },
      ],
    })
  }

  /** 一键把扫描出的缺失角色加入 draft */
  const addMissingCharacter = (name: string) => {
    if (draft.characters.some((c) => c.name.trim() === name.trim())) {
      notify(`角色「${name}」已存在于角色库`, true)
      return
    }
    patchDraft({
      characters: [
        ...draft.characters,
        {
          id: `char_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
          name,
          role: 'supporting',
          personality: '',
          appearance: '',
          costume: '',
          visual_prompt: '',
          looks: [],
          locked: false,
        },
      ],
    })
    setDiff((prev) =>
      prev ? { ...prev, missing_characters: prev.missing_characters.filter((n) => n !== name) } : prev,
    )
    notify(`已把「${name}」加入角色库，请记得点击「保存全部设定」`)
  }

  /** 一键把扫描出的缺失场景加入 draft */
  const addMissingLocation = (name: string) => {
    if (draft.locations.some((l) => l.name.trim() === name.trim())) {
      notify(`场景「${name}」已存在于场景库`, true)
      return
    }
    patchDraft({
      locations: [
        ...draft.locations,
        {
          id: `loc_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
          name,
          category: 'interior',
          atmosphere: '',
          lighting: '',
          description: '',
          visual_prompt: '',
          locked: false,
        },
      ],
    })
    setDiff((prev) =>
      prev ? { ...prev, missing_locations: prev.missing_locations.filter((n) => n !== name) } : prev,
    )
    notify(`已把「${name}」加入场景库，请记得点击「保存全部设定」`)
  }

  /* ---------------- 造型状态变体 (Looks) ---------------- */

  const addLook = (charIdx: number) => {
    const ch = draft.characters[charIdx]
    const looks = ch.looks || []
    const nextLook: CharacterLook = {
      id: `look_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
      name: `造型 ${looks.length + 1}`,
      costume: '',
      visual_prompt: '',
      locked: false,
    }
    updateChar(charIdx, { looks: [...looks, nextLook] })
  }

  const updateLook = (charIdx: number, lookIdx: number, patch: Partial<CharacterLook>) => {
    const ch = draft.characters[charIdx]
    const looks = [...(ch.looks || [])]
    looks[lookIdx] = { ...looks[lookIdx], ...patch }
    updateChar(charIdx, { looks })
  }

  const removeLook = (charIdx: number, lookIdx: number) => {
    const ch = draft.characters[charIdx]
    const looks = [...(ch.looks || [])]
    looks.splice(lookIdx, 1)
    updateChar(charIdx, { looks })
  }

  const missingCharCount = diff?.missing_characters?.length || 0
  const missingLocCount = diff?.missing_locations?.length || 0

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
      {/* 隐藏的本地文件选择器：角色主图 / 场景主图 / 造型图共用 */}
      <input
        ref={fileInputRef}
        type="file"
        accept="image/*"
        style={{ display: 'none' }}
        onChange={handleFilePicked}
      />

      <div className="card">
        <div className="section-header">
          <div className="section-title">
            <Sparkles size={17} color="#f59e0b" />
            Story Bible · 世界观与防穿帮视觉设定库
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            <select
              className="select"
              style={{ width: 190, padding: '6px 10px', fontSize: 12 }}
              value={imgAdapter}
              onChange={(e) => setImgAdapter(e.target.value)}
            >
              <option value="">生图：默认设置适配器</option>
              <option value="openai_compat">生图：SuperCoding (gpt-image-2.6)</option>
              <option value="mock">生图：本地电影级 SVG 概念图</option>
            </select>
            <button className="btn btn-sm" onClick={handleScanDiff} disabled={scanning}>
              <ScanSearch size={14} /> {scanning ? '扫描剧本中...' : '扫描剧本新增角色/场景'}
            </button>
            <button className="btn btn-teal btn-sm" onClick={handleExtract} disabled={extracting}>
              <Wand2 size={14} /> {extracting ? 'Kimi 抽取中...' : 'AI 从小说抽取/更新'}
            </button>
            <button className="btn btn-primary btn-sm" onClick={handleSave} disabled={saving}>
              <Save size={14} /> {saving ? '保存中...' : dirty ? '保存全部设定 *' : '保存全部设定'}
            </button>
          </div>
        </div>

        {/* 剧本差异扫描结果横条 */}
        {diff && (missingCharCount > 0 || missingLocCount > 0) && (
          <div
            className="card-elevated"
            style={{
              marginBottom: 14,
              borderLeft: '3px solid #f59e0b',
              display: 'flex',
              flexDirection: 'column',
              gap: 10,
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, fontWeight: 700 }}>
              <AlertTriangle size={15} color="#f59e0b" />
              剧本差异扫描（已扫描 {diff.total_episodes} 集）：缺失 {missingCharCount} 个角色 · {missingLocCount} 个场景
            </div>

            {missingCharCount > 0 && (
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
                <span className="badge badge-teal">缺失角色</span>
                {diff.missing_characters.map((name) => (
                  <button
                    key={`mc_${name}`}
                    className="btn btn-sm"
                    title={`把「${name}」加入角色库`}
                    onClick={() => addMissingCharacter(name)}
                  >
                    <Plus size={12} /> {name} · 加入角色库
                  </button>
                ))}
              </div>
            )}

            {missingLocCount > 0 && (
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
                <span className="badge badge-purple">缺失场景</span>
                {diff.missing_locations.map((name) => (
                  <button
                    key={`ml_${name}`}
                    className="btn btn-sm"
                    title={`把「${name}」加入场景库`}
                    onClick={() => addMissingLocation(name)}
                  >
                    <Plus size={12} /> {name} · 加入场景库
                  </button>
                ))}
              </div>
            )}

            <div className="muted" style={{ fontSize: 11.5 }}>
              点击即可自动追加到下方设定库草稿，追加后请点击右上角「保存全部设定」落库。
            </div>
          </div>
        )}

        <div className="grid-2">
          <div>
            <label className="label">世界观与时代背景</label>
            <textarea
              className="textarea"
              rows={3}
              value={draft.worldview}
              onChange={(e) => patchDraft({ worldview: e.target.value })}
              placeholder="时代背景、社会规则、超自然/科技设定..."
            />
          </div>
          <div>
            <label className="label">叙事基调与视觉美学</label>
            <textarea
              className="textarea"
              rows={3}
              value={draft.tone_and_style}
              onChange={(e) => patchDraft({ tone_and_style: e.target.value })}
              placeholder="整体影调、摄影风格、色彩基调..."
            />
          </div>
        </div>
      </div>

      {/* Characters */}
      <div>
        <div className="section-header">
          <div className="section-title">
            <Users size={16} color="#14b8a6" />
            角色定妆卡（{draft.characters.length}）
            <span className="muted" style={{ fontSize: 12, fontWeight: 400 }}>
              开启锁定后，AI 重新抽取设定不会覆盖你的精修内容
            </span>
          </div>
          <button className="btn btn-sm" onClick={addCharacter}>
            <Plus size={14} /> 新增角色
          </button>
        </div>

        {draft.characters.length === 0 ? (
          <div className="empty-state">暂无角色卡片，点击上方「AI 从小说抽取/更新」即可自动提取并生成英文一致性 Prompt。</div>
        ) : (
          <div className="grid-3">
            {draft.characters.map((ch, idx) => (
              <div key={ch.id} className="shot-card">
                <div className="shot-preview">
                  {ch.portrait_url ? (
                    <img src={ch.portrait_url} alt={ch.name} />
                  ) : (
                    <div className="muted" style={{ fontSize: 12, textAlign: 'center', padding: 16 }}>
                      暂无角色定妆照
                    </div>
                  )}
                  <span className="shot-code-chip">{ch.role || '角色'}</span>
                </div>
                <div style={{ padding: 14, display: 'flex', flexDirection: 'column', gap: 8 }}>
                  <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                    <input
                      className="input"
                      style={{ fontWeight: 700 }}
                      value={ch.name}
                      onChange={(e) => updateChar(idx, { name: e.target.value })}
                    />
                    <button
                      className={`btn btn-sm ${ch.locked ? 'btn-primary' : ''}`}
                      title={ch.locked ? '已锁定（防 AI 覆盖）' : '点击锁定'}
                      onClick={() => updateChar(idx, { locked: !ch.locked })}
                    >
                      {ch.locked ? <Lock size={13} /> : <Unlock size={13} />}
                    </button>
                  </div>
                  <div className="grid-2" style={{ gap: 8 }}>
                    <input
                      className="input"
                      placeholder="年龄/性别"
                      value={`${ch.age || ''} ${ch.gender || ''}`.trim()}
                      onChange={(e) => updateChar(idx, { age: e.target.value, gender: '' })}
                    />
                    <input
                      className="input"
                      placeholder="声线风格"
                      value={ch.voice_profile || ''}
                      onChange={(e) => updateChar(idx, { voice_profile: e.target.value })}
                    />
                  </div>
                  <input
                    className="input"
                    placeholder="性格与行为特征"
                    value={ch.personality || ''}
                    onChange={(e) => updateChar(idx, { personality: e.target.value })}
                  />
                  <input
                    className="input"
                    placeholder="外貌与服饰特征"
                    value={ch.appearance || ''}
                    onChange={(e) => updateChar(idx, { appearance: e.target.value })}
                  />
                  <div>
                    <label className="label">一致性视觉 Prompt（自动注入分镜生图）</label>
                    <textarea
                      className="textarea mono"
                      rows={3}
                      style={{ fontSize: 11.5 }}
                      value={ch.visual_prompt || ''}
                      onChange={(e) => updateChar(idx, { visual_prompt: e.target.value })}
                    />
                  </div>

                  {/* 主图操作：AI 生成 + 上传本地图 */}
                  <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                    <button
                      className="btn btn-teal btn-sm"
                      onClick={() => handleRenderTarget('character', ch.id, ch.visual_prompt)}
                    >
                      <ImageIcon size={13} /> 生成角色定妆照
                    </button>
                    <button
                      className="btn btn-sm"
                      title="导入即梦 / 可灵 / ComfyUI 生成的高清定妆照"
                      disabled={uploadingKey === `character:${ch.id}:main`}
                      onClick={() => pickLocalFile('character', ch.id)}
                    >
                      <Upload size={13} />{' '}
                      {uploadingKey === `character:${ch.id}:main` ? '上传中...' : '上传本地图'}
                    </button>
                  </div>

                  {/* 造型状态变体 (Looks) */}
                  <div
                    className="card-elevated"
                    style={{ display: 'flex', flexDirection: 'column', gap: 8, marginTop: 2 }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                      <span style={{ fontSize: 12.5, fontWeight: 700 }}>
                        造型状态变体 (Looks)（{(ch.looks || []).length}）
                      </span>
                      <button className="btn btn-sm" onClick={() => addLook(idx)}>
                        <Plus size={12} /> 新增造型
                      </button>
                    </div>

                    {(ch.looks || []).length === 0 ? (
                      <div className="muted" style={{ fontSize: 11.5 }}>
                        暂无造型变体。可为同一角色建立「现代西装版 / 明末便装版 / 皂隶官服版」等不同状态造型，分镜会按 look 保持一致性。
                      </div>
                    ) : (
                      (ch.looks || []).map((lk, lkIdx) => (
                        <div
                          key={lk.id}
                          style={{
                            display: 'flex',
                            flexDirection: 'column',
                            gap: 6,
                            padding: 8,
                            borderRadius: 8,
                            border: '1px solid rgba(148,163,184,0.22)',
                          }}
                        >
                          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                            <div
                              style={{
                                width: 46,
                                height: 46,
                                flex: '0 0 46px',
                                borderRadius: 6,
                                overflow: 'hidden',
                                background: 'rgba(148,163,184,0.12)',
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                              }}
                            >
                              {lk.portrait_url ? (
                                <img
                                  src={lk.portrait_url}
                                  alt={lk.name}
                                  style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                                />
                              ) : (
                                <span className="muted" style={{ fontSize: 10 }}>
                                  无图
                                </span>
                              )}
                            </div>
                            <input
                              className="input"
                              style={{ fontWeight: 600, fontSize: 12.5 }}
                              placeholder="造型名称，如 明末便装版"
                              value={lk.name}
                              onChange={(e) => updateLook(idx, lkIdx, { name: e.target.value })}
                            />
                            <button
                              className={`btn btn-sm ${lk.locked ? 'btn-primary' : ''}`}
                              title={lk.locked ? '该造型已锁定' : '点击锁定该造型'}
                              onClick={() => updateLook(idx, lkIdx, { locked: !lk.locked })}
                            >
                              {lk.locked ? <Lock size={12} /> : <Unlock size={12} />}
                            </button>
                            <button
                              className="btn btn-sm"
                              title="删除该造型"
                              onClick={() => removeLook(idx, lkIdx)}
                            >
                              <Trash2 size={12} />
                            </button>
                          </div>

                          <input
                            className="input"
                            style={{ fontSize: 12 }}
                            placeholder="服饰/妆造描述（costume）"
                            value={lk.costume || ''}
                            onChange={(e) => updateLook(idx, lkIdx, { costume: e.target.value })}
                          />
                          <textarea
                            className="textarea mono"
                            rows={2}
                            style={{ fontSize: 11 }}
                            placeholder="该造型的英文视觉 Prompt"
                            value={lk.visual_prompt || ''}
                            onChange={(e) => updateLook(idx, lkIdx, { visual_prompt: e.target.value })}
                          />

                          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                            <button
                              className="btn btn-teal btn-sm"
                              onClick={() => handleRenderLook(ch, lk)}
                            >
                              <ImageIcon size={12} /> 生成此造型图
                            </button>
                            <button
                              className="btn btn-sm"
                              title="上传该造型的本地定妆图"
                              disabled={uploadingKey === `character:${ch.id}:${lk.id}`}
                              onClick={() => pickLocalFile('character', ch.id, lk.id)}
                            >
                              <Upload size={12} />{' '}
                              {uploadingKey === `character:${ch.id}:${lk.id}` ? '上传中...' : '上传本地图'}
                            </button>
                          </div>
                        </div>
                      ))
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Locations */}
      <div>
        <div className="section-header">
          <div className="section-title">
            <MapPin size={16} color="#a78bfa" />
            核心场景美术设定（{draft.locations.length}）
          </div>
          <button className="btn btn-sm" onClick={addLocation}>
            <Plus size={14} /> 新增场景
          </button>
        </div>

        <div className="grid-3">
          {draft.locations.map((loc, idx) => (
            <div key={loc.id} className="shot-card">
              <div className="shot-preview">
                {loc.reference_url ? (
                  <img src={loc.reference_url} alt={loc.name} />
                ) : (
                  <div className="muted" style={{ fontSize: 12 }}>
                    暂无场景概念图
                  </div>
                )}
                <span className="shot-code-chip">{loc.category || '场景'}</span>
              </div>
              <div style={{ padding: 14, display: 'flex', flexDirection: 'column', gap: 8 }}>
                <div style={{ display: 'flex', gap: 8 }}>
                  <input
                    className="input"
                    style={{ fontWeight: 700 }}
                    value={loc.name}
                    onChange={(e) => updateLoc(idx, { name: e.target.value })}
                  />
                  <button
                    className={`btn btn-sm ${loc.locked ? 'btn-primary' : ''}`}
                    onClick={() => updateLoc(idx, { locked: !loc.locked })}
                  >
                    {loc.locked ? <Lock size={13} /> : <Unlock size={13} />}
                  </button>
                </div>
                <input
                  className="input"
                  placeholder="光影与氛围"
                  value={`${loc.atmosphere || ''} ${loc.lighting || ''}`.trim()}
                  onChange={(e) => updateLoc(idx, { atmosphere: e.target.value, lighting: '' })}
                />
                <textarea
                  className="textarea mono"
                  rows={3}
                  style={{ fontSize: 11.5 }}
                  placeholder="Environment Visual Prompt"
                  value={loc.visual_prompt || ''}
                  onChange={(e) => updateLoc(idx, { visual_prompt: e.target.value })}
                />
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  <button
                    className="btn btn-teal btn-sm"
                    onClick={() => handleRenderTarget('location', loc.id, loc.visual_prompt)}
                  >
                    <ImageIcon size={13} /> 生成场景概念图
                  </button>
                  <button
                    className="btn btn-sm"
                    title="导入即梦 / 可灵 / ComfyUI 生成的高清场景图"
                    disabled={uploadingKey === `location:${loc.id}:main`}
                    onClick={() => pickLocalFile('location', loc.id)}
                  >
                    <Upload size={13} />{' '}
                    {uploadingKey === `location:${loc.id}:main` ? '上传中...' : '上传本地图'}
                  </button>
                </div>
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Props & Timeline */}
      {(draft.props.length > 0 || draft.timeline.length > 0) && (
        <div className="grid-2">
          <div className="card">
            <div style={{ fontSize: 14, fontWeight: 700, marginBottom: 10 }}>关键道具（{draft.props.length}）</div>
            {draft.props.map((p) => (
              <div key={p.id} className="card-elevated" style={{ marginBottom: 8 }}>
                <div style={{ fontWeight: 600, fontSize: 13 }}>
                  {p.name} {p.owner && <span className="badge badge-amber" style={{ marginLeft: 6 }}>归属：{p.owner}</span>}
                </div>
                <div className="muted" style={{ fontSize: 12, marginTop: 4 }}>{p.description}</div>
              </div>
            ))}
          </div>
          <div className="card">
            <div style={{ fontSize: 14, fontWeight: 700, marginBottom: 10 }}>剧情时间线（{draft.timeline.length}）</div>
            {draft.timeline.map((t) => (
              <div key={t.id} className="card-elevated" style={{ marginBottom: 8 }}>
                <div style={{ display: 'flex', gap: 8, alignItems: 'center', fontSize: 12 }}>
                  <span className="badge badge-purple">#{t.order}</span>
                  <strong>{t.time_marker}</strong>
                  {t.location && <span className="muted">· {t.location}</span>}
                </div>
                <div style={{ fontSize: 12.5, marginTop: 4, color: '#cbd5e1' }}>{t.description}</div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
