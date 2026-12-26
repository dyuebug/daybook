# 个人知识库

## 第十五阶段 · 验收与发布准备

[31 项功能清单与六条业务流程](knowledge-base/acceptance.md) · [接口和页面完整性](knowledge-base/acceptance-contracts.md) · [安装、备份、迁移与回滚](knowledge-base/release.md)

本次候选只完成 Windows 本机和桌面浏览器模拟验收，真机、实际局域网和真实模型结果请按清单独立验证。

## 模块概览

知识库使用原有 SQLite 连接和 HTTP API。第四阶段在 Markdown 编辑器上增加自动保存、浏览器草稿和版本历史。第五阶段增加本地图片、附件管理和单篇 ZIP 导出。第六阶段增加全局检索、标签、收藏、置顶和最近访问。第七阶段增加快速笔记、每日笔记和双向链接。日序备忘录（原记事本）使用原记录表，和知识库快速笔记分开。

## 第十四阶段 · 性能、可靠性和数据一致性

[专项报告与复现方法](knowledge-base/performance.md)包含本机只读检查、SQLite 执行计划、四档隔离规模测试、编辑器测量和未验证范围。

## 第十三阶段 · 阅读与工作区体验

[界面操作与验收记录](knowledge-base/ui-ux.md)包含首页导航、侧栏调宽、目录快捷键、删除撤销、文档显示偏好以及桌面和 Android 测试范围。

## 第十二阶段 · 知识图谱与知识统计

首页可进入[知识图谱与知识统计](knowledge-base/graph-stats.md)。文档工具栏和目录菜单支持局部图谱。统计页按需加载趋势、日历、排行和整理助手。编辑事件从迁移 013 开始记录，采集前的次数保持未知。

## 第十一阶段 · 文档模板与增强编辑器

从知识库首页进入[模板中心](knowledge-base/templates.md)，可收藏、复制和管理 Markdown 模板，选择知识库与目录创建文档。文档工具支持保存当前正文为模板、插入模板、查找替换、生成目录和调整阅读宽度。编辑时在空行输入 `/` 打开快捷菜单。公式和 Mermaid 图表按需加载本地资源，原始 Markdown 继续参与自动保存和历史版本管理。

## 第十阶段 · AI 基础服务、文档助手和知识问答

