import React, { useEffect, useState } from 'react'
import { CheckCircle2, Cpu, RefreshCw, Save, Sparkles, X } from 'lucide-react'
import { api } from '../api'
import type { AppSettings } from '../types'

interface Props {
  open: boolean
  onClose: () => void
  onSaved: (settings: AppSettings) => void
}

/** 国产常用生图渠道快捷预设 */
interface ImageChannelPreset {
  key: string
  label: string
  image_adapter: string
  image_endpoint: string
  image_model: string
}

const IMAGE_CHANNEL_PRESETS: ImageChannelPreset[] = [
  {
    key: 'siliconflow',
    label: '硅基流动 FLUX',
    image_adapter: 'openai_compat',
    image_endpoint: 'https://api.siliconflow.cn/v1',
    image_model: 'black-forest-labs/FLUX.1-schnell',
  },
  {
    key: 'zhipu',
    label: '智谱 CogView-3-Flash',
    image_adapter: 'openai_compat',
    image_endpoint: 'https://open.bigmodel.cn/api/paas/v4',
    image_model: 'cogview-3-flash',
  },
  {
    key: 'supercoding',
    label: 'SuperCoding 生图',
    image_adapter: 'openai_compat',
    image_endpoint: '',
    image_model: 'gpt-image-2.6',
  },
]

/** 判断输入是否为脱敏占位符（含 * 或 • 等掩码符号），此类值不覆盖后端已存密钥 */
const isMaskedValue = (value: string) => /[*•]/.test(value)

