import React, { useState } from 'react'
import { Download, Layers, RefreshCw, RotateCcw, XCircle } from 'lucide-react'
import { api } from '../api'
import type { Episode, MediaJob } from '../types'

interface Props {
  projectId: string
  episodes: Episode[]
  jobs: MediaJob[]
  onReloadJobs: () => Promise<void>
  notify: (msg: string, isErr?: boolean) => void
}

export const JobsExportTab: React.FC<Props> = ({
  projectId,
  episodes,
  jobs,
  onReloadJobs,
  notify,
}) => {
  const [exportEpId, setExportEpId] = useState('')

  const handleRetry = async (jobId: string) => {
    try {
      await api.retryJob(projectId, jobId)
      await onReloadJobs()
      notify('任务已重新提交队列')
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const handleCancel = async (jobId: string) => {
    try {
      await api.cancelJob(projectId, jobId)
      await onReloadJobs()
      notify('任务已取消')
    } catch (e) {
      notify((e as Error).message, true)
    }
  }

  const exportItems: {
    format: 'script_md' | 'storyboard_csv' | 'storyboard_json' | 'prompts_txt' | 'timeline_json'
    title: string
    desc: string
  }[] = [
    {
      format: 'script_md',
      title: '标准影视剧本 (.md)',
      desc: '含世界观、人物设定表、场景表与完整场次对白，适合审稿打印与分发剧组',
    },
    {
      format: 'storyboard_csv',
      title: '分镜表 Excel CSV (.csv)',
      desc: '带 UTF-8 BOM 编码，Excel 直接打开不乱码，含景别、运镜、时长与双语 Prompt',
    },
    {
      format: 'storyboard_json',
      title: '结构化分镜包 (.json)',
      desc: '完整镜头与生成素材元数据，便于接入第三方自动化管线或漫剧渲染器',
    },
    {
      format: 'prompts_txt',
      title: 'AI 视觉提示词合集 (.txt)',
      desc: '汇总角色一致性 Prompt、场景参考 Prompt 与全部镜头的生图/图生视频提示词',
    },
    {
      format: 'timeline_json',
      title: '剪辑时间轴清单 (.json)',
      desc: '带累计 SMPTE 时间码（HH:MM:SS.mmm）的视频/音频/字幕三轨剪辑草稿数据',
    },
  ]

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
      {/* Export Center */}
      <div className="card">
        <div className="section-header">
          <div className="section-title">
            <Download size={17} color="#f59e0b" />
            专业交付与导出中心
          </div>
          <select
            className="select"
            style={{ width: 220, padding: '6px 10px', fontSize: 12 }}
            value={exportEpId}
            onChange={(e) => setExportEpId(e.target.value)}
          >
            <option value="">导出范围：全部剧集</option>
            {episodes.map((ep) => (
              <option key={ep.id} value={ep.id}>
                仅导出：第 {ep.number} 集 · {ep.title}
              </option>
            ))}
          </select>
        </div>

        <div className="grid-3">
          {exportItems.map((item) => (
            <div key={item.format} className="card-elevated" style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ fontWeight: 700, fontSize: 13.5 }}>{item.title}</div>
              <div className="muted" style={{ fontSize: 12, lineHeight: 1.5, flex: 1 }}>
                {item.desc}
              </div>
              <a
                className="btn btn-primary btn-sm"
                style={{ textDecoration: 'none' }}
                href={api.exportURL(projectId, item.format, exportEpId || undefined)}
                download
              >
                <Download size={13} /> 一键导出下载
              </a>
            </div>
          ))}
        </div>
      </div>

      {/* Async Media Render Queue */}
      <div className="card">
        <div className="section-header">
          <div className="section-title">
            <Layers size={17} color="#14b8a6" />
            异步多媒体渲染任务队列（{jobs.length}）
          </div>
          <button className="btn btn-sm" onClick={onReloadJobs}>
            <RefreshCw size={13} /> 刷新队列
          </button>
        </div>

        {jobs.length === 0 ? (
          <div className="empty-state">暂无渲染任务。在「设定库」生成角色/场景图，或在「分镜看板」触发单镜/批量生图、视频或配音即可实时监控进度。</div>
        ) : (
          <div className="table-wrap">
            <table className="studio-table">
              <thead>
                <tr>
                  <th>目标</th>
                  <th>类型 / 适配器</th>
                  <th>状态 & 进度</th>
                  <th>预览 / 产物</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {jobs.map((job) => (
                  <tr key={job.id}>
                    <td>
                      <div style={{ fontWeight: 600 }}>{job.target_label || job.target_id}</div>
                      <div className="muted mono" style={{ fontSize: 11 }}>
                        {job.id}
                      </div>
                    </td>
                    <td>
                      <span className="badge badge-purple">{job.kind.toUpperCase()}</span>{' '}
                      <span className="badge">{job.adapter}</span>
                    </td>
                    <td style={{ minWidth: 220 }}>
                      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4 }}>
                        <span
                          className={`badge ${
                            job.status === 'succeeded'
                              ? 'badge-teal'
                              : job.status === 'failed'
                              ? 'badge-danger'
                              : job.status === 'running'
                              ? 'badge-amber'
                              : ''
                          }`}
                        >
                          {job.status}
                        </span>
                        <span className="mono">{job.progress}%</span>
                      </div>
                      <div className="progress-track">
                        <div className="progress-fill" style={{ width: `${job.progress}%` }} />
                      </div>
                      <div className="muted" style={{ fontSize: 11.5, marginTop: 4 }}>
                        {job.error || job.message}
                      </div>
                    </td>
                    <td>
                      {job.result_url ? (
                        job.kind === 'tts' ? (
                          <audio controls src={job.result_url} style={{ height: 28, width: 180 }} />
                        ) : (
                          <a href={job.result_url} target="_blank" rel="noreferrer">
                            <img
                              src={job.result_url}
                              alt={job.target_label}
                              style={{ width: 96, height: 54, objectFit: 'cover', borderRadius: 4, border: '1px solid var(--border)' }}
                            />
                          </a>
                        )
                      ) : (
                        <span className="muted">-</span>
                      )}
                    </td>
                    <td>
                      <div style={{ display: 'flex', gap: 6 }}>
                        {(job.status === 'failed' || job.status === 'canceled') && (
                          <button className="btn btn-sm" onClick={() => handleRetry(job.id)}>
                            <RotateCcw size={12} /> 重试
                          </button>
                        )}
                        {(job.status === 'queued' || job.status === 'running') && (
                          <button className="btn btn-danger btn-sm" onClick={() => handleCancel(job.id)}>
                            <XCircle size={12} /> 取消
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  )
}
