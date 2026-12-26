# 个人知识库第六阶段 · 搜索、标签与个人首页

[开发入口](../knowledge.md) · [索引同步](../../backend/internal/storage/knowledge_search.go) · [查询](../../backend/internal/knowledge/search.go) · [首页](../../frontend/pages/knowledge/home.js) · [搜索面板](../../frontend/pages/knowledge/discovery.js) · [标签面板](../../frontend/pages/knowledge/tags.js)

## 使用与范围

- 在知识库页按 Ctrl+K 或点顶部搜索框。上下键选结果，Enter 打开，Esc 或手机返回关闭。编辑 Markdown 时 Ctrl+K 保留插入链接。搜索面板按可视视口高度适配键盘，中文组词结束后等待 220 ms 发请求，输入变化后忽略过期响应。高亮先逐段转义。打开文档时尝试滚到阅读区首个匹配文本节点，跨格式、仅源码命中或仅元数据命中时可能无法定位。
- 搜索历史在当前前端来源的 localStorage 中保留最近 8 条打开过结果的关键词，可单独清除。共享设备或同一前端切换后端前请清除历史。搜索词通过认证 GET 查询发给当前服务器，部署反向代理时应避免记录查询串。
- 首页「写入文档」沿用第六阶段的快速记录，直接保存到选定库根目录，标题留空取正文首行的前 48 个字符。第七阶段的「写一条」可在未建库时创建[独立快速笔记](notes.md)，与其他业务的记事本分开存储。
- 阅读页标题下可收藏、置顶、添加或移除标签。输入标签名实时过滤候选，Enter 选择或创建，重名时禁止重复创建。首页管理颜色、重命名、合并和删除。合并转移全部关联并去重，包括回收站关联。删除标签只移除标签和关联。常用标签按可见文档数取前 8 个，点选可查文档。
- 首页的「继续阅读」和「最近编辑」各取最近 20 篇。「置顶文档」可上下调整顺序。「我的收藏」同时保留知识库和文档。首页各列表默认显示 5 条，可分批展开。文档总数只计可见文档，附件字节数按附件元数据总和统计，包括仍占空间的未引用文件。文件删除待完成时统计可能暂时偏大。

## SQLite、索引与恢复

Windows amd64、Go 1.24.0，沿用 `modernc.org/sqlite v1.38.2`。内存数据库实际返回 SQLite 3.50.3、`ENABLE_FTS5=1`。普通 FTS5 和 trigram 表均创建成功。直接使用 trigram MATCH 搜索「知识」「知」「Go」「JS」均为 0 条，字面查询各为 1 条。无需安装分词器或启动额外服务。

[迁移 004](../../backend/internal/storage/migrations/004_knowledge_personal.sql) 为单人实例增加收藏、置顶、最近访问、访问时钟和编辑时间五张表。旧文档编辑时间以节点更新时间回填，升级以前的移动和真实编辑无法追溯区分。迁移后仅创建、标题或正文变化触发编辑时间更新。访问不改节点时间或 revision。可见文档视图排除删除的节点及整库，恢复后原标记随之可用。置顶重排在事务内校验完整可见集合，保留隐藏项的排序位置。

[迁移 005](../../backend/internal/storage/migrations/005_knowledge_search.sql) 增加标签表、关联表和 `kb_search_rows`。标签名去首尾空白、转小写后唯一，保留原始显示大小写，限 64 字符。文档和标签 ID 组合为主键，另有标签到文档的反向索引。搜索行用稳定整数 seq 映射文档 ID，dirty 部分索引定位待同步项。

