# 个人知识库第七阶段 · 快速笔记

[知识库入口](../knowledge.md) · [数据库迁移](../../backend/internal/storage/migrations/006_knowledge_notes.sql) · [接口实现](../../backend/internal/knowledge/notes.go) · [时间线](../../frontend/pages/knowledge/notes.js) · [编辑与转换](../../frontend/pages/knowledge/notes-editor.js)

## 记录与整理

- 知识库首页点「快速笔记」打开时间线，点「写一条」直接打开输入窗口。知识库页面可用 Alt+N，新建窗口中 Ctrl+Enter 或 Cmd+Enter 提交。未创建知识库时也能保存笔记。
- 直接输入 Markdown，无需标题。支持粘贴图片、拖放文件、选择多张图片或多个附件。窄屏可点拍照按钮，能否启动相机由设备决定。添加标签时可点已有标签，或输入名称后按 Enter 创建并选中。
- 时间线优先显示置顶内容，再按创建时间倒序。每次加载 20 条，长笔记先展示前 2,048 个字符，展开、编辑、复制、转换时使用完整 Markdown。按浏览器本地创建日期、正文关键词和标签筛选。点笔记下方的标签可直接筛选，点「重置」清除条件。
- 复制取得 Markdown 源码，浏览器不允许剪贴板写入时可手动复制。删除将整条笔记移至笔记回收站，可恢复。回收站保留文件、标签和置顶状态，如需批量恢复或永久删除，使用第八阶段的[统一回收站](recycle.md)。
- 「转为正式文档」使用正文首行建议标题，可修改。选择知识库后，目录选择器每次列出当前位置、祖先和子目录，切换上级可重新选择分支。默认保留原笔记，取消勾选后原笔记移至回收站。

## 持久化与一致性

迁移 006 新增 `kb_notes`、`kb_note_tags` 和 `kb_note_attachments`，使用同一 SQLite 数据库。笔记不占目录节点。复用既有标签 ID，标签合并包含回收站笔记，删除标签不删除笔记。正文保留原始 Markdown，非空，UTF-8 最多 2 MiB，每条最多 64 个标签。创建和更新时使用服务端毫秒时间，置顶、删除、恢复、转换只递增 revision，不改正文更新时间。

**草稿。** 在首页或笔记页打开输入窗口后，每次正文或标签变化都写入既有 IndexedDB 草稿库。按实例、用户、笔记和窗口标识隔离，新建草稿使用独立的 `note:new` 分组。关闭窗口后，再次新建或编辑对应笔记可查看未提交草稿摘要并选择恢复或放弃。服务端 revision 变化时旧稿只能另存新笔记。草稿存储异常时显示警告。请等「已保留本地草稿」后再关闭，页面刚打开就断网时可能无法读取实例信息。浏览器清除站点数据会丢失未提交草稿。

**附件。** 复用既有认证上传、文件检查、Markdown 相对路径、图片预览和下载。上传队列等待中文组词结束，文件尚未插入时禁止提交，关闭窗口会取消未完成的上传。尚未保存到服务器的本地草稿无法永久保护附件，孤立文件仍按[附件保护期](attachments.md)处理。服务端依据已保存的正文解析文件 ID 和行号，附件管理可查看及打开对应笔记。回收站引用也会阻止清理。移除引用会重新启动保护期。

**转换。** 一次事务内校验笔记版本、目标知识库和目录，调用正常文档创建流程，保留原笔记创建时间，复制标签，解析附件引用并写入目标文档 ID。任一步失败即整体回滚。每条笔记只绑定第一次转换的文档，重试返回同一目标。之后两份正文分别编辑，互不覆盖。目标文档改名或移动后通过稳定 ID 解析最新位置；目标在回收站时需先恢复，重复转换不会创建另一份文档。

## API

统一前缀 `/api/knowledge/`，沿用已有的 X-Daybook 头和配对认证。POST 使用 JSON。请求中的时间为 Unix 毫秒。可见状态与回收站分开查询。

| 方法 | 路径 | 参数与响应 |
| --- | --- | --- |
| GET | `notes` | q、tagId、from（含）、to（不含）、offset 可选，deleted=1 查看回收站。返回 instanceId、userId、items、more |
| GET | `note?id=…` | 单条完整笔记，含回收站笔记 |
| POST | `notes/save` | body、tagIds、instanceId、userId。创建时传 requestId，编辑时传 id 和 revision。返回已保存笔记 |
| POST | `notes/pin` | id、revision，切换置顶状态 |
| POST | `notes/delete` | id、revision，软删除 |
| POST | `notes/restore` | id、revision，从回收站恢复 |
| POST | `notes/convert` | id、revision、title、bookId、parentId（根目录为空字符串）、keep 布尔值。返回目标文档 |

笔记响应包含 id、body、tagIds、pinned、revision、createdAt、updatedAt。可选 deletedAt、documentId 和 truncated。创建请求重试时，保持 requestId、正文和标签集合一致才会重放成功。编辑时 tagIds 为完整标签集合，省略将移除标签。过期修改、无效标签关联及重复请求内容不一致返回 409。正文超限返回 413。旧浏览器可省略实例信息，当前界面始终回传列表中的实例与用户 ID。

## 验证

```powershell
go test -count=1 -v ./backend/internal/knowledge -run '^Test(Note|FileReference)'
go vet ./backend/internal/knowledge
```

2026-12-26 在隔离数据库通过[笔记测试](../../backend/internal/knowledge/notes_test.go)和现有附件回归。覆盖创建重试、编辑冲突、日期与标签过滤、摘要和完整正文、置顶、删除恢复、回收站标签合并、附件行号及不可清理、错误目录、标签复制故障回滚、四个并发转换请求、保留或删除原笔记、原始创建时间和附件关联。

额外使用真实本地服务与 Edge 浏览器 1440×900、360×740 触摸模拟验证。依次关闭并恢复中文 Markdown 草稿、创建标签、上传 PNG 和 TXT、查看图片与文件信息、置顶、搜索，在另一页面新增目标库后转入二级目录，核对目标图片、原笔记编辑、删除与恢复。未实测 Android 真机、系统相机、厂商 WebView 或浏览器突然被系统终止。
