import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { Shot } from '../types'

interface Props {
  open: boolean
  episodeTitle: string
  shots: Shot[]
  onClose: () => void
}

/** 单镜最短停留时长（秒），避免 duration_sec 缺失或过小导致画面一闪而过 */
const MIN_SHOT_SEC = 2

/** 判断是否为可直接播放的视频地址 */
function isPlayableVideo(url?: string): boolean {
  if (!url) return false
  const clean = url.split('?')[0].split('#')[0].toLowerCase()
  return clean.endsWith('.mp4') || clean.endsWith('.webm')
}

/** 秒 -> mm:ss 时间码 */
function formatTimecode(totalSec: number): string {
  const safe = Math.max(0, Math.floor(totalSec))
  const mm = Math.floor(safe / 60)
  const ss = safe % 60
  return `${String(mm).padStart(2, '0')}:${String(ss).padStart(2, '0')}`
}

/** 镜头有效时长（秒） */
function shotDuration(shot: Shot): number {
  return Math.max(Number(shot.duration_sec) || 4, MIN_SHOT_SEC)
}

/** 依据运镜类型映射到内联关键帧动画名 */
function motionClass(cameraMovement?: string): string {
  const m = (cameraMovement || '').toLowerCase()
  if (m.includes('拉') || m.includes('pull') || m.includes('zoom out') || m.includes('zoom-out')) {
    return 'animatic-pull'
  }
  if (m.includes('摇') || m.includes('pan') || m.includes('truck') || m.includes('横移')) {
    return 'animatic-pan'
  }
  if (m.includes('手持') || m.includes('handheld') || m.includes('shake') || m.includes('晃动')) {
    return 'animatic-handheld'
  }
  if (m.includes('推') || m.includes('push') || m.includes('zoom in') || m.includes('zoom-in')) {
    return 'animatic-push'
  }
  // 其他（固定/环绕/升降等）统一使用缓推，保持画面有呼吸感
  return 'animatic-push'
}

/** 影院运镜关键帧样式（内联注入，避免污染全局样式表） */
const CINEMA_KEYFRAMES = `
@keyframes animatic-push {
  from { transform: scale(1) translate3d(0, 0, 0); }
  to { transform: scale(1.12) translate3d(0, -1%, 0); }
}
@keyframes animatic-pull {
  from { transform: scale(1.12) translate3d(0, -1%, 0); }
  to { transform: scale(1) translate3d(0, 0, 0); }
}
@keyframes animatic-pan {
  from { transform: scale(1.1) translate3d(-2.5%, 0, 0); }
  to { transform: scale(1.1) translate3d(2.5%, 0, 0); }
}
@keyframes animatic-handheld {
  0% { transform: scale(1.06) translate3d(0, 0, 0) rotate(0deg); }
  25% { transform: scale(1.07) translate3d(0.6%, -0.5%, 0) rotate(0.25deg); }
  50% { transform: scale(1.06) translate3d(-0.5%, 0.6%, 0) rotate(-0.25deg); }
  75% { transform: scale(1.07) translate3d(0.4%, 0.4%, 0) rotate(0.18deg); }
  100% { transform: scale(1.06) translate3d(0, 0, 0) rotate(0deg); }
}
.animatic-push { animation: animatic-push var(--animatic-dur, 4s) ease-out both; }
.animatic-pull { animation: animatic-pull var(--animatic-dur, 4s) ease-out both; }
.animatic-pan { animation: animatic-pan var(--animatic-dur, 4s) ease-in-out both; }
.animatic-handheld { animation: animatic-handheld var(--animatic-dur, 4s) linear both; }
`