在服务所在电脑打开知识库首页 → [AI 设置](knowledge-base/ai.md)。默认关闭，可独立配置多个模型，也可复制日序助手的模型配置。启用后可手动测试和取消连接。在文档中点击「AI」，也可以选中原文后在格式栏点「选区 AI」。[文档助手使用方法](knowledge-base/ai.md#第十阶段第二部分--文档助手)涵盖生成、对比、应用、撤销、独立摘要、标签确认和指令模板。

[AI 知识助手使用手册](knowledge-base/qa.md)介绍首页问答、文档侧栏、逐库权限、来源核对和会话管理。默认仅允许本机模型，严格模式按 SQLite 关键词检索，不使用向量库。

## 第八阶段回收与迁移

在知识库首页选择要进行的操作。

- [回收站](knowledge-base/recycle.md)支持搜索、查看、原位或指定位置恢复、批量操作及二次确认永久删除。默认不自动清空。
- [导出 Markdown](knowledge-base/export.md)用于离线阅读和选择性迁移。可导出单篇、目录、多选、整库或全部知识库。
- [导入 Markdown](knowledge-base/import.md)可预览文本或 ZIP、选择目标与重名策略。请先备份再执行批量覆盖。
- [备份与恢复操作手册](knowledge-base/backup-restore.md)说明自动计划、跨实例迁移、恢复前保护和失败处理。在线恢复替换所有知识库，保留其他模块。包含其他业务的整项目快照只在本机创建，须停服后另行还原。

## 第七阶段记录与关联

- 首页点「写一条」或在知识库按 Alt+N，输入无标题 Markdown，Ctrl+Enter 保存。可在[快速笔记](knowledge-base/notes.md)时间线筛选、置顶、恢复或转为正式文档。原「快速记录」入口现叫「写入文档」，仍直接创建正式文档。
- 首页点「打开今天」，或从[每日笔记](knowledge-base/daily.md)日历选择日期。首次使用请先建库。日记按年月归档，支持自选知识库、时区和模板。
- 在文档中键入 `[[`，选择目标文档或章节。到阅读页底部查看[知识关联](knowledge-base/links.md)、打开反向引用、预览推荐或导出含直接引用的 ZIP。

## 第六阶段搜索与个人首页

点击顶部「搜索知识库」或按 Ctrl+K 查看文档、快速笔记、知识库和标签。源码编辑区内 Ctrl+K 仍用于插入链接。首页可快速记录、继续阅读、查看最近编辑、管理收藏和置顶。详见[搜索方案、接口示例、重建与验收](knowledge-base/search.md)。

## 第五阶段图片与附件

在编辑工具栏选择图片或文件，也可以拖入文件或粘贴图片。在知识库首页进入「附件管理」，可查看当前正文、回收站和历史版本的引用。清理前须核对其他设备的草稿。详见[上传、浏览、管理、接口和验收](knowledge-base/attachments.md)。

## 第四阶段保存与恢复

**保存状态**　标题去除首尾空白后与原值不同，或正文有改动，编辑器显示「未保存」。停止输入约 1.5 秒后自动提交，Ctrl+S 或保存按钮可以立即提交。中文组词期间暂停提交。每篇打开的文档一次只有一个请求在保存，多次请求合并，下一次发送时取最新内容和修订号。回包仅确认发出的内容，仍有修改时继续等待保存。没有改动时不重复提交。保存期间暂时阻止切换文档。

**失败与冲突**　成功时显示服务端保存时间。网络中断或超时后保留修改并提示重试，重试先回读，确认已写入相同内容时直接完成。服务端在同一事务中校验修订号、更新标题及正文并维护历史。版本不一致时返回 409，自动保存暂停。可另存副本，或查看服务端最新内容，确认采用服务端版本或用本地内容替换。替换以刚查看的修订号为准，期间发生的其他写入仍会触发冲突。实例或用户不符时先复制内容，核对连接和配对身份。

**本地草稿**　输入时写入当前浏览器同源的 IndexedDB（daybook-knowledge / drafts），页面隐藏或离开时再次检查，不依赖退出提示。按数据库实例、所有者、文档和编辑会话隔离。日序目前每个数据库只有一个所有者，配对端共用该身份，标识与配对码无关。完整复制数据库会继承这两个标识。草稿以明文保存在浏览器，清除站点数据、存储不可用或事务提交前强制结束进程都可能丢失未提交的修改。看到存储告警时请先保存至服务端或复制内容。

重新打开文档后，点击「查看草稿」核对时间、基线版本和原文，可选择恢复或放弃。同版本恢复后继续自动保存，跨版本恢复先进入冲突处理。其他标签页仍在编辑的草稿也可能出现在列表中。清理时核对草稿序号，旧回包不能删除后续内容。已打开的文档可以离线继续编辑，刷新后需要恢复服务连接才能重新打开文档。

**历史版本**　首次修改前保留原文，手动修改、重命名和恢复时记录完整快照。自动保存每次都更新当前正文和修订号，持续输入时约每 5 分钟才保留一次完整快照。手动保存、重命名或间隔较长的再次编辑会补存必要的上次内容。自动快照和变更前补存跳过与最近快照相同的内容。每篇按修订号保留最近 50 份，编号可能不连续。恢复前保留当前内容，再把所选标题和正文写成新版本。历史差异按行比较，大范围变动按块显示。

### 保存与恢复验收

1. 连续输入并撤销到原文，检查没有额外保存请求。再次输入后停顿，检查保存时间。限速后按 Ctrl+S，在请求期间继续编辑并尝试切换文档，核对最终正文与修订号。
2. 断开网络继续写作，检查保存失败提示。恢复网络后重试。另做一次未提交时刷新，核对草稿原文，分别测试放弃和恢复。
3. 两个标签页修改同一篇文档，先后保存。后保存的一页应保留本地内容。尝试另存副本并核对原文不变。再次制造冲突，在核对服务器内容后让另一页继续保存，确认替换仍应遇到冲突。
4. 修改标题和正文并手动保存，在历史中查看原文、比较差异、确认恢复，再核对恢复前的版本和新的恢复记录。
5. 在 Android 真机分别测试中文组词、软键盘收放、切后台后返回及进程重启后的草稿提示。记录浏览器版本和存储权限。禁用 IndexedDB 后检查告警及服务端保存。

运行 `node tools/knowledge-save-smoke.cjs` 可使用独立数据目录和临时端口验证保存、断网、重启、刷新、双标签页及恢复。可追加单程序路径。触摸、后台事件和中文输入法事件由桌面浏览器模拟。

## 第三阶段文档编辑器

打开文档默认阅读。点击「编辑」修改标题和 Markdown，「预览」查看当前草稿，桌面还可以「分屏」对照。切回阅读保留未保存修改。点「保存」或按 Ctrl+S 将标题和正文一起提交。字数为 Markdown 源码中非空白的 Unicode 码点数，包含格式符号。阅读进度按文档 ID 保存为当前浏览器的滚动比例，不写入正文。

复用备忘录的原生文本输入方式和项目的同源 API、配对认证、主题与 Lucide 图标。评估 Vditor 后选择原生 textarea 加独立渲染区，避免富文本与源码来回转换。选区、中文输入和撤销栈交给浏览器管理。输入时只更新状态，停顿 200 毫秒后再统计并刷新分屏预览。浏览器缺少 execCommand 时格式插入回退到 setRangeText，此时工具栏撤销与重做可能不可用。

| 本地模块 | 版本 | 许可 | 用途 |
| --- | --- | --- | --- |
| marked | 18.4.4 | MIT | 解析 Markdown 和 GFM 表格、任务列表、删除线 |
| dompurify | 3.5.2 | Apache-2.0 或 MPL-2.0 | 按允许列表清洗渲染结果，直接挂载 DOM 片段 |
| @highlightjs/cdn-assets | 11.13.0 | BSD-3-Clause | highlight.js 常用语言模块，按围栏语言标记高亮 |

依赖锁定在 tools/package-lock.json。更新依赖后执行 `npm ci --prefix tools` 和 `node tools/knowledge-vendor.cjs`，将浏览器模块及许可证一同纳入 frontend/pages/knowledge/vendor。部署沿用单程序内嵌或分离版静态文件，运行时不需要 Node 或 CDN。原始 HTML 显示为文本。支持 HTTP、HTTPS、mailto 和文内标题链接。普通图片只加载同源非 API 地址，远程图片显示替代文字。第五阶段的附件图片通过认证接口取得 Blob。未标记语言、未收录语言或超过 65536 个 UTF-16 码元的代码块按纯文本展示。

沿用 `documents/save` 的 id、revision、title、body，标题最多 200 个字符，正文上限为 2 MiB UTF-8，保存的是源码。只改标题时保留原始换行，修改正文时保留统一的 CRLF，其余换行按 LF 保存。已有纯文本可直接编辑，阅读时符合 Markdown 语法的内容会按格式展示。保存和冲突处理见第四阶段。

### 验收

1. 新建文档并编辑标题。输入多级标题、表格、任务列表和带语言标记的代码块，选中文本试用 Ctrl+B、Ctrl+I、Ctrl+K、Tab、Shift+Tab，核对撤销和重做。分屏编辑后 Ctrl+S 保存，重开核对源码和目录标题。
2. 阅读时点击大纲和正文内的标题链接，检查滚动高亮、代码复制、宽表独立滚动、同源图片缩放。全屏后按 Esc 退出，刷新检查阅读位置。
3. 断网保存，恢复后重试。两个窗口打开同一文档，先后修改并保存，后保存的一端应保留草稿并提示冲突。
4. 在 Android 真机用中文输入法连续拼写、选词和改词，输入中旋转屏幕，在长文底部呼出或收起键盘，检查光标可见、选区和草稿不丢失。横滑工具栏并点击格式按钮，检查单栏预览、大纲弹窗及返回。单独记录设备、浏览器和输入法版本。Edge 触摸与 composition 事件模拟不代替此步骤。

## 第二阶段页面与验收

桌面在「计划与记录」中打开「知识库」，手机从底栏「更多」进入。列表地址为 `#knowledge`，已删除列表为 `#knowledge/deleted`。库首页使用 `#knowledge/<库 ID>`，文档使用 `#knowledge/<库 ID>/<文档 ID>`。在其他设备上访问时沿用日序的配对流程。

1. 在空列表创建知识库，返回列表编辑名称、简介、图标和颜色。先取消一次删除，再确认删除，从「已删除」恢复。
2. 在库首页创建目录和文档。右键目录或打开行尾菜单，创建子目录并重命名。点击文档查看正文。阅读时左右侧栏可分别收起，右栏显示文档大纲。
3. 将节点拖到另一行上沿或下沿以调整顺序，拖到目录中间以移入，拖到「根目录」以移出。尝试把目录移到自身子目录中，应看到错误且层级不变。
4. 刷新文档链接，检查目录自动展开并高亮文档。折叠无关目录并切换主题，重新打开核对状态。展开状态按库保存在当前浏览器，主题和侧栏偏好仅用于知识库页面。
5. 在 360px 宽度下打开目录抽屉，长按节点，连续返回两次应依次关闭菜单、抽屉。用「移动到…」选择目标库、目录和插入位置。跨库移动当前文档后，返回应显示原库首页。
6. 在两个窗口打开同一文档，一个窗口重命名后，在旧窗口再重命名。旧窗口应提示冲突并重读服务端内容。断网刷新，恢复网络后点击「重试」。

在仓库根目录运行 `node tools/knowledge-smoke.cjs` 可构建单程序并启动真实接口和 Edge 触摸模拟。使用已构建的分离程序时运行 `node tools/knowledge-smoke.cjs ./daybook-backend.exe ./daybook-frontend.exe`。脚本使用临时端口和独立数据，截图保存在 `artifacts/knowledge-*`。回退方式见文末。

## 数据与迁移

`storage.Open` 在原数据库连接上按序应用[内嵌迁移](../backend/internal/storage/migrations/)。001–005 分别负责基础模型、历史、附件、个人首页和搜索。006–008 分别负责快速笔记、内部链接和每日笔记。009 增加删除时的路径快照并回填已有记录。010 新增用户明确保存的文档摘要和自定义指令模板。必需表、索引和版本记录一起提交，失败时回滚本次知识库迁移。可选全文索引通过保存点隔离，无法启用时使用兼容查询。重启跳过已应用的版本。遇到必需表同名冲突、版本断档或超出程序支持范围的版本，停止启动并保留数据，先核对数据库及程序版本。服务启动时回填待解析的链接，解析事务失败保留待处理记录。

| 表 | 内容 |
| --- | --- |
| `kb_migrations` | 版本号和应用时间 |
| `kb_books` | 名称、描述、图标、颜色、顺序、元数据版本、树版本和时间 |
| `kb_nodes` | 目录和文档共享的 ID、库、父目录、类型、标题、位置、版本、时间和删除批次 |
| `kb_documents` | 以节点 ID 为主键的正文，每篇一个当前版本 |
| `kb_ai_summaries`、`kb_ai_templates` | 文档摘要、对应版本、模型名称和生成时间，以及用户保存的指令名称与内容 |
| `kb_ai_sessions`、`kb_ai_messages`、`kb_ai_message_sources` | 011 的问答会话、消息和历史来源快照 |
| `kb_ai_book_policies`、`kb_ai_book_grants` | 011 的逐库策略与模型授权 |
| `kb_templates`、`kb_template_favorites`、`kb_template_attachments` | 012 的用户文档模板、收藏与资源引用 |
| `kb_book_archives`、`kb_edit_coverage`、`kb_edit_events`、`kb_body_metrics` | 013 的归档、编辑采集范围、事件与正文指标缓存 |
| `kb_recycle_paths` | 已删除节点的原库名和父路径，随恢复或永久删除移除 |
| `kb_scope` | 实例和所有者的持久标识，不保存配对凭证 |
| `kb_versions` | 以文档 ID 和修订号为复合主键，保存时间、原因、标题和正文 |
| `kb_attachments` | 附件元数据、摘要、相对路径和删除标记，文件保存在数据目录的 assets 下 |
| `kb_document_attachments` | 正文引用及行号，软删除仍保留 |
| `kb_version_attachments` | 快照引用及行号，随快照裁剪 |
| `kb_removed_attachments` | 已清理的随机路径和时间，用于检测离线草稿中的失效链接 |
| `kb_favorites`、`kb_pins` | 收藏的库或文档、独立排序的置顶文档 |
| `kb_recent_views`、`kb_visit_clock` | 访问时间、阅读比例和单调递增的访问标识 |
| `kb_document_edits`、`kb_visible_edits` | 最后编辑时间表和可见文档视图 |
| `kb_tags`、`kb_document_tags` | 标签及文档多对多关联 |
| `kb_search_rows`、`kb_document_fts` | 整数键与待同步标志、可选 trigram 虚拟表 |
| `kb_notes`、`kb_note_tags`、`kb_note_attachments` | 快速笔记、标签和附件引用，软删除保留关联 |
| `kb_document_links`、`kb_link_aliases`、`kb_link_pending` | 逐处双向引用、手输标题的固定绑定和待回填队列 |
| `kb_daily_notes`、`kb_daily_settings` | 本地日历日期与文档的一对一绑定、单人实例日记设置 |

ID 使用服务端生成的随机字符串，时间字段为 Unix 毫秒。根节点的父 ID 存为 NULL，API 返回空字符串。复合外键在事务提交时检查父子是否同库。显式索引分别服务于库列表、同级排序及子树遍历、恢复批次、回收列表。正文按单篇加载。

## 接口清单

统一前缀 `/api/knowledge/`。沿用现有本机及配对访问规则，必须带 `X-Daybook: 1`。配对端还需 `Authorization: Bearer <配对码>`。浏览器使用同源地址。除[附件上传](knowledge-base/attachments.md)、文件导入和上传备份使用 multipart 外，POST 请求为 UTF-8 JSON 对象，表中的问号表示可选字段。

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
| GET | `document?id=…` | 返回文档元数据、`body, instanceId, userId` |
| POST | `documents/create` | `bookId, parentId?, title, body?, instanceId?, userId?`，返回新文档 |
| POST | `documents/save` | `id, revision, title, body, auto?, instanceId?, userId?`，返回保存后的文档 |
| GET | `history?id=…` | 倒序返回历史版本的 revision、title、createdAt、reason，不含正文 |
| GET | `version?id=…&revision=…` | 返回单个历史版本及 body |
| POST | `documents/restore-version` | `id, revision, version, instanceId?, userId?`，revision 为当前修订号，version 为目标快照号。返回恢复后的文档 |
| POST | `nodes/rename` | `id, revision, title`，返回更新后的节点 |
| POST | `nodes/move` | `id, revision, bookId, parentId?, beforeId?`，返回移动后的节点 |
| POST | `nodes/reorder` | `bookId, parentId?, treeRevision, ids`，返回重排后的这一层 |
| POST | `nodes/delete` | `id, revision`，返回软删除后的节点 |
| GET | `trash?bookId=…` | 返回该库每个删除批次的根节点数组，无正文 |
| POST | `nodes/restore` | `id, revision`，返回恢复后的节点 |

第六阶段的 `search`、`tags`、`home`、`personal`、`favorites`、`pins` 和 `recent` 接口见[详细参数和示例](knowledge-base/search.md#接口清单)。

第八阶段新增[回收站接口](knowledge-base/recycle.md#接口)、[迁移包导出](knowledge-base/export.md)、[导入预览与执行](knowledge-base/import.md#api)、[备份及恢复](knowledge-base/backup-restore.md#api-与实现)。客户端先通过 GET 读取响应头 `X-KB-Instance`，后续知识库请求携带相同标识。在线恢复换发标识，旧标识或恢复后缺少标识的 POST 返回 409。先保留未提交文本，再重新加载页面。不要自动改写旧请求重试。

第七阶段接口按用途分列在[笔记与转换](knowledge-base/notes.md#api)、[日历和设置](knowledge-base/daily.md#api)、[链接与导出](knowledge-base/links.md#http-接口)。端到端测试见[第七阶段验收](knowledge-base/daily.md#第七阶段验收)。

### 一致性约定

- 标题和库名去首尾空白，非空、单行、最多 200 字符。描述最多 2000 字符。图标名以小写字母开头，仅允许小写字母、数字、连字符，最长 48 字符。颜色格式为 `#RRGGBB`。
- 正文最大 2 MiB，按 UTF-8 字节计。保存须传完整标题与正文，显式传空串可清空。内容未变时保存不增加版本。文档标题与正文共享节点 `revision`，从 1 开始，移动、删除、恢复也会更新对应节点版本。`auto` 省略时按手动保存处理。新编辑器提交时回传文档的 `instanceId` 和 `userId`，旧客户端可同时省略两项。
- `treeRevision` 是全库的结构版本。创建、移动、重排、删除和恢复改变它。整层重排必须提交该层全部可见节点 ID，每个只出现一次。纯重排不影响正文版本。标题或正文编辑不会改变树结构版本。
- `bookId` 指目标库。必须使用可见库及其有效目录，不能挂到文档、自身或后代下。根节点为第 1 层，含文档最多 64 层。可用 `beforeId` 插到目标同级某节点之前，省略则放在末尾。跨库时整棵子树一起移动，保留 ID、正文和原删除批次，更新所有移动节点版本与两库树版本。重新读取后代再编辑。
- 删除目录仅标记当时可见的子树。恢复时只恢复同一批次，已单独删除的文档保持隐藏。父目录被删时可先恢复父目录，或通过回收站指定新的位置。原位置被占时追加到同级末尾。整库删除只隐藏该库，保留节点状态。永久删除须在回收站核对影响并明确确认，附件文件另行管理。

成功返回 HTTP 200 和表列对象或数组。失败返回带 `error` 的 JSON。400 为参数、父级、循环或深度错误，401/403 为访问被拒，404 为资源不可见或不存在，413 为内容超限，503 为数据库繁忙，500 为内部错误。409 的 `code` 可为 `REVISION_CONFLICT`、`SCOPE_CONFLICT`、`TREE_CONFLICT` 或 `RESTORE_CONFLICT`。保留本地草稿，重新读取并核对差异再提交，或先恢复上级目录。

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
2. 如需回退，停止新版，另存一份升级后的完整数据目录，包括与数据库同一时点的 `assets/`。旧后端拒绝超出其支持版本的数据库，迁移 010 后不要用仅支持 001–009 的后端直接打开。第八阶段前端和后端需配套发布，旧页面不能向已在线恢复的实例继续写入。先处理浏览器中未提交的文档和笔记草稿。第七阶段之前的前端缺少笔记和双链入口，第五阶段之前的前端缺少附件解析，第三阶段前端还缺少自动保存和历史恢复入口。
3. 如需还原数据库结构，将升级前备份复制到独立目录，用旧版指向该目录，验证后再切换。该副本不包含升级后任何模块的新写入，须先保留并核对这部分数据。不要直接删表、手改版本号或单独替换正在使用的数据库文件。
