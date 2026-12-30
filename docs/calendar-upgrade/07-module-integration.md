# 07 · 业务联动与统计口径

**P2–P4 为各阶段交付记录，任务以 P4 为准。P5、P6 逐项实装与原设计的差异以文末实录为准。** 所有模块沿用各自的写入权限和数据版本。时间层只提供可见摘要和操作入口。

## P3 原生日程操作边界

只有 source=event 且具有对应能力的条目允许拖动，日历写命令只接收原生日程身份。冲突提示只检查活动原生日程的忙碌区间。任务截止、健康历史、账本业务日期和其他只读投影均不占用计划时间，不通过日程编辑器改写。尚未引入专注投影或任务执行块。

## P2 已接入工作区的只读投影

| 来源 | 时间含义与入口 |
|---|---|
| 原生日程 | 全天或定时区间走 calendar 服务。跨天只切显示片段，不复制记录 |
| 待办、习惯 | 待办沿用截止优先的兼容日期，仅开始日标目标。习惯按原计划和达标 SQL 计算。展开原记录或进入对应习惯日期，完成动作沿用原业务处理 |
| 倒数日 | `countdate.Due` 只算非归档目标发生日，不把提醒和里程碑算作安排。点击调用原倒数日编辑器 |
| 备忘录 | 业务日期与标题，点击后才读当日所选来源正文，复用原记录入口 |
| 健康、账本 | 默认关闭。仅在选择后按业务日取类别和可用钟点，不显示健康数值、金额或备注。主动展开健康记录才取原详情，财务点击进入账本主页，未定位单笔。未就绪账本标为不可用 |

P2 的截止优先条目已在 P4 扩展为多角色投影。旧月历和订阅保留原始日期口径。

## P4 · 任务与待安排

| 时间或操作 | 实际语义 |
|---|---|
| `task_meta.start_date/start_time` 与 `due_date/due_time` | 任务个人时区内的日期和可选钟点。`Schedule.Legacy()` 为 `records.date/time` 提供截止优先、其次开始的兼容值。全局按真实端点分别显示开始和截止，两者同日也各自有标记。旧待办日历仍保留原日期段和单点占位规则 |
| `task_segments`、`task_time_blocks` | 两个工作区按稳定 blockId 读取全部分段，原表仅镜像首段。即使没有任何任务日期或截止在窗口外也能展示。一个任务的几个角色可分别贡献年密度，各天仅计相交部分，不据此统计任务数或真实工时 |
| 写入和恢复 | `tasks.mutate` 校验版本、实例、请求号和动作，事务更新父版本、执行块、records.updated 与 task_requests。执行安排不改任务日期、估时、状态、提醒或重复模板。完成保留计划，归档和软删除隐藏，恢复重现。复制及真实后继没有预设执行块 |
| 重复与撤销 | `CalendarPreviews` 共用任务域展开规则，按锚点日期生成只读序号。真实完成仍走原 mutation 生成合法后继。同号重放不重复生成。原 undo 只处理既有快照，校验有效期、目标及后继版本。后继已排程时拒绝过期撤销。执行块本身用调整或取消修正，无独立撤销令牌 |
| 详情、专注 | `GET tasks/{id}` 按需读取正文，子任务取直接可见项，重复信息来自 repeat。原编辑器用 `openLinkedTask` 定位。点击启动才读专注状态并按专注版本提交番茄计时。活动会话保留。计划不产生专注历史，日历投影不读取或结算专注 |

两端的执行区间通过同一命令与同一时区表单写入。全局用日历显示区切段，待办日历用任务个人时区切段。相同瞬间可能分到不同自然日。回拨时可选偏移，时钟缺口拒绝保存。接口示例见 [05](05-api-design.md)，历史基线见 [01](01-current-state.md)。

## P5 · 计划、实际与健康

