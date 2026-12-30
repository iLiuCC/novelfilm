# NovelFilm Studio · 全链路小说改编影视工作台

前后端分离的百万字长篇小说改编影视全链路工作台（Go 零外部依赖后端 + React/Vite/TypeScript 暗黑导演工作台前端），预置对接国产大模型 OpenAI 兼容网关，支持从长篇小说拆书、跨百章大事件规划、分集剧本、视觉定妆、专业视频分镜到动态连播预览与多格式交付。

## 5 步工业化改编闭环

1. **小说理解与金字塔索引（L0 → L1 → L2）**：
   - 自动识别 UTF-8 / GB18030(GBK) / UTF-16 编码，按章独立落盘（`chapters_index.json` + `chapters/<id>.txt`），400 万字上千章毫秒级加载；
   - 支持按区间并发构建 **L1 章节事件卡**（150 字梗概 + 时间/地点/人物状态/跨章主线标签/伏笔，断点续跑、永久缓存）并聚合 **L2 阶段鸟瞰卡**。
2. **大章节与剧本大纲（跨多章大事件规划）**：
   - 基于 L1/L2 压缩摘要识别横跨几十上百章的大事件边界，自动梳理「人物-事件-时间因果链」与分集大纲（前 5 秒钩子 / 核心冲突 / 集尾卡点）；
   - 支持非连续跳章勾选与原著章节分级（`核心必拍 / 压缩带过 / 删减`），内置零成本 Go 逻辑/时间线校验器与大纲锁定。
3. **小章节剧本与滚雪球状态账本**：
   - 自动拼装「三层记忆包（世界观与大章因果链 + 滚雪球状态账本 + 核心/压缩原著素材）」生成视听分场剧本，单集输入恒定控成本；
   - 内置零成本 Go **规则秒检（ScriptLinter）**（4.2 字/秒口播时长估算、心理独白提醒）+ AI 防穿帮一致性审稿 + 人物实时状态与跨章未回收伏笔账本。
4. **镜头人物与美术定妆（Story Bible + 造型状态变体）**：
   - 支持扫描剧本新增角色/场景差异一键补录；
   - 角色支持多套 **造型状态变体（Look Variants）**（如现代装/便装/官服/战损装），支持锁定防 AI 覆盖、AI 生图与本地定妆图上传。
5. **分镜设计、动态连播与渲染导出**：
   - 支持「按场次逐场拆镜」与「整集拆镜」，内置零成本 **ShotTimingEngine 节奏红灯校验**（4.2 字/秒台词校验、>6s/多动作告警）与单镜 **智能 1 拆 2**；
   - 支持 **首帧 / 尾帧（End Frame）** 独立控制、单镜 AI 重设计（Reroll）、多版本抽卡切换与 **本地上传图片 / MP4 视频 / 音频**；
   - 内置 **Windows 原生中文人声配音（`windows_tts`，免费免 Key）** 与 **全集动态分镜连播器（Animatic Player）**（推/拉/摇/手持电影运镜动画 + 字幕 + 同步语音 + 原生 MP4 播放）；
   - 支持独立配置生图/视频/TTS 渠道 API Key（预置硅基流动 FLUX / 智谱 CogView-3-Flash / SuperCoding 快捷填充）及 5 格式专业导出（Markdown 剧本、UTF-8 BOM Excel CSV 分镜表、JSON 分镜包、AI 提示词合集、带 SMPTE 时间码的三轨剪辑时间轴 JSON）。

## 快速启动

### 一键启动（Windows PowerShell）

```powershell
powershell -ExecutionPolicy Bypass -File D:\Project\novelfilm\start-studio.ps1
```

### 手动分端启动

```powershell
# 1. 启动 Go 后端（默认监听 http://127.0.0.1:8090）
cd D:\Project\novelfilm\backend
.\bin\novelfilm.exe

# 2. 启动 Vite 前端（默认监听 http://127.0.0.1:5173）
cd D:\Project\novelfilm\frontend
npm install
npm run dev
```
