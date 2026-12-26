# 个人知识库发布验收 · 接口与前端完整性

本次按仓库内实际 JS、Go 和 SQLite 迁移核查。接口表中的路径均省略 `/api/knowledge/`。测试使用临时库和测试服务，不接触个人数据库。所有数字只代表本次运行。

## 自动核查结果

| 核查范围 | 实际结果 | 边界 |
| --- | --- | --- |
| 请求方法与路径 | 161 处调用，对应 97 组 HTTP 方法与路径，均找到 Go 分发分支 | 静态推导，不代表每条路由都发起过请求 |
| 服务端额外路由 | 另有 `GET trash`，上述前端入口没有使用 | 现行页面走 `GET recycle`，保留旧接口 |
| 主界面操作 | 50 个字面量 `data-kb` 或共用按钮动作找到分发入口 | 不包括全部动态键和各组件私有事件。匹配处理器不证明每次点击的结果 |
| 工具页 | 7 个 `lazy` 注册的模块导出匹配 | 图谱、统计、模板、回收站、导入、导出、备份。浏览器网络加载和跳转须另测 |
| 占位与测试残留 | 审查自有业务 JS、Go 中 TODO、FIXME、待开发、敬请期待、尚未实现、未开放、示例数据、mock、模拟数据、开发中等匹配 | 命中待办功能标识和模板文字，未见占位处理器或示例数据注入。未检查个人数据，也未将第三方资源纳入此扫描 |

`tools/knowledge-contracts.test.mjs` 使用已有开发依赖 Prettier 的 Babel 解析器读取 `frontend/pages/knowledge` 顶层 JS。识别 `request`、`this.request`、`api`、`attachmentBlob`、`download`，展开条件分支、查询参数包装及笔记、回收站等动态路径。服务端读取 `backend/internal/knowledge` 顶层非测试 Go 的路由字面量，并单独核对备份、导入、导出与一致性检查的分发形式。新增请求封装、目录层级或路由写法时应更新脚本。脚本没有对所有消息进行类型推导，不验证身份、SQL、响应数据或交互时序。

## 关键字段与响应人工复核

前端入口见 `frontend/shared/api.js:21` 和 `frontend/pages/knowledge/knowledge.js:58`。有请求体时使用 POST，否则使用 GET。普通请求为 JSON，文件用 FormData，认证附件通过同一请求封装取得 Blob。后端 `backend/routes.go:46` 使用统一 Guard，知识库 AI 限本机。普通业务 JSON 由 `backend/internal/knowledge/http.go` 的 `post` 严格解码。下列为重点字段抽查，文件名分别相对前端知识库页面及后端 knowledge 包。

| 业务 | 前端请求与消费 | 服务端证据 |
| --- | --- | --- |
| 目录和排序 | `tree.js` 的 GET tree 传 bookId、parentId，读取 nodes 和 treeRevision。POST nodes/reorder 使用同级 ids 和 treeRevision，POST nodes/move 携带节点 id、revision、bookId、parentId、beforeId | `model.go:32`、`move.go:15`、`http.go:92`。HTTP 用例还断言树不带 body |
| 编辑和离线同步 | `editor.js`、`offline-sync.js:41` 的 POST documents/save 提交 id、revision、instanceId、userId、title、body，编辑器还传 auto。草稿副本 POST documents/create 可带 requestId。确认返回内容和归属后才移除对应草稿 | `documents.go:12`、`documents.go:76`、`model.go:48`。副本重试检查既存内容 |
| 文档历史 | `history.js:163` 以 id 取列表，以 id 和 revision 获取旧正文。POST documents/restore-version 分开传当前 revision 和目标 version | `http.go:84`、`history.go:25`。旧版本列表与正文查询分离 |
| 图片和文件 | `uploads.js:3` 的 POST attachments/upload 提交 documentId、instanceId、userId、file，使用 name、mime、path 生成相对引用。读取使用 GET attachments/file?id=… | `file_http.go:20`、`file_http.go:131`。单文件上限 32 MiB，服务端返回 assets 下的逻辑路径 |
| 搜索与关联 | `discovery.js:165` 的 GET search 传 q、scope、bookId、sort、tags、from、to、offset，消费 items、more、engine。`links.js:165` 按 sourceRevision 校验 outgoing、incoming 和 related | `search.go:15`、`links.go:101`。搜索返回摘要，链接面板区分失效引用 |
| 回收站 | `recycle.js:177` 先 POST recycle/impact，按 items 或 all 预览涉及库、目录、文档、笔记和附件，确认后 POST recycle/purge 加 token 和 confirm，指定恢复支持 bookId、parentId | `recycle.go:29`、`recycle.go:126` |
| 导入 | `import.js:146` 的 POST import/preview 与 import/apply 都发送 file、bookId、parentId、strategy。应用时还传 token、confirm、jobId。GET import/progress 按 id 读取 done、total | `import_http.go:24`、`import_http.go:87`、`import_http.go:123`。覆盖和普通导入的确认值分别为 OVERWRITE 和 IMPORT |
| 备份 | `backups.js:183` 支持备份 id 或上传 file。POST backups/preview 返回 backup、current、token、scope，POST backups/restore 需提交 token 和确认文字 | `backup_http.go:103`、`backup_http.go:254`。重新校验当前摘要与实例，恢复成功返回 restored、safety。整项目快照限本机 |
| 图谱 | `graph.js:148` 的 GET graph 传 scope、id、bookId、tagId、limit、depth、hideIsolated，消费 nodes、edges、truncated | `graph.go:39`。深度 1–4，节点上限参数 3–500 |
| AI 问答 | `qa.js:256` 的 POST ai/retrieve 提交模型 id、revision、范围、模式、问题、上文和会话选项，POST ai/ask 补 digest 与 confirmRemote，读取 turn 和 sessionId | `rag_prompt.go:18`、`rag_http.go:14`。使用受控服务测试流式返回、中断、取消、权限和会话历史，不代表真实模型质量 |

