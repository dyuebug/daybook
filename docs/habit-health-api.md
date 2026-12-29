# 习惯与健康后端交付记录

本轮在原有 Daybook 服务内完成模型、迁移、判定、写入与读取。原审计和后续路线见[改造方案](habit-health-refactor-plan.md)。后端阶段的变更及验证记录保留在下文。后续首页已接入打卡、健康原件和历史明细，详见[首页实施记录](habit-health-refactor-plan.md#93-首页实施记录)。

## 阶段 3 离线写入协议

复用 `POST /api/tasks/habits` 和 `POST /api/health`。前者支持事件操作，后者支持 `drink/create/update/delete/restore`。配置、目标、关联变更和不带请求号的旧入口不入队。每次用户操作生成一次 128 位随机 `requestId`，在当前实例内以原包重试。关联新增带 `habitId/habitVersion`，编辑测量和手动打卡带各自的 `id/version`。关联测量的返回版本属于测量本身。

Go 在事务内先核对请求回执，再校验新请求的版本。相同原包重放返回原 ID，健康接口带 `replayed=true`。同号异内容或版本冲突返回 409。客户端只在收到有效响应并核对实例与 ID 后移除成功操作。详见[同步模型](habit-health-data-model.md#阶段-3-本机存储与同步)。旧阶段关于仅内存重试的说明保留作历史记录。

## 数据升级与回退

**先确认用药提醒的替代方式。** 习惯及健康数据不再进入 ICS、第三方提醒或其旧队列重试。用药只提示个人时区当日到期、未服用、开启提醒且当前版本未读的记录。页面关闭、休眠、断网或跨日时不能保证送达。浏览器通知只显示通用提示。习惯统计保留在本地复盘，提交给模型的复盘事实仅含任务和专注数据。

1. 先停用所有指向同一数据库的后端及写入程序。完整备份实际 `-data` 目录，包括数据库、存在的 WAL/SHM 和附件。保存匹配的程序、配置与前端资源。校验备份清单和副本可读性，封存原备份。
2. 新后端首次打开时由 `initRecordMetadata` 执行任务迁移。`010_record_habit_health.sql` 对应 `task_migrations` **v8**，原 v1–v7 和全库 `user_version` 不变。`011_record_habit_achievements.sql` 对应 **v9**。全局日历任务联动另追加 `012_record_task_blocks.sql`，对应 **v10**，不改健康字段。更早的库依序升级。拒绝版本断档、更高版本及必需结构缺失。升级建议先在隔离、禁用外发的授权副本演练。
3. 保留 `records` 全部旧列和 ID。扩展 `habit_meta` 的分类、置顶、步长、结束日及软删标记，`habit_pauses` 增加原因，`habit_goals` 增加方向、类型与可为零的上限。旧正数 target 约束保留，API 对限制与戒除返回真实上限。重建 `habit_created` 使其显式列出字段。`task_requests.health_effects` 只保存受影响编号和日期。
4. 每个旧 `habit_entries` 日汇总回填一条 `habit_events.legacy_daily`，保留原数量、备注、更新时间。发生时刻未知留空。v7 已导入 `checks`，不重复累加。新手动事件用千分整数按 ID 重放。正数写回兼容汇总，`checks` 供旧统计使用。零确认及跳过使用 `habit_special_days` 视图。联动零值按原件与有效期读取。
5. `health_metrics` 预置 14 项定义。旧 med、water、weight、sport 按原 ID 各增一行 `health_details`，保留原日期、时分、数值、用药状态和未知时区。新指标使用 `records.kind=health`。`habit_health_links` 用左闭右开区间和防重叠约束，不按名称猜关联，不自动创建习惯。
6. 首次升级在事务内核对回填总数、逐日数值、备注、更新时间和健康原件映射，再写版本行。失败回滚该事务。后续财务与知识库初始化独立，整次启动并非单一事务。成功后核对 `PRAGMA integrity_check`、`PRAGMA foreign_key_check`、版本、分组数和历史日期合计。
7. 如需回退，先停服封存故障目录及新增数据，在另一个空目录恢复整套升级前快照和旧程序。只支持到 v9 的旧版会拒绝 v10。不得手改版本、删表或覆盖唯一副本。升级后的新增记录需单独核对，直接还原旧快照会缺少这部分增量。

## 通用约定

使用原有同源请求，附 `X-Daybook: 1`，共享端另需配对授权。POST 使用 JSON。`GET /api/info` 新增 `habitHealthVersion=1`、`instance`、`habitToday`、`habitTimezone`。旧 `today` 仍是服务器日。习惯和健康接口的 `today` 按个人时区，日期用 YYYY-MM-DD，支持 1900 至 9998 年，范围含首尾。习惯 `weekStart=1` 表示周一。

每个新动作使用不同 `requestId`（1–128 位英数字、点、下划线、冒号或短横线），带本库 `instance`。修改时携带当前 `id`、`version`。同号同内容先查回执，再查版本。原包重放不会再写记录，同号异内容、过期版本、实例不匹配返回 409。无效参数返回 400，资源缺失返回 404。收到 409 后重新读取核对，不能换号盲目覆盖。首次成功、请求回执和联动写在同一事务中。

## 首页批量接口

首页使用 v8 引入的记录结构，当前数据库版本为 v9。前后端一起更新。旧请求不带首页选项时保持原有响应。

- `GET /api/tasks/habits?view=home&compact=1&instance=INSTANCE` 读取个人时区当天。可加 `date` 回看历史，`id` 同时读取所选习惯的目标版本、原始事件、月历和历史，`offset` 翻页。未选中的卡片省略详细统计、说明和提醒内容，打开详情后再编辑完整配置。
- `home` 包含 `hour/clock`、`planned/done/remaining` 和整数百分比 `rate`。没有计划时返回 null。健康摘要 `health` 按当日汇总饮水、步数、运动和睡眠分钟，体重取当日最近一次。未测量返回 null，隐藏项按 `hidden` 排除。
- `home.cards[习惯ID]` 返回连续值及单位、当日有效的健康关联、最近可撤销事件 ID 和 `days`。每卡 168 个自然日，从周一排到所选周的周日。日格含日期、状态、实际量、单位、是否记录及当日完成度。周目标的当日贡献与本周累计分开展示。
- `POST /api/tasks/habits` 在原参数上增加 `home:true`，用 `detailId` 指明正在查看的习惯，列表传 0。服务端从写入事务的同一快照生成首页，视图参数不改变幂等指纹。失败时页面不预先增加进度。结果未知保留原请求号和内容，版本冲突改为重新读取。
- 关联卡片通过 `POST /api/health` 写入原件。快捷饮水支持携带 `habitId/habitVersion`。当天直接累计且单位匹配的关联指标可用 `create` 携带日期、省略时刻，由服务端记时。成功后重新读取首页。若仅重读失败，重试只发 GET。关联日的编辑和撤销按原件 ID 与版本处理。
- 睡眠可将 `endAt` 换为成对的 `endDate/endTime`，与 `date/time` 一样按个人时区解析。夏令时跳过或重复的本地时刻拒绝，需改用带偏移的明确时刻。睡眠仍按醒来日入账。

### 阶段 4、5 新增字段和写入约定

- `GET /api/tasks/habits?view=home` 的 `home.dayEnd` 为服务端个人时区下一个午夜的 Unix 秒，用来判断今天的计划是否过期。`home.health.moodMetric` 是实际心情编码，`home.health.mood` 是所选日期最近一次有效心情，隐藏或无记录时为 null。
- `GET /api/health` 顶层返回 `moodMetric`。使用该编码查历史或提交 `POST /api/health`，避免误用同名自定义指标。心情 `create/update` 的 `amount` 为 1 至 5 的整数，目标参考值允许区间内的小数。快捷新增以 `measuredAt` 固定记录瞬间，手动补录沿用 `date/time`，只改分数或备注保留原时刻。删除和恢复沿用原件 ID 与版本。
- 计时保存使用开始时的日期、版本和稳定 `requestId`。普通时长按 `POST /api/tasks/habits` 的 `check` 写入 `id/version/amount/occurredAt`。关联运动走 `POST /api/health` 的 `create`，带 `metric=sport`、`habitId/habitVersion`、`amount` 和 `measuredAt`，只写一份运动原件。两条路径均带实例号，重试使用相同原包。

## 习惯接口

| 请求 | 结果或用途 |
| --- | --- |
| `GET /api/tasks/habits?date=2024-02-29` | 列表含 `items[].day`、`stats`、`categories`。`category` 精确匹配，空字符串只查未分类。`compact=1` 只为所选详情取完整历史。 |
| `GET /api/tasks/habits?view=day&id=1&date=2024-02-29` | 单个习惯、当日有效手动 `events`、当前 `link`、全部 `links`、`goalVersions`、`month`、`history`。历史按日倒序，每页 50 日，以 `offset` 翻页。联动原件用健康接口按日期和指标查询。 |
| `GET /api/tasks/habits?view=trash` | 软删除列表含 ID、名称、版本与删除时间。 |
| `GET /api/tasks/insights?section=habits&range=custom&from=2024-02-01&to=2024-02-29` | `settled` 及单习惯已结算数据。`completionRate` 为完全达标率，`averageCompletion` 为封顶完成度均值，均为 0–1，分母为空时均为 null。保留旧统计字段。 |
| `GET /api/tasks/alerts?unread=1` | 原提醒响应增加 `medicines`，只携带 ID、版本、日期、时间和触发时刻。 |

向 `POST /api/tasks/habits` 发送下列独立 JSON 请求。示例中的实例、ID、日期与版本按实际返回替换。创建后从 `items` 中按 `id` 找到最新版本。

```json
{"instance":"INSTANCE","requestId":"water-1","action":"create","habit":{"name":"喝水","category":"健康","step":250,"startDate":"2024-02-01","goal":{"kind":"daily","recordType":"quantity","target":2000,"unit":"mL"}}}
```

```json
{"instance":"INSTANCE","requestId":"water-2","action":"check","id":1,"version":1,"date":"2024-02-29","amount":250}
```

```json
{"instance":"INSTANCE","requestId":"water-3","action":"revokeEvent","id":1,"version":2,"date":"2024-02-29","eventId":1}
```

```json
{"instance":"INSTANCE","requestId":"quit-1","action":"create","habit":{"name":"戒烟","startDate":"2024-02-01","goal":{"kind":"daily","direction":"quit","recordType":"quit","target":0,"unit":"支"}}}
```

```json
{"instance":"INSTANCE","requestId":"quit-2","action":"confirm","id":2,"version":1,"date":"2024-02-29"}
```

| action | 规则 |
| --- | --- |
| create、update | `habit` 为完整配置，支持 name、description、icon、color、category、pinned、step、startDate、endDate、taskId、reminders、goal。分类去首尾空白，最多 40 字。空提醒数组关闭面板提醒，保留旧记录单独的提醒配置。 |
| check、set | check 累加，未传 amount 时用当前 step。set 校正总量并保留此前原件。两者都要求正数，最多三位小数且服从类型。事件可带 RFC3339 的 occurredAt 或 note。未传备注沿用，空串清空。 |
| confirm、skip | confirm 为明确零，布尔型表示未完成，限制或戒除按上限判定。已有正数须先撤销。skip 从该日计划剔除，恢复先撤销跳过事件。 |
| editEvent、revokeEvent、cancel | 逐笔改撤需 eventId、所属习惯版本和原日期。修改数量事件必须带 amount。撤销校正恢复此前累计。cancel 撤销整日手动记录。联动日拒绝上述手动操作。 |
| pause、resume、archive、restore | 暂停或归档后排除相应区间。当天已有记录时从保护期之后开始，恢复日不再暂停。 |
| delete、undelete、up、down | 删除保留原件，恢复用回收站版本。置顶状态通过 update 保存，排序在同组内调整。 |
| link、unlink | link 传 metric 和 mode，两者均可传 validFrom。默认次日，周目标默认下周一。拒绝重叠、覆盖有效手动记录或抹掉已有记录的解除操作。 |
| read、dismiss | 操作原习惯提醒 ID。用药标读使用健康接口。 |

### 规则与日期

`stats.total` 和 `stats.weekAmount` 均按所选日目标单位累计，后者只取所选周。例如周一阅读 1 次，周二起改为分钟并记录 30 分钟，查看周一得到 1 次，查看周二得到 30 分钟，`weekDone` 仍为 2 个达标日。整周明确零算有记录，跳过不算记录。其他日期达标不会使明确零的日格变成已完成。

`goal.kind` 支持 daily、weekdays（`weekdays` 为 1–7，周一为 1）、weekly、旧 quantity。`direction` 为 build 或 quit，达标规则由 `recordType` 决定。缺省类型保留旧计次和精度。每日 boolean 至多一次完成，quantity 和 duration 按实际值除以正目标，比例最高 1。limit 和 quit 必须有记录且实际不超上限。未记录与明确零分开。九杯各 250 mL 对 2000 mL 目标返回实际 2250、比例 1。撤销第九杯并把第一杯改为 100 后返回 1850、比例 0.925。

`day.amount` 是日实际值，`recorded` 表示有记录，`state` 区分 before_start、ended、paused、non_plan、future、skipped、unrecorded、partial、failed、done、contributed。周目标保留旧 `progress/done` 的周累计含义，`completion` 表示当天贡献比例，`periodCompletion/periodDone` 表示整期，`closed` 表示已结算。首尾不完整周标记 transition，单列于结算统计。周目标按首个有效计划日归月。未截止的失败不提前中断连续，非计划、暂停及跳过不消耗连续。`stats.streak/longest/streakUnit` 区分天与周。

按记录所属日选取最后已生效的目标。开始日与结束日都包含当天，改周期不得排除已有记录。目标保护到今天与最后记录日中较晚者。有记录时日目标从次日切换，涉及周目标从后续周一切换。改时区保留原日期标签及已知瞬间，补录未知时刻为空。

## 健康与关联接口

`GET /api/health?from=2024-02-29&to=2024-03-01&metric=water&offset=0` 返回 `metrics/items/more`、实例、个人时区及今日。默认查询今日，跨度最多 367 天，每页 50 笔。`GET /api/health?id=42` 定位单条。指标包括 water、weight、sport、distance、kcal、med、height、bodyFat、waist、bloodPressure、heartRate、glucose、steps、sleep。distance 和 kcal 是同笔 sport 的可选字段。BMI 由当时最近的有效身高推导，缺少依据时不返回。

### 健康页汇总与撤销

`GET /api/health?view=summary&metric=water&from=2024-02-01&to=2024-02-29&offset=0&instance=INSTANCE` 沿用上述查询约束，默认指标为 water，不能与 id 合用。未带 view 的旧查询保留原返回格式。汇总、历史和今日联动状态共用一个 SQLite 读取事务。

| 字段 | 口径 |
|---|---|
| `today / clock / timezone` | 个人时区日期、当前时分与时区。`metric / from / to` 标明筛选条件。 |
| `overview[code]` | 始终取今天。amount 是当天累计或最近测量，secondary 是配对值，count 为笔数，time 为最后记录的时分。未测为 null，明确零单独保留。用药 amount 为已服次数。 |
| `linkedHabits[]` | 所选指标今天有效的未归档习惯，含 id、name、mode、day。day 与习惯页复用排期、历史目标和达标计算。周目标 progress 是本周累计，amount 是当天贡献。 |
| `summary` | 区间内的 latest、change、average、minimum、maximum、笔数 count 和有记录天数 days。数据不足的变化量为 null。血压同时提供以 Secondary 结尾的各项值。 |
| `summary.points[]` | 每个有记录日期一项，按日期升序排列，含 date、amount、secondary、count。历史 items 每页 50 条，翻页不改变区间统计。 |

逐次测量按原始读数计算最近值、前后差和平均，图上为每日均值。累计类、睡眠和服药先按日汇总，再按有记录的日期统计。无记录日不补零，图表在缺测处断线。运动距离和消耗读取同笔运动的补充字段，旧版未填的零值不参与这两项统计。个人范围用于展示，血压的目标范围仅针对收缩压，不作诊断。

删除用 `action=delete` 加原件 ID 和版本。撤销用删除响应中的 id 和更新后的 version，另取新的请求号。相同请求号和相同请求体可重放。

```json
{"instance":"INSTANCE","requestId":"restore-1","action":"restore","id":42,"version":2}
```

恢复在原 ID 上递增版本，保留原时区和归属日期，同事务重算相关习惯。旧版本或已恢复后换号重试返回 409。睡眠恢复时若与有效记录重叠，整笔回滚。健康页提供最近一次删除的撤销入口，切换指标或成功执行下一笔写入后清除。

饮水卡片的每日目标与旧设置共用 `prefs.goal`。summary 的 water 定义返回 `trend=higher` 和 `minimum`。通过 `action=metric` 修改时要求本机入口、当前指标版本和 1 至 50000 的整数 mL。旧设置修改会同步更新指标版本。配对设备可在保留原目标的情况下隐藏卡片，越权修改目标返回 403。饮水习惯本身的目标及历史版本独立保留。

### 关联与原件写入

以下先向 `POST /api/tasks/habits` 建立关联。示例假设生效日及之后无手动事件。

```json
{"instance":"INSTANCE","requestId":"link-1","action":"link","id":1,"version":3,"metric":"water","mode":"sum","validFrom":"2024-03-01"}
```

再向 `POST /api/health` 写一笔。由习惯入口新增时附 `habitId/habitVersion`，健康入口省略二者。

```json
{"instance":"INSTANCE","requestId":"cup-1","action":"create","habitId":1,"habitVersion":4,"metric":"water","amount":250,"measuredAt":"2024-03-01T09:00:00+08:00"}
```

- `create/update` 保存完整测量，更新带原 ID 和版本。可用带偏移、秒精度的 measuredAt，或个人时区 date 和 time。跳过的本地时刻拒绝，重复小时须明确偏移。仅修改数值时省略时间可保留原时刻。除用药计划外拒绝未来测量。
- 饮水详情仅改备注时发送 `POST /api/health`，携带 `action=update`、`metric=water`、`bodyOnly=true`、`id`、`version`、`instance`、`requestId` 和 `body`。正文最多 60000 UTF-8 字节，空正文可清除。勿混传数值或时间，非零额外修改会被拒绝。原件在同一事务中更新，保留提醒、数值、标题、标签和原始时间。旧完整更新省略此标记，旧请求指纹不变。版本、实例或同号异包冲突均不覆盖原件。同号同包按原机制重放。旧服务不支持该请求，升级或回退须配套，先核对未同步请求。详见[审查记录](daybook-3-upgrade/reviews/Phase-03-测试执行报告.md)。
- `sleep` 需给出 endAt 或 endDate 与 endTime，按实际时差计算整分钟，归醒来日，拒绝时段重叠。未提供 measuredAt 时 date 和 time 表示起点。血压同时传 amount 和 secondary。用药使用 title、tag、time、done、remind，服用与提醒互斥。
- `drink` 仅需实例、请求号、date 和正 amount。当天由服务端记时，历史保留日期。`delete` 使用 ID 和版本软删除。`read` 用同样的定位字段标读到期用药提醒，不增加原件版本。
- `metric` 传完整 definition，含 code、name、unit、aggregation、hidden、minimum、maximum、trend、sortOrder。自定义支持 sum 或 measurement。新建不带版本，更新带顶层 version，单位和汇总方式不可原地改写。趋势可选 observe（默认）、higher、lower、range，range 需上下界。
- `sum` 要求相同规范单位与可表示的千分精度，不进行跨单位换算。`exists` 以存在有效原件为一次，多次称重仍只贡献一次。用药、限制和戒除不自动关联。健康记录不另写手动事件。解除后旧日继续按历史链接派生。
- `link` 或 `update` 新设的 `exists` 组合要求日目标为 1、周目标为 1–7，超过上限返回 400 并回滚。保留原有高目标关联及其历史，可改名、下调目标或解除。手动周计次仍允许同日多次。
- 写入响应含 id、version、可用的 item、affectedHabits、affectedDates 和 replayed。改日时返回原日和新日，按受影响 ID 重读单日详情获取最新版本和连续。结果丢失用原请求重发，返回原受影响范围及仍可见的最新原件。旧 `save/check/delete/list/metrics` 保留，无请求号的两次相同新增无法区分主动操作和重试，旧客户端不能自动重发。

## 实际变更文件

以下路径相对项目根目录。原方案文档由上一阶段保留，本轮只更新状态与交付入口。

| 目录 | 文件 |
| --- | --- |
| `根目录` | `README.md` |
| `backend/` | `habit_health_test.go`、`routes.go`、`routes_test.go`、`tasks_compat_test.go` |
| `backend/internal/finance/` | `compat.go` |
| `backend/internal/ical/` | `feed.go` |
| `backend/internal/records/` | `health.go`、`health_http.go`、`health_legacy.go`、`health_test.go`、`http.go`、`medicine_test.go`、`query.go`、`record.go`、`write.go` |
| `backend/internal/reminders/` | `efficiency_test.go`、`qq_assistant_test.go`、`scheduler.go`、`scheduler_test.go`、`settings_test.go` |
| `backend/internal/storage/` | `habit_health_test.go`、`sqlite.go`、`tasks_test.go` |
| `backend/internal/storage/migrations/` | `010_record_habit_health.sql` |
| `backend/internal/tasks/` | `ai_review.go`、`ai_review_test.go`、`ai_source.go`、`alert_http.go`、`habit.go`、`habit_alerts.go`、`habit_events.go`、`habit_events_test.go`、`habit_health.go`、`habit_health_test.go`、`habit_http.go`、`habit_scoring_test.go`、`habit_stats.go`、`habit_test.go`、`habit_write.go`、`insight_habits.go`、`medicine.go` |
| `docs/` | `habit-health-api.md`、`habit-health-refactor-plan.md`、`notifications.md` |
| `frontend/app/` | `main.js` |
| `frontend/pages/records/` | `editor.js` |
| `frontend/pages/settings/` | `settings.js` |
| `frontend/pages/tasks/` | `habits.js`、`notices.js` |
| `frontend/shared/` | `api.js` |

## 验证记录

2026-12-27 至 28 日，本地 Windows，内存库、临时文件库和随机端口。实际执行结果如下。

| 检查 | 结果 |
| --- | --- |
| `go test ./...`、`go vet ./...` | 均通过 |
| `go test -buildvcs=false -count=1 -timeout=180s -cover ./...` | 通过。tasks 73.9%、storage 72.2%、records 44.1%，为整包语句覆盖率。 |
| `go test -race -buildvcs=false -count=1 -timeout=180s ./backend/internal/tasks ./backend/internal/storage ./backend/internal/records ./backend/internal/ical ./backend/internal/reminders ./backend/internal/assistant ./backend` | 7 包通过 |
| `node --test` 指定 Git 跟踪的 `tools/*.test.mjs`、`*.test.js` 和 `*.test.cjs` | 27 个文件，135 项通过。直接在根目录自动发现还会选中 artifacts 内其他项目的 TypeScript 文件，该次退出 1。 |
| `node tools/smoke.cjs` 分别传入隔离构建的单程序和分离版程序 | Edge 无头桌面与手机视口均通过，含习惯、提醒、复盘、待办、账本、日历、设置、搜索、重载和模拟通知。另行运行 `tools/finance-analytics-smoke.cjs` 通过。 |
| 临时 HTTP 和 Edge 专项 | 上文 7 个请求均成功。模拟快捷喝水已提交后丢失响应，再次点击并确认后原号重发，查询仅 1 笔 250 mL。用药提醒中心无药名或剂量，标读后服务端未读结果为空。 |
| `gofmt -l`、`node --check`、`git diff --check`、严格 UTF-8 检查 | 通过，无 BOM。 |

最终两种部署的模拟库 `artifacts/smoke-SG589o` 和 `artifacts/smoke-doRFNe`、专项库 `artifacts/habit-v8-target-CmPXBF` 均只读核验 v8、完整性 ok、外键违规 0。初次单程序整站测试跨午夜，在选择前一日后立即刷新进入新一天，导致当日水量断言失败。该模拟库中三笔仍在原选日期，未更改断言，在同一自然日重跑通过。

专项测试覆盖 v7 回填、内容偏差、事务失败及重复打开、零目标与显式零、布尔重复、指定星期、跨月年、历史目标、暂停归档恢复、逐笔改撤、跨日联动、并发同号、查询计划、夏令时及跨夜睡眠。已验证投影写入失败时原件与请求凭证一并回滚。实际库可能包含测试夹具未涵盖的历史差异。

**本轮边界**　未使用真实个人库、真实通知渠道、远程模型或 Android 真机。未演练整套真实备份恢复和断电，未对大型个人历史做压力测试。快捷饮水的待核对请求只保留在当前页面内存，刷新后须先核对记录。后续健康阶段已加入测量恢复接口、趋势和关联配置，见[健康联动验收](habit-health-refactor-plan.md#94-健康联动实施记录)。跨单位关联和导出不在本阶段范围内。勋章见下节。

## 统计、连续打卡与成就

沿用同源、配对、禁止缓存和实例校验。GET 建议携带 `instance`，导出和 POST 必须携带。保留旧习惯、日常统计和效率复盘 API。前后端需一起更新。

### GET /api/tasks/habit-report

| 视图 | 参数和范围 |
| --- | --- |
| `view=stats`（默认） | `range=today/yesterday/week/lastWeek/month/lastMonth/year/lastYear/custom`，默认本周。本期截至个人时区今天。自定义同时传 `from` 和 `to`，含首尾、最多 367 个自然日，截止日不能晚于今天。 |
| `view=streak` | `range=week/month/year`，默认年。可用 `date=YYYY-MM-DD` 定位，默认今天。返回完整日历，未来格不参与计算。上期和下期用 `prev` 和 `next`，空值表示无法继续。 |
| 两视图通用 | 可传 `id` 选择单个习惯或 `category` 选择分类，空分类表示未分类。省略时包含全部未删除习惯，保留归档前的历史。 |

响应包含 `instance, today, timezone, view, range, from, to, options, categoryOptions, summary, items, categories, days`。每个汇总均有 `planned, done, completion, rate`。完成度取各计划期封顶进度的平均值，完全达标率取达标期数占比。两者均为整数百分比，无分母为 null。内层 `settled` 只统计已结算的完整周期，另列 `inProgress` 和 `transition` 的数量。今日看板包含进行中的周目标，其他区间按首个有效计划日归属周目标，读取完整周并以今天为截止。每日趋势取当天贡献。

`view=stats` 的 `range=week/month` 支持 `date=YYYY-MM-DD` 定位历史报告，锚点不能在未来。周、月及上周、上月返回前后周期首日 `prev/next`，无法翻页时为空串。用 `week/month` 和该首日继续查询。`previous` 为完整上期的 `from,to,summary`，超出日期边界时省略。`completionDelta` 为本期完成度减上期完成度的整数百分点，两期缺任一值时为 null。`weekdays` 按周一至周日排列七项，基于未取整的每日贡献按计划数汇总。

连续视图另有 `streak.current/longest/total/unit`，按全部历史计算到今天。翻页只切换日历。单项复用习惯详情的计划日或计划周规则，累计与最长使用当前单位。休息、跳过、暂停不打断连续，尚未结束的计划未达标时不提前断签。全部习惯及分类按全勤日计算，至少一项应执行且全部达标。完整周的周目标仅在周日参与全勤。单项周目标日格显示当日贡献。

### GET /api/health?view=trends

传 `instance,from,to,metric`。区间含首尾，最多 367 天，不允许未来日期、分页或单条 ID。一次读事务返回可见 `metrics`、当前普通指标 `metric` 与 `summary`、系统心情编码 `moodMetric` 及 `mood`。普通指标不可见时回退到首个可见普通指标，没有可用项时省略对应结果。隐藏心情时省略 `mood`。两条曲线复用健康页趋势计算，不返回测量列表、备注及关联习惯详情。

### GET /api/tasks/habit-export

预览沿用统计视图的周期和日期参数，必传 `instance`，不接受 `id`、`category` 或连续视图。响应含同一快照的报告及 `export` 对象。默认无明细，`events=1` 选择有效的手动原件，`metric` 指定一个可见健康指标。选中明细后才能附加 `notes=1`。空列表可省略。实例冲突为 409，重复参数、隐藏指标或明细合计超过 10,000 笔返回 400。

`export.events` 和 `export.measurements` 包含所属日 `date`、名称、动作或指标 `action`、原单位数值 `amount,unit`，按实际情况提供 `habitId,time,at,end,timezone,secondary,note`。时间戳为 Unix 秒，缺失时不推测。排除已撤销事件、已删除习惯的事件和已删除测量。未撤销的旧日汇总、设总量及此前事件保留原动作。导出关联测量需选择相应指标。浏览器只从预览响应中选取允许字段，确认后本机生成文件，排除实例和配对信息。整库备份及恢复仅使用[本地命令](habit-health-guide.md#5-停服备份和恢复)。

### GET /api/tasks/awards

`compact=1` 只返回 `instance, today, timezone, unread`。完整响应另含 `pending`（今日未达标的计划及已读状态）和 `awards`（有效勋章，按获得日期倒序）。勋章含 `id, habitId, habitName, icon, color, code, name, condition, date, read, ruleVersion`。全局全勤的 habitId 为 0。仅显示自然日，不推测历史发生时刻。角标为未读待完成与未读勋章总数。

### POST /api/tasks/awards

请求为 JSON，共同字段为 `instance, requestId, action`。单枚勋章传 `action=read, id`。单条待完成传 `action=read, habitId, date`。全部已读传 `action=readAll, date`。日期必须为服务返回的个人今天。成功返回最新完整结果。响应丢失时用原号和原内容重试，重放旧的全部已读操作不会读掉新消息。同号不同内容或首次提交已跨日的待完成请求返回 409。

### v9 增量升级

新增 `habit_achievements`、`habit_pending_reads` 和 `prefs` 中的 `tasks.awards.snapshot`。不复制打卡事件和健康测量，不改旧记录 ID。结构迁移与版本行在同一事务内。旧库在开放服务前另行回算，历史勋章自动已读。如果回算失败，本次服务启动终止，保留 legacy 标记供重启重试。

数据版本、个人日期或规则版本变化后，下一次读取角标、勋章或提醒会在事务内重算最早达成日期。每项习惯按编码唯一，全勤有独立唯一索引。修改或撤销使条件失效时隐藏并标为已读，重新达标复用原 ID。每日待完成的已读按习惯和日期保存，标为已读不会代替打卡。升级前备份和回退步骤见[数据升级与回退](#数据升级与回退)。
