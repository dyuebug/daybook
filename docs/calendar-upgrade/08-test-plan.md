# 08 · 验证基线与分阶段验收

## Phase 4 实际执行

基线 `0dd6ec2`。使用测试临时库、独立临时构建、随机回环端口和 Playwright Edge。所有联动操作走真实 Go/SQLite 服务。失败注入只在测试中截断已到达服务端的响应。未打开正式用户数据库。

| 检查 | 结果 |
|---|---|
| 后端与数据 | 下列 Go 命令全部退出 0。任务包 7 个新增用例覆盖并发、同号同体及异体、失败回滚、清除后旧版本、估时与提醒、软删归档与恢复、重复完成和撤销、筛选分页及子项。`backend/calendar_tasks_test.go` 通过本机、配对和无认证路由核对日期端点、无截止、跨日、只读年计数和虚拟条目。聚合前后 total_changes 不变 |
| 迁移与备份 | 存储及 CLI 测试覆盖空库、旧库、重复启动、损坏与未来版本拒绝、v10 执行块备份恢复。另用 `41918fa` 的 v7 临时库运行 `tools/habit-legacy-smoke.cjs`，当前后端两次启动至 v10 并核对原件和明细。`0dd6ec2` 的 v9 临时程序创建 10:15 截止任务，用旧 CLI 备份、新 CLI 验证恢复仍为 v9，当前程序连续启动两次后为 v10，实例、截止、任务版本保持，执行块为零，外键检查正常 |
| Node | P0 的 9 个文件与 `tools/calendar-*.test.mjs`、`tools/tasks-*.test.mjs`、`tools/task-time-block.test.mjs` 去重后 20 个文件，118 项通过、0 失败、0 跳过。覆盖执行块权限、日期吸附、跨月续段、午夜、夏令时缺口和回拨、深链接、旧任务日历及布局 |
| 真实联动 | 两种部署都通过 `--tasks`。1440×900 从待办快建高优先级任务，3 月 3 日 17:00 截止。筛选后拖到 2 月 29 日 10:00，移动至 3 月 1 日 11:00，拉长到 12:30。查父子、跳原编辑器改名、在待办日历缩至 11:45、跳回全局日历，核对专注的 taskId，已有会话不重复启动，完成、撤销再完成并回读实际状态。拖动预览无写入，原截止未动，未新增日程 |
| 失败与触屏 | 409 保留输入，服务已提交但响应中断后重试请求体一致且版本只前进一次。取消后任务回到待安排，删除后再写 404。重复预览只读。无日期任务完成后可经面板撤销。360×800 模拟触摸按表单安排长中文标题的无截止任务，23:45–00:15 读回 1800 秒。纽约浏览器、上海显示区及服务器 Local 跨日定位均通过 |
| 旧功能与布局 | 两种部署均复跑 P3 原生交互和 P2 七档视口、七种视图，结果通过，每套保存 81 张截图（含任务专项 9 张）。单程序 `tools/smoke.cjs` 全站退出 0，覆盖原任务 6A/6B、重复、专注、撤销、书写保护、经典入口及其他业务，模型与外发沿用原脚本测试替身。待办侧还单独跑过 6A 和临时执行模式拖放、跨午夜与失败重放 |

**静态资源升级**　新增日历任务面板及共享执行表单样式，按项目约定将 `frontend/habit-sw.js` 静态外壳从 v5 升至 v6。以 `git archive` 提取 `0dd6ec2` 的 frontend 至临时目录，运行 `node tools/habit-upgrade-smoke.cjs "$out/app.exe" "$old/frontend" --bad-manifest` 退出 0。缺图标及错误清单均保留旧外壳，恢复后核对两份新样式已缓存、旧队列原包和其他缓存保留、离线刷新、联网同步及同号重放。只更新公共静态资源，未给任务接入离线写入或缓存业务响应。

复用下方 P2 的临时输出目录与构建步骤。三个浏览器模式须分别运行，每次自动创建新的隔离数据库。

~~~powershell
go test -count=1 -timeout=180s ./backend/internal/tasks ./backend/internal/calendar ./backend/internal/storage ./backend -run 'TimeBlock|Unscheduled|Calendar|DaybookBackupCLI|ConcurrentEvent|ReceiptAtomic'
go test -count=1 -timeout=180s ./...
go vet ./...
go test -race -count=1 -timeout=180s ./backend/internal/tasks ./backend/internal/calendar ./backend -run 'TimeBlock|Unscheduled|Calendar|ConcurrentEvent|ReceiptAtomic'
$tests = Get-ChildItem tools/almanac.test.mjs,tools/holidays.test.mjs,tools/countdown-*.test.mjs,tools/calendar-*.test.mjs,tools/tasks-*.test.mjs,tools/task-time-block.test.mjs
node --test @tests
node tools/calendar-workspace-smoke.cjs "$out/app.exe" "--shots=$out/app-shots" --tasks
node tools/calendar-workspace-smoke.cjs "$out/api.exe" "$out/ui.exe" "--shots=$out/split-shots" --tasks
node tools/smoke.cjs "$out/app.exe"
~~~

