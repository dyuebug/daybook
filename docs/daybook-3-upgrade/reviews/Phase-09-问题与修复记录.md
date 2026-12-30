# Phase 09 问题与修复记录

2026-12-30 · daybook-3-upgrade · a9e9f29 之上的未提交代码。按根因编号，专项保留独立号段。18 项已修复并复验，全部属于本阶段新增路径。下方专项测试记录保留过程构建，最终版本以[复验报告](Phase-09-测试执行报告.md)为准。

## 通知与规则工作区

以下均为本机用户使用 Edge 在隔离库对照复现。前端路径相对 frontend/pages/notifications。回归脚本 tools/review09-ui.cjs，证据相对 artifacts/phase-review/phase-09 下 ui-before、ui-after、ui-split。除另有说明外仅影响页面显示或焦点，不改变原件，不涉及数据库迁移，真机仍需复核。

| 编号及级别 | 前提、步骤和实际影响 | 预期、根因与实际修复 | 回归、状态及边界 |
|---|---|---|---|
| PH09-BUG-001 · P2 | 390 宽新建规则，选微信饮水、启用但不授权，或点本机预览。提示顶边分别为 −661、−482 px，用户看不到拒绝原因或结果 | 应在操作附近反馈。rules.js edit、submit、finish 复用状态节点，放到提交区前，center.css 用已有色值和间距，revealFeedback 核对底栏。首轮仅移动节点仍压住按钮，已继续修正 | permission、preview 的提示顶边 651、625 px，按钮离底栏 38 px。保留输入，未授权零规则。VERIFIED |
| PH09-BUG-002 · P2 | 键盘标记、取消规则后 activeElement 变 BODY，Esc 未退出编辑。列表整段替换、表单移除后失去定位 | inbox.js paint 恢复原行同类控件，没有原行则相邻详情或范围。rules.js edit、finish 补 Esc、取消及保存后的焦点，保留脏表单确认和输入法保护 | metrics 中 afterMark 为 read、cancel 为 new、esc 为 0。原生弹窗另测。VERIFIED，读屏器未实测 |
| PH09-BUG-003 · P2 | 任务筛选并显示 61 条，打开原件再返回，筛选丢失只剩 50 条。从偏好去渠道设置后退变成收件箱 | 旧页面每次默认挂载。app/positions.js、app/navigation.js、center.js 复用标签页历史位置，inbox.js 保存筛选和批次，三个分区提供首次读取完成信号。按实例和历史项恢复，不持久化正文 | taskOriginal 和 metrics.restored 为 task、pending、61，back 为 preferences。VERIFIED，不恢复未提交字段和所有子详情 |
| PH09-BUG-004 · P2 | 刷新含先失败后成功的规则历史。旧逻辑只找带 error 的记录，当前列表仍报异常 | rules.js paint 一次遍历最近 100 条，按规则取最新记录，仅最新失败或未知显示错误。旧错误在历史保留 | 注入失败及恢复回执，staleError 由 1 变 0。配合 024 的 retryTime 由 false 变 true。VERIFIED，仅限历史窗口 |
| PH09-BUG-005 · P3 | 模块下拉有用药，后端投影无此来源，选择后永远为空 | inbox.js modules 按实际来源枚举，取消无对应项的过滤选项。保留设置中的今日提醒、习惯与用药入口 | 模块选项计数从 1 到 0，settings 截图，原提醒测试通过。VERIFIED，未扩展用药投递 |
| PH09-BUG-006 · P3 | 390 宽长标题右侧标签悬在段落中央，规则删除独占一行，按钮层级倒置 | center.css 的行居中和按钮等比例扩展所致。状态改为顶部对齐，明确启停颜色和文字，限制危险按钮扩展，压缩表单重复外边距，保留触控高度 | portrait、saved、rule、small 对照，390 下五项并排，320 可换行，所查控件未横溢。VERIFIED |
| PH09-BUG-007 · P3 | 空库断网，设备离线条和无通知文案同时显示。首轮复审截图发现，原判空只看服务端数组 | inbox.js showSync、paint 共同判断设备提示和空状态，仅联动空提示节点。加载前不允许全部已读。空库说明可接收的来源 | offlineEmpty 由 true 变 false，断网能进队列，Esc 关闭、联网后恢复空提示。VERIFIED，未实测长时间离线积压 |

## Phase 09 自动化规则与主动微信复审

