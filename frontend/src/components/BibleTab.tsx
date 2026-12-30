import React, { useEffect, useState } from 'react'
import { Image as ImageIcon, Lock, MapPin, Plus, Save, Sparkles, Unlock, Users, Wand2 } from 'lucide-react'
import { api } from '../api'
import type { CharacterCard, LocationCard, StoryBible } from '../types'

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

  useEffect(() => {
    setDraft(bible)
  }, [bible])

  const handleExtract = async () => {
    setExtracting(true)
    try {
      const updated = await api.extractBible(projectId, [])
      setDraft(updated)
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
      await onReload()
      notify('Story Bible 设定库已保存')
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setSaving(false)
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

  const updateChar = (idx: number, patch: Partial<CharacterCard>) => {
    const next = [...draft.characters]
    next[idx] = { ...next[idx], ...patch }
    setDraft({ ...draft, characters: next })
  }

  const updateLoc = (idx: number, patch: Partial<LocationCard>) => {
    const next = [...draft.locations]
    next[idx] = { ...next[idx], ...patch }
    setDraft({ ...draft, locations: next })
  }

  const addCharacter = () => {
    setDraft({
      ...draft,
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
          locked: false,
        },
      ],
    })
  }

  const addLocation = () => {
    setDraft({
      ...draft,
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

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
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
            <button className="btn btn-teal btn-sm" onClick={handleExtract} disabled={extracting}>
              <Wand2 size={14} /> {extracting ? 'Kimi 抽取中...' : 'AI 从小说抽取/更新'}
            </button>
            <button className="btn btn-primary btn-sm" onClick={handleSave} disabled={saving}>
              <Save size={14} /> {saving ? '保存中...' : '保存全部设定'}
            </button>
          </div>
        </div>

        <div className="grid-2">
          <div>
            <label className="label">世界观与时代背景</label>
            <textarea
              className="textarea"
              rows={3}
              value={draft.worldview}
              onChange={(e) => setDraft({ ...draft, worldview: e.target.value })}
              placeholder="时代背景、社会规则、超自然/科技设定..."
            />
          </div>
          <div>
            <label className="label">叙事基调与视觉美学</label>
            <textarea
              className="textarea"
              rows={3}
              value={draft.tone_and_style}
              onChange={(e) => setDraft({ ...draft, tone_and_style: e.target.value })}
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
                  <button
                    className="btn btn-teal btn-sm"
                    onClick={() => handleRenderTarget('character', ch.id, ch.visual_prompt)}
                  >
                    <ImageIcon size={13} /> 生成角色定妆照
                  </button>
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
                <button
                  className="btn btn-teal btn-sm"
                  onClick={() => handleRenderTarget('location', loc.id, loc.visual_prompt)}
                >
                  <ImageIcon size={13} /> 生成场景概念图
                </button>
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
