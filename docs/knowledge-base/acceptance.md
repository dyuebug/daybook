# 个人知识库 · 第十五阶段功能验收

2026-12-26 · 基线 `a6faf32` 加本轮工作区修复。结论为 **Windows x64 本机 Edge 候选通过，暂不作全平台正式放行**。未发布到外部，也未直接检查或变更个人数据库。升级、备份、回滚和已知限制见[发布手册](release.md)，字段、方法、页面分发及规模查询见[接口核查](acceptance-contracts.md)。

## 口径与范围

按用户确认的 31 项主流程核对。仓库入口为根 README、docs/architecture.md、[知识库说明](../knowledge.md)及本目录专题手册。未找到仓库级 AGENTS.md，按会话提供的 3.8 规范执行。模块目录未提供单独的 requirements、architecture、database、api、frontend、editor、mobile、data-safety、roadmap、progress 或 testing 文件。核验依据还包括实际页面入口、Go 路由、SQLite 迁移、HTTP 回读和浏览器结果，不以历史进度作证。

**通过**表示已实现并在所列环境测试通过，按主流程判定，未覆盖所有输入组合。其余分类为已实现但尚未测试、部分实现、存在明确问题、尚未实现、已明确延期、当前环境无法验证。单独列出的限制不计作新增功能。代码列中 Go 相对 `backend/internal/knowledge/`，JS 相对 `frontend/pages/knowledge/`。浏览器脚本省略 `tools/knowledge-` 前缀和 `.cjs` 后缀。多个专项共享用例，计数不累加。

## 31 项功能清单