2026-12-30 · daybook-3-upgrade · 基线 a9e9f2989b4ae24949a9c987fe553cd68c324a52，审查对象为未提交的 Phase 09 工作区。以下四项均由本阶段新增代码引入。采用 Go 1.24.0 windows/amd64、临时 SQLite、合成业务样本、模拟时钟与模拟发送器。没有连接真实平台、修改正式数据或变更迁移。VERIFIED 限本报告涉及的后端测试，前端展示和真机另验。

### 问题单

#### PH09-BUG-021 · P2 · 统计边界 · VERIFIED

- 模块和影响用户为自动化晚报、周报及使用午夜跳时时区的用户。发现方式为代码比对和新增失败测试。
- 复现条件与步骤为选 America/Sao_Paulo，2018-11-04 当地从前一日 23:59 跳到 01:00。在边界前后各完成一项任务，建立跨界 120 秒专注，再于次日完成第三项，读取当日晚报和次周周报。
- 预期晚报 1 项 1 分钟，修前实际 2 项 2 分钟。直接构造当地 00:00 回落到前一天，污染摘要，无业务原件写入。周报也用了同一构造方式，当前测试样本的周报未出现错误。
- 修复方案和实际改动为在 backend/automation_templates.go:83 的 automationMessage 复用 tasks.Days 计算自然日区间。backend/automation_test.go:400 TestAutomationSummaryCalendarBoundaries 复验晚报 1 项 1 分钟、上周 2 项 2 分钟。剩余边界为没有穷举所有历史时区变动。

#### PH09-BUG-022 · P1 · 时段和投递 · VERIFIED

- 模块和影响用户为自动化调度与配置了免打扰或跨日提醒的用户。发现方式为代码审查、可控时钟与发送计数。
- 在 08:15:59 进入调度，设置 08:16 起免打扰。让取数后或抢占后时间前进两秒。另一路在补当日周期时切至次日。原实现沿用取数前的时间，修前进入免打扰和跨日两路均误调模拟发送器 1 次。可能外发本应跳过或已过期的摘要，不涉及业务原件写入。
- 预期零次发送，过期或取消且不保留待发送正文。实际在 backend/automation_scheduler.go:158、176 的 checkWindow、commitAutomation 中于周期抢占前与微信发送前复验时钟、周期和免打扰，将新时间传给微信策略。
- backend/automation_test.go:427 TestAutomationDispatchWindow 复验三路发送数均为 0，跨日取 23:59:59 后两秒，另两路分别在取数后和抢占后进入免打扰。剩余风险为发送器实际接收后不能保证渠道可撤回，真实平台未测。

#### PH09-BUG-023 · P2 · 规则历史 · VERIFIED

- 模块和影响用户为夏令时缺失时刻后启用规则的用户。代码审查与可控时间复现。在纽约 2026-03-08 10:00 启用 02:30 的规则并扫描当日。
- 预期不生成启用前历史，修前得到当日 expired。缺失时刻分支提前返回，未比对生效时刻，产生错误历史和过期通知，但不会发出微信。
- backend/automation_scheduler.go:83 的 due 将启用时间换算为同一规则时区后核对缺失时刻。backend/automation_test.go:467 TestAutomationMissingClockBeforeActivation 验证不生成周期，原 TestAutomationClock 保证此前已启用的仍记过期。既有年度历史不会自动重写。

#### PH09-BUG-024 · P2 · 重试反馈 · VERIFIED（接口）

- 模块和影响用户为通过规则历史判断是否需要处理失败的用户。对照通知聚合与规则历史 SQL，并经 GET /api/automation 失败测试复现。
- 模拟首次明确未发，数据库已排定一分钟重试，预期返回下一次时间。修前响应缺少 nextAt，解码得到 0，与终止失败无法区分。原因是 automationHistory 未读取 next_at。无新增投递或业务数据改动。
- backend/automation.go:66、171 的 automationRun、automationHistory 增加只读可选 history[].nextAt，Unix 秒，零值省略。兼容旧客户端与请求。backend/automation_test.go:207 TestAutomationDelivery 复验得到 1793520960，转 unknown 后消失。:479 TestAutomationRetryOnRestart 验证 0、59、60、179、180、400 秒重建 App 后发送次数依次为 1、1、2、2、3、3，成功后清空错误与重试。展示由前端另外核对，待重试时间不保证渠道实际送达。

### 验收证据

