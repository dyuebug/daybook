# 个人知识库第五阶段 · 图片和附件

[返回知识库开发文档](../knowledge.md) · [迁移 SQL](../../backend/internal/storage/migrations/003_knowledge_attachments.sql) · [后端入口](../../backend/internal/knowledge/http.go) · [编辑器](../../frontend/pages/knowledge/editor.js)

## 使用流程

1. 打开文档并进入编辑或分屏模式。在插入点点「上传图片」或「上传附件」，可多选。也可把文件拖入源码框，或直接粘贴剪贴板图片。窄屏工具栏另有「拍照上传」，由系统决定是否调用相机。
2. 每个文件单独排队。失败可重试或取消，超限和空文件须重新选择。上传期间可以继续打字。引用按选择顺序写回原来的插入点，保留选区文字，组词期间等待输入法提交。切换文档时确认离开会取消尚未完成的上传。刷新不会恢复本地 File 队列。
3. 引用插入后走既有草稿和自动保存流程。**上传成功和文档已保存是两个状态**。在「已保存」后再离开。上传已提交但客户端未收到响应时，再次上传会生成另一份文件，可在管理页核对。
4. 阅读时点击图片打开大图。支持滚轮、双击、双指缩放、拖动放大后的图片、左右滑动或方向键切换、查看原图、下载、复制相对路径和移除引用。系统返回优先关闭预览。图片说明优先使用 Markdown title，其次使用 alt。图片读取失败可点重试。
5. 文件卡显示原名、类型和大小，支持下载、复制 Markdown、移除当前引用。浏览器允许时可在新窗口预览 PDF，若无内置 PDF 阅读器或弹窗被阻止，使用下载。删除引用需确认，若同样的源码也出现在代码示例中而无法定位，请手动编辑 Markdown。
6. 知识库首页 → 附件管理（`#knowledge/attachments`）显示全库统计。支持按文件名、图片、其他文件、扩展名、未引用、可清理筛选，按时间或大小排序。查看引用可核对知识库、文档、正文或历史修订号和行号。历史记录的「打开文档」进入当前正文，再从历史入口查看对应修订。回收站项目须先恢复。

## 文件和引用

上传采用原文件字节，单文件非空、上限 **32 MiB**。图片单边不超过 32768 像素，总像素不超过 6400 万。未生成缩略图。ZIP 读取目录，不在服务器解压。格式检查不能替代病毒扫描。

| 类型 | 检查方式 |
| --- | --- |
| JPG、JPEG、PNG、GIF、WebP | 按图像头读取真实格式和尺寸，WebP 通过 `golang.org/x/image/webp` 注册 |
| TXT、MD、Markdown | UTF-8 文本，无 NUL |
| PDF | 文件头与末尾标记 |
| DOC、XLS | OLE 容器标识和主数据流名 |
| DOCX、XLSX | ZIP 结构、内容类型目录项和对应主文档 |
| ZIP | 文件签名和中央目录 |

服务器只用随机 128 位 ID 和已验证扩展名生成存储名。文件在 `<实际 -data 目录>/assets/`，SQLite 保存元数据。不要把此目录映射为静态资源目录。上传、读取、导出和删除均经既有 Guard。原始文件名只作显示和下载名称，重名不覆盖。除图片外均按下载处理。下载设置 nosniff，图片和 PDF 由页面认证请求取得 Blob，文档切换时释放。分离版沿用同源 `/api/` 代理，无需在正文保存端口、配对码或临时 URL。

```markdown
![流程图](assets/31f4ea0ec5214c03a2eac74758f1a604.png "保存与恢复流程")
[使用说明](assets/1ff96038b189462eac605ea270b2a3bf.pdf)
```

以上 ID 仅示意语法。保留 `assets/<32 位小写十六进制 ID>.<小写扩展名>` 原样。复制的链接用于同一实例下的文档或导出目录。编辑器不会写入 Base64 或把正文发送给外部服务。普通远程图片仍遵守原有过滤规则。

## 接口

沿用 `/api/knowledge/`，请求头 `X-Daybook: 1`，配对端另带 `Authorization: Bearer <配对码>`。浏览器使用共享 API 和当前会话。下表为相对路径。

