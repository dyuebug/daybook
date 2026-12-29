# 04 · 数据模型与迁移设计

**Phase 1 已实现日历 v1。** 表结构以 [001_calendar.sql](../../backend/internal/storage/migrations/001_calendar.sql) 为准。仅在临时隔离目录执行了初始化、升级和恢复。表中 P3 及以后为规划。

## 1. 当前真实装配顺序

`backend/internal/storage/sqlite.go:25–50,208–258` 的 `Open` 设置每连接 busy_timeout、foreign_keys 和缓存，限制一个连接。按以下显式调用启动。

1. 内联 schema 打开 WAL，建立 records、checks、prefs、channels、deliveries 和索引。插入缺失的 feed、pair、goal。
2. `initRecordMetadata` 在一个事务中执行 `001_record_notes.sql`、`002_record_countdowns.sql`、`migrateTasks`、`initMoodMetric` 后提交。前两份可重复执行。`sqlite.go:52–110` 列出的 003_record_tasks 至 011_record_habit_achievements 依次对应任务版本 **1–9**，并非版本 3–11。检查 task_migrations 连续性、v8 首次回填及结构完整性。不能扫描文件名自动排序。
3. `backend/internal/finance/migration.go:61–84` 的 finance.Init 独立检查 finance_migrations，已有版本 1/2 和遗留收支待迁移状态要分别处理。随后 `backend/internal/storage/knowledge.go:53–105` 的 initKnowledge 依照独立内嵌列表及 kb_migrations 升级到 v13。知识库恢复暂存库有单独入口，不应在那里初始化全局日历。
4. `cmd/daybook-backup/inspect.go:21–53,85–103` 检查任务版本 **7–9**、实例等并生成业务摘要。`backend/internal/storage/backup_cli_test.go:108–112,150–180` 和 `tasks_test.go:99,145–149` 有当前版本和未来版本假设。仅添加任务迁移会令旧备份工具拒绝新库。

## 2. 新表与所有权

在完整库 initKnowledge 成功后执行 [initCalendar](../../backend/internal/storage/calendar.go) 独立事务。以显式 embed 列表管理 calendar_migrations，缺表且无日历结构时初始化，存在半套表、版本缺口或未知未来版本则报错并停止，避免用 IF NOT EXISTS 掩盖损坏。只回滚本次日历事务，不声称先前已提交的模块会一起回滚。默认日历与偏好在一次事务中种入，重复启动不重置用户设置。

| 阶段和所有者 | 表与字段 | 约束、索引与理由 |
|---|---|---|
| P1 calendar | `calendar_migrations(version,applied_at)`、`calendars(id,name,color,description,sort_order,archived_at,version,created_at,updated_at)` | 主键不复用，索引 (archived_at,sort_order,id)。归档前统计影响，不物理删除容器 |
| P1 calendar | `calendar_preferences(id=1,default_calendar_id,timezone,work_week,work_start,work_end,default_minutes,version)` | 单行非空外键指向活动日历，事务内换默认，禁止归档默认。与设备偏好分离 |
| P1 calendar | `calendar_events(id,uid,calendar_id,title,description,location,color,busy,all_day,start_date,end_date,start_time,end_time,tzid,start_offset,end_offset,start_at,end_at,rule,version,created_at,updated_at,deleted_at)` | calendar_id 外键限制删除。稳定 uid 唯一。活动精确项按 (calendar_id,start_at) 与 end_at，全天项按 (calendar_id,start_date,end_date) 建索引，限制正区间。软删不再进入范围或订阅 |
| P1 calendar | `calendar_requests(instance,request_id,operation,fingerprint,result_id,result_version,receipt,created_at)` | 主键 (instance,request_id)，同事务存规范化请求指纹与最小回执，避免丢响应重复创建。回执不保存正文、密钥。未规定安全重放期限前不自动淘汰创建去重键 |
| P3 calendar | calendar_events 在已有 rule 上扩展 `series_root,split_from,series_until`。`calendar_event_exceptions(event_id,original_key,action,override_fields,actual_start_at,actual_end_at,actual_start_date,actual_end_date,version)` | 系列规则结构化校验，原始身份唯一 (event_id,original_key)，另索引实际起止，可命中窗口外移入的例外。取消只记例外。字段覆盖采用白名单，区分未改和清空 |
| P4 tasks | `task_time_blocks(record_id,start_at,end_at,tzid,updated_at)` | record_id 主键外键指向 task_meta(record_id)，提议首版每个真实任务 0 或 1 块。正时长，按起止相交独立查询。版本使用父任务 version，取消后仍防止旧请求复活。仅实体清除时随父清理 |
| P5 专注 | `focus_event_links(session_id,event_id,original_key)` | session_id 主键关联 focus_sessions，按事件和实例反查。会话删除只删关系，日程软删不抹专注。专注命令持有写权，关系表随 calendar 迁移装配 |
| P6 calendar | `calendar_event_relations(event_id,original_key,target_kind,target_instance,target_id)` | 组合唯一，系列公共关联使用固定空键，按目标反查。目标 ID 用文本，保留知识库字符串 ID。跨域软引用，按可见性解析，禁止级联删除源对象 |
| P7 calendar | `calendar_event_reminders(id,event_id,original_key,offset_value,offset_unit,local_clock,channel,enabled,version)`、`calendar_deliveries(event_id,original_key,rule_id,channel,fire_at,event_version,state,attempts,next_at,lease_id,lease_until)` | 偏移量非负，单位区分分钟、小时与自然日，全天配当地钟点。定义与投递历史分离，规则 ID 稳定。唯一 (event_id,original_key,rule_id,channel,fire_at)，按 (state,next_at) 和事件查找。待发失效不清已发历史 |
| P7 calendar | `calendar_feeds(id,token_digest,scope,version,revoked_at)`、`calendar_feed_members(feed_id,calendar_id)` | 独立可撤销凭据和非空白名单。只存校验摘要，原值创建时显示一次。导入采用稳定 UID 与 original_key 对照，重复 UID 不自动覆盖。无需复制整份 ICS |

