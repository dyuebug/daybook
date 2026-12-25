# 个人知识库

第一阶段提供 SQLite 存储和 HTTP API。第二阶段接入知识库首页、目录树和只读文档区。已有记事本继续使用原表和读写方式。

## 第二阶段页面与验收

桌面在「计划与记录」中打开「知识库」，手机从底栏「更多」进入。列表地址为 `#knowledge`，已删除列表为 `#knowledge/deleted`。库首页使用 `#knowledge/<库 ID>`，文档使用 `#knowledge/<库 ID>/<文档 ID>`。在其他设备上访问时沿用日序的配对流程。

1. 在空列表创建知识库，返回列表编辑名称、简介、图标和颜色。先取消一次删除，再确认删除，从「已删除」恢复。
2. 在库首页创建目录和文档。右键目录或打开行尾菜单，创建子目录并重命名。点击文档查看只读正文。左右侧栏可分别收起，右栏预留大纲区域。
3. 将节点拖到另一行上沿或下沿以调整顺序，拖到目录中间以移入，拖到「根目录」以移出。尝试把目录移到自身子目录中，应看到错误且层级不变。
4. 刷新文档链接，检查目录自动展开并高亮文档。折叠无关目录并切换主题，重新打开核对状态。展开状态按库保存在当前浏览器，主题和侧栏偏好仅用于知识库页面。
5. 在 360px 宽度下打开目录抽屉，长按节点，连续返回两次应依次关闭菜单、抽屉。用「移动到…」选择目标库、目录和插入位置。跨库移动当前文档后，返回应显示原库首页。
6. 在两个窗口打开同一文档，一个窗口重命名后，在旧窗口再重命名。旧窗口应提示冲突并重读服务端内容。断网刷新，恢复网络后点击「重试」。

在仓库根目录运行 `node tools/knowledge-smoke.cjs` 可构建单程序并启动真实接口和 Edge 触摸模拟。使用已构建的分离程序时运行 `node tools/knowledge-smoke.cjs ./daybook-backend.exe ./daybook-frontend.exe`。脚本使用临时端口和独立数据，截图保存在 `artifacts/knowledge-*`。第二阶段没有新增数据库迁移，回退界面时保留第一阶段的后端和数据库，换回与之配套的旧前端或单程序即可。

## 数据与迁移

`storage.Open` 在原数据库连接上应用内嵌迁移 `001_knowledge.sql`。建表、建索引和登记版本一起提交，失败时回滚本次知识库迁移。重启跳过已应用的版本。遇到同名表冲突、版本断档或超出程序支持范围的版本，停止启动并保留数据，先核对数据库及程序版本。

| 表 | 内容 |
| --- | --- |
| `kb_migrations` | 版本号和应用时间 |
| `kb_books` | 名称、描述、图标、颜色、顺序、元数据版本、树版本和时间 |
| `kb_nodes` | 目录和文档共享的 ID、库、父目录、类型、标题、位置、版本、时间和删除批次 |
| `kb_documents` | 以节点 ID 为主键的正文，每篇一个当前版本 |

ID 使用服务端生成的随机字符串，时间字段为 Unix 毫秒。根节点的父 ID 存为 NULL，API 返回空字符串。复合外键在事务提交时检查父子是否同库。显式索引分别服务于库列表、同级排序及子树遍历、恢复批次、回收列表。正文按单篇加载。

## 接口清单

统一前缀 `/api/knowledge/`。沿用现有本机及配对访问规则，必须带 `X-Daybook: 1`。配对端还需 `Authorization: Bearer <配对码>`。浏览器使用同源地址。POST 请求为 UTF-8 JSON 对象，表中的问号表示可选字段。