| 方法 | 路径 | 参数与响应 |
| --- | --- | --- |
| POST | `attachments/upload` | multipart/form-data 每次一个 `file`。编辑器还提交 `documentId,instanceId,userId`。返回 `id,name,ext,mime,size,width,height,path,createdAt,updatedAt`。上传本身不修改正文 |
| GET | `attachments` | 可选 `q,type,sort,offset`。响应 `total,bytes,images,unused` 为全局统计，`count` 为匹配数，`items` 每页最多 20 个 |
| GET | `attachment?id=…` | 单个可用附件元数据。列表和详情额外有 `orphan,eligible,pending,until`，时间均为 Unix 毫秒 |
| GET | `attachments/refs?id=…` | 返回数组，每项含 `id,bookId,book,title,revision,deleted,lines`。id 为文档 ID，revision 为 0 代表正文，行号从 1 起 |
| GET | `attachments/file?id=…` | 受认证的原文件，支持 Range。图片加 `download=1` 可强制下载 |
| POST | `attachments/delete` | JSON 如 `{"ids":["附件ID"],"confirm":true}`，每次 1 至 20 个不同 ID。成功返回 `{"deleted":1}` |
| GET | `documents/export?id=…` | 传文档 ID，返回已保存正文及其引用原文件的 ZIP |

列表 `q` 匹配文件名子串，`type` 允许空、images、files、unused、eligible 或小写扩展名。默认最新优先，`sort` 另支持 oldest、largest、smallest。offset 从 0 起。例如 `GET /api/knowledge/attachments?q=笔记&type=txt&sort=largest&offset=0`。

失败沿用 JSON 的 `error`。400 表示格式、确认或参数问题，401/403 为配对或请求检查失败，404 表示资源不可用，413 表示超限。409 的 `ATTACHMENT_CONFLICT` 表示清理条件变化或提交了已删除路径，先核对清单或修改失效链接，避免覆盖本地草稿。实例或文档冲突继续走 `SCOPE_CONFLICT` 和 `REVISION_CONFLICT`。500 删除失败需刷新后仅重试剩余项。

## 生命周期与运维

迁移 003 在同一 SQLite 连接上创建四张表，不改写既有 Markdown 和快照。原有记账图片的存储方式保持不变。

| 表 | 关键字段和职责 |
| --- | --- |
| `kb_attachments` | id 主键，name、ext、mime、size、sha256、width、height、created_at、updated_at、deleted_at，唯一生成列 path，按时间及大小索引 |
| `kb_document_attachments` | node_id 与 attachment_id 复合主键，lines 存 JSON 行号数组，created_at 记录关联写入时间 |
| `kb_version_attachments` | node_id、revision、attachment_id 复合主键，lines 对应历史内容，快照被裁剪时级联移除 |
| `kb_removed_attachments` | path 主键与 deleted_at，保留已清理的随机路径，拒绝旧草稿重新写入失效链接 |
| `kb_note_attachments`（迁移 006） | note_id 与 attachment_id 复合主键，记录快速笔记的引用行号与时间 |

正文新增、修改和历史恢复在文档事务内扫描规范路径，按附件记录所有位置。快照建立独立关联，两张关联表都有附件反查索引。多篇共享、跨库移动、回收站和可恢复版本均保留引用。为防误删，代码示例里的规范路径也会被计入。未知相对路径按旧 Markdown 保留，无法自动补齐不存在的原文件。

**清理只由用户发起**。上传后或最后一次解除引用后保护 7 天，历史裁剪也重启保护期。「未引用」包含尚在保护期内的文件。其他设备的未提交草稿对服务端不可见，清理前请先同步并核对。选择「可清理」后逐项或按页勾选，检查名称、大小、路径，明确确认永久删除。同一批次先在事务中复核全部引用与保护期，再统一标记。已标记文件暂停读取和新增引用。随后逐个移除磁盘文件并清理元数据，文件已不存在时可继续完成。崩溃或磁盘错误可能使部分项处于「删除待重试」，修复权限或占用问题后刷新、重试。已完成的项无法通过重试撤回。