**习惯**　`backend/internal/tasks/habit.go:223–233,390–426` 的 readHabitData 支持按区间读。使用 habit_meta、habit_goals、habit_pauses、habit_entries、habit_events，按个人时区将读取扩至完整目标周期后裁剪。`habit_stats.go:43–144` 的 goalAt、planned、day 处理历史目标、暂停、跳过和达标。未来日 day 提前返回 future，需单独判定计划。区分日贡献 Amount/Completion 与周 Progress/PeriodDone，禁止用 checks 估算新完成率。`habit_home.go:120` 有长跨度热图，不能为每一天调用。

明细使用 `GET /api/tasks/habits?view=day&id=…&date=…` 和 `#habit/{id}/{date}`。将 `frontend/pages/tasks/habits.js:28–37,552–559` 的 quickCheck 抽成域内共享动作。通过 `frontend/shared/habit-data.js:12–14,139` 的 writeRecord 按允许动作提交 tasks/habits 或 health，携目标日、实例、请求号和相应版本。显示离线待同步/失败，按 instance 合并待处理和服务端结果。需测量、特殊日、补记或不满足快捷条件时走详情。健康关联由 `backend/internal/tasks/habit_health.go:246,272` 的 ValidateHealthHabit、RefreshHealthHabits 处理，严禁双写。原生日程不走 `frontend/shared/habit-offline.js`。

**健康**　`backend/internal/records/health_http.go:83–216` 的 GET /api/health 有 id、metric、from/to、summary、trends 等，包含分页或历史边界。`health.go:110–156` 允许旧记录缺精确时刻，end_at 当前有睡眠语义。新增域内批读 records、health_details、health_metrics，忽略软删，饮水按日总量，用药显示待服/已服，运动汇总分钟，体重按 `storage/sqlite.go:16–23` 的 HealthOrderTimeSQL 取最后测量，区分无数据与零。运动测量点不能推定为开始，只有能证明起点和时长才画块。默认关闭，不读取健康正文。`frontend/pages/health/page.js:21,99` 与 `#health/{metric}` 可复用，日期/记录定位需扩展。改目标等本机限制照旧。

**专注**　`backend/internal/storage/migrations/008_record_focus.sql:14–48` 保留单一活动会话和 task_id。范围读复用 `backend/internal/tasks/insight_focus.go:11–23,137` 的 insightFocusSpans、addSpan。取未删除 pomodoro/countup 的封口片段和运行尾段，截止 now/target，排除暂停间隙、休息和丢弃，按实际时刻跨日拆分。`focus_http.go` 的 GET /api/tasks/focus 可能触发 DispatchFocus，不当作纯读。开始时复用现有 focus 命令与版本/请求号，在同一事务关联真实会话和日程原实例。重放不能把后来的活动会话错绑给原日程。历史只读，能查看任务并进入 `#insights`。

**倒数日**　`backend/internal/records/countdown.go:63–105` 的全量事件含正文、工作日偏好和里程碑开关。新增精简范围读，只取可见锚点和规则，使用 `backend/internal/countdate/due.go:8–39` 的 `Due(anchor, day, repeat, interval, 0)` 按发生日匹配，提前提醒日不计入日历。原 `milestone.go` 和 `frontend/pages/countdown/dates.js:66–110,185` 保留正计时、纪念日、公农历、工作日与详情计算。按 `count:{id}:{occurrenceDate}` 合并，切到范围投影后停止该窗口的旧 calendarCounts 二次合并。保留 editCount、分类、封面、归档和提醒。若 Go 与 JS 对照不一致，先查规则和边界，不另写农历。

## P6 · 财务与内容

**财务**　`backend/internal/finance/http.go:72–83,224–287` 和 `migration.go:61–84` 的 Ready、原域操作权限为准。未就绪显示需电脑端处理，不自动迁移或混算旧流水。`compat.go:9–18` 的 DisplaySettings 和偏移编号仅供兼容，跳转用真实交易 ID。按账本 location 与 day 查询，计划和交易分层，隐藏金额时服务端去掉金额及可能泄露数字的备注、标题。默认两层都关。