export const SettingsModal: React.FC<Props> = ({ open, onClose, onSaved }) => {
  const [form, setForm] = useState<AppSettings | null>(null)
  const [apiKeyInput, setApiKeyInput] = useState('')
  const [imageKeyInput, setImageKeyInput] = useState('')
  const [videoKeyInput, setVideoKeyInput] = useState('')
  const [ttsKeyInput, setTtsKeyInput] = useState('')
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [fetching, setFetching] = useState(false)
  const [statusMsg, setStatusMsg] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    if (!open) return
    setError('')
    setStatusMsg('')
    api
      .getSettings()
      .then((s) => {
        setForm(s)
        setApiKeyInput('')
        setImageKeyInput('')
        setVideoKeyInput('')
        setTtsKeyInput('')
      })
      .catch((e) => setError(String(e)))
  }, [open])

  if (!open || !form) return null

  const modelChoices = Array.from(
    new Set([
      ...(form.models || []),
      form.routing.bible_model,
      form.routing.script_model,
      form.routing.storyboard_model,
      form.routing.review_model,
      form.routing.fast_model,
      form.routing.image_model,
      'kimi-k3.1-pro',
      'glm-5.3-flash',
      'deepseek-v4.1-flash',
      'glm-5.3',
      'qwen4-max',
      'gpt-image-2.6',
      'black-forest-labs/FLUX.1-schnell',
      'cogview-3-flash',
    ].filter(Boolean)),
  )

  /** 独立媒体 Key：留空或脱敏占位符时返回 undefined，由后端保留原密钥 */
  const resolveMediaKey = (input: string): string | undefined => {
    const v = input.trim()
    if (!v || isMaskedValue(v)) return undefined
    return v
  }

  const handleSave = async () => {
    setSaving(true)
    setError('')
    setStatusMsg('')
    try {
      const payload: AppSettings = {
        ...form,
        api_key: apiKeyInput.trim() || undefined,
        media: {
          ...form.media,
          image_api_key: resolveMediaKey(imageKeyInput),
          video_api_key: resolveMediaKey(videoKeyInput),
          tts_api_key: resolveMediaKey(ttsKeyInput),
        },
      }
      const saved = await api.updateSettings(payload)
      setForm(saved)
      setApiKeyInput('')
      setImageKeyInput('')
      setVideoKeyInput('')
      setTtsKeyInput('')
      onSaved(saved)
      setStatusMsg('配置已安全保存到本地 data/settings.json')
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setSaving(false)
    }
  }

  const handleTest = async () => {
    setTesting(true)
    setError('')
    setStatusMsg('')
    try {
      await handleSave()
      const res = await api.testSettings()
      setStatusMsg(`连接成功：${res.message}`)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setTesting(false)
    }
  }

  const handleFetchModels = async () => {
    setFetching(true)
    setError('')
    setStatusMsg('')
    try {
      await handleSave()
      const res = await api.fetchModels()
      setForm(res.settings)
      onSaved(res.settings)
      setStatusMsg(`已从网关动态发现 ${res.models.length} 个可用模型`)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setFetching(false)
    }
  }

  /** 一键填充国产生图渠道预设 */
  const applyImagePreset = (preset: ImageChannelPreset) => {
    setForm({
      ...form,
      routing: { ...form.routing, image_model: preset.image_model },
      media: {
        ...form.media,
        image_adapter: preset.image_adapter,
        image_endpoint: preset.image_endpoint,
      },
    })
    setStatusMsg(`已套用「${preset.label}」生图渠道预设，请确认对应 API Key 后保存`)
  }

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-box" onClick={(e) => e.stopPropagation()}>
        <div className="section-header">
          <div className="section-title">
            <Cpu size={18} color="#f59e0b" />
            国产大模型网关与多媒体适配器配置
          </div>
          <button className="btn btn-sm" onClick={onClose}>
            <X size={14} /> 关闭
          </button>
        </div>

        {error && (
          <div className="card-elevated" style={{ borderColor: '#ef4444', color: '#fca5a5', marginBottom: 12 }}>
            {error}
          </div>
        )}
        {statusMsg && (
          <div className="card-elevated" style={{ borderColor: '#14b8a6', color: '#5eead4', marginBottom: 12, display: 'flex', alignItems: 'center', gap: 8 }}>
            <CheckCircle2 size={15} /> {statusMsg}
          </div>
        )}

        <div className="grid-2" style={{ marginBottom: 14 }}>
          <div>
            <label className="label">网关名称</label>
            <input
              className="input"
              value={form.provider_name}
              onChange={(e) => setForm({ ...form, provider_name: e.target.value })}
            />
          </div>
          <div>
            <label className="label">OpenAI 兼容 Base URL</label>
            <input
              className="input mono"
              value={form.base_url}
              onChange={(e) => setForm({ ...form, base_url: e.target.value })}
              placeholder="https://supercoding.me/v1"
            />
          </div>
        </div>

        <div style={{ marginBottom: 16 }}>
          <label className="label">
            API Key {form.has_api_key && <span className="badge badge-teal" style={{ marginLeft: 8 }}>已配置：{form.api_key_masked}</span>}
          </label>
          <input
            className="input mono"
            type="password"
            value={apiKeyInput}
            onChange={(e) => setApiKeyInput(e.target.value)}
            placeholder={form.has_api_key ? '留空保持当前已配置 Key 不变，输入新 Key 可覆盖' : '请输入 sk-...'}
          />
        </div>

        <div style={{ display: 'flex', gap: 8, marginBottom: 18, flexWrap: 'wrap' }}>
          <button className="btn btn-teal btn-sm" onClick={handleTest} disabled={testing}>
            <Sparkles size={14} /> {testing ? '测试中...' : '测试网关连通性'}
          </button>
          <button className="btn btn-sm" onClick={handleFetchModels} disabled={fetching}>
            <RefreshCw size={14} className={fetching ? 'spin' : ''} /> {fetching ? '拉取中...' : '拉取 /models 列表'}
          </button>
        </div>

        <div className="card-elevated" style={{ marginBottom: 16 }}>
          <div style={{ fontSize: 13, fontWeight: 700, marginBottom: 10 }}>影视工序国产大模型路由</div>
          <div className="grid-2">
            {(
              [
                ['bible_model', '拆书 & Story Bible 抽取'],
                ['script_model', '分集剧本创作 & 润色'],
                ['storyboard_model', '分镜拆解 & 运镜 Prompt'],
                ['review_model', '防穿帮连续性审稿'],
                ['fast_model', '章节快速摘要'],
                ['image_model', '角色定妆照 & 分镜生图'],
              ] as const
            ).map(([key, label]) => (
              <div key={key}>
                <label className="label">{label}</label>
                <select
                  className="select mono"
                  value={form.routing[key]}
                  onChange={(e) =>
                    setForm({
                      ...form,
                      routing: { ...form.routing, [key]: e.target.value },
                    })
                  }
                >
                  {modelChoices.map((m) => (
                    <option key={m} value={m}>
                      {m}
                    </option>
                  ))}
                </select>
              </div>
            ))}
          </div>
        </div>

        <div className="card-elevated" style={{ marginBottom: 18 }}>
          <div style={{ fontSize: 13, fontWeight: 700, marginBottom: 10 }}>可插拔多媒体渲染适配器（生图 / 图生视频 / 配音）</div>
          <div className="grid-2">
            <div>
              <label className="label">生图适配器 (Image)</label>
              <select
                className="select"
                value={form.media.image_adapter}
                onChange={(e) =>
                  setForm({ ...form, media: { ...form.media, image_adapter: e.target.value } })
                }
              >
                <option value="openai_compat">SuperCoding / OpenAI 生图接口</option>
                <option value="mock">本地电影级 SVG 分镜卡（零成本秒出）</option>
                <option value="webhook">外部 Webhook（ComfyUI / 即梦 / 可灵）</option>
              </select>
            </div>
            <div>
              <label className="label">生图 Webhook / 覆盖地址（可选）</label>
              <input
                className="input mono"
                value={form.media.image_endpoint || ''}
                onChange={(e) =>
                  setForm({ ...form, media: { ...form.media, image_endpoint: e.target.value } })
                }
                placeholder="留空默认复用上方 Base URL"
              />
            </div>

            <div style={{ gridColumn: '1 / -1' }}>
              <label className="label">
                独立生图 API Key（留空复用主 Key）
                {form.media.image_api_key && (
                  <span className="badge badge-teal" style={{ marginLeft: 8 }}>已配置</span>
                )}
              </label>
              <input
                className="input mono"
                type="password"
                value={imageKeyInput}
                onChange={(e) => setImageKeyInput(e.target.value)}
                placeholder="留空或保持脱敏值则沿用已保存的生图 Key"
              />
            </div>

            <div style={{ gridColumn: '1 / -1' }}>
              <label className="label">国产常用生图渠道快捷填充</label>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                {IMAGE_CHANNEL_PRESETS.map((preset) => (
                  <button
                    key={preset.key}
                    className="btn btn-sm"
                    onClick={() => applyImagePreset(preset)}
                    title={`${preset.image_endpoint || '复用主 Base URL'} · ${preset.image_model}`}
                  >
                    {preset.label}
                  </button>
                ))}
              </div>
            </div>

            <div>
              <label className="label">图生视频适配器 (Video)</label>
              <select
                className="select"
                value={form.media.video_adapter}
                onChange={(e) =>
                  setForm({ ...form, media: { ...form.media, video_adapter: e.target.value } })
                }
              >
                <option value="mock">本地动态分镜预览卡（Mock 演示）</option>
                <option value="webhook">外部 Webhook（可灵 / 即梦 / Veo 异步轮询）</option>
              </select>
            </div>
            <div>
              <label className="label">视频 Webhook 地址（可选）</label>
              <input
                className="input mono"
                value={form.media.video_endpoint || ''}
                onChange={(e) =>
                  setForm({ ...form, media: { ...form.media, video_endpoint: e.target.value } })
                }
                placeholder="https://your-video-gateway/submit"
              />
            </div>

            <div style={{ gridColumn: '1 / -1' }}>
              <label className="label">
                独立视频 API Key（留空复用主 Key）
                {form.media.video_api_key && (
                  <span className="badge badge-teal" style={{ marginLeft: 8 }}>已配置</span>
                )}
              </label>
              <input
                className="input mono"
                type="password"
                value={videoKeyInput}
                onChange={(e) => setVideoKeyInput(e.target.value)}
                placeholder="留空或保持脱敏值则沿用已保存的视频 Key"
              />
            </div>

            <div>
              <label className="label">配音适配器 (TTS)</label>
              <select
                className="select"
                value={form.media.tts_adapter}
                onChange={(e) =>
                  setForm({ ...form, media: { ...form.media, tts_adapter: e.target.value } })
                }
              >
                <option value="windows_tts">Windows 本机中文人声配音（免费免 Key，推荐）</option>
                <option value="mock">本地 WAV 试听音轨（Mock 演示）</option>
                <option value="openai_compat">OpenAI 兼容 /audio/speech</option>
                <option value="webhook">外部 TTS Webhook</option>
              </select>
            </div>
            <div>
              <label className="label">TTS 音色 / Webhook 地址</label>
              <input
                className="input mono"
                value={form.media.tts_adapter === 'webhook' ? form.media.tts_endpoint || '' : form.media.tts_voice || 'alloy'}
                onChange={(e) =>
                  setForm({
                    ...form,
                    media:
                      form.media.tts_adapter === 'webhook'
                        ? { ...form.media, tts_endpoint: e.target.value }
                        : { ...form.media, tts_voice: e.target.value },
                  })
                }
                placeholder={form.media.tts_adapter === 'windows_tts' ? '如 Huihui / Yaoyao（留空用系统默认中文人声）' : ''}
              />
            </div>

            <div style={{ gridColumn: '1 / -1' }}>
              <label className="label">
                独立 TTS API Key（留空复用主 Key）
                {form.media.tts_api_key && (
                  <span className="badge badge-teal" style={{ marginLeft: 8 }}>已配置</span>
                )}
              </label>
              <input
                className="input mono"
                type="password"
                value={ttsKeyInput}
                onChange={(e) => setTtsKeyInput(e.target.value)}
                placeholder="Windows 本机配音无需 Key；留空或保持脱敏值则沿用已保存的 TTS Key"
              />
            </div>
          </div>
        </div>

        <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
          <button className="btn" onClick={onClose}>
            取消
          </button>
          <button className="btn btn-primary" onClick={handleSave} disabled={saving}>
            <Save size={14} /> {saving ? '保存中...' : '保存配置'}
          </button>
        </div>
      </div>
    </div>
  )
}
