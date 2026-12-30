# NovelFilm 全链路小说改编影视工作台 — 系统架构与接口契约

## 1. 总体定位
NovelFilm 是一套前后端分离的小说改编影视全链路工作台：
- **后端**：`backend/` — 纯 Go 1.24+ 标准库实现（**零外部 Go 依赖**，编译秒级完成，无需下载第三方包），默认监听 `127.0.0.1:8090`。
- **前端**：`frontend/` — React + TypeScript + Vite（暗黑电影导演工作台风格），开发模式监听 `127.0.0.1:5173`，通过 Vite proxy 转发 `/api` 和 `/media` 至 `http://127.0.0.1:8090`。
- **数据落盘**：`data/` — 原子 JSON 文件持久化 + 本地媒体文件目录（`data/media/<project_id>/`）。
- **AI 能力**：默认对接 SuperCoding OpenAI 兼容网关（`https://supercoding.me/v1`），按影视工序路由国产大模型：
  - 拆书与 Story Bible：`kimi-k3.1-pro`
  - 分集剧本：`qwen4-max`
  - 分镜拆解与运镜 Prompt：`glm-5.3`
  - 连续性防穿帮审稿：`kimi-k3.1-pro`
  - 轻量摘要：`deepseek-v4.1-flash`
  - 生图模型：`gpt-image-2.6`（配 `openai_compat` / `mock` / `webhook` 可插拔适配器）

## 2. 后端包职责划分
- `backend/internal/config`：`.env` 与环境变量加载。
- `backend/internal/domain`：全局唯一领域模型（**禁止修改既有字段名**，如需扩展只能增量追加）。
- `backend/internal/store`：线程安全原子 JSON 持久化（`settings.json`、`projects/<id>/project.json|chapters.json|bible.json|episodes.json|shots.json|jobs.json`、媒体二进制存储）。
- `backend/internal/llm`：OpenAI 兼容 Chat Completions（支持 JSON 提取、429/5xx 指数退避重试）、`/models` 发现、连通性测试、`/images/generations` 生图客户端。
- `backend/internal/pipeline`：核心影视改编业务流水线：
  - 小说智能拆章（支持中英文常见章节标题正则 + 超长文本按字数兜底切分 + AI 章节摘要）
  - Story Bible 抽取与合并（严格尊重 `Locked: true` 角色/场景/道具不被覆盖）
  - 分集剧本生成（自动注入 Story Bible 角色外貌/性格/场景设定防穿帮）、剧本 AI 润色、AI 一致性审稿
  - 分镜表拆解（自动关联 CharacterIDs / LocationID 并拼接一致性 VisualPrompt）、单镜 AI Reroll
- `backend/internal/media`：异步媒体任务队列（Worker Pool + SSE 事件发布 + 取消/重试）与可插拔适配器（`openai_compat` 生图 / `mock` 本地电影级 SVG 分镜卡与模拟视频音频占位 / `webhook` 第三方即梦、可灵、ComfyUI、TTS 接口适配）。
- `backend/internal/exporter`：多格式导出（标准 Markdown 剧本、JSON 分镜包、Excel 友好 UTF-8 BOM CSV 分镜表、AI 提示词合集包、剪辑时间轴 Timeline JSON）。
- `backend/internal/server`：REST API + CORS + SSE 事件流 + `/media/` 静态资源服务。
- `backend/cmd/novelfilm`：服务启动入口（自动预置默认配置与内置示例短篇小说模板）。

## 3. REST API 契约（必须严格遵守）

### 系统与模型配置
- `GET  /api/health` -> `{ "status": "ok", "version": "0.1.0" }`
- `GET  /api/settings` -> `AppSettings`（脱敏）
- `PUT  /api/settings` -> 更新网关、API Key（留空不覆盖既有 Key）、模型路由与媒体适配器
- `POST /api/settings/test` -> 测试大模型网关连通性
- `POST /api/settings/models` -> 动态拉取 `/models` 并保存