| 需求 | 隔离结果和证据 |
|---|---|
| 保存、编辑、停用、删除、预览 | TestAutomationAPI 走路由，校验共享拒绝、实例、非法时间、微信未授权、同号重试、版本冲突、删除后旧创建请求、预览无历史 |
| 晨晚周月及其他模板 | TestAutomationTemplates 覆盖 11 项，使用真实临时库任务、习惯、置顶倒数、订阅、会议及备份故障。TestAutomationSummaryCalendarBoundaries 补非零跨界样本，TestAutomationLocalPrivacyAndRestart 检查财务历史隐私和重启去重 |
| 免打扰、时区、频率 | TestAutomationClock、TestAutomationDispatchWindow、TestAutomationMissingClockBeforeActivation 检查缺失与重复时刻、周一限制、截止日期、跨夜与跨日。微信策略按服务时区执行 |
| 并发、重试、恢复、停止 | TestAutomationDelivery、TestAutomationRetryOnRestart、TestAutomationRetryBoundaries、TestAutomationCancelInFlight、TestAutomationDiagnosticsAndStop 检查五路并发、结果未知、残留 sending、三次上限、过夜过期、在途撤销、诊断及停止。没有持事务等待网络 |
| 主动微信权限 | backend/internal/assistant/automation_test.go:10 TestAutomationWechatAuthorization 以模拟身份检查实例、授权模块、脱敏、时区免打扰、撤权、主体和提醒目标变化、发送失败转未知。未验证真实微信窗口与接收端 |

go test -count=1 -timeout 60s ./backend ./backend/internal/assistant -run '^TestAutomation' 通过 13 个顶层测试，分别 0.573s 和 0.091s。go test -race -count=2 -timeout 90s ./backend ./backend/internal/assistant -run '^TestAutomation' 通过，分别 16.527s 和 2.322s。gofmt -l 在上述四个修改文件无输出。程序级实际重启、真机与浏览器以独立验证为准。

## Phase 09 个人偏好与备份复审

2026-12-30，daybook-3-upgrade 的 a9e9f29 之上未提交工作区。单机 Edge 模拟，临时数据库、随机回环端口、合成偏好和微信业务身份。未接触真实账户或用户数据。以下均属 Phase 09 新增个人偏好。无生产数据库、旧迁移或授权边界修改。

### 问题与复验

| 编号、级别、类别、状态 | 影响用户、前置与复现 | 预期、实际、数据影响 | 原因、实际修复及源码 | 新回归和剩余风险 |
|---|---|---|---|---|
| PH09-BUG-031 · P2 · 日程预填 · VERIFIED | 本机用户设工作 08:30–18:00、会议 45 分钟，快捷新增日程，关闭全天，改为 13:00。旧构建真实浏览器断言失败 | 应结束于 13:45，实际仍为 09:15，无法直接提交。未发生错误写入 | frontend/pages/palette/capture-fields.js:54、145 只在初始模板计算。共用 suggestedEnd，开始时间联动，超时清空并提示，手改结束日期或时刻停止联动 | tools/preferences09-smoke.cjs:120–139 两模式通过，含 17:15、17:30 和手填。仅自动预填，日程时区仍由日历原逻辑处理 |
| PH09-BUG-032 · P3 · 保存反馈 · VERIFIED | 本机用户改名项目简称并保存，观察状态再输入。真实截图与源码交叉检查 | 应能辨认已操作对象。原表单回到饮水，只有通用更新提示，继续输入还可见旧成功反馈。数据库值正确 | frontend/pages/notifications/preferences.js:22、213、231 原状态未区分操作。复用名称和别名，textContent 展示具体操作结果，编辑时清除旧反馈 | tools/preferences09-smoke.cjs 中禁用和更名输出断言通过。仍沿用成功后回到默认表单策略 |
| PH09-BUG-033 · P2 · 别名校验与入口指引 · VERIFIED | 本机用户填写含空格简称或含全角数字习惯别名，再按原提示直接输入 #简称 事项。代码和接口规则对照 | 应指出输入限制及准确命令。原表单送出后仅能获得通用 400，未注明通过 /t 入口展开，未错误入库 | frontend/pages/notifications/preferences.js:19、237–243。对齐 backend/preferences.go:65 限制，提交前提示并聚焦别名，指明 /t 命令，保留后端严格验证 | tools/preferences09-smoke.cjs:65–81、105–112 在两种部署下确认无请求且保留表单，实际命令展开通过。未验真机输入法 |

### 需求证据