| 方法 | 路径 | 请求与成功响应 |
| --- | --- | --- |
| GET | `books` | 返回可见知识库数组，使用 `?deleted=1` 单独列出已删除库 |
| GET | `book?id=…` | 返回知识库详情 |
| POST | `books/save` | 新建传 `name, description?, icon?, color?`，更新还要传 `id, revision`。返回库 |
| POST | `books/delete` | `id, revision`，返回隐藏后的库 |
| POST | `books/restore` | `id, revision`，返回恢复后的库 |
| GET | `tree?bookId=…&parentId=…` | 省略 parentId 查根层。返回 `{treeRevision,nodes}`，按需逐层查询 |
| GET | `node?id=…` | 目录或文档元数据，含 `kind, hasChildren`，没有正文 |
| POST | `folders/create` | `bookId, parentId?, title`，返回新目录 |
| GET | `document?id=…` | 返回文档元数据和 `body` |
| POST | `documents/create` | `bookId, parentId?, title, body?`，返回新文档 |
| POST | `documents/save` | `id, revision, title, body`，返回保存后的文档 |
| POST | `nodes/rename` | `id, revision, title`，返回更新后的节点 |
| POST | `nodes/move` | `id, revision, bookId, parentId?, beforeId?`，返回移动后的节点 |
| POST | `nodes/reorder` | `bookId, parentId?, treeRevision, ids`，返回重排后的这一层 |
| POST | `nodes/delete` | `id, revision`，返回软删除后的节点 |
| GET | `trash?bookId=…` | 返回该库每个删除批次的根节点数组，无正文 |
| POST | `nodes/restore` | `id, revision`，返回恢复后的节点 |

### 一致性约定

- 标题和库名去首尾空白，非空、单行、最多 200 字符。描述最多 2000 字符。图标名以小写字母开头，仅允许小写字母、数字、连字符，最长 48 字符。颜色格式为 `#RRGGBB`。
- 正文最大 2 MiB，按 UTF-8 字节计。保存须传完整标题与正文，显式传空串可清空。内容未变时保存不增加版本。文档标题与正文共享节点 `revision`，从 1 开始，移动、删除、恢复也会更新对应节点版本。没有历史快照。
- `treeRevision` 是全库的结构版本。创建、移动、重排、删除和恢复改变它。整层重排必须提交该层全部可见节点 ID，每个只出现一次。纯重排不影响正文版本。标题或正文编辑不会改变树结构版本。
- `bookId` 指目标库。必须使用可见库及其有效目录，不能挂到文档、自身或后代下。根节点为第 1 层，含文档最多 64 层。可用 `beforeId` 插到目标同级某节点之前，省略则放在末尾。跨库时整棵子树一起移动，保留 ID、正文和原删除批次，更新所有移动节点版本与两库树版本。重新读取后代再编辑。
- 删除目录仅标记当时可见的子树。恢复时只恢复同一批次，已单独删除的文档保持隐藏。父目录被删时先恢复父目录。原位置被占时追加到同级末尾。整库删除只隐藏该库，保留节点状态。没有永久删除接口。

成功返回 HTTP 200 和表列对象或数组。失败返回带 `error` 的 JSON。400 为参数、父级、循环或深度错误，401/403 为访问被拒，404 为资源不可见或不存在，413 为内容超限，503 为数据库繁忙，500 为内部错误。409 的 `code` 可为 `REVISION_CONFLICT`、`TREE_CONFLICT` 或 `RESTORE_CONFLICT`。保留本地草稿，重新读取并核对差异再提交，或先恢复上级目录。

## PowerShell 手动验收

在仓库根目录的独立终端启动测试后端。仅用空闲端口和新建的临时目录，避免写入个人数据。

```powershell
$testData = Join-Path ([IO.Path]::GetTempPath()) ("daybook-kb-" + [guid]::NewGuid())
go run ./cmd/backend -port 18766 -data "$testData"
```

在第二个终端运行以下示例。端口调整后同步修改 `$base`。每次运行都会新建两个测试库。