将两条日历命令的 `--tasks` 分别换成 `--interactions` 和空参数再跑。首次联动测试直接点击待办的悬停按钮超时，改为先悬停再点击，未使用强制点击。后续补了窄列标题、服务器 Local 定位及无日期撤销的检查，复跑两种部署。截图在本轮工作区外 `calendar/phase4/verified` 和其 `split` 子目录中。全站脚本在最终窄列和撤销入口调整前跑过。双部署日历专项在外壳版本调整前跑过，调整后另验外壳升级并复跑 Go 和 Node。未验证实体手机、真实远程网络、安装包、生产数据或大规模压力。

## Phase 3 实际执行

基于当前未提交工作区，使用临时构建、独立数据目录和随机回环端口。单程序、分离版均使用真实 Go 服务、SQLite 和 Playwright Edge 浏览器。日程通过正式接口建立，故障测试仅控制请求送达顺序和回执返回时机。未连接用户库。

| 检查 | 结果 |
|---|---|
| Go | 复跑下方 Phase 1 四条命令，定向、全仓、vet、定向 race 均退出 0。`calendar_test.go` 覆盖空库、v1 升级、中途失败回滚、重复启动及损坏库拒绝。`backup_cli_test.go` 覆盖带例外和映射的备份恢复 |
| 业务与 HTTP | `backend/internal/calendar/exceptions_test.go` 覆盖取消、归档恢复、移入移出、原序号、拆分重映射与事务回滚。`backend/calendar_preview_test.go` 覆盖只读预览、空闲、半开相邻、跨区、同系列、隐藏标题、42 日与 20 条上限、旧版本、取消保留、后段计次、范围和密度 |
| Node | Phase 0 的 9 个文件加 `tools/calendar-{layout,range,editor-rule}.test.mjs`，78 通过，0 失败，0 跳过。包含完全及部分重叠、长包短、链式、相邻、极短、跨午夜与跨周、跨年和闰日、时区回拨与缺口、吸附、系列相对位移及剩余次数 |
| 双部署工作区 | 两套均通过下方 P2 所列七视口与七视图，另断言宽度 ≥1024 的周视图无需横滚。覆盖长标题、滚动、底栏、重复导航、页面离开、过期响应、请求中断与预览时 409 |
| 双部署交互 | `tools/calendar-interactions.cjs` 在纽约浏览器时区、上海日历时区实测。1440×900 鼠标拖选与取消、移动中无写、跨月、双端缩放、复制冲突返回和继续、并排几何、删除、方向键和快捷保存、三种系列范围及回读、跨年全天、当前线。360×800 触摸模拟改所属日历、颜色、中文地点与说明，23:45–00:15 跨夜读回和切段 |
| 失败恢复 | 隐藏日历只返回忙碌提示。拦住已成功的真实创建回执超过 20 秒，连续触发保存后仅一次提交。重试请求体完全相同，回执除 replayed 外一致，只有一条日程。另一个客户端在预览后先更新，正式提交 409，原草稿保留，回读仍是另一端的内容 |
| 旧功能 | 单程序 `tools/smoke.cjs` 与 `tools/countdown-smoke.cjs` 退出 0。覆盖经典月历、原任务日历 6A/6B、重复任务、写入保护、倒数日与桌面和手机主流程。全站外部渠道和模型使用原有测试替身。最后的隐藏标题和归档文案微调后复跑双部署日历、Go 与 Node |

按下方 P2 命令构建并执行两组工作区检查，另运行以下交互专项。每次执行均自动分配独立数据目录。

~~~powershell
node tools/calendar-workspace-smoke.cjs "$out/app.exe" "--shots=$out/shots" --interactions
node tools/calendar-workspace-smoke.cjs "$out/api.exe" "$out/ui.exe" "--shots=$out/shots/split" --interactions
~~~

本次最终截图保存在本机 `calendar/phase3/final/` 与其 `split/` 子目录，各 64 张工作区截图及 8 张交互截图，共 144 张。包括 drag-preview、collision、overlap、recurrence、scope、version-conflict、mobile-edit 和 mobile-midnight。截图为本地验收附件，未写入仓库。首次检查发现 1440 双栏下周日需横滚，调整最小列宽并新增断言。首次超时用例错误地要求重放标志不变，改为核对首次 false、重试 true 及其余字段一致，复跑通过。