入口均为本机 #notifications 的个人偏好。除浏览器清单外，GET/POST /api/preferences，持久化于 prefs 的 notifications.preferences.v1。后端 backend/preferences.go:104、164、236。除标明范围外，均为 VERIFIED（隔离验证）。

| 要求 | 实现与复核 |
|---|---|
| 默认饮水容量 | scope=water，快捷饮水 360 mL，显式值优先，禁用不下发，恢复演练再写新值 |
| 常用账户 | scope=ledger，快捷支出选择账户但分类留空，归档后不能重启该项，未创建流水 |
| 默认清单 | frontend/shared/preferences.js:40，按实例沿用 localStorage，快捷待办选中，禁用保留 ID，删除不跨实例 |
| 会议默认时长 | scope=event，PH09-BUG-031 复测，未手动覆盖时按时长联动 |
| 习惯别名 | backend/wechat_tools_match.go:37，模拟发送“今天读书30分钟”三次，同消息 ID 只产生一次指定习惯的 30000 记录。禁用或归档拒绝，真实平台未验 |
| 工作时间 | scope=event，工作起点预填，结束边界允许，超出需手动确认 |
| 项目简称 | scope=task，改名后旧项不存在，真实输入 /t #晨会 复盘 正确展开并保留尖括号，未创建项目 |
| 查看、修改、删除、禁用和清空 | 七项刷新回读、饮水改值与禁用、恢复启用、跨客户端冲突保留输入、删除、双存储清空后版本 13。浏览器储存不可用时部分清空提示仅静态复核 |
| 明确确认、不默认记忆聊天 | confirm 缺失拒绝，未定义字段拒绝，非本机拒绝，错误实例拒绝。仅保存结构化值及最近请求校验，未改变微信历史保留 |
| 迁移备份 | 老库模拟回滚、再次打开、拒绝未知版本和缺索引，WAL 备份恢复、已读与规则历史校验。实际进程恢复后偏好原请求重放、二次写入及再次启动通过 |

### 执行

- go test -count=1 ./backend ./backend/internal/storage -run 'TestNotificationUpgrade|TestDaybookBackupCLI|TestPreferences09' -timeout=150s -v，改前 6 项通过。go test -race -count=1 -timeout=90s -run 'TestPreferences09|TestWechat08Habit' ./backend，改后含新增 TestPreferences09WechatHabitReplay 的 6 项通过。
- node --test tools/preferences09.test.mjs，5/5。node tools/preferences09-smoke.cjs 单程序及分离 --dev 两者通过。基线为 artifacts/release-8f2388353fae42c1af375305d7674dd3，分离模式用该批次的后端与静态服务器加当前源码。内嵌单程序和备份工具以 go build -buildvcs=false 构建到 artifacts/phase-review/phase-09/prefs-bin-9e996fe31b0b4ec984962ad9fa9357b2。
- node tools/preferences09-recovery.cjs 同目录的 daybook.exe。停本次临时子进程后执行 create、verify、restore 到独立新目录。回读禁用规则，原包重试版本保持 1，改值后再次启动版本 2、425 mL，规则执行历史为空。浏览器默认清单不含在服务端副本。
- 截图以 artifacts/phase-review/phase-09 为基准。偏好改名前后对照在 preferences-PYW4yH、preferences-bFVoyX，分离复测在 preferences-eSRHRn。会议对照在 ui-before、ui-after 的 prefs-meeting-390.png 和 prefs-meeting-1366.png。390×844 深色、1366×768 浅色已人工检查。未验证真机、真实微信和跨机器恢复。

## Phase 09 通知聚合审查

基线 a9e9f29 上的未提交工作区。以下 4 个问题均由本阶段通知聚合引入，均影响本机通知中心用户。先审阅原业务约束，再通过临时 SQLite 与应用真实路由 /api/notifications 做失败复现和修复后复验。合成投递、日历例外和状态变化直接写入测试库，不联系外部渠道。

### PH09-BUG-041 · P2 · 自动化重试状态 · VERIFIED

- 自动化第一次明确失败且等待重试时，标记已读。模拟同一周期第三次失败，应该出现新的未读失败通知。实际仍为已读，已删除标记同样可能覆盖后续失败。
- 原因是调度复用运行行，投影键只含行号和状态。影响中心提示，不改变实际发送次数。
- 在 backend/notifications_sources.go:162 的 automationNotifications 中为第二次及后续失败加入尝试次数。backend/notifications_test.go:40 的 TestNotificationsRetryFailure 已验证新失败未读且无继续重试时刻，旧操作返回 409。旧版已标记的多次失败升级后可能重新提醒一次。

