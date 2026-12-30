# Daybook 3.0 阶段交接

## Phase 11 最新复审交接

2026-12-30 · **CONDITIONAL_PASS，停在 Phase 11**。73 个检查点中 70 项隔离验证通过，3 项受环境限制。8 项 P2 和 5 项 P3 均已复验，另有 1 项非阻塞性能评估建议。11.01–11.04 保持隔离 VERIFIED，累计 50/62，TODO 12。[独立审查报告](reviews/Phase-11-最终审查报告.md)。

- 当前隔离成品为 `artifacts/release-dc9c05dfd6534c4c8ad640768ee4b77e/`，外壳 v33。下方开发批次 v32 保留为对照。未安装或替换正式程序，未修改生产后端与迁移。
- 列表返回、搜索与弹窗焦点、断网重试转冲突、周期切换、收集转换和动态标题均有回归。21 个 Go 测试包、20 项竞态、23 项数据专项、vet、Node 239 项及独立弹窗通过。两种启动方式的 6 组核心浏览器回归通过。72 对截图与日志见[测试执行报告](reviews/Phase-11-测试执行报告.md)。
- 真机键盘和缩放、真实微信与历史程序交叉验证见[人工清单](reviews/Phase-11-人工验收清单.md)。仅建议授权后继续隔离开发。正式使用前保全整目录及匹配程序，回退用升级前副本。未进入 Phase 12。

## Phase 11 交接 · 2026-12-30