未验证真实手机输入法、WebView、原生返回、生产库规模、实际网络长时间离线、安装包覆盖升级和真实外部服务。其他边界见[风险记录](10-decisions-and-risks.md)。

## Phase 2 实际执行

测试从 `953c2886` 继续。复跑下方 Phase 1 的四条 Go 命令，定向、全仓、vet 和日历相关 race 均通过。`backend/calendar_workspace_test.go` 覆盖年计数、跨午夜、被跳过的自然日、非法筛选、各来源投影、未配对访问、正文隔离、账本未就绪与只读性。Node 使用下方 Phase 0 的 9 个文件加 `tools/calendar-layout.test.mjs` 和 `tools/calendar-range.test.mjs`，共 65 通过、0 失败、0 跳过。

### 浏览器复跑

在仓库根目录运行 PowerShell，需 tools 已安装项目 Playwright 和本机 Edge。可将构建与测试分开执行，任一命令失败应检查退出码。日历专项自行创建系统临时目录并传入 `-data`，服务用 `-port 0`。测试数据通过本次进程的真实写接口建立。未使用用户库或真实通知接收人。

~~~powershell
$out = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))
go build -buildvcs=false -o "$out/app.exe" .
go build -buildvcs=false -o "$out/api.exe" ./cmd/backend
go build -buildvcs=false -o "$out/ui.exe" ./cmd/frontend
node tools/calendar-workspace-smoke.cjs "$out/app.exe" "--shots=$out/shots"
node tools/calendar-workspace-smoke.cjs "$out/api.exe" "$out/ui.exe" "--shots=$out/shots/split"
node tools/smoke.cjs "$out/app.exe"
node tools/countdown-smoke.cjs "$out/app.exe"
~~~

| 实测 | 结果 |
|---|---|
| Edge 无头浏览器，单程序及前后端分离 | 各 7 种视口 × 7 个视图通过。1920×1080、1440×900、1366×768、1024×768、768×1024、390×844、360×800。每种部署含视图 49 张、详情与图层 14 张、手机编辑器 1 张 |
| 布局 | 根页面无非预期滚动，检查主区尺寸、底栏边界、遮挡、工具栏与滚动区宽度、时间轴垂直滚动及粘性表头。时间轴窄屏允许内部横滚。人工抽看长中文标题、重叠时段、跨月和手机面板，修复窄卡片起始时间截断 |
| 交互 | 闰日深链、非法日期回退、年页只查密度、跨页恢复、空列表、前后周期、今天、跳转与迷你月历、左右折叠、浮层焦点、隐藏日历与图层、任务完成后 API 回读、手机新建编辑、脏表单拒绝离开、延迟响应和三次重复导航 |
| 异常恢复 | 两种部署均在真实创建提交后中断首次响应，重试请求体与请求号相同，回执 replayed 为 true，范围回读仅一条。另一请求更新原日程后旧版本保存返回 409，表单保留原输入。中断范围 GET 后重试成功，回读显示其他设备更新内容 |
| 原有主回归 | 单程序 `tools/smoke.cjs` 通过，包括经典月历、任务日历 6A/6B、专注、习惯、财务、桌面和移动主流程。旧网格与记录断言在 `#calendar/classic` 继续执行，工作区另有专测。原回归中的外部通知和模型使用测试替身 |
| 倒数日 | 单程序 `tools/countdown-smoke.cjs` 通过。首次在快进 125 秒后捕获全局未读提醒轮询。临时导出 `953c2886` 用未改程序与脚本在同一断言复现。现单独检查 `GET /api/tasks/alerts?unread=1` 至多一次，其余非图片 API 仍须为空。保留三次挂载释放、焦点去重、午夜、延迟保存与 502 恢复检查 |

本机截图位于 `C:/Users/yanc/.codex/visualizations/2026/12/28/01a2bda4-1f54-74b2-8c01-b4f7ca1bd1f0/calendar/final`，分离版在其 `split` 子目录。截图和二进制未入仓。全站回归产物 `artifacts/smoke-BVzAC2`，倒数日专项 `artifacts/countdown-khvT6z`。未验证真实手机、Android WebView、实体软键盘、跨设备网络断连、生产部署和大历史库性能。七视口是浏览器 CSS 尺寸，不能证明真机行为。

## Phase 1 实际执行