1. 启动时尝试创建 `kb_document_fts`，使用 FTS5 trigram、`content=''` 和 `contentless_delete=1`。只建倒排索引，正文仍以 `kb_documents` 为准。节点标题及文档增删改触发 dirty 标记。正常创建、改名、保存和历史恢复在同一事务内同步。库名、标签、路径及删除状态直接关联业务表，移动、软删除和恢复无需重写全文索引。
2. 关键词按连续字面短语处理，SQL 参数化，FTS 内部双引号再次转义。3 个及以上 Unicode 字符优先 trigram，标题与正文 BM25 权重为 8 和 1，标题完全匹配或包含再加分。1–2 字符走 `instr(lower(...),lower(?))`，英文大小写不敏感。百分号、下划线、星号和 OR 均按字面处理。空词用于筛选浏览。短词和降级模式可能扫描所有正文，SQLite 内置 lower 对非 ASCII 的大小写折叠有限。
3. 同步失败回滚至保存点，保留待同步项。缺表、模块不可用、索引同步或 MATCH 查询出错时使用兼容查询。遇到静默缺项可在搜索面板底部点「重建索引」，从业务表重新生成映射和倒排索引，运行 FTS 完整性检查。重建失败返回 fallback 并标记待同步；底层事务或数据库本身损坏需先恢复备份。重建占用项目共享连接，大库建议空闲时操作。
4. 第八阶段[导入](import.md)在事务内同步检索，[逻辑恢复](backup-restore.md)从业务表重建索引。通过正常业务写入或保留触发器的 SQL 批量导入后，启动或第一次长词搜索会补齐待同步数据。批量替换、绕过触发器或导入外部备份后，先备份，再调用重建接口并核对样本文档。不要把 FTS 影子表作为独立备份。回滚需用与旧程序匹配的整份升级前数据，见[安全回滚](../knowledge.md#升级与安全回滚)。

## 接口清单

统一前缀 `/api/knowledge/`，沿用 `X-Daybook: 1` 和配对访问的 Bearer 凭证。POST 使用 JSON 对象。无效参数返回 400，未配对 401，来源或请求头无效 403，不存在或已隐藏的目标通常返回 404，重名标签返回 409 和 `TAG_EXISTS`。置顶集合冲突刷新后重排。

| 方法 | 路径 | 参数与响应 |
| --- | --- | --- |
| GET | `search` | 见下表。返回 `{engine,items,more}`，每页最多 20 条 |
| POST | `search/rebuild` | `{}`，返回 `{engine}`，检查是否为 trigram |
| GET | `tags` | 可选 q、documentId，返回数组，含 id、name、color、count、assigned |
| POST | `tags/save` | name、可选 id 和 color（#RRGGBB）。无 id 创建，有 id 更新。返回标签 |
| POST | `tags/set` | id 为文档 ID，另传 tagId、enabled 布尔值。返回 true |
| POST | `tags/merge` | id 为来源标签，targetId 为保留标签。返回 true |
| POST | `tags/delete` | id 为标签 ID。返回 true |
| GET | `home` | 返回 count、bytes、recent、edited、pinned、favorites。仅含元数据 |
| GET | `personal?id=…` | 返回文档 favorite、pinned、visitedAt、position |
| POST | `favorites/set` | kind 为 book 或 document，另传 id、enabled。返回 favorite |
| POST | `pins/set` | 文档 id、enabled。返回 pinned |
| POST | `pins/reorder` | ids 为按目标顺序排列的全部可见置顶文档 ID，返回 count |
| POST | `recent/visit` | 打开传 id，旧版可附 initialPosition；进度更新传 id、visitedAt、position。返回 visitedAt、position |
| POST | `recent/clear` | `{}` 清空访问记录和服务端进度，返回 cleared 数量 |

| 搜索参数 | 规则 |
| --- | --- |
| q | 可空，去首尾空白后最多 200 字符 |
| scope | all、title、body、daily。默认 all 也匹配所属库名、日期绑定和标签名。无库、标签或时间限制时可返回独立库和标签。daily 仅返回每日笔记文档 |
| bookId、tags | 库 ID、逗号分隔的标签 ID，最多 64 个不同标签，文档需同时具有全部选中标签 |
| from、to | Unix 毫秒，起点包含、终点排除。界面选至某日时用本地次日零时作为终点 |
| sort、offset | relevance 或 recent，默认相关度。同分按最近编辑及稳定键排序。offset 从 0 开始，按已加载条数递增 |

搜索引擎响应为 trigram、literal 或 fallback。结果含 id、kind、title、book、bookId、path、summary、updatedAt 和 tags。正文仅提取当前页最多 260 字符的摘要。文件名和代码可搜索其在标题或 Markdown 中的文本，未解析 PDF、Office 等附件内部内容。

第七阶段增加 `kind=note`。未限定知识库时 all 和 body 同时查可见快速笔记，all 也查笔记标签。笔记采用参数化字面子串查询，复用时间、多标签联合过滤和分页。engine 描述文档检索路径，笔记不写入文档 FTS。标签管理的使用次数仍按可见正式文档统计。日记复用普通文档索引，并可在 all 和 daily 范围按稳定日期搜索，结果附带 day。

在已加载的知识库页面模块内使用既有 request 的调用示例，docId 为可见文档 ID。

```js
const tag = await request('tags/save', { name: '开发笔记', color: '#12654e' })
await request('tags/set', { id: docId, tagId: tag.id, enabled: true })
const params = new URLSearchParams({ q: 'Go', tags: tag.id, scope: 'body', sort: 'recent', offset: 0 })
const page = await request('search?' + params)
await request('favorites/set', { kind: 'document', id: docId, enabled: true })
await request('pins/set', { id: docId, enabled: true })
```

## 进度与多页面

每次打开在单调时钟上生成 visitedAt，按文档 ID 合并。仅首次建记录可迁移旧浏览器中的数字进度。滚动只观察阅读区，按 0–1 保存比例，350 ms 合并上报，切后台和关闭时尝试补报。旧访问标识不能改写新页面或重建已清空的记录。新版本本机缓存用于加载时预定位和断网兜底；联网时服务端零进度也生效。清空不远程擦除其他浏览器的本地存储。断网期间的进度不保证跨设备同步。图片晚加载和不同屏幕排版可能让恢复位置有偏差。

## 验证与手动验收

```powershell
go test -count=1 -timeout 120s ./...
go vet ./...
go test -count=1 -v ./backend/internal/knowledge -run 'TestKnowledge(Search|Tag)|TestPersonal'
$tests = (Get-ChildItem tools/*.test.mjs).FullName
node --test $tests
node tools/knowledge-smoke.cjs
node tools/knowledge-save-smoke.cjs
```

2026-12-26 在 Windows 隔离 SQLite 数据库和临时数据目录验证。Go 测试、vet、28 项 Node 测试通过。使用 scripts/build.ps1 在隔离源码副本构建单程序、前端和后端，分别在单程序及分离版运行知识库浏览器测试。保存专项和项目通用冒烟在单程序运行。

- [后端检索用例](../../backend/internal/knowledge/search_test.go) 实测「个人知识库」「知识」「知」、Go、js、Linux、readme.md、README.MD、foo_bar()、C++、Go语言、Mixed中文、引号和通配符。覆盖参数及配对校验、标签增删改查及合并、目录路径、标题和历史同步、回收恢复、缺表和异常表降级、导入更新、手动修复缺项。未重新编译禁用 FTS5 的驱动。
- 5,000 篇短文档，每篇约 0.55 KB。一次本机隔离运行导入并重建约 385 ms。按最近编辑取首屏，广泛命中「索引测试」19.2 ms、「资料」17.9 ms、「知」18.9 ms、Go 18.7 ms；唯一命中 Go 4999 约 2.4 ms。校验首屏、下一页、末页和空页。计时仅覆盖 Go 检索调用，未测海量长正文、并发负载或网络延迟。
- [首页和访问测试](../../backend/internal/knowledge/personal_home_test.go) 验证跨库移动、重复操作、隐藏与恢复、置顶顺序、编辑时间独立和旧进度保护。[迁移测试](../../backend/internal/storage/knowledge_test.go) 验证旧版本回填和重复启动。
- [浏览器流程](../../tools/knowledge-discovery-smoke.cjs) 使用 Edge 1440×900 和 360×740 触摸模拟。覆盖 21 条分页、键盘导航、旧响应延迟、HTML 转义、组合筛选、重建、标签管理、收藏、置顶、阅读定位、去除本机缓存后恢复和清空。当前仓库未见 Android Gradle 工程，本机未检出可用的 adb、Gradle、Android SDK。浏览器直接访问 Go 后端，SQLite 运行于服务端。Android 真机、输入法、系统返回、WebView 和原生打包仍待验证。

手动验收请使用独立测试目录。先快速记录包含中英文、代码和长段落的文档，添加两个标签。用 Ctrl+K 分别搜单字、双字和文件名，切换标题、正文、日期、标签与排序，打开命中后核对阅读位置。在编辑区按 Ctrl+K 核对插入链接。收藏文档和库、置顶两篇并重排，刷新后核对。通过节点 API 软删除再恢复，检查各列表及搜索可见性。手机上重复操作并检查软键盘遮挡、返回关闭和横竖屏切换。