- `finance/query.go:71–110,328–372` 提供 loans、totals、StateAt。按 finance_transactions 的 book、deleted、stats 和业务日以分聚合。退款抵扣、转账手续费、偿还/收回利息沿用原口径。交易摘要进入当日明细，再用 `frontend/pages/ledger/ledger.js:59,150` 的 setLedgerPage、openMoney。只按需加载单笔。
- `finance/planning.go:190–213,248–335` 对 finance_schedules.info 的普通周期和订阅按 Next、Paused、End、续费状态在副本上推进，结合 finance_schedule_runs 区分已过账与计划。借贷只取有余额且有 dueDate 的 borrow/lend，储蓄只取 finance_goals 有明确到期的有效节点。补原页面按 ID 定位。禁止调用 tick、RunDue 或 postOccurrence。用冻结调度的隔离库比对连续读取前后的交易、分录和运行记录。

**备忘录**　保留 `records.kind='note'`、note_meta、note_folders 和 #note，按记录日期取标题和版本。`backend/internal/records/http.go:32–49` 没有按 id 的笔记 GET，需补单条受控读取，避免从截断摘要构造保存体。复用 `frontend/app/main.js:127–145` 和 `frontend/pages/notebook/writer.js:71–207` 的 writer、writingSession、草稿、输入法、flush、离开保护。`records/notes.go:66–125` 的 saveNote 和 deleteNote 沿用 /api/save、/api/delete、版本和相同快照重放。快速新建显式带选中日，创建成功拿到 ID 后才关联。冲突保留草稿，不以缺省版本覆盖。

**知识库**　`backend/internal/knowledge/daily.go:53–83,144–191` 的 GET /api/knowledge/daily/month 只返回 date/title，POST daily/open 可创建目录和文档。按月标记可复用前者，独立范围接口复用 kb_daily_notes JOIN kb_visible_edits，补可见 bookId、nodeId，不扫描更新时间。点击现有记录用 `frontend/pages/knowledge/knowledge.js:26` 的 `#knowledge/{bookId}/{docId}`。新建会议记录由用户选备忘录或知识库，后者显式走 documents/create 和 documents/save。每日记录显式创建才用 daily/open。

`frontend/shared/api.js:21–64` 只在 knowledge/ 路径维护 X-KB-Instance。`backend/internal/knowledge/http.go:76–108`、`backup_http.go:54–63` 负责 scope 和实例。关联选择先验 scope，沿用 revision、可见性和离开保护。失效、回收站或换库只显示“关联不可用”和解除操作，不泄露旧标题。由内容创建任务仅预填用户选择的标题/片段，调用任务服务，成功后按回执绑定。

## P7 · 提醒、订阅与复盘

**提醒**　`backend/internal/reminders/scheduler.go:99–178,202–245` 在渠道空返回之前增加日程适配，独立失败不阻断原任务。复用 `channels.go:36` 的 channelConfig、`backend/internal/notify/notify.go:36,96` 和 `assistant/wechat.go:272` 的授权发送路径。无、准时、提前分钟/小时/天、多条、全天当地钟点均可选。配对端不得新建或重定向外发规则，修改已有外发的事件时必须展示影响并执行本机管理策略。自然日提前在原时区先减日期，分钟和小时按精确时长，不混淆 DST。按规则倒推有限发生窗口，按[投递唯一键](04-data-model.md)入队。修改、取消、归档同事务作废旧待发，已发历史保留，改标题不重发，改期形成新未来触发点须明示。

沿用原外发补查 10 分钟、超 30 分钟过期、60/120 秒退避、最多三次的策略作为建议。新队列限批并公平分配，不挤占旧投递。领取用短事务和租约，发送前再查渠道、版本、例外和有效时间，网络在事务外，回写须验证领取身份。后端停机期间无投递。外部已收到而本地回执丢失时无法保证绝对仅一次，显示不确定状态并按渠道能力处理。