所有数据库用 `t.TempDir()` 或独立的系统临时目录。浏览器与进程测试指定 `-data`、随机回环端口和临时构建输出。没有打开正式数据目录。

~~~text
go test -count=1 -timeout=180s ./backend/internal/calendar ./backend/internal/storage ./backend -run 'Calendar|DaybookBackupCLI|ConcurrentEvent|ReceiptAtomic'
go test -count=1 -timeout=180s ./...
go vet ./...
go test -race -count=1 -timeout=180s ./backend/internal/calendar ./backend -run 'Calendar|ConcurrentEvent|ReceiptAtomic'
~~~

最终以上四条命令退出码均为 0。重新用 `node --test` 跑下方 Phase 0 同一组 9 个文件，53 通过、0 失败、0 跳过。首次范围查询计划测试发现系列分支用了通用计数索引，修正为限定系列部分索引后，在有无日历 ID 筛选时复核真实 SQL 的 EXPLAIN 均通过。

| 验收范围 | 已执行的证据 |
|---|---|
| 初始化和历史库 | `backend/internal/storage/{calendar,backup_cli}_test.go`。空库共打开三次，保护已改默认、归档、偏好、日程与回执。任务 v7、v8、v9 隔离样本经停服备份、恢复、新版首次启动及再次启动。双向 EXCEPT 比较 records，核对任务截止和版本、习惯、配对、实例及外键。既有时区继承和缺行回退 Local 均覆盖 |
| 失败恢复 | 空时区造成的种入失败回滚，修复后重试。缺表、缺列、缺索引、触发器、未来版本和版本行缺失拒绝启动。WAL 样本恢复后可读，修改日程标题会改变业务摘要。回执写入故障时不留孤立日程 |
| 领域逻辑 | `backend/internal/calendar/{service,time,recurrence,query}_test.go`。并发同号仅一次提交，并发同版本仅一次成功。重启重放、23/25 小时、整日跳过、回拨歧义、月末/闰日、跨日重复、窗口与取消、10001 条候选拒绝及查询计划 |
| HTTP 与投影 | `backend/calendar_http_test.go`、`backend/calendar_range_test.go`。真实路由、配对和本机权限、版本冲突、跨动作重号、超长输入、归档恢复、复制 UID、移动及定时转全天派生值清空、午夜相邻不重叠。GET 前后 total_changes 不变。旧 list、metrics、任务日历和旧 ICS 未混入原生日程。测试专用任务 reader 验证同 ID 不串源、关闭不读、去重与投影前释放连接 |
| 运行与重启 | 分别以 `go build -o <临时输出>` 构建 `.`、`./cmd/backend` 和 `./cmd/frontend`。单程序与分离反代均实际创建并按范围回读；重启同一数据目录的服务端，原请求 replayed=true、ID 一致、详情仍在。分离版重启回读直接访问后端。另从 [05](05-api-design.md) 提取 10 段 JSON，在独立新库替换实例及动态时间和 UID，实际 HTTP 逐项核对，含第二次周重复实例与整组删除 |
| 旧页面 | 临时 Node + Playwright 驱动无头 Edge。单程序及分离版均验证 1440×960、390×844，旧全局月历 42 格、历书、选日与议程、任务日历载入，无页面异常和 API 错误。单程序另跑 `tools/tasks-6a-smoke.cjs`，通过 4 种视图、9 档宽度、拖动、缩放、提醒时间、写后回读、同请求重试、迟到响应、触摸长按和返回 |

**浏览器失败与复验。** 窄屏初次脚本误选折叠侧栏，改点可见的 `#task-calendar-switch`。旧任务专项首次在搜索后拖拽时等待排程框超时。当前版和 `c558d9b` 临时构建均复现。搜索前后从两项变为一项，旧按钮在 150 毫秒防抖重绘后脱离 DOM，手势按原逻辑取消。仅调整专项等待条件，等唯一结果为目标再开始拖动，未改产品交互或移除断言。两版对照通过，最终工作区脚本再次通过。搜索仍在重绘时立即拖动可能被取消。

**未覆盖。** 未执行整套 `tools/smoke.cjs`、真实手机或 Android WebView、外网 HTTPS 部署、真实用户库、真实投递或模型。配对权限通过 Go 路由测试验证。没有对新工作区 UI、其他生产来源、十万级数据延迟或长期内存作验收。

## Phase 0 实际执行

仅运行不需要业务数据库的现有测试。Node 用 `node --test` 显式传入下列 9 个文件。**53 项通过，0 失败，0 跳过**。Go 两条命令均返回 ok。