### PH09-BUG-042 · P2 · 旧外部投递的原件可用性 · VERIFIED

- 存在历史投递时，软删除习惯并归档倒数日。应过滤已删除习惯，保留倒数日历史且不显示无效入口。实际仍返回习惯标题、路由及无法通过 discover 原件检查的倒数日编号。
- 原因是原查询只核对任务元数据。影响本机历史展示与原件定位。backend/notifications_sources.go:69 的 deliveryNotifications 关联两类元数据，过滤删除并标示归档，归档时不返回倒数日原件入口。
- backend/notifications_test.go:54 的 TestNotificationsUnavailableOriginals 验证投影及恢复后的两条原始投递。没有修改旧队列。历史习惯渠道用合成数据覆盖，未实测旧电脑升级。

### PH09-BUG-043 · P2 · 重复日程原件日期 · VERIFIED

- 定时系列首日为 12 月 1 日，将 12 月 3 日的实例改为 12 月 4 日全天。应定位 4 日且保留原键 3 日，实际路由返回系列首日 1 日。
- 原因是全天例外的实际时间戳为 NULL，被误用主事件时间戳填补。backend/notifications_sources.go:111 的 calendarNotifications 按有无例外选择时间戳，允许全天例外保留空时间戳和实际日期。仅影响路由，不改原事件。
- backend/notifications_test.go:73 的 TestNotificationsAllDayException 已核对日期、路径及原键。此例外验证到 API，未在真实手机上重放。

### PH09-BUG-044 · P2 · 习惯已读版本冲突 · VERIFIED

- 中心获取未读习惯提醒，在原入口改为已读后从旧页面执行删除，应提示版本冲突，原实现返回 200 并隐藏中心提醒。
- 习惯表没有独立版本，原实现只看中心标记计数。backend/notifications.go:220 的 setRevision 给每个习惯标记版本区分未读、已读和归档，update 用写入返回的实际修订号计算响应版本。未新增迁移。
- backend/notifications_test.go:91 的 TestNotificationsHabitReadConflict 已验证旧删除返回 409，重新获取后读写一致。二次复测发现归档后仅修改中心标记时版本不一致，已改为独立归档状态并复验。跨入口状态变动后需刷新重做操作。

### 需求证据及限制

执行 `go test -count=1 -timeout 90s ./backend ./backend/internal/assistant ./backend/internal/reminders ./backend/internal/tasks -run 'Notifications|Notice|Alert|Deliver' -v`。四包通过，含 8 个后端通知用例和 1 个微信快照用例。

| 检查 | 实测或源码证据 | 边界 |
|---|---|---|
| 本机、实例、冲突、已读、未读、延后、全部已读、删除和回滚 | TestNotificationsAccessAndStation、TestNotificationsHabitReadConflict | 旧实例 409，模拟已配对共享端 403，插入失败整笔回滚 |
| 七类渠道状态、任务、日历、备份和系统异常 | TestNotificationsProjectionReadOnly、TestNotificationsAllDayException | 结果未知不改写，原尝试数、租约和外部投递保留 |
| 财务、备忘录脱敏及未就绪账本 | TestNotificationsFinanceAndNote | 不读取正文或触发迁移，隐私模式只回通用提示 |
| 微信回复失败、同秒不同结果、过期与实例隔离 | TestNotificationsWechatSnapshot | 模拟会话，未使用真实微信 |
| 大批量、顺序、全部已读和写入次数 | backend/notifications_test.go:114 的 TestNotificationsLargeInbox | 1000 条，GET 加解码 6.7147 ms，全部已读加解码 26.0268 ms，1000 条已读标记与 1000 条原已发投递。单次本机数据，未测超大库、真实网络或前端渲染 |

原有普通投递表只有 queued 等已存状态，正在外发时不会凭空生成 sending。旧外部队列的重试策略不在中心改动范围内。中心接口每次读取全部四类业务历史，数据持续增长时需关注响应体与单连接占用，不能由千条样本推断任意规模。

## 二轮结论

PH09-BUG-024 的页面部分也通过，详见 retry.png 及 metrics.json。以上 18 项均有复验。P09-01 至 P09-04 是持续跟踪的外部或规模限制，见[风险表](../23-已知问题与技术债.md#phase-09)，不作为新缺陷重复计数。