### 数据库映射

- `backend/internal/storage/knowledge.go` 按 `kb_migrations` 递增迁移。001 将 `kb_books`、`kb_nodes`、`kb_documents` 分离。节点的 book_id、parent_id、sort_order 对应 bookId、parentId、sortOrder，根目录空字符串入库时转为 NULL。正文按 node_id 读取，树模型单独给出 hasChildren。
- 002–005 涵盖作用域、历史、附件及版本引用、收藏、置顶、访问记录、标签和搜索。搜索索引的可用性与降级逻辑另见 `backend/internal/storage/knowledge_search.go`。006–009 分别覆盖快速笔记、文档链接、每日笔记和回收站原路径。
- 010–012 覆盖 AI 摘要、指令、会话、来源、授权、模板与附件。013 中归档使用独立 `kb_book_archives` 表，不能按 `kb_books.archived` 取值。编辑趋势有单独的 `kb_edit_coverage` 和 `kb_edit_events`。这些为结构核对，未对每一列进行随机数据往返测试。

### 错误、弹窗与加载状态

`http.go:150` 区分 400 输入、404 资源、409 版本/树/作用域等冲突、413 大小限制、503 数据库繁忙和 500 通用错误。`frontend/shared/api.js:38` 处理 401 配对失效、实例变化、非成功响应和 SSE 完成标识。普通 JSON 以外的代理错误页可能只触发解析异常，未模拟所有反向代理行为。

`knowledge.js` 的 refresh 用序号隔离过期请求，finally 复位 aria-busy，错误页提供重试和返回入口。搜索按序号丢弃过时结果，显示空结果与重试。图谱和关联面板有空状态。`layers.js` 管理对话框、抽屉、历史和焦点恢复。移动目录的上一级与重试由 `forms.js:131` 就地处理，撤销提示由 `workspace-ux.js:214` 处理。此处为源码复核，未将所有弹窗、移动输入法、原生返回键及每个按钮逐一标记为真机通过。

## 复现与运行结果

在仓库根目录、团队既有 Go 与 tools 开发依赖可用时运行。下列定向用例与全量回归可能重叠，不能相加计算总数。

```powershell
node --test tools/knowledge-contracts.test.mjs tools/knowledge-ai-stream.test.mjs tools/knowledge-history.test.mjs tools/knowledge-uploads.test.mjs
go test -count=1 ./backend ./backend/internal/storage ./backend/internal/knowledge -run '^Test(Knowledge|Personal|RAGHTTP|LinkedZIPAndHTTP|BackupRestoreIsolation|ImageTransferAndPortableExport|FileReferenceRetentionAndRecovery|NoteConversionAndAttachments|LinkLifecycle|ImportSourceReferences|DailyConcurrentAndStable|AIDocument)'
go test -count=1 -v ./backend/internal/knowledge -run '^TestKnowledgeQueryScale$' -args -kb-query-scale
```

Node 16 项通过，含上述两项静态检查。Go 定向测试三个包通过，涵盖并发保存、无效输入、历史恢复、搜索、附件、备份隔离、旧结构升级、迁移回滚、新版本拒绝和受控 AI 服务。规模用例默认跳过，已用第三条命令单独启用，100、1,000、5,000、10,000 篇均通过。

万篇样本中，后端操作按测试批次统计的中位耗时为首页 2.580 ms、目录 100 项 0.260 ms、打开 0.035 ms、搜索 3.954 ms、短词 11.228 ms、标签 0.501 ms、链接 14.361 ms、保存 1.144 ms、移动 0.716 ms。数值来自本次临时库的一次运行，不包含网络、HTTP 和浏览器绘制时间，不作为发布时延保证。
