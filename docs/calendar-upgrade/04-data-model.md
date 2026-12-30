# 04 · 数据模型与迁移设计

**Daybook 3.0 Phase 10 当前为日历 v5、任务 v11。** 新库按 [v1](../../backend/internal/storage/migrations/001_calendar.sql)、[v2](../../backend/internal/storage/migrations/002_calendar_recurrence.sql)、[v3](../../backend/internal/storage/migrations/003_calendar_focus.sql)、[v4](../../backend/internal/storage/migrations/004_calendar_relations.sql)、[v5](../../backend/internal/storage/migrations/005_calendar_reminders.sql) 顺序执行，已有库仅补缺的后续迁移。任务、账本和知识库版本链独立。未增加新发布凭据。验证只使用隔离临时库。

## 1. 当前真实装配顺序

`backend/internal/storage/sqlite.go:25–50,208–258` 的 `Open` 设置每连接 busy_timeout、foreign_keys 和缓存，限制一个连接。按以下显式调用启动。

1. 内联 schema 打开 WAL，建立 records、checks、prefs、channels、deliveries 和索引。插入缺失的 feed、pair、goal。
2. `initRecordMetadata` 在一个事务中执行 `001_record_notes.sql`、`002_record_countdowns.sql`、`migrateTasks`、`initMoodMetric` 后提交。前两份可重复执行。`sqlite.go:52–110` 列出的 003_record_tasks 至 012_record_task_blocks 依次对应任务版本 **1–10**。检查 task_migrations 连续性、v8 首次回填及结构完整性。不能扫描文件名自动排序。
3. `backend/internal/finance/migration.go:61–84` 的 finance.Init 独立检查 finance_migrations，已有版本 1/2 和遗留收支待迁移状态要分别处理。随后 `backend/internal/storage/knowledge.go:53–105` 的 initKnowledge 依照独立内嵌列表及 kb_migrations 升级到 v13。知识库恢复暂存库有单独入口，不应在那里初始化全局日历。
4. `cmd/daybook-backup/inspect.go:21–53,85–103` 检查任务版本 **7–11**、实例等并生成业务摘要。`backend/internal/storage/backup_cli_test.go:108–112,150–180` 和 `tasks_test.go:99,145–149` 有当前版本和未来版本假设。仅添加任务迁移会令旧备份工具拒绝新库。

## 2. 新表与所有权

在完整库 initKnowledge 成功后执行 [initCalendar](../../backend/internal/storage/calendar.go) 独立事务。以显式 embed 列表管理 calendar_migrations，缺表且无日历结构时初始化，存在半套表、版本缺口或未知未来版本则报错并停止，避免用 IF NOT EXISTS 掩盖损坏。只回滚本次日历事务，不声称先前已提交的模块会一起回滚。默认日历与偏好在一次事务中种入，重复启动不重置用户设置。