**ICS**　旧 feed 保持不变。新订阅明确选择活动日历，默认只含原生标题、忙闲与起止，排除描述、地点、关系、提醒、备忘录和其他投影。导出允许显式增加原生字段。参照 [RFC 5545](https://www.rfc-editor.org/rfc/rfc5545.html) 的 VEVENT、DATE、DATE-TIME 和重复属性。设计支持范围如下，均待互操作测试。

| 场景 | 目标处理 |
|---|---|
| UID、DTSTART、DTEND | 稳定 UID，全天 VALUE=DATE 末日排他，定时 UTC 或可解析 IANA TZID。全天无结束按单日。定时缺结束、浮动时间无时区选择、未知 TZID 或自定义时区不擅自推断。导出 TZID 时配套可验证的 VTIMEZONE，能力不足明确阻止对应导出 |
| RRULE | 白名单 DAILY/WEEKLY/MONTHLY/YEARLY、INTERVAL、周 BYDAY、COUNT 或 UNTIL。拒绝多规则、无法映射的 BYSETPOS、RDATE 等。不可静默摊平无限系列 |
| EXDATE、RECURRENCE-ID | 取消用原日期排除，改期用相同 UID 和原 DTSTART 类型的 RECURRENCE-ID。按原实例去重，缺母项、孤立例外、无法映射的 RANGE 逐项说明并阻止该组导入 |
| 文件和确认 | 限文件、行长、组数和展开预算。处理 UTF-8、折行、转义、CRLF。拒绝不支持的组件、外部附件与未经授权的闹钟。预览按 UID+原键区分新增、重复、冲突和不支持。确认校验摘要、目标版本和 requestId，按所选完整系列事务写入，失败不留半组。禁止自动覆盖 |

**统计**　日/周按显示时区裁剪。计划总长为有明确起止的日程与执行块时长之和，分类按日历或执行块互斥归类。占用取忙碌区间并集，全天忙碌按工作窗口相交，空闲为工作窗口减并集。展示冲突用真实重叠而非最小像素高度。截止点、任务估时、虚拟预览和普通日期标记不占时。任务按真实 ID 去重，分别统计窗口内相关任务的当前完成/未完成状态，不冒充实际完成日期。习惯按目标日及原域周期达标，周目标不每天重复记完成。实际专注单列按有效段，不再叠入计划。例 09–10 和 09:30–10:30 均忙，计划 120 分钟、占用 90、冲突 30；若工作窗口 09–12，余 90 分钟。关联任务另有 25 分钟专注，实际列 25，计划仍为 120。

## P9 · AI 草稿

日历沿用自然语言记账的解析和确认分离流程，模型配置通过 `assistant.readModels` 读取。`backend/internal/assistant/calendar_ai*.go` 仅生成受限意图。`backend/calendar_ai*.go` 按同一事务的日历、任务、习惯和专注投影在本机计算日期、空档、冲突与复盘。模型不接收业务投影、聊天历史或关系正文。原本机限制和无模型手动入口保留。

确认只接受当前预览的行号。日程走 `calendar.WriteTx`，任务走 `tasks.CreateCalendarTask` 或 `tasks.ScheduleCalendarTask`，都保留实例、requestId、业务校验和回执。任务推荐不调用会改起止日期的旧 AI plan 写入，既有执行块和截止字段保持独立。所有选中行在一个事务中完成，任一冲突整批失败。详见[智能日历验收](12-ai-calendar.md)。

## P5、P6 联动实录

日历沿用本机与已配对设备的访问控制，未配对共享请求受原鉴权限制。业务数据保持在原领域，范围与年密度按已选图层读取。切换日期、图层、返回工作区及原应用刷新均重新查询。弹窗、写入或未决编辑期间延迟刷新，旧请求随切换取消。以下以实际落地为准。

### P5.1 习惯

`sources=habit` 从任务域按窗口补齐完整周，读取习惯配置、历史目标、暂停、条目与当日健康关联。`habit:id:日期` 按习惯个人时区保留业务日，`habit.day.daily` 为日贡献，`progress/periodDone` 沿用周期口径，未来日只展示计划。年视图沿用排期聚合。归档、删除、跳过或暂停后不再投影。

点击按需读 `tasks/habits?view=day`，展示当天事件，`#habit/id/date` 进入原详情。仅允许当天快捷动作，测量等进原页。沿用 `quickCheck/quickBody/writeRecord`、业务实例、版本、原请求号和本机待同步队列。关联健康只提交健康命令。写后刷新，待同步及冲突不提前计入完成。

### P5.2 番茄专注

`sources=focus` 复用 `insightFocusSpans`，读 focus_sessions、focus_segments、可见任务与日程关联。按显示时区拆分真实秒区间，键 `focus:会话ID:片段开始Unix秒`。运行尾段截止现在或目标时刻，排除休息、暂停间隙、丢弃和已删除记录。年密度按有效段计。与计划执行块分层，默认需勾选实际专注，历史只读，点击可看时长、关联任务，进入 `#focus`、`#insights`。

当日面板、任务、原生日程均可启动。点击才经 `tasks/focus` 取版本和提交，事件参数 `event={id,occurrenceId,version}` 与 taskId 互斥。启动和 v3 `focus_event_links` 同事务，业务回执防重，返回时重读。删除日程不抹历史，会话保留原始实例身份，系列拆分不自动迁移历史绑定。

### P5.3 健康管理

默认关闭。`sources=health` 查询 records、health_details、health_metrics，仅可见且未删除的原记录。按业务日期（睡眠按醒来日）聚合，`health:指标:日期` 返回笔数、单位、合计或最后测量。体重沿用 HealthOrderTimeSQL，运动分钟不推定起止。`health:记录ID:business` 是用药单条与状态，缺时分留空，药名及正文不进范围。右栏健康摘要不再加习惯进度，开关习惯无影响。点击 `#health/指标/日期` 进入健康服务同日明细，续用原编辑器、目标本机限制和版本规则，返回刷新。删除后按剩余记录重算，无记录不显示。

### P5.4 倒数日

`sources=count` 读 records、countdown_meta 和 prefs 里程碑设置。`count:原件ID:发生日` 按 countdate.Due 的纯日期、零提前量展开公历与农历，月历和全天区使用同一条目。`countdown.repeatType` 标识规则，`milestone` 仅合并同日天数和周年，尊重总开关。提前提醒和其他里程碑不会额外占位，完整规则仍在原业务。点击通过 editCount 打开原详情与编辑器，沿用原权限和保存接口，保存刷新范围。归档或删除后不再投影。

### P6.1 个人记账

`sources=financeSummary` 默认关闭，在账本域同一读事务按业务日读取 finance_transactions、finance_schedules、finance_schedule_runs、finance_goals 与 finance_savings。`financeSummary:kind:ID:日期` 中 daily 的 ID 取日期，实际收支按日汇总一条，退款抵扣支出、手续费和利息按原统计。schedule、subscription、repay、collect、goal 标为计划，按 Next 副本推进，未确认订阅取原快照，未偿本金与目标缺口按账本时区今日余额计算。历史已过账不反推计划，关闭续订不投影新续费。删除、结清、计划失效后重读重算。旧 `sources=finance` 仍可单用，两种投影互斥。未迁移账本只标不可用。

只读，点击可转 `#ledger/transactions/日期` 当日账单或计划对应的原账本分页，由原服务编辑，返回刷新。不调用调度、迁移或过账。范围仅在本机、`showAmounts=1` 且账本隐私关闭时返回金额字符串，关闭层和离开工作区后重置。配对端与年密度无金额，所有响应省略交易和计划名称、备注、对方。

### P6.2 备忘录

按 records.date 业务日读取 records.kind='note' 与 note_meta，键 `note:id:business`，范围仅含标识、日期、标题和版本等元数据，年视图仅计数。配对与本机可用。点击 `GET notes/detail?id=…&instance=…` 单独读取完整原件。写备忘录和日程关联内容共用原 writer、writingSession、/api/save 和 /api/delete，保留输入法、自动保存、新建请求号、快照重放和版本冲突处理。原 #note 与文件夹维持不变。

日历 v4 的 calendar_event_relations 仅存 event_id、original_key、target_kind、target_instance、target_id，五列联合主键。GET calendar/relations 按 instance、id、occurrenceId 返回当前目标标题及版本。POST calendar/relations/link 或 unlink 带日程版本、原实例键、目标实例、编号、版本和 requestId，关联及日程版本与回执同事务。单次用 single，重复用原日期，改系列与拆分按序号重映射。先保存并退出写作器再关联，可另选当天已有原件。两个事务独立，关联失败或直接关标签时已保存原件保留，可重选。解除不删原文，删除后过滤，返回时刷新。

### P6.3 知识库

知识库每日记录默认关闭。先读 knowledge/scope，显式持有 X-KB-Instance，再请求 range 或 density 的 sources=knowledge。统一鉴权覆盖本机、已配对入口，知识库读锁与 checkInstance 覆盖整个查询或关联写入，恢复独占时 503、实例冲突 409。按 kb_daily_notes.day 与 kb_visible_edits 过滤，键 `knowledge:节点ID:业务日`，只投影标题、节点与书的标识、实例和 revision，年只计数。查看日历不调用 daily/open，点击进入 `#knowledge/书ID/节点ID` 才打开原文。返回时重读。回收后不显示每日条目。

日程详情的 GET calendar/relations 加 knowledge=1，只列知识库目标。按 books、tree 逐层选文档，关联命令带 kind=knowledge、targetInstance、targetId、targetVersion=revision。回收、换库后仅显示关联不可用，解除时带当前实例及 relationRef，不返回旧标题或原文档编号。恢复可见、日程版本变化或进程重启后需重读引用。仅解除关系不删文档。新建会议记录显式选择书，调用 knowledge/documents/create，携 instanceId、userId 和请求号，创建后关联本次日程，进入原编辑器维护正文。关联失败时原文保留，可重新选择。

## P7 实录

- 原后台服务的 Run 并行轮询旧记录与日程，两者启动即检查，之后每 20 秒。日程每批最多 16，补查 10 分钟、超过 30 分钟过期。分钟和小时是精确时长，自然日回退原时区日期，全天使用显示区当地钟点。系列共享规则，单次按实际例外，后续拆分继承，取消和归档清理失效待发。投递按原键与实际触发时刻去重，领取时重新读取日程、渠道及时间，只发送标题和开始时间。
- 网络调用在事务外。普通失败按 60、120 秒退避，共至多三次。超时、取消或 60 秒租约过期按 unknown 处理，不盲目重发。已发历史保留。在途发送无法撤回。停机没有后台投递。
- 搜索与分析共享日历范围投影。分析按显示区民用日裁剪，工作窗跳时取下一有效时刻，回拨取第一次。端点合并扫描，占用与冲突按重叠层数 ≥1 和 ≥2 的实际秒数取并集。全天忙碌只占工作窗，定时空闲日程计计划但不阻塞，只有任务执行块计入时间。分类为所属日历和任务块。当前任务按 ID、习惯周目标按触及的习惯和周一去重，跳过未来习惯。专注来自有效片段。原生日程保存预览依旧专查日程冲突并遮蔽隐藏标题，日程与任务合并冲突在时间分析查看。
- 文件交换只走本机原生日程领域，旧订阅不扩容，无新公开 URL。导入不注册外发渠道，不生成业务投影副本。操作示例见 [05](05-api-design.md)。