| 编号 | 范围 | 状态 | 对照代码 | 本轮证据及边界 |
| --- | --- | --- | --- | --- |
| 01 | 首页 | 通过 | personal_home.go、home.js | discovery-smoke、ui-smoke 检查空态、写入入口、列表和跳转 |
| 02 | 知识库增删改查 | 通过 | books.go、knowledge.js | smoke 的 manageBooks、backend/knowledge_test.go 检查创建、修改、删除取消与恢复、配对访问 |
| 03 | 多级目录 | 通过 | tree.go、tree.js、tree-view.js | smoke、workspace-smoke、TestDepthAndCycle，展开状态、按层读取、循环保护 |
| 04 | 移动及排序 | 通过 | move.go、knowledge.js | 桌面拖动后回读节点顺序，触摸菜单、跨库移动和回滚用例 |
| 05 | 创建和编辑 | 通过 | documents.go、editor.js | acceptance、editor-smoke 回读中文 Markdown、父节点和图片 |
| 06 | Markdown 阅读 | 通过 | markdown.js、reading.js | editor-smoke、math-smoke、mobile-smoke，列表、代码、公式、表格和不可信内容 |
| 07 | 编辑器 | 通过 | editor-tools.js、slash.js、code-view.js | templates-smoke、math-smoke，查替、目录、斜杠、代码、公式和六类图 |
| 08 | 自动保存 | 通过 | autosave.js、editor.js | save-smoke，连续输入、组词模拟、迟到回包、切换、重试去重 |
| 09 | 本地草稿 | 通过 | drafts.js、recovery.js | recovery-smoke、save-smoke，刷新、恢复、跨会话隔离、存储不可用提示 |
| 10 | revision 冲突 | 通过 | documents.go、editor.js | 双标签 409，断网重连发现差异未发覆盖 POST，原文与副本分别复读 |
| 11 | 历史版本 | 通过 | history.go、history.js | recovery-smoke，差异、恢复、再写入、三份旧快照标题和正文 |
| 12 | 图片上传 | 通过 | file_http.go、uploads.js、gallery.js | upload-smoke、viewer-smoke、acceptance，选择、多图、粘贴、失败重试、预览和字节比对。系统相机未测 |
| 13 | 文件附件 | 通过 | attachments.go、manager.js | smoke、file_lifecycle_test.go、release_backup_test.go，文件卡、共享与历史引用、清理保护、下载 |
| 14 | 全文搜索 | 通过 | search.go、discovery.js | search_test.go、discovery-smoke，中文、短词、分页、索引更新与兼容检索 |
| 15 | 标签 | 通过 | tags.go、tags.js | discovery-smoke、acceptance，创建、分配、筛选、管理与重开后展示 |
| 16 | 收藏和置顶 | 通过 | personal.go、home.js | TestPersonalFavoritesAndPinOrder、discovery-smoke，库与文档收藏、置顶顺序 |
| 17 | 最近访问 | 通过 | personal.go、reading.js | TestPersonalVisitsAndEditing、discovery-smoke，访问与编辑分离、恢复位置及清空 |
| 18 | 快速笔记 | 通过 | notes.go、notes.js | journal-smoke、notes_test.go，编辑、转文档、附件保留和去重 |
| 19 | 每日笔记 | 通过 | daily.go、daily.js | journal-smoke、daily_test.go，时区、日期绑定、并发唯一性 |
| 20 | 双向链接 | 通过 | link_parse.go、links.go、links.js | acceptance、TestLinkLifecycle，改名、移动、失效、恢复。同名与首次未绑定不自动改指 |
| 21 | 回收站 | 通过 | recycle_restore.go、recycle_purge.go、recycle.js | recycle-smoke、recycle_test.go，分批删除、指定恢复、预览与确认 |
| 22 | Markdown 导入导出 | 通过 | import_apply.go、portable.go、portable.js | import-smoke、portable-smoke、TestTransferScale。5,000 条目上限含目录、附件和清单，超限需拆分 |
| 23 | 完整备份恢复 | 通过 | backup_service.go、backup_data.go、backups.js | 跨实例逻辑恢复、损坏拒绝、失败回滚、恢复前保护、整项目快照重开。未切换生产 |
| 24 | 文档模板 | 通过 | templates.go、template-values.js、templates.js | templates-smoke、templates_test.go，内置与自定义、变量、插入撤销 |
| 25 | 知识图谱 | 通过 | graph.go、graph-canvas.js | graph-smoke、graph_test.go，范围、交互、数量上限及 320px 模拟 |
| 26 | 知识统计 | 通过 | stats.go、stats_trend.go、knowledge-stats.js | graph-smoke、stats_test.go、stats_scale_test.go，趋势、整理及统计边界。013 之前不补造编辑事件 |
| 27 | AI 模型配置 | 通过 | ai_settings.go、ai.js | ai-smoke，两种部署，回环服务验证开关、脱敏、测试与取消 |
| 28 | AI 文档助手 | 通过 | ai_documents.go、ai-editor.js、ai-apply.js | ai-editor-smoke，受控生成、选区、写入、撤销、冲突与中断 |
| 29 | AI 知识问答 | 通过 | rag_search.go、rag_http.go、qa.js | qa-smoke，回环服务、指定库隔离、来源定位、保存和历史。未评价真实模型质量 |
| 30 | Android 移动操作 | 当前环境无法验证 | mobile.js、keyboard.js、gestures.js | 桌面 Edge 横竖屏、触摸、返回、组词和键盘模拟通过。无真机及 WebView 容器证据 |
| 31 | 离线阅读与草稿同步 | 通过 | offline-store.js、offline-sync.js、offline.js | 已打开页面断网读取正文及图片，清缓存保留草稿，无冲突同步和冲突副本。冷启动除外 |

**合计**为 30 项在上述限定环境通过，1 项真机待验。没有发现需要以“已实现但尚未测试”“部分实现”“存在明确问题”或“尚未实现”判定的其他整项核心流程。以下细项不进入通过数。

| 边界 | 分类与处置 |
| --- | --- |
| 重连版本冲突同时提示等待连接 | 原为明确问题 P2，本轮已修复并复测 |
| 局域网证书信任、Android 输入法、文件提供器、相机、系统返回和进程回收 | 当前环境无法验证。移动端已有适配代码，仅桌面模拟通过 |
| 完整离线冷启动和离线附件队列 | 尚未实现，按既定范围延期，保留已打开页面缓存和联网后上传提示 |
| 向量与语义检索、可选 HTML 导出 | 已明确延期到本次范围之外，关键词问答和 Markdown 迁移按现状验收 |
| 真实模型服务、生产停服回切、断电与极限容量 | 对应集成或操作路径已实现但尚未做这些实测。模拟服务不证明真实服务质量 |

## 六条连续业务流程