```powershell
$base = 'http://127.0.0.1:18766/api/knowledge'
$headers = @{ 'X-Daybook' = '1' }
function Invoke-KnowledgeApi([string]$Path, [hashtable]$Payload) {
    $params = @{ Uri = "$base/$Path"; Headers = $headers; ErrorAction = 'Stop' }
    if ($null -ne $Payload) {
        $params.Method = 'Post'
        $params.ContentType = 'application/json; charset=utf-8'
        $params.Body = [Text.Encoding]::UTF8.GetBytes(($Payload | ConvertTo-Json -Compress))
    }
    Invoke-RestMethod @params
}
$a = Invoke-KnowledgeApi 'books/save' @{ name = '学习' }
$b = Invoke-KnowledgeApi 'books/save' @{ name = '归档' }
$a = Invoke-KnowledgeApi 'books/save' @{ id = $a.id; revision = $a.revision; name = '学习笔记' }
Invoke-KnowledgeApi 'books'
Invoke-KnowledgeApi "book?id=$($a.id)"
$f = Invoke-KnowledgeApi 'folders/create' @{ bookId = $a.id; title = '后端' }
$f = Invoke-KnowledgeApi 'nodes/rename' @{ id = $f.id; revision = $f.revision; title = 'Go' }
Invoke-KnowledgeApi "node?id=$($f.id)"
$d = Invoke-KnowledgeApi 'documents/create' @{ bookId = $a.id; title = '事务'; body = '初稿' }
$edit = @{ id = $d.id; revision = $d.revision; title = '事务'; body = '提交或回滚' }
$d = Invoke-KnowledgeApi 'documents/save' $edit
$tree = Invoke-KnowledgeApi "tree?bookId=$($a.id)"
Invoke-KnowledgeApi 'nodes/reorder' @{
    bookId = $a.id; treeRevision = $tree.treeRevision; ids = @($d.id, $f.id)
}
$d = Invoke-KnowledgeApi 'nodes/move' @{
    id = $d.id; revision = $d.revision; bookId = $a.id; parentId = $f.id
}
$f = Invoke-KnowledgeApi 'nodes/move' @{ id = $f.id; revision = $f.revision; bookId = $b.id }
Invoke-KnowledgeApi "tree?bookId=$($b.id)&parentId=$($f.id)"
$d = Invoke-KnowledgeApi "document?id=$($d.id)"
$d = Invoke-KnowledgeApi 'nodes/delete' @{ id = $d.id; revision = $d.revision }
Invoke-KnowledgeApi "trash?bookId=$($b.id)"
$d = Invoke-KnowledgeApi 'nodes/restore' @{ id = $d.id; revision = $d.revision }
$f = Invoke-KnowledgeApi 'nodes/delete' @{ id = $f.id; revision = $f.revision }
$f = Invoke-KnowledgeApi 'nodes/restore' @{ id = $f.id; revision = $f.revision }
$b = Invoke-KnowledgeApi 'books/delete' @{ id = $b.id; revision = $b.revision }
Invoke-KnowledgeApi 'books?deleted=1'
$b = Invoke-KnowledgeApi 'books/restore' @{ id = $b.id; revision = $b.revision }
Invoke-KnowledgeApi "document?id=$($d.id)"
```

1. 查看重排结果，应先出现文档再出现目录，树节点没有 `body`。跨库后文档 ID 保持不变，所属库为第二个库。
2. 核对节点和整库回收列表。最后一次读取的正文应为“提交或回滚”。
3. 再执行 `Invoke-KnowledgeApi 'documents/save' $edit`，旧版本应返回 409。重新读取正文，确认未覆盖。
4. 执行 `Invoke-KnowledgeApi 'nodes/move' @{id=$f.id; revision=$f.revision; bookId=$b.id; parentId=$f.id}`，自循环应返回 400。再查树确认未改变。
5. 停止测试后端，以同一个 `$testData` 和端口重启，只重跑文档详情查询，确认正文仍存在。结束后停止测试进程。

## 升级与安全回滚

1. 正式升级前停止访问该数据目录的所有日序进程，完整备份实际 `-data` 目录及旧版程序。保留同一时点的 SQLite 主文件和可能存在的 WAL、SHM 文件。用副本检查能否正常打开。
2. 如需回退，停止新版，另存一份升级后的完整数据目录。优先恢复旧版程序并保留新增表，旧版不会操作知识库表。恢复原启动参数后抽查记录、账本和设置。
3. 如需还原数据库结构，将升级前备份复制到独立目录，用旧版指向该目录，验证后再切换。该副本不包含升级后任何模块的新写入，须先保留并核对这部分数据。不要直接删表、手改版本号或单独替换正在使用的数据库文件。