export const AnimaticPlayerModal: React.FC<Props> = ({ open, episodeTitle, shots, onClose }) => {
  const orderedShots = useMemo(
    () => [...shots].sort((a, b) => (a.order ?? 0) - (b.order ?? 0)),
    [shots],
  )

  const [index, setIndex] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [muted, setMuted] = useState(false)
  const audioRef = useRef<HTMLAudioElement | null>(null)

  const total = orderedShots.length
  const current = total > 0 ? orderedShots[Math.min(index, total - 1)] : undefined

  /** 累计时间码：当前镜之前所有镜头时长 + 当前镜已播放时长（按整镜计） */
  const { elapsedBefore, totalDuration } = useMemo(() => {
    let before = 0
    let all = 0
    orderedShots.forEach((s, i) => {
      const d = shotDuration(s)
      if (i < index) before += d
      all += d
    })
    return { elapsedBefore: before, totalDuration: all }
  }, [orderedShots, index])

  /** 打开时重置播放状态 */
  useEffect(() => {
    if (open) {
      setIndex(0)
      setPlaying(true)
    } else {
      setPlaying(false)
    }
  }, [open])

  /** 镜头列表变化时收敛索引，避免越界 */
  useEffect(() => {
    if (index > 0 && index >= total) {
      setIndex(Math.max(total - 1, 0))
    }
  }, [total, index])

  /** 自动推进定时器：按镜头时长推进到下一镜，最后一镜播完暂停 */
  useEffect(() => {
    if (!open || !playing || !current) return
    const dur = shotDuration(current)
    const timer = window.setTimeout(() => {
      if (index + 1 < total) {
        setIndex(index + 1)
      } else {
        setPlaying(false)
      }
    }, dur * 1000)
    return () => window.clearTimeout(timer)
  }, [open, playing, current, index, total])

  /** 同步真实语音：切换镜头或播放状态变化时重放当前镜配音 */
  useEffect(() => {
    const audio = audioRef.current
    if (!audio) return
    audio.muted = muted
    if (!open || !playing || !current?.audio_url) {
      audio.pause()
      return
    }
    if (audio.src !== current.audio_url) {
      audio.src = current.audio_url
    }
    audio.currentTime = 0
    const p = audio.play()
    if (p && typeof p.catch === 'function') {
      p.catch(() => {
        /* 浏览器自动播放策略拦截时静默降级，不影响画面连播 */
      })
    }
  }, [open, playing, current, muted])

  /** 静音开关即时作用于音频元素 */
  useEffect(() => {
    if (audioRef.current) audioRef.current.muted = muted
  }, [muted])

  const goTo = useCallback(
    (next: number) => {
      if (total === 0) return
      const clamped = Math.min(Math.max(next, 0), total - 1)
      setIndex(clamped)
    },
    [total],
  )

  const handlePrev = useCallback(() => goTo(index - 1), [goTo, index])
  const handleNext = useCallback(() => goTo(index + 1), [goTo, index])

  const handleTogglePlay = useCallback(() => {
    if (total === 0) return
    setPlaying((prev) => {
      // 已在最后一镜且处于暂停态时，重新播放从头开始
      if (!prev && index >= total - 1) setIndex(0)
      return !prev
    })
  }, [index, total])

  /** ESC 关闭 */
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  const subtitle = current ? current.dialogue || current.voiceover || '' : ''
  const hasVideo = isPlayableVideo(current?.video_url)
  const hasImage = Boolean(current?.selected_image_url)
  const motion = motionClass(current?.camera_movement)
  const currentDur = current ? shotDuration(current) : 0
  const progressPct = totalDuration > 0 ? Math.min(100, (elapsedBefore / totalDuration) * 100) : 0

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <style>{CINEMA_KEYFRAMES}</style>
      <div
        className="modal-box"
        style={{ maxWidth: 960, width: '100%', padding: 18, background: '#0a0c12' }}
        onClick={(e) => e.stopPropagation()}
      >
        {/* 顶部信息栏 */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            marginBottom: 12,
            flexWrap: 'wrap',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
            <span className="section-title" style={{ fontSize: 15 }}>
              🎬 {episodeTitle || '动态分镜连播'}
            </span>
            {current && (
              <>
                <span className="badge badge-amber mono">
                  {current.shot_code || `#${index + 1}`} · {index + 1}/{total}
                </span>
                {current.shot_size && <span className="badge badge-teal">{current.shot_size}</span>}
                {current.camera_movement && (
                  <span className="badge badge-purple">{current.camera_movement}</span>
                )}
              </>
            )}
            <span className="badge mono">
              {formatTimecode(elapsedBefore)} / {formatTimecode(totalDuration)}
            </span>
          </div>
          <button className="btn btn-sm" onClick={onClose} title="关闭 (ESC)">
            ✕ 关闭
          </button>
        </div>

        {/* 16:9 影院主画布 */}
        <div
          style={{
            position: 'relative',
            width: '100%',
            aspectRatio: '16 / 9',
            background: '#04060a',
            borderRadius: 10,
            overflow: 'hidden',
            border: '1px solid rgba(255,255,255,0.08)',
          }}
        >
          {!current ? (
            <div
              style={{
                position: 'absolute',
                inset: 0,
                display: 'grid',
                placeItems: 'center',
                color: 'var(--text-muted)',
                fontSize: 13,
              }}
            >
              本集暂无分镜，请先在分镜台生成镜头。
            </div>
          ) : hasVideo ? (
            <video
              key={current.id}
              src={current.video_url}
              autoPlay
              playsInline
              controls
              muted={muted}
              style={{ width: '100%', height: '100%', objectFit: 'contain', background: '#000' }}
            />
          ) : hasImage ? (
            <img
              key={current.id}
              src={current.selected_image_url}
              alt={current.shot_code || 'shot'}
              className={motion}
              style={
                {
                  width: '100%',
                  height: '100%',
                  objectFit: 'cover',
                  '--animatic-dur': `${currentDur}s`,
                } as React.CSSProperties
              }
            />
          ) : (
            <div
              key={current.id}
              className={motion}
              style={
                {
                  width: '100%',
                  height: '100%',
                  display: 'grid',
                  placeItems: 'center',
                  background:
                    'radial-gradient(circle at 50% 40%, #141a26 0%, #05070c 70%, #000 100%)',
                  color: 'var(--text-dim)',
                  textAlign: 'center',
                  padding: '0 12%',
                  '--animatic-dur': `${currentDur}s`,
                } as React.CSSProperties
              }
            >
              <div>
                <div className="mono" style={{ fontSize: 12, letterSpacing: 2, opacity: 0.7 }}>
                  {current.shot_code || 'SHOT'}
                </div>
                <div style={{ fontSize: 14, marginTop: 8, lineHeight: 1.7 }}>
                  {current.visual_desc || '（该镜头尚未生成画面）'}
                </div>
              </div>
            </div>
          )}

          {/* 左上角镜号 + 场次标题 */}
          {current && (
            <div
              style={{
                position: 'absolute',
                top: 10,
                left: 10,
                display: 'flex',
                flexDirection: 'column',
                gap: 4,
                pointerEvents: 'none',
              }}
            >
              <span className="shot-code-chip" style={{ position: 'static' }}>
                {current.shot_code || `#${index + 1}`}
              </span>
              {current.scene_heading && (
                <span
                  style={{
                    fontSize: 11,
                    color: 'rgba(241,245,249,0.82)',
                    background: 'rgba(8,10,15,0.6)',
                    padding: '2px 8px',
                    borderRadius: 4,
                    maxWidth: 320,
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                  }}
                >
                  {current.scene_heading}
                </span>
              )}
            </div>
          )}

          {/* 底部电影字幕条 */}
          {current && subtitle && (
            <div
              style={{
                position: 'absolute',
                left: 0,
                right: 0,
                bottom: 0,
                padding: '26px 8% 16px',
                background:
                  'linear-gradient(to top, rgba(0,0,0,0.88) 0%, rgba(0,0,0,0.55) 55%, rgba(0,0,0,0) 100%)',
                textAlign: 'center',
                pointerEvents: 'none',
              }}
            >
              <span
                style={{
                  fontSize: 16,
                  lineHeight: 1.6,
                  color: '#f8fafc',
                  textShadow: '0 2px 8px rgba(0,0,0,0.9)',
                  fontWeight: 500,
                }}
              >
                {subtitle}
              </span>
            </div>
          )}
        </div>

        {/* 隐藏语音播放器 */}
        <audio ref={audioRef} style={{ display: 'none' }} />

        {/* 底部播控条 */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 10,
            marginTop: 14,
            flexWrap: 'wrap',
          }}
        >
          <button className="btn btn-sm" onClick={handlePrev} disabled={index <= 0}>
            ⏮ 上一镜
          </button>
          <button
            className="btn btn-primary btn-sm"
            onClick={handleTogglePlay}
            disabled={total === 0}
            style={{ minWidth: 92 }}
          >
            {playing ? '⏸ 暂停' : '▶ 播放'}
          </button>
          <button className="btn btn-sm" onClick={handleNext} disabled={index >= total - 1}>
            下一镜 ⏭
          </button>
          <button
            className={`btn btn-sm ${muted ? 'btn-danger' : ''}`}
            onClick={() => setMuted((m) => !m)}
            title={muted ? '取消静音' : '静音'}
          >
            {muted ? '🔇 已静音' : '🔊 声音'}
          </button>
          <span className="muted mono" style={{ fontSize: 12, marginLeft: 'auto' }}>
            {current ? `本镜 ${currentDur}s` : '—'}
          </span>
        </div>

        {/* 镜头时间轴色块条 */}
        <div
          style={{
            display: 'flex',
            gap: 4,
            marginTop: 12,
            overflowX: 'auto',
            paddingBottom: 4,
          }}
        >
          {orderedShots.map((s, i) => {
            const active = i === index
            const d = shotDuration(s)
            return (
              <button
                key={s.id}
                onClick={() => goTo(i)}
                title={`${s.shot_code || `#${i + 1}`} · ${d}s`}
                style={{
                  flex: `0 0 ${Math.max(56, d * 22)}px`,
                  cursor: 'pointer',
                  border: active
                    ? '1px solid var(--accent)'
                    : '1px solid rgba(255,255,255,0.08)',
                  background: active
                    ? 'var(--accent-soft)'
                    : isPlayableVideo(s.video_url)
                      ? 'rgba(20,184,166,0.14)'
                      : 'var(--bg-elevated)',
                  color: active ? 'var(--accent-hover)' : 'var(--text-muted)',
                  borderRadius: 6,
                  padding: '6px 8px',
                  textAlign: 'left',
                  fontFamily: 'Consolas, monospace',
                  fontSize: 11,
                  lineHeight: 1.4,
                  transition: 'all 0.15s ease',
                }}
              >
                <div style={{ fontWeight: 700 }}>{s.shot_code || `#${i + 1}`}</div>
                <div style={{ opacity: 0.75 }}>{d}s</div>
              </button>
            )
          })}
        </div>

        {/* 整集播放进度 */}
        <div className="progress-track" style={{ marginTop: 10 }}>
          <div className="progress-fill" style={{ width: `${progressPct}%` }} />
        </div>
      </div>
    </div>
  )
}

export default AnimaticPlayerModal
