---
name: novelfilm-arch
description: NovelFilm 项目架构规范与前后端契约约定
---

# NovelFilm 开发规范

1. **后端零外部依赖**：`backend/` 必须严格只使用 Go 标准库（Go 1.24+），禁止在 `go.mod` 引入任何第三方包，保证离线秒级编译与 `go test ./...` 通过。
2. **领域模型冻结**：`backend/internal/domain/types.go` 是全局单一数据源（Single Source of Truth），所有后端包与 API 必须直接复用其中的结构体与 JSON 字段标签，不得破坏性重命名。
3. **JSON 容错**：解析大模型返回的 JSON 时，必须兼容 ```json 代码块包裹、前后说明文字及常见轻微格式问题，解析失败时给出明确可读错误。
4. **线程安全与原子写入**：所有存储写入必须加锁并使用临时文件 + rename 原子落盘，避免并发损坏 JSON 文件。
5. **一致性保护**：Story Bible 重新抽取合并时，必须保留用户标记 `Locked: true` 的角色、场景和道具不被覆盖。
6. **错误与空切片规范**：Go 返回给前端的 JSON 切片字段（如 `projects`、`chapters`、`characters`、`shots`、`jobs`）必须初始化为空切片 `[]T{}` 而不是 `nil`，避免前端拿到 `null`。
7. **验证要求**：后端修改后必须运行 `go test ./...`（在 `backend/` 目录下）验证通过；前端修改后必须运行 `npm run build` 验证 TypeScript 与 Vite 打包通过。