| 阶段和所有者 | 表与字段 | 约束、索引与理由 |
|---|---|---|
| P1 calendar | `calendar_migrations(version,applied_at)`、`calendars(id,name,color,description,sort_order,archived_at,version,created_at,updated_at)` | 主键不复用，索引 (archived_at,sort_order,id)。归档前统计影响，不物理删除容器 |
| P1 calendar | `calendar_preferences(id=1,default_calendar_id,timezone,work_week,work_start,work_end,default_minutes,version)` | 单行非空外键指向活动日历，事务内换默认，禁止归档默认。与设备偏好分离 |
| P1 calendar | `calendar_events(id,uid,calendar_id,title,description,location,color,busy,all_day,start_date,end_date,start_time,end_time,tzid,start_offset,end_offset,start_at,end_at,rule,version,created_at,updated_at,deleted_at)` | calendar_id 外键限制删除。稳定 uid 唯一。活动精确项按 (calendar_id,start_at) 与 end_at，全天项按 (calendar_id,start_date,end_date) 建索引，限制正区间。软删不再进入范围或订阅 |
| P1 calendar | `calendar_requests(instance,request_id,operation,fingerprint,result_id,result_version,receipt,created_at)` | 主键 (instance,request_id)，同事务存规范化请求指纹与最小回执，避免丢响应重复创建。回执不保存正文、密钥。未规定安全重放期限前不自动淘汰创建去重键 |
| P3 calendar | `calendar_event_exceptions(event_id,original_key,action,override_fields,actual_start_at,actual_end_at,actual_start_date,actual_end_date,version)` | 主键 (event_id,original_key)，外键指向母项。原日期索引及按定时和全天分别建立的实际区间部分索引。override 存完整的单次可写字段 JSON 和已校验的实际时间，cancel 存 `{}`、空日期及 NULL 时间 |
| P3 calendar | `calendar_occurrence_map(old_event_id,old_key,new_event_id,new_key)` | 前两列为主键，后两列组合唯一，两个 ID 均引用日程。仅为拆分迁移的既有例外建立对应关系 |
| P4 tasks | `task_time_blocks(record_id,start_at,end_at,tzid,updated_at)` | record_id 主键外键指向 task_meta(record_id)，每个真实任务 0 或 1 条首段兼容投影。索引 `task_blocks_time(start_at,end_at)`，按精确区间独立查询。版本使用父任务 version，取消后仍防止旧请求复活。仅实体清除时随父清理 |
| Daybook 3.0 Phase 10 | `task_segments(block_id,record_id,start_at,end_at,tzid,updated_at)` | 一个任务可有多段，最小存续 ID 镜像到原表。另有任务动态、文档引用、依赖和模板，见[完整设计](../daybook-3-upgrade/17-待办日历与专注.md) |
| P5 专注 | `focus_event_links(session_id,event_id,original_key)` | session_id 主键关联 focus_sessions，按事件和实例反查。会话删除只删关系，日程软删不抹专注。专注命令持有写权，关系表随 calendar 迁移装配 |
| P6 calendar | `calendar_event_relations(event_id,original_key,target_kind,target_instance,target_id)` | 五列联合主键，original_key 必填 single 或重复原日期。按 (target_kind,target_instance,target_id) 反查。kind 仅 note、knowledge。目标 ID 用文本，保留知识库字符串 ID。跨域软引用，按可见性解析，禁止级联删除源对象 |
| P7 calendar | `calendar_event_reminders(id,event_id,offset_value,offset_unit,local_clock,channel,enabled,active_from)`、`calendar_deliveries(event_id,original_key,rule_id,channel,fire_at,event_version,state,attempts,next_at,lease_id,lease_until)` | 偏移量非负，单位区分分钟、小时与自然日，全天配当地钟点。定义与投递历史分离，规则 ID 稳定。唯一 (event_id,original_key,rule_id,channel,fire_at)，按 (state,next_at) 和事件查找。待发失效不清已发历史 |
| 未实施的独立发布建议 | `calendar_feeds(id,token_digest,scope,version,revoked_at)`、`calendar_feed_members(feed_id,calendar_id)` | 独立可撤销凭据和非空白名单。只存校验摘要，原值创建时显示一次。导入采用稳定 UID 与 original_key 对照，重复 UID 不自动覆盖。无需复制整份 ICS |

### v1 的存储约束

日历与日程的 id 为 INTEGER PRIMARY KEY AUTOINCREMENT，版本从 1 递增。迁移版本为整数主键，applied_at 记录执行时间。偏好 id 固定为 1。首次生成“个人”日历 `#236aa8`，初始显示时区取 `prefs.tasks.timezone`（即 prefs 的 tasks.timezone 键，缺行按 Local）。此后偏好独立。工作日掩码 31 代表周一至周五，时段 09:00–18:00，默认 60 分钟。没有把 records 转成新日程。

