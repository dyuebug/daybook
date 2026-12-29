# 07 · 业务联动与统计口径

**左列或“现状”为现有代码，设计动作待实施。** 所有模块沿用各自的写入权限和数据版本。时间层只提供可见摘要和操作入口。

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

未接入任务执行块、专注实绩、知识库、关联与账本计划。以下为后续扩展设计。

## P4 · 任务与待安排

| 现有契约 | 拟议接入 |
|---|---|
| `backend/internal/tasks/calendar.go:35–132` 的单事务真项与预览 | 在 tasks 包内抽出共用 tx 函数。截止、起始提示、虚拟预览和独立执行块分角色查询。不能只在截止窗口内 JOIN 执行块。先按任务时区取候选，精确时刻再按显示窗口裁剪。 |
| `backend/internal/tasks/http.go:106–119,178–235` 的 GET/POST /api/tasks/{id}、repeat、batch、links | GET 单项取详情。`/api/tasks/links` 仅为精简候选，不能充当执行安排。编辑与完成/恢复调用原 mutation，带 version、instance、requestId。复杂重复和子任务转原工作区。 |
| `frontend/pages/tasks/notices.js:23` 的 openLinkedTask、`page.js:113,200`、`children.js` | 复用同实例定位、子任务和 `#focus/{taskId}`。重复预览只读，跳到真实头项。待安排分页查询未完成、可见、无执行块的任务，有截止时刻仍入选。 |
| `frontend/pages/tasks/calendar-plan.js:160–237`、`backend/internal/tasks/undo.go:9–69` | 保留旧“调整开始/截止”编辑。两处“安排执行”拖放和表单共用 set/clear。事务校验任务版本、写块、递增父版本、记原请求和回执。原 task_requests 重放规则不变，若回执不足以标识执行块则增加专用结果信息。只对已有 undo 支持的字段显示撤销，排程撤销需独立快照与后置版本检查。 |

执行块使用精确起止和创建时区。软删/归档时随任务不可见，恢复后可找回。完成后保留历史计划，未完成筛选隐藏完成项。重复后继或复制不自动继承。禁止修改原记录 date/time、due、done、提醒、重复模板或借批处理改截止。批量未实现前不提供批排按钮。任务实现细节参见[现状](01-current-state.md)。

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

参考 `backend/internal/assistant/draft_http.go:16–74` 的财务 parse/confirm 及 `task_ai.go:14–66` 的模型配置核对。日历 AI 建议严格限本机。服务端提供当前日期、周起点和时区，只向模型发送必要输入，默认不附行程正文、财务、健康、笔记、知识库或关系。模型只产出受限意图，服务端重算日期、规则、任务候选及冲突。找空档与上周总结优先本地统计。解析“明天下午两点开会一小时”“每周一九点例会”“下周三学习两小时”时展示绝对日期、歧义与冲突。

拟排未安排任务时先由本地求空档，展示逐项预览，不移动已有安排。用户明确确认后复核会话、实例、版本、草稿有效期、范围和冲突，通过正式服务写入并逐项显示回执。配置变化、超时、取消或模型输出越权时不写，批量部分成功只对未完成项按原号核对。禁用模型时手动流程完整可用。