~~~text
tools/almanac.test.mjs
tools/holidays.test.mjs
tools/countdown-dates.test.mjs
tools/countdown-milestones.test.mjs
tools/countdown-time-grid.test.mjs
tools/countdown-workdays.test.mjs
tools/tasks-calendar-grid.test.mjs
tools/tasks-calendar-plan.test.mjs
tools/tasks-calendar-time.test.mjs

go test -count=1 -timeout=60s ./backend/internal/countdate
go test -count=1 -timeout=60s ./backend/internal/ical -run '^(TestWrite|TestTextAndFolding|TestInvalidEvents|TestWriteErrors)$'
~~~

这组证据覆盖历表、倒数日算法、任务布局/日期/排程提案、已有 ICS 编码和错误路径。未运行完整 Go、迁移、备份 CLI、HTTP、Playwright、打包、单程序、分离、HTTPS 或真机测试。原因是本轮限定为设计审计，避免创建或修改业务数据库及启动应用。未调用真实模型、渠道或订阅。没有任何新增功能的运行证明。

## 现有回归资产（以下为源码盘点）

| 位置 | 保留的测试意义 |
|---|---|
| `backend/internal/tasks/calendar_test.go:44,88,140,165`、workspace_test.go、repeat_restore_test.go、`tools/tasks-6a-smoke.cjs`、tasks-6b-smoke.cjs | 范围、预览只读、大范围查询计划、系列生命周期、拖动和既有任务写入。已跑的 JS 单测不能代替这些测试 |
| `backend/routes_test.go:55,87,107,160`、`backend/internal/ical/feed_tasks_test.go:26`、`feed_countdown_test.go:12`、`cmd/frontend/main_test.go:41–54` | 旧订阅、跨批、归档、配对和管理限制、分离转发 |
| `backend/internal/storage/{tasks,habit_health,habit_achievements,backup_cli}_test.go` | 旧库、连续版本、首次回填、事务回滚、备份及恢复。随任务 v10 更新未来版本拒绝断言 |
| `backend/internal/tasks/{habit_audit,habit_health_projection,focus,insight_focus}_test.go`、`backend/internal/records/health_summary_test.go`、`tools/{habit-home,habit-mobile,health-integration,tasks-focus}-smoke.cjs` | 原域目标和联动、时区、移动输入、真实专注。增加通过日历使用同一业务服务的组合测试 |
| `tools/smoke.cjs:73–78,621–641,718–722`、`tools/countdown-smoke.cjs:258–263`、`tools/ledger-smoke.cjs:104–107` | 月历、历书、日期跳转、新增、手机、倒数日和收入编辑。工作区先断言财务图层默认关闭，再进入经典月历完成原编辑路径 |
| `backend/internal/reminders/scheduler_test.go:27,71,108,142`、`backend/internal/assistant/draft_test.go`、`tools/{draft,knowledge-journal,knowledge-save,knowledge-recovery}-smoke.cjs` | 原提醒重试与公平性、草稿预览/确认、知识库每日记录、冲突和恢复 |

## 拟新增测试与阶段通过条件

每阶段先保存最小失败样例，实施后跑本阶段及受影响的旧测试，保留命令、退出状态、输入规模和未覆盖项。后端使用 Go 表驱动测试、临时 SQLite 目录、可控时钟、模拟发送器/模型。浏览器按现有 tools 脚本使用随机回环端口、全新配置和隔离数据。禁止使用默认 data 目录、真实令牌、用户记录和外部通知接收人。