- `calendar_order` 排序，`calendar_events_calendar` 统计活动母项。`calendar_events_start/end` 分别按 calendar_id 加 start_at 或 end_at，`calendar_events_dates` 按 calendar_id、start_date、end_date，`calendar_events_series` 按 calendar_id、start_date 仅收重复母项。事件索引均排除软删行。`calendar_keep_default` 与 `calendar_default_active` 保护默认项。
- 日期、钟面、tzid、uid、rule、正文均为 TEXT。布尔值用 INTEGER 0/1。全天钟面与 tzid 为空串，偏移与派生秒均为 NULL。定时保存两端的 UTC 偏移秒和 Unix 秒，结束严格晚于开始。archived_at、deleted_at 为可空秒值。日历归档不改日程行。
- rule 是校验后的 JSON 文本。v1 只存母项，按查询窗口生成实例。calendar_requests 保存动作、类型化请求连同动作的 SHA-256 十六进制指纹、结果 ID、版本、最小 JSON 回执和时间。业务写入与回执共同提交。无自动清理策略，后续须评估保留成本。
- [只读检查](../../internal/calendarschema/check.go) 按版本核对 v1 至 v5 的五、七、八、九、十一张表、关键列、索引与触发器存在性及活动默认引用。备份工具保留未启用日历和 v1 的摘要顺序，v2 追加例外与映射表，v3 追加专注绑定，v4 追加内容关联，v5 追加提醒规则与投递记录，任务 v7–v9 沿用旧摘要，v10 追加按 record_id 排序的执行块摘要，v11 再按稳定主键追加五张扩展表。恢复本身不升级，第一次运行新程序才迁移。结构检查不替代外键检查或逐行内容校验。

统一约定日期为合法 YYYY-MM-DD，钟面为 HH:mm，精确时刻和新增审计时间为 Unix 秒。知识库既有毫秒字段不混用。事件唯一事实为全天日期或带 TZID 的本地起止，精确秒由服务端统一解析并校验同步，不能让客户端分别写两套值。时区规则库变更后的派生值重算与待发送项调整留待后续处理。颜色只允许受限色值，文本验证长度和 UTF-8。默认日历、专注绑定与内容关联已测，提醒约束留待后续。

## 3. 时间、系列与查询

### P1 已实现

- 日程起始范围 1900-01-01 至 9998-12-31。9999-01-01 仅允许作排他上界，定时限定 00:00。全天以自然日相交，定时由事件明确时区解释，在显示区的当地午夜之间按秒相交。`Local` 仅用于显示区。服务端拒绝 DST 缺口，回拨可指定真实偏移。
- `rule.frequency` 可取 none、daily、weekly、monthly、yearly。间隔 1–999，默认 1。count 1–1000 和含末日的 until 互斥，都省略则持续重复。周一为 1，周日为 7，weekdays 必须包含起始星期，缺省使用起始星期。月末无效日、非闰年的闰日及后续 DST 缺口跳过且不消耗次数。跨日按本地跨日数和结束钟面恢复。
- 展开从窗口回溯跨度，非计次规则按周期跳转，计次规则从锚点统计有效实例。单系列最多检查 8192 个候选，SQL 合计最多取 10000 个母项，响应最多 10000 项，超限报错。已结束的历史系列也可能占候选预算，尚无历史系列结束索引。
- 单次用 single。当前规则每天最多一次，重复 `occurrenceId` 直接用事件原时区的起始日期，全天用原日期，结合母项 ID 定位。v1 先提供整组写入，v2 扩展作用范围。

### P3 例外、拆分与查询