| 流程 | 结论与检查点 | 可复现位置 |
| --- | --- | --- |
| 一 | 通过。页面新建库、目录和文档，输入 Markdown 并插图，确认含引用的自动保存，添加标签后刷新、由书架重开，核对父节点、完整正文、标签、图片宽度和原始字节。实际等待保存后再切阅读态加标签 | tools/knowledge-acceptance.cjs，单程序和分离版 |
| 二 | 通过。真实 HTTP 建立标题与 ID 互引，逐步检查改名、移动后的双方入链和出链、路径和标题，删除后失效，恢复后重新出现。3 文档 1 附件只读检查零错误零警告 | tools/knowledge-acceptance.cjs、link_test.go |
| 三 | 通过。多次编辑后查看标题和正文差异，恢复旧版本，再次编辑保存，核对 revision 前移以及目标、恢复前、恢复后三个快照 | tools/knowledge-recovery-smoke.cjs，由 save-smoke 调用 |
| 四 | 通过。编辑时断网、继续输入，实读 IndexedDB，另一浏览器上下文修改服务端，重连暂停写入并另存副本，分别复读两篇及清除已处理草稿。另测无冲突离开文档后自动同步 | tools/knowledge-save-smoke.cjs、tools/knowledge-acceptance.cjs |
| 五 | 通过。两套临时 SQLite 和文件目录，经 HTTP 处理器上传 PNG 和中文 TXT、下载逻辑 ZIP、目标预览确认，核对 1 库、2 目录、2 文档、2 附件，历史、标签、双链、共享引用、下载字节、其他业务哨兵及安全备份。恢复后 SHA-256 检查零错误零警告 | release_backup_test.go、backup_test.go、tools/knowledge-backup-smoke.cjs |
| 六 | 通过。两库同名文章提供相互矛盾的内容，指定库后核实检索范围和实际发送片段，点击引用并检查原文进入视口，返回会话另存回答，复读来源和原文 | tools/knowledge-qa-smoke.cjs 的 scopedWorkflow，单程序与分离版 |

## 运行记录与复测

Windows amd64，Go 1.24.0，modernc.org/sqlite v1.38.2，Node 22.22.0，现有 Playwright 驱动本机 Edge。仅临时数据、回环监听和受控上游。各命令从仓库根目录运行，浏览器脚本使用自建临时目录。候选程序路径按实际输出替换。

| 检查 | 本轮结果 |
| --- | --- |
| Go 编译、vet、模块校验 | go build ./...、go vet ./...、go mod verify 通过，另构建三个 Windows 可执行程序 |
| Go 格式 | 知识库 gofmt -l 无输出。全项目列出 26 个模块外既有文件，未全仓重排 |
| Go 单元和集成 | 14 个有测试的包通过，另 5 包无测试。默认 300 个顶层测试通过，0 失败。3 项默认跳过的规模测试均另行启用通过。知识库 -race 通过 |
| 迁移 | storage 的 7 项知识库测试通过，包括回滚和拒绝超前版本。另测带正文的 005–012 临时恢复库升至 013，校验标签、链接及 FTS。旧 ZIP 只覆盖 005 空库，非逐版本真实 ZIP |
| Node 和接口 | 52/52 通过，157 份自有 JS/CJS/MJS 语法通过，排除第三方目录。161 处请求、97 组路由、50 个静态动作、7 个延迟模块匹配，静态核对不等于逐个交互验证 |
| Edge | 单程序、分离版知识库与整站冒烟通过。界面 16 页 × 桌面/手机 × 浅/深色共 64 组通过。工作区、保存、模板、公式图表、图谱与统计、移动专项通过。AI 三脚本各两种模式共 6 组通过 |
| 其他业务 | 整站覆盖记录、待办、记事本、日历、账本、财务、订阅、提醒设置及模拟通知。未验证真实消息送达 |
| 部署 | 真实程序回环 HTTP、同源代理和临时证书的回环 HTTPS 通过。共享入口无配对 401、配对读写、只读检查权限 403、换码后旧码 401。独立前端可加载静态页，缺后端时 502。未经过真实 LAN 或生产代理 |
| 负载 | 100/1,000/5,000/10,000 篇的查询、只读检查及迁移专项通过。万篇一次检查约 162 ms，备份约 1.06 s、恢复约 3.14 s，迁移样本为合成短文，未含万份图片。各档另导入 100 篇。5,000 和 10,000 篇的 Markdown 整库导出预期 413，未导出成功 |