| 阶段 | 新测试入口（候选） | 最低通过条件 |
|---|---|---|
| P0 | 文档与路径校验、上述纯逻辑测试 | 十份文档齐全，现状可追溯，规划与已完成分开，无生产代码及数据库写入 |
| P1 | `backend/internal/storage/calendar_test.go`、`backend/internal/calendar/service_test.go`、`backend/calendar_range_test.go` | 空库、历史 v7/8/9、重复启动、异常版本、故障回滚、旧数据逐项回读、停服备份恢复和外键检查。日历创建/编辑/默认保护/归档恢复，事件创建编辑复制删除、全天和跨天、相邻边界不误命中。两客户端 409、同号重试和同号异体。共享越权失败，同 ID 不串源 |
| P2 | `tools/calendar-range.test.mjs`、`tools/calendar-layout.test.mjs`、`tools/calendar-workspace-smoke.cjs` | 六类视图和三/四日共用，前后周期、今天、闰月月末、年份边界、密集条目展开、图层、长标题、键盘、深链刷新与返回。年接口不含正文。延迟旧响应、连翻、离开与并发刷新不污染新 DOM |
| P3 | `backend/internal/calendar/exceptions_test.go`、`backend/calendar_preview_test.go`、`tools/calendar-interactions.cjs` | 月末、闰日、跨年、间隔、指定星期、次数/截止、23/25 小时日、回拨歧义、跨区显示、跨午夜分段。例外从窗口外移入和反向移出、取消、系列拆分及失败回滚。拖建、改期、拉伸、跨列、滚动、取消、冲突仍可保存。核对真实回读及 POST 次数 |
| P4 | `backend/internal/tasks/time_blocks_test.go`、`backend/calendar_tasks_test.go`、`tools/calendar-tasks.cjs`（`--tasks`） | 有截止无块仍在待安排。清单/搜索/优先级可筛。两工作区设置、缩放、取消同一执行块，原 due、records、提醒和状态未变。重放、旧版本、跨实例、撤销边界、子任务、完成与恢复、虚拟项禁写和后继去重。备份 CLI 接受 v10 且拒绝更新未知版 |
| P5 | `backend/calendar_activity_test.go`、`tools/calendar-activity-smoke.cjs` | 个人时区昨日、未来计划、跨周目标、暂停跳过、关联健康只写一次、离线待同步及重放。饮水聚合、体重最后一笔、用药和无起点运动不虚构时段。专注跨午夜/暂停/丢弃与 insights 一致，日历 GET 不结算。倒数日对照 Go/JS，含农历、工作日、跨月、归档与里程碑 |
| P6 | `backend/calendar_sources_test.go`、`tools/calendar-relations-smoke.cjs` | 关闭层无查询、无敏感字段，Ready=false 不迁移，账本独立跨日。重复 GET 不改计划、交易、分录、运行记录。验证会议备忘录与文档关联、创建任务、草稿离开、版本冲突无覆盖请求、换库/回收站失效及解除无级联 |
| P7 | `backend/internal/{reminders/calendar,ical/events,calendar/analysis}_test.go`、`tools/calendar-exchange-smoke.cjs` | 多渠道、多提前量、全天、例外、改期、重启去重、授权撤销、失败退避、过期和无渠道。旧订阅内容不扩张，新凭据隔离、撤销和隐私。ICS 往返、重复文件、未知规则、孤立例外、预览无写和确认回滚。搜索定位、分页、相邻时段、并集、冲突与空档口径 |
| P8 | `tools/calendar-mobile-smoke.cjs` 及原完整回归 | 桌面/手机尺寸、横竖、触摸与滚动、长按、键盘、焦点、安全区、返回、未保存离开、网络中断、请求取消、实例切换。单程序及分离版分别验证本机、HTTPS 配对/撤销和订阅。真机不可用时单列未验 |
| P9 | `backend/calendar_ai_test.go`、`backend/internal/{assistant,tasks}/calendar_ai_test.go`、`tools/calendar-ai-smoke.cjs` | 固定时钟、模拟两种协议、十项能力、最小发送范围、错误/取消/重配、草稿替换与过期、并发确认、选择、冲突、任务版本、个人偏好、习惯、DST、无模型手动日历和两个入口，见[实测](12-ai-calendar.md) |

## 失败路径与性能记录

1. 用独立观察连接在写事务结束后核对行数、版本、关联、请求回执与实际字段。拦截“已提交但响应丢失”，比较重试的请求号和请求体，重启回读只有一条。另拦截写成功后的 GET，必须仅刷新，不能第二次保存。
2. 给 event、task、note、交易等构造相同数值编号，检查按钮目标和实际出站路径。构造标题、地点及搜索文本的 HTML 特殊字符和长 Unicode，验证没有插入可执行节点、任意样式或导航。
3. 建议按 1 千、1 万、10 万历史条目分档，另设高密度一周、大量长系列和极端重叠。记录窗口、启用层、SQL 次数、EXPLAIN QUERY PLAN、等待、返回字节、冷/热 p50/p95、布局时间和峰值内存。比较 1/7/42 天及年密度。SQL 不应随显示天数逐日增长，手势移动中无写请求。数字是待测规模，无实测性能承诺。
4. 反复挂载/销毁、延迟请求、跨午夜和切换隐私层，观察活动计时器、监听器与未决请求回落。月历与新旧任务日历分别核对。实机、外部订阅客户端、外部投递与真实模型效果必须单列证据。
5. 每阶段先跑定向测试再执行相关包与前端回归。发布前运行 `go test -count=1 ./...`、`go vet ./...`、可用环境的 race 测试、Node 测试和 Playwright。按仓库现有构建入口在隔离输出目录生成三个程序，避免覆盖本地可执行文件。保留脱敏日志、请求断言、截图和重启回读，不凭 toast 判定。

## P5、P6 分项实测

