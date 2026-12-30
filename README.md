# NovelFilm Studio · 全链路小说改编影视工作台

前后端分离的 AI 小说改编影视全链路工作台（Go 零外部依赖后端 + React/Vite/TypeScript 电影感暗黑工作台前端），预置对接国产大模型 OpenAI 兼容网关（SuperCoding）。

## 核心功能闭环

1. **小说导入与智能拆章**：支持粘贴长文本或上传 `.txt`/`.md`，自动识别中英文章节标题或按段落字数切分，支持 AI 一键生成章节摘要与关键事件。
2. **Story Bible（防穿帮设定库）**：由国产大模型抽取世界观、角色定妆卡、场景美术设定、关键道具与时间线；支持单卡片「锁定防 AI 覆盖」，支持一键生成角色定妆照与场景概念图。
3. **分集剧本与防穿帮审稿**：自动注入 Story Bible 设定编写标准影视分集剧本，支持在线编辑、导演指令 AI 精修润色、以及 AI 一致性审稿（自动排查人物 OOC、时间线矛盾与道具穿帮）。
4. **分镜看板（Storyboard）**：自动将剧本拆解为专业分镜镜头（镜号、景别、视角、运镜、时长、角色/场景绑定、中英文生图与图生视频 Prompt），支持卡片/表格双视图、单镜 AI 重设计（Reroll）、单镜与整集批量渲染以及多版本抽卡切换。
5. **异步媒体任务队列 & 可插拔适配器**：内置 Worker 并发队列与 SSE 实时进度推送，支持生图（SuperCoding `/images/generations` / 本地电影级 SVG 分镜卡 Mock / 外部 Webhook）、图生视频（Mock / 外部可灵·即梦·ComfyUI Webhook 异步轮询）与配音 TTS（Mock WAV / OpenAI-compat / Webhook）。
6. **专业导出中心**：一键导出标准 Markdown 剧本、Excel 友好 UTF-8 BOM CSV 分镜表、JSON 分镜包、AI 视觉提示词合集包、以及带 SMPTE 时间码的三轨剪辑时间轴 JSON。

## 快速启动

### 1. 启动后端（默认监听 `http://127.0.0.1:8090`）

```powershell
cd D:\Project\novelfilm\backend
.\bin\novelfilm.exe
# 或直接运行源码：go run ./cmd/novelfilm
```

### 2. 启动前端（默认监听 `http://127.0.0.1:5173`）

```powershell
cd D:\Project\novelfilm\frontend
npm install
npm run dev
```

浏览器打开 `http://127.0.0.1:5173`，点击左侧 **「一键体验示例小说」** 即可体验从《长安雨夜：青铜镜》到 Story Bible、分集剧本、分镜看板与导出的全流程！