### v1 的存储约束

日历与日程的 id 为 INTEGER PRIMARY KEY AUTOINCREMENT，版本从 1 递增。迁移版本为整数主键，applied_at 记录执行时间。偏好 id 固定为 1。首次生成“个人”日历 `#236aa8`，初始显示时区取 `prefs.tasks.timezone`（即 prefs 的 tasks.timezone 键，缺行按 Local）。此后偏好独立。工作日掩码 31 代表周一至周五，时段 09:00–18:00，默认 60 分钟。没有把 records 转成新日程。

- `calendar_order` 排序，`calendar_events_calendar` 统计活动母项。`calendar_events_start/end` 分别按 calendar_id 加 start_at 或 end_at，`calendar_events_dates` 按 calendar_id、start_date、end_date，`calendar_events_series` 按 calendar_id、start_date 仅收重复母项。事件索引均排除软删行。`calendar_keep_default` 与 `calendar_default_active` 保护默认项。
- 日期、钟面、tzid、uid、rule、正文均为 TEXT。布尔值用 INTEGER 0/1。全天钟面与 tzid 为空串，偏移与派生秒均为 NULL。定时保存两端的 UTC 偏移秒和 Unix 秒，结束严格晚于开始。archived_at、deleted_at 为可空秒值。日历归档不改日程行。
- rule 是校验后的 JSON 文本。v1 只存母项，按查询窗口生成实例。calendar_requests 保存动作、类型化请求连同动作的 SHA-256 十六进制指纹、结果 ID、版本、最小 JSON 回执和时间。业务写入与回执共同提交。无自动清理策略，后续须评估保留成本。
- [只读检查](../../internal/calendarschema/check.go) 核对版本、五表、关键列、索引与触发器存在性及活动默认引用。备份工具在存在日历时把五表纳入业务摘要，旧库沿用旧摘要和任务 v7–v9 范围。恢复本身不升级，第一次运行新程序才迁移。结构检查不替代外键检查或逐行内容校验。

统一约定日期为合法 YYYY-MM-DD，钟面为 HH:mm，精确时刻和新增审计时间为 Unix 秒。知识库既有毫秒字段不混用。事件唯一事实为全天日期或带 TZID 的本地起止，精确秒由服务端统一解析并校验同步，不能让客户端分别写两套值。时区规则库变更后的派生值重算与待发送项调整留待后续处理。颜色只允许受限色值，文本验证长度和 UTF-8。默认日历已测，关系、提醒的约束待后续验证。

## 3. 时间、系列与查询

### P1 已实现

- 日程起始范围 1900-01-01 至 9998-12-31。9999-01-01 仅允许作排他上界，定时限定 00:00。全天以自然日相交，定时由事件明确时区解释，在显示区的当地午夜之间按秒相交。`Local` 仅用于显示区。服务端拒绝 DST 缺口，回拨可指定真实偏移。
- `rule.frequency` 可取 none、daily、weekly、monthly、yearly。间隔 1–999，默认 1。count 1–1000 和含末日的 until 互斥，都省略则持续重复。周一为 1，周日为 7，weekdays 必须包含起始星期，缺省使用起始星期。月末无效日、非闰年的闰日及后续 DST 缺口跳过且不消耗次数。跨日按本地跨日数和结束钟面恢复。
- 展开从窗口回溯跨度，非计次规则按周期跳转，计次规则从锚点统计有效实例。单系列最多检查 8192 个候选，SQL 合计最多取 10000 个母项，响应最多 10000 项，超限报错。已结束的历史系列也可能占候选预算，尚无历史系列结束索引。
- 单次用 single。当前规则每天最多一次，重复 `occurrenceId` 直接用事件原时区的起始日期，全天用原日期，结合母项 ID 定位。编辑与删除系列仅接受显式 series。尚未实现单次覆盖、后续拆分、实例关联与冲突预览。