基线 `9736dae`。以下新增浏览器模式均用 `node tools/calendar-workspace-smoke.cjs <app.exe> --shots=<目录> --<模式>`，分离版将程序替换为 `<api.exe> <ui.exe>`。各次使用独立临时数据、随机回环端口、真实 Go 接口、Playwright Edge。手机尺寸为浏览器模拟。

### P5.1 习惯

`go test -count=1 ./backend/internal/tasks ./backend -run 'Habit|CalendarWorkspace'` 通过，含配对权限、时区、冲突和同号重放。习惯和日历 Node 38 项通过。`--habit` 单程序通过，1440×900 快捷打卡、回读事件、跳转及未来日，360×800 跨时区断网后核对 IndexedDB 原包、联网仅重放一次、完成状态与两次事件。

### P5.2 番茄专注

`go test -count=1 ./backend/internal/tasks ./backend -run 'Focus|CalendarWorkspace'`、`tasks-focus.test.mjs` 2 项及 `--focus` 单程序通过。开图层不请求 tasks/focus，日程开始并回读绑定、正计时任务片段、无拖动、详情、进入任务及复盘、移动启动与丢弃。storage 包回归通过，v1/v2 到 v3 升级、重启、外键和 CLI 备份恢复通过。另用旧版 953c288、9736dae 创建的隔离备份验证新 CLI verify/restore。

### P5.3 健康管理

`go test -count=1 ./backend/internal/tasks ./backend/internal/records ./backend -run 'Health|HabitLink|CalendarWorkspace'` 与 `--health` 通过。验证两个饮水原件合计 600、关联习惯仅计 600、体重 68 后 67.5、运动 35 分钟、用药状态、隐私和默认关闭。桌面及 360×800 跳转后日期、记录 ID 一致，浏览过程中无健康或习惯写入。

### P5.4 倒数日

`go test -count=1 ./backend/internal/countdate ./backend/internal/records ./backend/internal/reminders ./backend -run 'Count|Due|Milestone|CalendarParity|CalendarWorkspace'` 和单独 TestCalendarCountdownProjection 通过。Node 倒数日 34 项通过。`--count` 单程序及分离版通过，含 2026-02-17 农历春节与公历周年、年密度、全天区、月视图、开关、原编辑器改名和回读、360×800 详情。另验归档、删除、里程碑总开关、权限与实例。

### P5 整体验收

按习惯、专注、健康、倒数日逐项回归后通过阶段验收。`go test -count=1 -timeout=180s ./...`、`go vet ./...`、tasks、records、countdate、calendar 和 backend 定向 `-race` 通过。日历、任务、习惯、倒数日、历书等 Node 共 127 项通过。单程序和分离版四组浏览器模式全部通过。单程序另跑原工作区七视口、`--tasks` 和 `--interactions`。基线 9736dae 前端通过 habit-upgrade-smoke 的 v6 到 v7、坏清单、断网待同步原包与重试。截图在本次交付的 calendar/phase5，未验证实体手机。

### P6.1 个人记账

`go test -count=1 ./backend/internal/finance ./backend -run 'Calendar|Finance|Subscription|Savings'`、finance 全包、两包 CalendarFinance 定向 race、财务 Node 11 项和新标签 2 项通过。`--finance` 单程序及分离版验证六类节点、隐私开关与重置、按日进入账单、两端布局。已修正右栏金额截断并增加宽度断言。冻结调度对比到期自动计划、交易、分录、执行记录和 total_changes，无写入。另测未迁移、待确认快照、月末、结清、目标达成。

### P6.2 备忘录

records 全包、日历及备份定向 Go、storage 的 Calendar 竞态、calendar/records/backend 的 Note|Relation|Exception|Series 竞态通过。覆盖本机和配对、无权拒绝、实例、版本、同号重放、事务回滚、删除过滤、单次改期、拆分、合并、v4 升级与 CLI 恢复。单程序及分离版 `--note` 均通过，桌面两次自动保存、单条回读、重载重开、解除保留原件、当天重新选择、丢包同体重放和真实 409 保留草稿，360×800 新建和重开。

### P6.3 知识库

独立 Go 专项及竞态通过，覆盖本机、配对与拒绝、恢复锁、旧实例、重复鉴权字段、日期跨时区、年密度、零写入、删除恢复和 revision 冲突。Go 关联换库测试使用临时库替换 kb_scope。另在两种部署的浏览器专项通过真实 backups/create、preview、restore。恢复时原服务主动提升 revision，首次断言误以为版本不变，修正为验证新实例、版本提升、旧回执拒绝、同号文档不重绑、解除失效关联前后完整原件相等。知识库与日历 Node 70 项通过。两种部署的 `--knowledge` 均通过，含按层选书、无正文预取、关联、解除、打开原文、未保存标题退出保护、断开创建响应后原包重试、仅一条会议记录和关联、手机重开每日笔记。首次分离版测试在切至手机布局时操作了即将隐藏的桌面控件，改为等 matchMedia 更新后再操作，连同 `--note` 两端复验通过。