### 项目与小说拆章
- `GET    /api/projects` -> `{ "projects": Project[] }`
- `POST   /api/projects` -> 创建项目
- `GET    /api/projects/{id}` -> `Project`
- `PUT    /api/projects/{id}` -> 更新项目信息
- `DELETE /api/projects/{id}` -> 删除项目
- `POST   /api/projects/sample` -> 一键创建带高质量示例短篇小说（3章）的演示项目
- `GET    /api/projects/{id}/chapters` -> `{ "chapters": Chapter[] }`
- `POST   /api/projects/{id}/chapters/import` -> `{ "raw_text": "...", "auto_split": true, "max_chars_per_chapter": 3500 }` 自动拆章入库
- `PUT    /api/projects/{id}/chapters/{chapterId}` -> 编辑章节
- `DELETE /api/projects/{id}/chapters/{chapterId}` -> 删除章节
- `POST   /api/projects/{id}/chapters/{chapterId}/summarize` -> AI 生成章节摘要与关键事件

### Story Bible（设定防穿帮库）
- `GET  /api/projects/{id}/bible` -> `StoryBible`
- `PUT  /api/projects/{id}/bible` -> 保存完整 StoryBible（支持编辑角色/场景/道具/锁定状态）
- `POST /api/projects/{id}/bible/extract` -> `{ "chapter_ids": [] }` AI 从选定章节提取并合并 StoryBible（保留 Locked 项）

### 分集剧本
- `GET    /api/projects/{id}/episodes` -> `{ "episodes": Episode[] }`
- `POST   /api/projects/{id}/episodes` -> 手动新建分集
- `POST   /api/projects/{id}/episodes/generate` -> `{ "chapter_ids": [], "episode_number": 1, "title": "", "target_duration_sec": 120, "extra_instruction": "" }` AI 生成分集剧本
- `PUT    /api/projects/{id}/episodes/{epId}` -> 保存/编辑分集剧本
- `DELETE /api/projects/{id}/episodes/{epId}` -> 删除分集
- `POST   /api/projects/{id}/episodes/{epId}/polish` -> `{ "instruction": "..." }` AI 按指令润色/改写剧本
- `POST   /api/projects/{id}/episodes/{epId}/review` -> AI 对照 Story Bible 执行防穿帮一致性审稿

### 分镜看板
- `GET    /api/projects/{id}/episodes/{epId}/shots` -> `{ "shots": Shot[] }`
- `POST   /api/projects/{id}/episodes/{epId}/shots/generate` -> `{ "shot_count_hint": 8, "extra_instruction": "" }` AI 将分集剧本拆解为分镜表
- `POST   /api/projects/{id}/episodes/{epId}/shots` -> 手动新增分镜
- `PUT    /api/projects/{id}/shots/{shotId}` -> 编辑单镜（景别/运镜/Prompt/选择历史版本等）
- `DELETE /api/projects/{id}/shots/{shotId}` -> 删除单镜
- `POST   /api/projects/{id}/shots/{shotId}/reroll` -> `{ "instruction": "..." }` AI 重新设计该单镜及提示词

### 异步媒体任务队列 & SSE
- `GET  /api/projects/{id}/jobs` -> `{ "jobs": MediaJob[] }`
- `POST /api/projects/{id}/jobs` -> `{ "target_type": "character|location|shot", "target_id": "...", "kind": "image|video|tts", "adapter": "", "prompt": "", "negative_prompt": "" }` 提交异步媒体任务
- `POST /api/projects/{id}/episodes/{epId}/jobs/batch` -> `{ "kind": "image|video|tts", "adapter": "" }` 批量为整集未生成镜头提交任务
- `POST /api/projects/{id}/jobs/{jobId}/retry` -> 重试失败任务
- `POST /api/projects/{id}/jobs/{jobId}/cancel` -> 取消排队/运行中任务
- `GET  /api/events` -> SSE 实时事件流（支持 `?project_id=` 过滤）
- `GET  /media/{projectId}/{fileName}` -> 静态媒体资源访问

### 导出中心
- `GET /api/projects/{id}/export?format=script_md|storyboard_json|storyboard_csv|prompts_txt|timeline_json&episode_id=` -> 直接返回下载内容与合适 `Content-Type` / `Content-Disposition`