### 后续扩展约束（保留设计）

以下包含尚未落地的 P2 编辑器和 P3 例外策略。未来若引入一天多次或日期时间元组，须兼容 v1 的日期键，不能直接改变已发布的定位规则。

- 所有新窗口使用 `[from,until)`。全天保存纯日期，结束日排除。编辑器展示“最后一天（含）”，提交加一日。例 7 月 15–16 日两天，保存 15 至 17。任务全天截止含末日只在适配时加一天。旧 metrics 传 until 前一天。日期上限 9998-12-31 必须允许只作右边界的次日哨兵，视图溢出格禁用。
- 精确区间以 `start < windowEnd && end > windowStart` 命中，点事件用 `from <= point < until`。取显示时区两个本地午夜，不能给时间戳加固定 86400 秒求次日。重复以事件原时区墙钟为锚点。用户录入 DST 缺口拒绝并展示下一有效时间，回拨默认第一次并显示偏移，可明确选择另一次并保存对应偏移。导入无法无损表示时拒绝。全天、习惯目标日、账务业务日和倒数日不随设备 UTC 偏移移动。
- 新规则支持 none、daily、weekly、monthly、yearly，正间隔，周一为周起点，指定星期集合，COUNT 或含末次的 UNTIL 二选一。月末不存在日和 2 月 29 日非闰年跳过，按原锚点恢复；重复落入 DST 缺口跳过，不计 COUNT。任务与倒数日保留现有截短等各自规则。定时跨天按原墙钟结束及跨日数恢复，若解析后不为正区间则提示异常，不能补造时长。
- 从窗口起点减最大跨日跨度定位候选周期，按规则跳跃到近端，不能从几十年前逐日遍历。COUNT 型计算前序有效序号，按周期计数或有界分段，设置候选和响应上限、取消检测，超限明确要求缩小范围。先取相交单项和可能仍活跃的系列，再批读原键命中及实际区间命中的例外。按原键先覆盖或排除，最后按实际区间裁剪、去重。年密度走同一规则计数，不构造全年正文。
- `original_key` 为原始 DTSTART 的日期或原当地日期时间加时区及歧义偏移，单次事件固定 single。序列化为无歧义的编码元组。7 月 15 日改到 20 日仍用 15 日的原键；15 日无残影，20 日仅一条。例外和提醒绑定原键，分段只增加显示段键。主事件 version 对任何例外和关联变更递增。
- “本次”写 override 或取消标记。“本次及之后”按原序号截断旧系列并新建 UID，首项分割等价于整组操作。旧 COUNT 保留此前生成数，新链仅拿剩余次数。后段例外和实例关联按原序号映射。仅为已有例外、关联或投递的受影响实例保存 `calendar_occurrence_map(old_event_id,old_key,new_event_id,new_key)`，双向唯一，已发历史按旧键保留，发送前沿映射查重，不能按移动后的日期分割。无一一对应、规则变形或已发冲突时先展示受影响清单，未确认不提交。整组修改保留可映射例外，整组删除软删并撤销待发。拆分、重映射、版本和回执原子提交。

## 4. 兼容、恢复和回退

P1–P3 不改 task_migrations。P4 若基线未变，明确追加拟新增的 `012_record_task_blocks.sql` 为任务 v10，同步更新 migrateTasks、结构检查、CLI 支持区间与摘要、未来版本拒绝样例和旧版升级测试。不同阶段再次核对真实版本，不抢占编号。绝不按旧 start/due 推断执行块，旧任务截止、重复、提醒和完成状态原样保留。

全库停服备份工具按有无 calendar_migrations 兼容旧库，新增摘要随每批迁移覆盖日历业务和关联，验证重复启动、损坏库拒绝、恢复至新目录、外键检查及跨域失效引用。知识库/账本单域备份保持各自范围。还原知识库后旧 instance 引用显示失效，不能按同名或同号重绑。整库恢复可能连同 tasks.instance 一并回退，须关闭旧页面、清理或隔离未决写入，不能只凭 instance 保证恢复隔离。旧版程序可能忽略新表或拒绝 v10。回退先停服并保全当前库，再用升级前完整目录和对应程序恢复，另行核对升级后新增数据，禁止直接降版本号或删表。