```powershell
go build ./...
go vet ./...
go mod verify
gofmt -l backend cmd internal main.go
go test ./... -count=1 -timeout 300s
go test -race ./backend/internal/knowledge -count=1 -timeout 360s
go test ./backend/internal/knowledge -run '^Test(IntegrityScale|KnowledgeQueryScale)$' -count=1 -v -args -kb-query-scale
node -e "const r=require('node:child_process').spawnSync('go',['test','./backend/internal/knowledge','-run','^TestTransferScale$','-count=1','-v'],{stdio:'inherit',env:{...process.env,KB_TRANSFER_SCALE:'1'}});process.exit(r.status??1)"
node --test (Get-ChildItem tools/*.test.mjs).FullName
node tools/knowledge-smoke.cjs --acceptance
node tools/knowledge-save-smoke.cjs
node tools/knowledge-ui-smoke.cjs --workspace
foreach ($t in 'mobile','templates','graph','math','ui','ai','ai-editor','qa') { node "tools/knowledge-$t-smoke.cjs" }
foreach ($t in 'ai','ai-editor','qa') { node "tools/knowledge-$t-smoke.cjs" --split }
```

对已构建的候选程序，将 `$out` 指向候选目录，额外运行以下命令。不要将任何测试指向现有服务或个人库。

```powershell
node tools/knowledge-smoke.cjs "$out/daybook.exe"
node tools/knowledge-smoke.cjs "$out/daybook-backend.exe" "$out/daybook-frontend.exe"
node tools/knowledge-smoke.cjs "$out/daybook-backend.exe" "$out/daybook-frontend.exe" --acceptance
node tools/smoke.cjs "$out/daybook.exe"
node tools/smoke.cjs "$out/daybook-backend.exe" "$out/daybook-frontend.exe"
```

## 首轮失败、修复和剩余风险

- P2 重连时版本已冲突，编辑器仍显示「等待重新连接」。修正 editor.js 的状态展示，保留冲突警告、核对入口及另存副本。回归断言面板已隐藏等待提示、无覆盖请求，双方文本可读。未发现尚未处理的 P0/P1。
- 测试修正包括临时附件目录初始化、重连时预检版本已拦截写入而不应等待 POST、先创建链接目标再建立互引，以及为临时证书显式指定 OpenSSL 配置。首次未绑定的标题保持失效，符合[防误绑约定](links.md)。这些初始问题已分别复验，未放宽业务约束。
- 跨来源浏览器存储、无权限存储、超大 ZIP、弱网长期重试与断电仍有风险。已测禁用 IndexedDB、离线、回包丢失、延迟、服务重启、503 及重试，未测真实无线网络长时间抖动。未做安全审计、签名发布或用户生产数据校验。

## 真机放行清单

桌面模拟覆盖 320×568、360×740、390×844、412×915、430×932、768×1024、844×390、1024×768。当前无可用 adb，仓库未见原生 Android 工程或 WebView 容器。下一轮对 Android 浏览器、可用的 WebView 宿主分别登记设备、系统、浏览器/内核、证书、输入法及结果。

1. 从手机在真实局域网以可信 HTTPS 配对。测试换码、未认证拒绝和其他账户/实例不可见。确认配对页没有本机 AI 入口。
2. 竖屏、横屏和平板分别切换深浅色。检查抽屉、长按移动、排序、搜索、弹窗、大纲、底栏和安全区。返回先关预览和弹层，不陷入返回循环。
3. 用系统拼音连续组词、插入换行、粘贴长文、滑动工具栏和切换前后台。核对选区、键盘收起、光标位置、自动保存和旋转后内容。
4. 实际调起相册、多选、相机及权限拒绝，测试中文附件下载、PDF 降级、手势缩放，上传中切文档不得误插。
5. 加入含图片的离线缓存，断网读写，清阅读缓存保留草稿。分别验证无冲突重连、另一端改写后的保留副本、服务端删除后的另存及系统回收页面后联网恢复。
6. 核对页面无横向溢出、触屏无悬停依赖。出现数据丢失、误覆盖、无法打开或无法保存时停止放行，保存复现步骤和脱敏证据。