### P6 整体验收

已在 P5 验收之后按个人记账、备忘录和知识库逐项完成。最终构建使用本页 P2 的三条隔离构建命令。单程序和分离版分别运行 `--habit`、`--focus`、`--health`、`--count`、`--finance`、`--note`、`--knowledge`，全部通过。额外在单程序复测工作区原七档视口、`--tasks`、`--interactions`。在本轮截图目录 calendar/phase6/verified 保留 137 张验收截图。手机为 Edge 模拟视口，未验证实体手机或 Android WebView。

- `go test -count=1 -timeout=180s ./...` 及 `go vet ./...` 均退出 0。竞态检测为各组定向覆盖，见上文。
- Node 179 项通过，失败及跳过均为 0。选取 tools 下 knowledge、calendar、finance、habit、tasks、countdown 前缀的 *.test.mjs 及 task-time-block、almanac、holidays。
- 单程序 `node tools/smoke.cjs <app.exe>` 退出 0。原写作器、桌面及手机 CRUD、账本、任务、专注与效率复盘、习惯、旧日历和导航通过。通知渠道和模型使用原脚本的测试替身，不代表真实投递。
- `node tools/habit-upgrade-smoke.cjs <app.exe> <9736dae 的 frontend> --bad-manifest` 通过。从 v6 直接升级至 v9，错误资源不替换旧缓存，离线队列保留、重连重放后健康与习惯仍各显示 500 mL。
- 数据库和服务只使用隔离目录及随机回环端口。未运行真实用户库升级、生产发布、真实网络配对或大规模压力测试。未引入新的业务离线队列。

## Phase 7 和 Phase 8 实际执行

[最终报告](11-acceptance.md)列出两种部署的实际覆盖、脚本分组、初次失败、修复和未执行项。前文 P7/P8 表格保留为原验收计划，独立新凭据测试未实施。复现使用从当前工作树独立构建的三个程序，避免运行仓库根目录旧程序。所有浏览器脚本自行创建随机回环端口与隔离目录。

```powershell
$out = Join-Path ([IO.Path]::GetTempPath()) ('daybook-check-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $out | Out-Null
go build -buildvcs=false -o "$out/app.exe" .
go build -buildvcs=false -o "$out/api.exe" ./cmd/backend
go build -buildvcs=false -o "$out/ui.exe" ./cmd/frontend
go test -count=1 -timeout=300s ./...
go vet ./...
go test -race -count=1 -timeout=300s ./backend ./backend/internal/calendar ./backend/internal/ical ./backend/internal/reminders ./backend/internal/storage -run 'Calendar|ICS|Feed|Reminder|Dispatch|DaybookBackupCLI|PairedHTTPS|ManagementAccess'
node --test (Get-ChildItem tools/*.test.mjs).FullName
node tools/smoke.cjs "$out/app.exe"
node tools/smoke.cjs "$out/api.exe" "$out/ui.exe"
foreach ($case in 'workspace','interactions','tasks','habit','focus','health','count','finance','note','knowledge','planning','exchange','reminders','mobile') {
    $flag = @()
    if ($case -ne 'workspace') { $flag += "--$case" }
    node tools/calendar-workspace-smoke.cjs "$out/app.exe" "--shots=$out/$case" @flag
    if ($LASTEXITCODE) { throw "单程序失败 $case" }
    node tools/calendar-workspace-smoke.cjs "$out/api.exe" "$out/ui.exe" "--shots=$out/split-$case" @flag
    if ($LASTEXITCODE) { throw "分离版失败 $case" }
}
```

`--mobile` 先在修复前复现 Ctrl+K 抢焦点。修复后连续进出三次，验证对话框只有一份、一次搜索一个请求、转为横屏后能定位条目、拒绝放弃时草稿仍在、转回竖屏保存一次、刷新回读、旧订阅不含测试日程、全局搜索仍能找到任务且无控制台错误。`--reminders` 在远期事件使用 localhost 测试配置，改期前后回读真实规则，无网络外发。`--exchange` 验证预览无写、确认重放、重载去重和下载隐私。`--planning` 检查跨时区、中文长标题、过期响应、工作时段校验、计算及复盘跳转。