**停在 Phase 11**。11.01–11.04 隔离 VERIFIED，累计 50/62，TODO 12。详见[设计、API 与数据结构](18-项目目标与跨模块关联.md)、[测试记录](06-测试与验收策略.md#phase-11)和[任务清单](22-开发进度与任务清单.md)。下方早期阶段的状态保留作历史对照。

- 从 `#projects`、`#goals`、`#tags`、`#inbox` 或相应详情进入。首页、全局搜索、命令面板、快速新增、日历及通知中心已接入。Phase 10 D08 已通过项目打开统一任务详情验证，S22、U04、U05 仍沿用原人工清单。
- `/api/links` 使用带工作区、知识库和日程实例的引用。复用原任务文档、日历和专注关系。项目优先取有效任务进度，缺少任务时取里程碑，专注按会话去重。目标每次只用一种进度来源。财务仅在本机关闭隐私并显式请求时显示。知识库恢复后须重新选择旧引用对应的原件。
- 项目模板只生成勾选的里程碑。部分原件先展示实时摘要，再进入业务列表。移动收集条目先创建目标再归档源条目，两步独立提交。归档失败仅重试归档。微信四类授权默认关闭，只查未归档数量或经确认写入收集箱。
- `links.schema=1` 独立迁移增加对象、关联、历史及回执四表。只在临时库验证升级及恢复。正式升级前停服保留整目录和旧版程序，配套更新前后端、外壳 v32 和备份工具。回退使用升级前完整快照及匹配程序，注意升级后写入的差异。未验证旧程序直接打开新版库。
- 隔离构建 `artifacts/release-52a26195cdbf49f1a500bfc150f674a2/`，日志和截图在 `artifacts/phase-review/phase-11/`。全量 Go 21 个测试包、vet、16 项定向竞态通过。Node 239 项通过，跳过的弹窗另跑通过。共 11 组浏览器检查通过，含单程序与分离模式。未使用正式库、真机、真实微信或模型，未部署。未进入 Phase 12。

## Phase 10 最新复审交接

2026-12-30 · **CONDITIONAL_PASS，停在 Phase 10**。[审查报告](reviews/Phase-10-最终审查报告.md)记录 108 个检查点，104 项隔离验证通过，1 项延期，3 项受阻。13 项界面与交互问题已修复并复验。10.01–10.04 保持隔离 VERIFIED，累计 46/62，TODO 16。

最终隔离构建 A2 为 `artifacts/release-d923eb04a0f94176b053e3bb12db1beb/`，外壳 v31。下文原开发批次与外壳 v30 留作历史对照。

- 对照[验收矩阵](reviews/Phase-10-功能验收矩阵.md)、[问题记录](reviews/Phase-10-问题与修复记录.md)和[测试报告](reviews/Phase-10-测试执行报告.md)。改动限任务模板、分段展示、日历详情及专注交互。未更改后端、数据库与备份格式。新增 tools/review10-{tasks,calendar,focus}.cjs。
- 最终主回归 43 份日志退出 0。截图在 `artifacts/phase-review/phase-10/{ui-before,ui-after}/`，同名 59 对。窄屏按层退出后重排通过，手动快速切地址和异步回退同时发生的情况仍需单独复测。
- [人工清单](reviews/Phase-10-人工验收清单.md)保留 S22 历史程序、U04 真机、U05 原生缩放及离线升级。D08 待 11.01 明确项目归属。收到新指令才开始下一阶段。未操作正式库，未部署、提交或推送。

以下为原开发交接。

## Phase 10 · 待办、日历、专注与时间管理

2026-12-30，分支 daybook-3-upgrade，起点 f77306e，变更留在工作区。10.01–10.04 隔离验证通过，累计 VERIFIED 46、TODO 16。**停在 Phase 10，未开始 Phase 11。**

- 先读[需求、API 与迁移](17-待办日历与专注.md)、[验收证据](06-测试与验收策略.md#phase-10)、[主表](22-开发进度与任务清单.md)和[限制](23-已知问题与技术债.md)。详情复用真实任务原件，日历可精确定位单段，模板与依赖可回读。项目尚未建模，后续接入沿用 openLinkedTask。日历多选范围为当日可编辑未完成任务。
- 任务 v10 → v11，日历 v5 保持。首段兼容表仅作镜像，多段调整须指定 blockId，冲突重读整个任务。旧任务动态起点为升级快照。个人时区自然日专注分布与历史结束日口径不同。
- 隔离构建 `artifacts/release-2c3ed4c2a1d7401c8efbc5df5361b838/`，全量 Go、vet、定向 race、Node、双模式四组页面、日历八组及恢复后写入再启动均通过。专项截图在 `artifacts/phase-review/phase-10/` 等目录。未安装、未停用用户程序、未操作用户数据、未提交或推送。
- 正式升级前需自行安排停服窗口，使用匹配工具备份并校验完整目录，保留旧版程序，前后端、离线资源与备份工具一起更新。回退先保全新目录，再用旧程序配升级前备份恢复到独立位置，核对之后的增量。真机与真实旧二进制未验收，Phase 09 的真实微信边界保持。

## Phase 09 独立复审与 UI 验收

2026-12-30 · Phase 09 独立复审 **CONDITIONAL_PASS**。95 项中 93 项隔离验证通过，真实微信接收、实体移动设备 2 项受阻。18 项缺陷已修复复验，详见[最终审查报告](reviews/Phase-09-最终审查报告.md)与[人工清单](reviews/Phase-09-人工验收清单.md)。停在 Phase 09。

- 以 artifacts/release-1db1aa8b59984510b6f2e9ed6a6731df 和外壳 v29 为最新隔离证据。下方 v28 是原开发记录。参阅[逐项矩阵](reviews/Phase-09-功能验收矩阵.md)、[问题单](reviews/Phase-09-问题与修复记录.md)、[测试及截图](reviews/Phase-09-测试执行报告.md)。改前后各 26 张，分离 24 张。
- 取数和发送前复查周期与免打扰。规则历史 nextAt 为可选 Unix 秒，结果未知禁止盲目重发。历史回退恢复当前标签页分区与筛选。原三表及迁移版本不变。
- 保持 P09-01 至 P09-04 跟踪。未用真实微信、模型或正式数据，未安装、提交或推送。仅在用户明确指令下开始 Phase 10。

## Phase 09 通知中心与自动化

2026-12-30 · **停在 Phase 09**。分支 daybook-3-upgrade，基线 a9e9f2989b4ae24949a9c987fe553cd68c324a52。09.01–09.04 限隔离 VERIFIED，累计 42/62。详见[契约](16-通知中心与自动化.md)、[执行证据](06-测试与验收策略.md#phase-09)、[风险](23-已知问题与技术债.md#phase-09)。

- 本机 #notifications 接入通知、自动化规则和个人偏好。后台新增 automation 作业，注册 notifications.schema 1，缓存 v28。部署前停服备份完整目录，前后端及备份工具同时更新。
- 测试构建 artifacts/release-8f2388353fae42c1af375305d7674dd3。Go 全量、Node、独立弹窗、双模式 Edge 和实际站内规则重启回读通过。未知发送结果不重投。
- 尚未接入真实平台验收。只有获授权后才能实测微信。未操作正式程序、用户数据、Git 提交或推送。等待明确指令，未开始 Phase 10。

## Phase 08 独立复审与界面验收

2026-12-30 · **CONDITIONAL_PASS**，停止在 Phase 08。基线 fd9db19 的未提交工作区。08.01–08.04 限隔离 VERIFIED。103 项中 92 验证、3 部分、1 实现待验、1 受阻、6 延期。[最终报告](reviews/Phase-08-最终审查报告.md)及[测试执行记录](reviews/Phase-08-测试执行报告.md)为当前依据。

- PH08-BUG-001–015 已复验。旧绑定脱敏、规划模型、处理状态、财务草稿、撤销、长回复、搜索、轮询焦点与保存体验已修正。未知状态仍须核账，不能重发整组。
- 最新隔离构建 artifacts/release-b81a9d166e7a46a59395c6b0ee3c5515，缓存 v27。artifacts/phase-review/phase-08 下 ui-before、ui-after、ui-split 各 41 张。旧构建号和 v26 为历史记录。
- [人工验收](reviews/Phase-08-人工验收清单.md)待明确授权。未调用真实平台或模型，未执行正式替换、提交、推送或 Phase 09。

## Phase 08 微信智能助手

2026-12-30 · **停在 Phase 08，隔离验证通过，真实平台未验收**。分支 daybook-3-upgrade，基线 fd9db19f90d7fd1db6ecb54e82507f9eb3c06944。08.01–08.04 隔离 VERIFIED，累计 38/62，余 24 TODO。未提交、推送、安装或启动 Phase 09。

- 先读[微信契约](15-微信智能助手.md)。本机扫码后需明确授权，默认全关。入口 #settings/wechat，前端缓存 v26。微信复用 Phase 07 计划与回执，未新增迁移。旧微信指令适配范围见契约，QQ 和网页维持原入口。
- 复核路径为 weixin → assistant/inbox → backend/wechat_agent.go → internal/agent → wechat_tools → 领域服务。策略变更会使旧确认失效。确认后逐项提交，出错即停。回复失败不得重复执行业务，占位成功但无结果时先人工核账。
- 最终隔离构建为 artifacts/release-c194dabc0edf4c52be0d10ccca9ae203，四目标校验通过。[测试与截图](06-测试与验收策略.md#phase-08)包括两个启动模式、模拟通信和真实临时库断言。无真实微信或外部模型调用。
- [真实微信人工清单](reviews/Phase-08-真实微信人工验收清单.md)待用户授权。优先验证消息编号稳定性、扫码恢复、主动窗口、提醒目的地与撤权。不可直接连接正式库。以下为历史记录。

## Phase 07　独立复审与 UI 验收

2026-12-30 · **CONDITIONAL_PASS**。07.01–07.04 的 VERIFIED 限隔离验证。复审 98 项，95 项已验证，3 项待充分验证。PH07-BUG-001 至 016 均已修复复测。停在 Phase 07。 累计 34/62，28 TODO，未提交、推送或安装。以下开发记录的 v24 和旧构建号仅供追溯。

[最终审查报告](reviews/Phase-07-最终审查报告.md) · [功能验收矩阵](reviews/Phase-07-功能验收矩阵.md) · [问题与修复记录](reviews/Phase-07-问题与修复记录.md) · [测试执行报告](reviews/Phase-07-测试执行报告.md) · [人工验收清单](reviews/Phase-07-人工验收清单.md)

- 以工作区和 `artifacts/release-47b07b7dbec048b484849f4b0631d8df` 为复审依据，未替换正式程序。测试日志位于 `artifacts/phase-review/phase-07/review-1798606111653/`，前后图见同级 ui-before 与 ui-after。外壳 v25，结构仍为 v1。
- 连续补充留在本机，重复目标拆开。跨域部分成功不自动补偿，结果未知按原号核对，计划正文随整目录保留。旧入口离页保护覆盖仅修改日期。
- 待验真实模型、真机软键盘与读屏、菜单缩放。生产数据和真实渠道未接触。回退用升级前程序与停服整目录副本。收到新指令前不进入 Phase 08，微信身份不得继承网页本机授权。

## Phase 07　统一 AI 智能中枢（原开发记录）

2026-12-30 · 分支 `daybook-3-upgrade`，起点 `3c73801c324f648fdbc17677cfca111f0ce392e1`。**停在 Phase 07**，07.01–07.04 隔离 VERIFIED，累计 34/62，余 28 TODO。改动保留在工作区，未提交、推送、替换正式运行产物或接触真实数据。未启动 Phase 08。

- 电脑端 `#assistant` 顶部「智能工作区」默认只用本地规则。原七页签与微信、QQ、日历、任务及知识库的授权路径保留。`#settings/ai` 增场景分配、同范围备用、能力检测和调用统计。
- 入口 `backend/agent_http.go`，实现 `backend/internal/agent`，App 注入 11 个真实工具。读取[授权清单与 API](14-统一AI智能中枢.md)后再改。确认须绑定本机身份、渠道、实例、会话、计划版本与时效。跨域依次提交，不自动重放未知结果。
- 独立中枢结构 v1，智能中枢表与索引随元数据事务初始化。整目录备份检查和系统诊断已同步。升级前保留停服整目录备份，回退使用升级前副本。历史在本地保留，展示最近 100 项。缓存外壳 v24。
- [测试证据](06-测试与验收策略.md#phase-07)在 `artifacts/phase-review/phase-07/run-1798599641058`。最终四目标批次 `artifacts/release-2c7a78ba56bc45f4b0321c548be1920e`。两个部署均跑过主烟测、工作区、场景分配、设置和模拟消息渠道。
- [遗留边界](23-已知问题与技术债.md)包括实际模型与真机、跨域部分成功、回执落盘异常和长期正文保留。下一阶段需新指令。现有本机权限不可直接授予微信或 QQ。

## Phase 06　独立复审与 UI 验收

2026-12-30 · **CONDITIONAL_PASS**。开发任务 06.01–06.04 的 VERIFIED 限隔离环境。复核 72 项，68 已验证、3 待设备或真实输入环境验证、1 个后续扩展不适用。PH06-BUG-001 至 015 已修复并复测。保留全部前期记录。停在 Phase 06，未启动 Phase 07。

[最终审查报告](reviews/Phase-06-最终审查报告.md) · [功能验收矩阵](reviews/Phase-06-功能验收矩阵.md) · [问题与修复记录](reviews/Phase-06-问题与修复记录.md) · [测试执行报告](reviews/Phase-06-测试执行报告.md) · [人工验收清单](reviews/Phase-06-人工验收清单.md)

分支 daybook-3-upgrade，HEAD `991b68b238e6bbec775a30ac1cd8bafd2ce7c6ed`。原开发和复审均在工作区。审查前文件指纹、日志与 60 对同名图在 `artifacts/phase-review/phase-06/`。最新隔离验收批次 `artifacts/release-f1945727abf54c2dbea498df6e2c741e`，外壳 v23。旧批次仅用于复现。保留用户运行程序和数据，未安装、提交或推送。

已验证丢回执、预填保护、离线饮水、超时和身份、横屏操作、长词与跨日、双部署、合成库备份恢复后重启写读。无迁移。回退前先核对未决写入与同步队列，停服备份后使用同一已知良好批次的程序和资源，禁止混用。倒数日未知回执仍须先核对，偏移分页在并发写入后应重新检索。

下一次先复核实际工作区与发布清单。真机软键盘、原生输入法、macOS、系统缩放、读屏、真实共享与旧缓存接管见人工清单。待用户明确授权下一阶段。以下为原开发和历史交接。

## Phase 06　全局搜索、快速新增与命令面板

2026-12-30 · 当前停在 Phase 06。06.01–06.04 在隔离环境内 VERIFIED，累计 30/62，TODO 32。未启动 Phase 07。分支 daybook-3-upgrade，开发起点 `991b68b238e6bbec775a30ac1cd8bafd2ce7c6ed`，本轮修改留在工作区，未提交、推送或替换正式程序。

先读[操作与检索范围](13-全局搜索与快捷操作.md)、[运行契约](07-可靠性与运行契约.md#phase-06)、[测试证据](06-测试与验收策略.md#phase-06)和[风险](23-已知问题与技术债.md)。入口在 frontend/app/main.js 与 frontend/pages/palette/。后端 backend/discover.go 注册领域查询，财务选项沿用原记账权限。原 #search 和各领域检索保留。本地快捷语法只预填，原件只读与编辑路径见专项表。

验收批次 `artifacts/release-63d1a89ca577455a882e832e2df5ee5e/`，日志及截图 `artifacts/phase-review/phase-06/`。两种部署均通过面板、原件、快速新增和综合回归。外壳 v22，未改数据库、历史迁移和离线队列。下一次操作先核对工作区与发布清单，使用同批文件，确保未决写入已核对再切换。

保留边界包括倒数日回执未知禁止重提、财务需本机单选且隐私关闭、普通历史受限于标签页、知识库专用快捷键优先。真实设备及 macOS 快捷键、旧缓存接管、生产网络和大文档负载尚未实测。以下为历史交接。

## Phase 05　首页工作台交接

2026-12-30，停在 Phase 05。05.01–05.04 在隔离测试范围内 VERIFIED，累计 26/62。未进入 Phase 06。起点为 daybook-3-upgrade 分支 `9eec1da91afd01d14783b30cda88c1df2c8bc9c9`，本轮修改留在工作区，无提交、推送或正式安装。先读[卡片与日期契约](12-首页工作台与卡片契约.md)、[运行接口](07-可靠性与运行契约.md#phase-05)、[证据](06-测试与验收策略.md#phase-05)及[问题台账](23-已知问题与技术债.md)。

**最新 UI 复验批次** 为 `artifacts/release-771c21dcc4b14ad4a1624f97631c316c`，v21。见[专项报告](reviews/Phase-05-UI与交互审查.md)及 artifacts/phase-review/phase-05/ 的 103 对截图。标题操作组、双列留白、触控尺寸、进度、重点弹窗、键盘排序、日历定位与回退已复验。Node 220 加单独弹窗 1、双部署首页 6 项、双部署综合冒烟和共享生命周期、旧主题均通过。首次综合测试旧定位器失败已修正并加强断言。构建改名受拒后仅重试本批次并复核清单。未正式安装。

当前结论为隔离浏览器内有条件通过。需保留跨日日程中段标题、密集折叠、真机软键盘、实际缩放和离线外壳接管边界。未改数据库与写入协议，勿将 v20 计时作为 v21 性能复测。继续停在 Phase 05。

- 保留 #home 和旧业务入口。14 张卡片按需读取，桌面和手机各有一套布局。重点按实例和日期在浏览器保存最多 6 个任务 ID。改截止日保留原日重点引用。快速录入的未决请求号留在原标签内。
- 首页默认隐藏收支，查看受账本隐私约束。知识库沿用原范围。快捷任务复用 task_requests，专注 peek 不结算。没有数据库和 IndexedDB 迁移。
- 首页开发基线隔离构建为 `artifacts/release-585c8216439d4452abe9c3cf91a4289f`，v20 外壳。Go 727 + 4、Node 219 + 浏览器 1 通过。两种部署的三套专项及完整综合冒烟均通过。新旧计时见 [06](06-测试与验收策略.md#phase-05)。旧批次 c75c1aee 早于首页默认遮罩修正。
- 后续部署需成套更新、核对未决写入并刷新旧标签。生产迁移、真实手机和外部渠道未验。大列表仍需读取全日快照，跨夏令时仅有 Local 偏移时刷新投影。保留 Phase 04 复审中的权限和混装限制。

后续工作须等用户发出新指令。以下是历史交接。

## Phase 04　独立复审交接

2026-12-29 · **Phase 04 独立审查为 CONDITIONAL_PASS**，停在设置中心。04.01–04.04 仅在已测隔离环境 VERIFIED，累计 22/62，TODO 40。95/99 个检查点通过，余 4 个为真实微信、QQ 及通知、模型平台和真机。15 项修复已复验，含 2 项测试问题。另有 2 项长期决策。详见[最终报告](reviews/Phase-04-最终审查报告.md)、[矩阵](reviews/Phase-04-功能验收矩阵.md)及[人工验收](reviews/Phase-04-人工验收清单.md)。未进入 Phase 05。

起点 293b68d，83 个开发期文件未提交。以本次 [执行报告](reviews/Phase-04-测试执行报告.md) 为准。v19 批次 56f71166a93342afb39c41a60a3ae6eb，开发期 v18 及下方记录保留作对照。Go 顶层 723 项及另跑 4 项通过，四包竞态与 vet 通过。Node 202 项和单独浏览器补跑 1 项通过。最终 68 条中首次 67 条通过，主题测试补退栈检查后三次复验通过。单程序、分离版、回环 HTTPS 与停服恢复到新目录均实测。无新增迁移，未替换正式程序。

继续前先核对 Git 和 [015、016](reviews/Phase-04-问题与修复记录.md)，确认同批更新、刷新旧标签及可信配对设备范围。旧端可省略实例和版本，降级可能重启已暂停通知。实际发布前另做账号、真机、证书与通知验收。仅在用户确认边界并明确发出下一阶段指令后再启动 Phase 05。

## 2026-12-29　Phase 04 设置中心交接

**停在 Phase 04，未启动 Phase 05。** 当前基线 293b68d，开发工作区未提交。04.01–04.04 在[隔离测试范围](06-测试与验收策略.md#phase-04)内 VERIFIED，累计 22/62，TODO 40。先读[迁移对照表](11-设置中心与配置迁移.md)、[任务记录](22-开发进度与任务清单.md)、[已知问题](23-已知问题与技术债.md)和[决策](24-设计决策与变更记录.md)。下方为历史交接。

- 入口保留 #settings，新增 11 个子路由。本机完整管理，配对端保留 8 类，按原权限呈现知识库逻辑备份。停止、解绑、测试消息、模型配置和通知渠道分别管理。设备启动、格式和清单偏好不迁移原业务数据。
- 构建 3.0.0-dev，独立目录 artifacts/release-7c76f3b4fb594488b2c88cf85006bf19。四目标哈希及 370 个资源复核通过。外壳 v18，原有 Go、原生 JS、SQLite 和单程序、分离部署不变。数据库及 IndexedDB 均无 schema 变更。无安装、提交或推送。
- 61 条构建和测试命令成功。Go 721 顶层通过，4 个跳过项另跑通过。Node 202 通过，跳过 1 项另跑通过。双部署浏览器及回环 HTTPS 配对、9 项拒绝与旧码失效通过。真机、真实网络和平台未验，Phase 03 真机边界继续有效。
- 升降级须使用完整同批程序和资源。旧程序忽略 reminders.paused.*，可能恢复投递。配对可恢复和删除逻辑备份，R04 待单独裁决。整目录恢复仍停服到新目录。账本导出与外部离线备份不提供历史成功时间。
- 后续须另获用户指令。不要根据本次模拟和回环结果推断实际账号可用或真机通过。

## 2026-12-29　Phase 03 独立审查交接

**CONDITIONAL_PASS，停在 Phase 03。** [审查结论](reviews/Phase-03-最终审查报告.md) · [证据](reviews/Phase-03-测试执行报告.md) · [设备清单](reviews/Phase-03-人工验收清单.md)。后文 v16 和无 API 变化均属开发期记录。

- daybook-3-upgrade，HEAD dffee07。起始工作区已有 34 项，原件在 artifacts/_review03-dffee07/before。当前修改仍在工作区。没有暂存、提交、推送、安装、停止用户程序或接触真实库。
- 使用 artifacts/release-94e8c36485b247619916160e08bd12c3，3.0.0-dev，外壳 v17。单程序与分离均已跑。Go 711 通过、4 默认跳过另测通过，Node 200 通过、1 默认跳过另测通过。恢复副本验证写入并重启，未改库结构。
- 14 项根因修复并复测。仅饮水备注对健康接口增加可选 bodyOnly。旧后端返回 400，勿混装。回退前先完成待同步核对，保留数据和队列。
- 长期任务 03.01–03.04 在原测试范围 VERIFIED。独立矩阵 58/61 实测通过，余 3 项按 P03-05 跟踪。进入 Phase 04 设置中心全面重构须另获指令并明确设备验证安排。若出现阻断操作或丢稿问题，先回到本阶段处理。

## 2026-12-29　Phase 03 导航与布局交接

**停在 Phase 03，未开始 Phase 04。** [03.01–03.04](22-开发进度与任务清单.md) 在所测环境内通过，累计 VERIFIED 18、TODO 44。后续开发等待明确指令。优先阅读[导航信息架构](10-全局导航与工作区外壳.md)、[验收矩阵](06-测试与验收策略.md#phase-03)和[问题复核](23-已知问题与技术债.md)。

- 起点为 daybook-3-upgrade 分支 dffee07，交付在工作区。隔离批次 `artifacts/release-c2e4bed785ec4cf68ef4489acee75420`，3.0.0-dev，外壳 v16。未提交、推送、安装或改用户数据。无数据库、后端权限或 API 变更。
- app/nav-layout、shell、navigation、main 负责七组 28 入口、本地布局、三个手机槽位、临时菜单历史和切页保护。保留 25 个顶层键。收集箱可直达，任务日历内局部筛选仍保留原地址。知识库及账本保留专用操作。
- app/detail 以喝水记录验证通用右侧面板。使用健康接口，真实冲突留稿，丢失回执后同号重放只增一次版本。详情刷新重新读记录，后台列表回到第一页。首页快速输入只保留本标签切页时的同实例同日草稿。
- 最终日志在 `artifacts/_phase03-dffee07`，以 -final03 为准。单程序和分离版综合、224 次入口激活、布局、路由、详情、移动专项、发布校验、备份恢复及重启读写均通过。Go 顶层 709 通过、4 默认跳过且另跑通过。Node 200 通过、1 默认跳过且显式传入程序后通过。早期批次的收集箱与待办排程回归已修复，原断言保留。
- 仍需实机验证软键盘、系统返回、安全区和读屏。配对导航过滤为模拟，未访问真实外部服务。布局同源保存，不随数据库备份或跨设备同步。回退使用完整同批程序和资源，保留旧壳与待同步原包。

## 2026-12-29　Phase 02 独立审查交接

**CONDITIONAL_PASS，停在 Phase 02。** 先看[Phase 02 独立验收](reviews/Phase-02-独立审查与验收.md)，再读[任务主表](22-开发进度与任务清单.md)。02.01–02.04 环境内通过，累计 VERIFIED 14、TODO 48。未开始 Phase 03，等待用户明确指令。

- 起点为 4d6c134 加 54 个已改或未跟踪文件。保留已有工作，未提交、推送、安装或接触真实业务库。D 为 `artifacts/_phase02-review-4d6c134`，含起点、日志、回放和恢复脚本。旧交接中的批次与 v14 为历史记录。
- 新批次 `artifacts/release-0ca457948ff7438cbb2d9caf09c96036`，外壳 v15。app/main、navigation、dialog、shared/api、forms 处理分页、输入保留、删除锁、实例、拒绝存储。shared/workspace、controls 与全局和日历样式修正重入、键盘、触控和对比度。未改数据库和后端协议。
- 新增 tools/phase02-review.cjs，扩展 controls.test.mjs、dialog-browser.test.mjs、legacy-theme-smoke.cjs。起点 6 败 1 过，最终专项两模式各 7/7。综合、专项、Go、vet、Node、备份恢复、离线两条升级及 release 校验均通过，默认跳过项另跑。具体命令和样本见报告。
- 剩余风险见 [23](23-已知问题与技术债.md)。旧普通记录协议无法证明换库未刷新情况下的实例安全。真机、实体输入法、读屏、长期运行和部分旧组件待验证。不得仅凭本次浏览器结果批准生产部署。

以下保留开发交付历史。

## 2026-12-29　Phase 02 设计系统与基础组件交接

**当前停止在 Phase 02。** [02.01–02.04](22-开发进度与任务清单.md) 在 Windows 桌面浏览器与模拟视口范围内通过，累计 VERIFIED 14、TODO 48。未进入 Phase 03。后续需用户明确指令。

- 分支 daybook-3-upgrade，起始 HEAD 4d6c134f8ac126e74a6f61c3b4dcbb9a93f25e95，开始时干净。本阶段未暂存、未提交、未推送、未安装。无数据库、接口或队列结构变更。
- [设计与使用说明](09-Daybook设计系统与组件.md) 记录变量、23 类控件、表单转义、语义反馈与六项生命周期。设置基础区和记录列表已接入。Drawer、Dropdown、Tabs 独立验证，后续按真实业务逐项迁移。专业编辑器和局部偏好继续保留。
- 隔离批次 `artifacts/release-22782795e9de4b9cb35087d1cabdc0ea`，3.0.0-dev、dirty=true、清单格式 2，前端资源摘要 `f322cf1e916aebe4b9d608ff461a2d36ded21959e523470f5801bb3cb9a1d955`。外壳 v14，回退使用匹配的完整批次，不清除未同步记录或用户偏好。
- [验收证据和复现](06-测试与验收策略.md#phase-02) 包含 Go 顶层 709 通过及另测 4 项、Node 195 通过及补跑 1 项、控件浏览器 8/8、两套综合回归、模拟模型和离线升级。原版 62 张，单程序和分离各 71 张。日志及前后对照在本机 `artifacts/_phase02-4d6c134/`，以 smoke-checked 和 smoke-split-checked 为综合复验。
- [问题与复测](23-已知问题与技术债.md) 包含全屏备忘录边框、倒数日动态标题、保存中 Esc、旧主题断言和首帧取色时序。PH01-BUG-022 首页面板复验通过。020、021、023 沿用旧归属。未接入的专业画布、真机、实体输入法、读屏和真实外部服务保留边界。

### 本阶段改动位置

| 位置 | 文件或范围 |
|---|---|
| frontend 根和 app | index.html、habit-sw.js，app 下 appearance.js、tokens.css、base.css、design.css、responsive.css、shell.js、dialog.js/css、main.js、navigation.js |
| frontend/shared | ui.js、forms.js、controls.js/css、workspace.js、habit-appearance.js/css |
| frontend/pages | settings 的 appearance.js、settings.js/css、models.css，records 的 editor.js、list.js，home/overview.js，assistant/assistant.css，notebook/notebook.css，countdown 的 dialogs.js、page.js，knowledge/knowledge.js，tasks 的 catalog.css、query.css、tasks.css |
| tools | controls.test.mjs、design-smoke.cjs、dialog.test.mjs、dialog-browser.test.mjs、legacy-theme-smoke.cjs，tasks、tasks-focus、tasks-habits、tasks-insights 四个 smoke 脚本 |
| 文档 | 根说明、升级索引、00、04、06、07、09、22、23、24、本交接 |

以下为历史快照。以页首为当前交接点。

## 2026-12-29　Phase 01 质量审查与修后独立复审

**CONDITIONAL_PASS。停止在 Phase 01，未启动 Phase 02。** [审查索引](reviews/README.md)汇集[矩阵](reviews/Phase-01-功能验收矩阵.md)、[台账](reviews/Phase-01-问题与修复记录.md)、[执行结果](reviews/Phase-01-测试执行报告.md)、[最终差异及回退](reviews/Phase-01-最终审查报告.md)和[人工清单](reviews/Phase-01-人工验收清单.md)。

- 分支 daybook-3-upgrade，审查 HEAD f283fc420198c34b92bd0b65dc6f1848a64c01d1。开始时干净，本次修复与文档均未暂存、未提交、未推送。无新增迁移，未替换正式程序。原 62 项仍为 VERIFIED 10、TODO 52。
- 74 个阶段检查点在注明的范围内通过，24 项发现有 20 项修复后复验。已补 QQ 撤权及凭据清理、首页重提与错日、微信组合失败与停止、版本与诊断、长金额等回归。旧交接中 QQ 连接留存的描述已由本次复测更新。
- 隔离批次 `artifacts/release-bb6bb78068ce4326bf16c035bf54b1c1`，3.0.0-dev、dirty=true、清单格式 2、外壳 v13。测试输出由 Git 忽略，换环境需重建，并重新校验。整批切换前须核实数据路径、旧服务和备份，禁止拼装或自动安装。
- 020–023 延期。倒数日保存结果不明须先核对，配对端保有逻辑恢复及删除权，主题和任务读取成本留后续。真实服务、手机、正式部署与长时限未验。请先复查工作区，确认接受限制，收到明确指令方可进入 02 全局 UI 设计系统与基础组件。

## 2026-12-29　Phase 01 完成，停止于本阶段

分支 `daybook-3-upgrade`，起点与交接 HEAD 均为 `944f14301fcab217592ec45b0443ed3a251102a0`。起始工作区干净，本次变更未暂存、未提交、未推送。未安装程序、未停用户服务、未动真实数据或历史迁移。任务 01.01–01.06 已按[验收记录](06-测试与验收策略.md)验证。共 10 项 VERIFIED、52 项 TODO。

**接手先读** [根规范](../../AGENTS.md)、[任务表](22-开发进度与任务清单.md)、[运行契约](07-可靠性与运行契约.md)、[性能报告](08-SQLite性能基线.md)及 [问题复核](23-已知问题与技术债.md)。重新核对分支、工作区和现有程序，避免覆盖本轮未提交改动。

- 本机三项诊断、六项内存作业、财务失败恢复、完整性检查时限、版本清单、前端取消与业务通知已接入。技术栈、主池单连接、原写协议和配对权限不变。离线外壳 v12。
- 隔离候选包 `artifacts/release-c4fc66e443d94bb2826d4cfc9556ff6f/`，版本 `3.0.0-dev`，构建时间 `2026-12-29T09:48:41Z`，dirty 为 true。目录由 Git 忽略，换机需重新构建。切换前核对原 `-data`，避免新工作目录产生空库。未在正式环境部署。
- 常规及竞态各 694 个顶层测试通过，4 个按需项另测通过。vet 和 Node 185 项通过。双部署浏览器、随机端口 HTTPS、版本错配与发布故障注入通过。测试环境异常与未测范围见 06。
- QQ 解绑或换绑后旧助手上下文仍可存在。配对有逻辑恢复和删除权限。倒数日重发能重复创建，后写覆盖旧页。不得自动重发结果未知的写入，授权语义需产品复审。真机、真实供应商与固定端口双击均未测。

等待用户明确指令，未启动 Phase 02。[完整文件清单](#phase-01-文件清单)附在文末。以下保留上次交接快照。

## 2026-12-29　Phase 00 已完成，等待 Phase 01 指令

仓库 ToDoLists，分支 `daybook-3-upgrade`，HEAD `931c0e1e694361616619b3635149430cdb4206d6`。起始工作区干净。相对 `fced8e9c38b229c81336a551463934f560e00dd4` 仅多一次历史分析文档提交。未刷新远端，未将 Git 版本当作现有运行程序版本。

### 已交付

- 新建根 [AGENTS.md](../../AGENTS.md) 与 [升级目录 15 份中文文档](README.md)。未改业务代码、原计划、历史迁移、正式程序或用户数据。无暂存、提交或推送。
- [审计](01-现有项目审计报告.md) 覆盖 26 域、18 项架构和 6 项历史问题。[进度](22-开发进度与任务清单.md) 中 00.01–00.04 为 VERIFIED，其余 58 项均为 TODO，Phase 01 尚未启动。
- [隔离复测](06-测试与验收策略.md) 17 个有测试的 Go 包通过，677 个顶层测试通过，默认跳过的 3 个规模测试独立通过。vet、全量 race、4 个构建、Node 179/179、Edge 脚本 46/46 通过。Node 首次因临时副本缺 Prettier 失败，补齐本地依赖后复测通过。
- 文档交付检查覆盖新增文件清单、UTF-8 无 BOM、相对链接、表格结构、模块编号、任务字段及依赖、源码路径与行号范围。历史说明保留原文，已知偏差见 [D03–D05](23-已知问题与技术债.md)。

### 接手时先看

1. 先核对授权与 [规范](../../AGENTS.md)，运行 `git status --short --branch`、`git rev-parse HEAD`、`git diff --stat`、`git diff --cached --stat`。若仍未提交，当前新增文件属于应保留的既有成果。后续变化以新工作区实查为准。
2. 取得 Phase 01 指令后，按 [01.01–01.06](22-开发进度与任务清单.md) 建立新对照。建议先从财务调度错误观测开始，独立核查知识库超时和多目标安装回退。单连接从测量开始，切页、离线、QQ 解绑和配对备份按动作做隔离回归，再校正旧说明。
3. 每项先补失败用例，记录旧行为、落地范围、回归证据和未验证项。写入应核对原件、版本、回执和最终笔数。更新 06、22、23、24 和本页，阶段完结停止等待。

### 风险与边界

已确认调度错误被忽略和完整性检查时限不一致。混装属于结构风险，尚未复现。万篇知识库夹具实测有等待，无法推断用户卡顿。日历乱序与习惯跨日专项已通过，跨页和跨缓存版本组合仍待验证。不能由这些结果推断漏账、数据损坏或越权。

没有授权真实迁移、恢复、停止用户服务、覆盖正式产物或发布。未验证真机、真实渠道、外部模型和生产负载。日志位置和复跑命令见 [06](06-测试与验收策略.md)。下阶段详细设计待对应指令后补充。

## Phase 01 文件清单

按交接时 Git 工作区统计，共 69 个文件，修改 42 个，新增 27 个。忽略目录中的临时产物单列于验收记录。

| 目录 | 修改 | 新增 |
|---|---|---|
| . | [README.md](../../README.md)、[Start-Daybook.cmd](../../Start-Daybook.cmd)、[main.go](../../main.go) | — |
| backend | [routes.go](../../backend/routes.go)、[server.go](../../backend/server.go) | [backup_access_test.go](../../backend/backup_access_test.go)、[countdown_replay_test.go](../../backend/countdown_replay_test.go)、[sqlite_baseline_test.go](../../backend/sqlite_baseline_test.go)、[system.go](../../backend/system.go)、[system_test.go](../../backend/system_test.go) |
| backend/internal/assistant | [http.go](../../backend/internal/assistant/http.go)、[inbox.go](../../backend/internal/assistant/inbox.go)、[qq.go](../../backend/internal/assistant/qq.go)、[wechat.go](../../backend/internal/assistant/wechat.go)、[wechat_test.go](../../backend/internal/assistant/wechat_test.go) | [qq_access_test.go](../../backend/internal/assistant/qq_access_test.go) |
| backend/internal/finance | [migration.go](../../backend/internal/finance/migration.go)、[planning.go](../../backend/internal/finance/planning.go) | [scheduler_test.go](../../backend/internal/finance/scheduler_test.go) |
| backend/internal/jobs | — | [jobs.go](../../backend/internal/jobs/jobs.go)、[jobs_test.go](../../backend/internal/jobs/jobs_test.go) |
| backend/internal/knowledge | [backup_service.go](../../backend/internal/knowledge/backup_service.go) | [backup_status_test.go](../../backend/internal/knowledge/backup_status_test.go) |
| backend/internal/reminders | [scheduler.go](../../backend/internal/reminders/scheduler.go) | — |
| backend/internal/webapi | [access.go](../../backend/internal/webapi/access.go) | — |
| cmd/backend | [main.go](../../cmd/backend/main.go) | — |
| cmd/daybook-backup | [main.go](../../cmd/daybook-backup/main.go) | — |
| cmd/frontend | [main.go](../../cmd/frontend/main.go)、[main_test.go](../../cmd/frontend/main_test.go) | [integrity_test.go](../../cmd/frontend/integrity_test.go)、`cmd/frontend/resources.go`（审查时迁至 [internal/buildinfo](../../internal/buildinfo/resources.go)） |
| docs | [architecture.md](../../docs/architecture.md)、[assistant.md](../../docs/assistant.md)、[implementation.md](../../docs/implementation.md) | — |
| docs/daybook-3-upgrade | [00-项目升级总计划.md](../../docs/daybook-3-upgrade/00-项目升级总计划.md)、[03-系统架构规划.md](../../docs/daybook-3-upgrade/03-系统架构规划.md)、[06-测试与验收策略.md](../../docs/daybook-3-upgrade/06-测试与验收策略.md)、[22-开发进度与任务清单.md](../../docs/daybook-3-upgrade/22-开发进度与任务清单.md)、[23-已知问题与技术债.md](../../docs/daybook-3-upgrade/23-已知问题与技术债.md)、[24-设计决策与变更记录.md](../../docs/daybook-3-upgrade/24-设计决策与变更记录.md)、[HANDOFF.md](../../docs/daybook-3-upgrade/HANDOFF.md)、[README.md](../../docs/daybook-3-upgrade/README.md) | [07-可靠性与运行契约.md](../../docs/daybook-3-upgrade/07-可靠性与运行契约.md)、[08-SQLite性能基线.md](../../docs/daybook-3-upgrade/08-SQLite性能基线.md) |
| frontend | [habit-sw.js](../../frontend/habit-sw.js) | — |
| frontend/app | [main.js](../../frontend/app/main.js)、[navigation.js](../../frontend/app/navigation.js) | — |
| frontend/pages/countdown | [api.js](../../frontend/pages/countdown/api.js) | — |
| frontend/pages/habit-report | [page.js](../../frontend/pages/habit-report/page.js) | — |
| frontend/pages/health | [page.js](../../frontend/pages/health/page.js) | — |
| frontend/shared | [api.js](../../frontend/shared/api.js)、[habit-data.js](../../frontend/shared/habit-data.js)、[health-sync.js](../../frontend/shared/health-sync.js) | [async.js](../../frontend/shared/async.js)、[changes.js](../../frontend/shared/changes.js) |
| internal/apierror | — | [error.go](../../internal/apierror/error.go)、[error_test.go](../../internal/apierror/error_test.go) |
| internal/buildinfo | — | [info.go](../../internal/buildinfo/info.go)、[info_test.go](../../internal/buildinfo/info_test.go) |
| internal/httpserver | [server.go](../../internal/httpserver/server.go) | — |
| scripts | [build.cmd](../../scripts/build.cmd)、[build.ps1](../../scripts/build.ps1) | [probe-service.ps1](../../scripts/probe-service.ps1)、[test-build-failures.ps1](../../scripts/test-build-failures.ps1)、[test-release.ps1](../../scripts/test-release.ps1)、[verify-release.ps1](../../scripts/verify-release.ps1) |
| tools | — | [page-lifecycle-smoke.cjs](../../tools/page-lifecycle-smoke.cjs)、[page-lifecycle.test.mjs](../../tools/page-lifecycle.test.mjs)、[tasks-load-perf.cjs](../../tools/tasks-load-perf.cjs) |