- 日期窗口采用 `[from,until)`。全天编辑器含末日，提交加一日。定时相交按实际秒，使用显示区两个自然日午夜。系列按事件原区钟面展开。界面区分回拨偏移，时间缺口不能作为新起点。重复展开仍沿用上面的跳过规则。
- 改期后沿用原键。7 月 15 日移到 20 日，15 日不留原项，20 日仍以 15 日为键。批查窗口内的原键与实际区间移入项，先压制原项，再按实际区间和所属日历过滤。母日历或例外目标归档后隐藏相应内容。年密度复用区间与例外语义，不传标题和正文。
- `one` 仅覆盖或取消指定原键，递增母项版本。`series` 完整替换母项，保留按有效序号可映射的改期与取消。`following` 以所选原序号分界，替换起点例外，映射其后例外。第一项不另建母项。其余拆分截断前段 COUNT 或 UNTIL，前段版本递增，后段新 ID、UID、版本 1。计次后段不能扩大剩余次数。不能一一映射则拒绝，版本、例外、映射和回执同事务提交。
- 删除本次写取消，删除后续截断并清理后段例外，从第一项删除后续或删除整组执行软删。P6 内容关联按出现序号随改期和后段拆分迁移，缩短系列会丢失受保护关联时拒绝。P5 专注保留原关联，不随计划重排。尚未接入投递。固定区或全天的每日、单星期规则可直接定位，其他规则实例定位与重映射使用 65536 候选预算，窗口展开仍限 8192。超限返回错误，不能把未完成的检查当作无冲突。

## 4. 兼容、恢复和回退

P4 在 `migrateTasks` 显式追加 [012_record_task_blocks.sql](../../backend/internal/storage/migrations/012_record_task_blocks.sql)，对应 `task_migrations` v10。新库及 v9 升级库初始均无执行块。启动检查主键、字段、级联外键和索引，Phase 10 在 v10 后追加 [分段及动态](../../backend/internal/storage/migrations/013_record_segments.sql)和[依赖及模板](../../backend/internal/storage/migrations/013_record_task_relations.sql)，两份 SQL 在同一迁移事务登记一次 v11。停服备份工具支持 v7 至 v11，拒绝更新的未知版本。旧程序可能拒绝 v11，先停服备份整个数据目录，再同步更新程序、前端与备份工具。

`start_at`、`end_at` 为整分钟的 Unix 秒，`updated_at` 为写入时的 Unix 秒。显式 `tzid` 保存计划时区，区间为正，包含开始、不含结束。查询条件为 `start_at < 窗口结束 AND end_at > 窗口开始`。启动和读取均不从任务开始或截止推断计划。执行安排随父任务的归档、软删除隐藏，恢复后重新可见，真正清除时级联删除。完成后保留计划只读。复制、重复模板和后继不继承，原任务截止、提醒和重复语义见[任务联动](07-module-integration.md)。

全库停服备份工具按有无 calendar_migrations 兼容旧库，新增摘要随每批迁移覆盖日历业务和关联，验证重复启动、损坏库拒绝、恢复至新目录、外键检查及跨域失效引用。知识库/账本单域备份保持各自范围。还原知识库后旧 instance 引用显示失效，不能按同名或同号重绑。整库恢复可能连同 tasks.instance 一并回退，须关闭旧页面、清理或隔离未决写入，不能只凭 instance 保证恢复隔离。旧版程序可能忽略新表或拒绝 v11。回退先停服并保全当前库，再用升级前完整目录和对应程序恢复，另行核对升级后新增数据，禁止直接降版本号或删表。

## v5 实际升级与撤回边界

[迁移](../../backend/internal/storage/migrations/005_calendar_reminders.sql) 进入原 calendar_migrations 事务。规则唯一索引 `calendar_reminders_event` 约束日程、提前量、单位、当地钟点与渠道，规则沿用父日程版本。投递主键包括原实例键，`calendar_delivery_queue` 按状态与下次执行时间检索。active_from、fire_at、next_at、lease_until 使用 Unix 秒。规则停用保留身份，旧日程不自动绑定任何渠道。

`calendar_channel_delete` 与 `calendar_channel_replace` 在渠道移除及已存在渠道重新插入时停用对应规则、取消排队项并提升受影响的日程版本。使用同一渠道重新连接也须重新确认。只记录触发与投递状态，队列不复制日程描述或收件配置。

升级前应停写并用匹配版本 CLI 备份、校验。只在首次新版启动时按需迁移。升级失败保留原库，核对完整性及迁移日志。回退应停止新版、另存当前目录、用原版和升级前已校验的完整快照恢复，禁止降低版本标记或让旧程序写入 v5。原快照不含升级后新增内容。备份 CLI 恢复和日历增量迁移是两个独立步骤。