**导出与备份**。编辑器有待保存内容、冲突或待处理上传时禁用导出。单篇 ZIP 含 `document.md` 和按路径去重的 `assets/`，导出核对字节数与 SHA-256，缺失或损坏则中止。完整解压后用本地 Markdown 阅读器打开，保持相对目录不变。导出使用服务端临时空间，浏览器下载需要容纳整个 Blob。单篇 ZIP 不包含历史、回收站、其他文档或本地草稿。

第七阶段新增[笔记附件](notes.md)。附件管理可打开引用笔记，笔记回收站也阻止清理。转为文档时复用原文件并建立独立文档引用。每日笔记使用普通文档规则。两种文档 ZIP 都将内部引用转为相对路径，只有确认[含引用导出](links.md#导出范围与已知限制)后才打包一层可见目标及其附件。

第八阶段的[迁移 ZIP](export.md)按选择范围打包关联附件。[知识库逻辑备份](backup-restore.md)还包括历史、回收站和未被引用的已登记附件，校验失败时不会发布。恢复不会自动清除原目录里的旧文件。

升级或迁移机器前，先同步草稿、停止访问同一目录的服务，完整复制 `-data` 目录，包括 daybook.db、存在的 WAL/SHM 和 assets。用副本重启并抽查正文、历史及附件。回退前另存升级后的完整数据，再用旧程序打开升级前的完整副本。不要删除迁移记录或只替换数据库。上传异常通常会清除未入库文件，进程强制中止仍可能留下未登记文件或临时 ZIP。管理页只统计已登记附件，手工排查前先停服备份。

## 验证与复测

本次在 Windows、Go 1.24 和 Node 22.22 环境执行了全仓 Go 测试、go vet、go mod verify 和 28 项 Node 测试，均通过。在独立副本执行 `scripts/build.ps1 -NoStop -Target all`，三个 Release 目标构建成功。单程序和分离版均通过 Edge 桌面与 360px 触摸模拟，包括 PNG 与 WebP 多选、引用行号、ZIP 下载、取消删除和批量清理。单程序另通过保存恢复与整站冒烟测试。

浏览器粘贴和拖放采用合成事件，文件选择器由 Playwright 填入文件。PDF 检查预览入口及 Blob 导航，未检查每页排版。Go 测试验证配对访问规则，尚未在真实局域网设备上完成配对和慢网传输测试。未验证 Android 真机、WebView、完整生产备份还原或所有 Office 版本。

仓库根目录执行，浏览器脚本使用独立的 artifacts 测试目录。需要已有 Playwright、Edge 和支持 `node:sqlite` 的 Node，清理用例只调整脚本新建库中两条测试记录的保护时间。

```powershell
go test -count=1 -timeout 120s ./...
go vet ./...
node --test (Get-ChildItem tools/*.test.mjs).FullName
node tools/knowledge-smoke.cjs
node tools/knowledge-save-smoke.cjs
# 使用本次构建的分离版程序时
node tools/knowledge-smoke.cjs .\daybook-backend.exe .\daybook-frontend.exe
```

| 场景 | 验收重点 |
| --- | --- |
| Go 临时库、临时文件 | 旧库升级和重启、中文重名、格式与大小、配对、范围下载、写入失败补偿、批量回滚、历史保护、删除重试、失效链接及 ZIP 内容 |
| 桌面浏览器 | 多选、模拟粘贴和拖放、网络中断和重试、上传时继续输入和切文档、删除单处引用、图片重试、下载、PDF 入口和管理页 |
| 360px 触摸模拟 | 文件选择、capture 声明、缩放、滑动、返回优先关闭、引用行号、取消清理和批量确认 |
| Android 真机与 WebView，待验证 | 相册多选、相机授权及实际回传格式、输入法切换、后台恢复、下载保存、PDF 系统打开、横竖屏和系统返回 |

手工复测建议在独立测试库上传两份同名图片和一份中文 PDF，复制引用到第二篇。删除第一篇后在第二篇下载并核对原文件。还原第一篇、移除引用再恢复旧版本，确认管理页仍能列出引用。最后导出 ZIP，断网解压验证图片和文件。Android 使用真实配对连接复测，不支持的相机格式应显示失败且保留原文。
