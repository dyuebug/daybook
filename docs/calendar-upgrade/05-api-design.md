# 05 · 日历 API 与集成示例

## Phase 1–7 已注册接口

Phase 7 的正式契约见[高级接口](#高级接口)。早期规划中的独立订阅凭据端点未注册。

单程序和分离版共用 `/api/calendar/` 前缀。下表为相对路径。所有请求都带 `X-Daybook: 1`，浏览器使用同源请求，配对入口另带 `Authorization: Bearer <配对码>`。沿用 Protect、webapi.Guard 和 [App.api](../../backend/routes.go)。旧 `/calendar/{token}` 继续提供原订阅内容，不发布新日程。

| 方法与路径 | 输入 | 结果和权限 |
|---|---|---|
| GET `calendars` | 可选 includeArchived=0 或 1 | 默认列活动日历，仅本机可查归档 |
| GET `preferences` | 无业务参数 | 本机和配对读取偏好及版本 |
| POST `calendars/create`、`calendars/update` | name、color、description、sortOrder，更新加 id、version | 仅本机。只编辑活动日历 |
| POST `calendars/archive`、`calendars/restore` | id、version，归档另带列表中的 eventCount | 仅本机。默认不可归档。归档保留日程，恢复后重新可见 |
| POST `preferences` | version 和完整偏好，不带 id 或 canManage | 仅本机，默认 ID 必须指向活动日历 |
| GET `events/detail` | id，可选 occurrenceId | 本机和配对。取母项和指定实例，归档或软删后不可见 |
| POST `events/create`、`events/update` | 完整可写字段，更新加 id、version 和适用的 scope | 本机和配对。可改期、转换全天或更换日历，拆出的新后段另发 uid |
| POST `events/delete` | id、version 和适用的 scope | 本机和配对。取消本次、截断后续或软删，递增母项版本 |
| POST `preview` | operation 与完整 command | 本机和配对。只读验证创建或更新，返回冲突和范围摘要 |
| GET `range` | 必填 from、until，可选 zone、sources、calendarIds、showAmounts | 本机和配对。默认 event，可选多个来源 |
| GET `density` | 必填 year，可选 zone、sources、calendarIds | 本机和配对。仅返回年度按日计数和元数据 |
| GET `day` | 必填 date，可选 sources | 本机和配对。按来源回读原记录，省略 sources 返回空数组 |

GET 可附 `instance` 核对原库，拒绝未知或重复参数。POST 使用 application/json，不接受查询参数或未知字段，最多 128 KiB。写入必带 `instance` 和 `requestId`，前者取自 `GET /api/info` 或日历 GET，后者为 1–128 个英文字母、数字、下划线、点、冒号或连字符。示例中的库实例、请求号、ID、时间和版本请换成实际值。ID 为不带前导零的正十进制字符串，version 为正整数。

### 日历与偏好

`GET /api/calendar/calendars` 在新库本机的响应如下。eventCount 统计未软删母项，一个系列计一条。从其他日历移入的单次例外不计入该数字，归档也会隐藏这些例外。列表按活动优先、sortOrder、id 排列。

~~~json
{"instance":"example-instance","canManage":true,"defaultCalendarId":"1","calendars":[
  {"id":"1","name":"个人","color":"#236aa8","description":"","sortOrder":0,"archived":false,"eventCount":0,"version":1}
]}
~~~

`POST /api/calendar/calendars/create` 的 name 去首尾空白后 1–80 字符，color 必填为 `#RRGGBB`，sortOrder 为 0–1000000。日历和日程的 description 均不超过 60000 个 UTF-8 字节。更新使用完整替换，省略可选字段会清空或恢复零值。

~~~json
{"instance":"example-instance","requestId":"cal-1","name":"工作","color":"#237689","description":"项目安排","sortOrder":5}
~~~

`GET /api/calendar/preferences` 返回如下结构。workWeek 是位掩码 1–127，最低位周一。工作起止使用同日 HH:mm，结束晚于开始。默认时长 1–1440 分钟。Local 指服务端本地时区。写入时移除 canManage、添加新 requestId，保留当前 version。偏好回执 id 固定为 "1"。

~~~json
{"instance":"example-instance","canManage":true,"defaultCalendarId":"1","timezone":"Local","workWeek":31,"workStart":"09:00","workEnd":"18:00","defaultMinutes":60,"version":1}
~~~

若新增日历 ID 为 2、仍为空且非默认，可向 `POST /api/calendar/calendars/archive` 提交下例。恢复使用 `calendars/restore`，移除 eventCount，换新请求号并使用归档后的版本。

~~~json
{"instance":"example-instance","requestId":"cal-2","id":"2","version":1,"eventCount":0}
~~~

### 日程写入与详情

`POST /api/calendar/events/create` 必填 calendarId、title 和起止。标题去首尾空白后 1–240 字符，location 最多 500 字符，color 为空继承日历颜色。busy 缺省 false。定时需要 HH:mm 和明确的 IANA 时区或 UTC，不允许 Local。可传 startOffset、endOffset 选择回拨时的真实偏移秒，默认第一次。变更日期或时区时重新核对偏移。不要上传派生时间戳、uid 或审计字段。

~~~json
{
  "instance":"example-instance","requestId":"event-1","calendarId":"1","title":"评审",
  "busy":true,"allDay":false,"startDate":"2026-07-15","startTime":"14:00",
  "endDate":"2026-07-15","endTime":"15:00","timezone":"Asia/Shanghai"
}
~~~

所有成功写操作都返回 HTTP 200 和最小回执。创建版本为 1，更新、归档、恢复及删除返回递增后的版本。

~~~json
{"instance":"example-instance","id":"1","version":1,"replayed":false,"refreshRequired":false}
~~~

`GET /api/calendar/events/detail?id=1` 返回母项。createdAt 和 updatedAt 为 Unix 秒。追加 `&occurrenceId=single` 则另有 occurrence 对象，含该次实际日历、标题、颜色、忙闲、地点、描述和时间规则，顶层 ordinal 从 1 起。顶层事件字段始终属于母项。重复项用原时区起始日期查询，如 `occurrenceId=2026-07-22`。不存在的实例返回 404。

~~~json
{
  "instance":"example-instance","id":"1","uid":"example@daybook.local","version":1,
  "calendarId":"1","title":"评审","description":"","location":"","color":"","busy":true,
  "allDay":false,"startDate":"2026-07-15","startTime":"14:00","endDate":"2026-07-15","endTime":"15:00",
  "timezone":"Asia/Shanghai","startOffset":28800,"endOffset":28800,"rule":{"frequency":"none"},
  "createdAt":1784030400,"updatedAt":1784030400
}
~~~

`POST /api/calendar/events/update` 完整替换。以下把原单次日程改成每周三开始、连续两天、共四次的全天系列。全天只传纯日期，endDate 排他。省略 rule 等效于单次，修改系列时需带回想保留的规则。详见[数据模型](04-data-model.md)。

~~~json
{
  "instance":"example-instance","requestId":"event-2","id":"1","version":1,"scope":"one",
  "calendarId":"1","title":"评审","busy":true,"allDay":true,
  "startDate":"2026-07-15","endDate":"2026-07-17",
  "rule":{"frequency":"weekly","interval":1,"weekdays":[3],"count":4}
}
~~~

按修改前的对象确定 scope。单次可省略或传 one。重复项改删必须显式指定范围。`one` 与 `following` 需传原键 occurrenceId，`series` 可省略原键。仅改本次须传单次规则，修改后续从所选实例重新定锚，修改整组从首项定锚。例外移动后仍按原键定位。复制请向 create 发送可写字段和新请求号，生成独立 ID 和 UID。下例向 `POST /api/calendar/events/delete` 删除刚才的整组。

~~~json
{"instance":"example-instance","requestId":"event-3","id":"1","version":2,"scope":"series"}
~~~

### P3 冲突预览与作用范围

以前述四次系列更新成功、尚未整组删除为例。将第二次改到周五，先向 `POST /api/calendar/preview` 发送下例。创建场景使用 `events/create` 并移除 id、version、scope 和 occurrenceId。

~~~json
{
  "operation":"events/update","visibleCalendarIds":["1"],
  "command":{
    "instance":"example-instance","requestId":"move-2","id":"1","version":2,
    "scope":"one","occurrenceId":"2026-07-22","calendarId":"1","title":"评审改期",
    "busy":true,"allDay":true,"startDate":"2026-07-24","endDate":"2026-07-25",
    "rule":{"frequency":"none"}
  }
}
~~~

假设显示区为上海，另有忙碌的单次会议，响应示例如下。定时冲突以显示区钟面返回，全天冲突以纯日期返回且结束排他。

~~~json
{
  "instance":"example-instance","zone":"Asia/Shanghai","scope":"one","split":false,
  "preservedExceptions":0,"checkedUntil":"2026-09-03","limited":false,
  "conflicts":[{"id":"8","occurrenceId":"single","title":"会议","start":"2026-07-24 09:00","end":"2026-07-24 10:00"}]
}
~~~

- 预览不写库、不登记回执、不锁定时段。检查活动日历中的忙碌原生日程，包含被隐藏图层的日程，工作区传 visibleCalendarIds，仅返回这些日历的真实冲突标题，其他标题显示为“隐藏日历中的忙碌时段”。此参数只用于预览展示，省略时按已有设备权限返回标题。检查时排除替换的旧区间，保留同系列其余实例及已有改期。相邻区间不冲突。空闲候选跳过冲突检查。
- 从显示区起日检查最多 42 个自然日，checkedUntil 含末日，最多列 20 条。limited 为 true 时即使列表为空也需告知范围局限。冲突可返回修改或继续。继续时将 **command 原样** 发给 `POST /api/calendar/events/update`，服务端重新校验版本和规则，不能强制覆盖 409。上例成功后得到母项版本 3，按原键查详情可见 ordinal=2、occurrence.startDate=2026-07-24。
- 改后续时，将 scope 换成 `following`，提供新段完整规则，例如从第二次起改成每周五，`{"frequency":"weekly","interval":1,"weekdays":[5],"count":3}`。split 表明将分段，preservedExceptions 为保留映射数。实际拆分返回新段 id、version=1。删除无需冲突预览，例如在上述单次改期成功后提交 `{"instance":"example-instance","requestId":"cancel-2","id":"1","version":3,"scope":"one","occurrenceId":"2026-07-22"}` 至 `events/delete`。

### 范围与统一展示结构

在上例创建后、更新前请求 `GET /api/calendar/range?from=2026-07-13&until=2026-07-20&zone=Asia%2FShanghai&sources=event&calendarIds=1`。范围左闭右开 1–42 个自然日。省略 zone 用偏好。省略 sources 取 event，显式 `sources=` 关闭全部来源。省略 calendarIds 查活动日历，显式 `calendarIds=` 不查原生日程。列表用英文逗号分隔，最多 256 项，不可重复。当前不接受 hideAmounts 或其他未注册筛选。

~~~json
{
  "instance":"example-instance","zone":"Asia/Shanghai","zoneName":"Asia/Shanghai","now":"2026-07-14T09:00:00+08:00",
  "complete":true,"layers":{"event":"ok"},"items":[{
    "key":"event:1:single","source":"event","sourceId":"1","occurrenceId":"single",
    "calendarId":"1","title":"评审","start":"2026-07-15T14:00:00+08:00","end":"2026-07-15T15:00:00+08:00",
    "timezone":"Asia/Shanghai","allDay":false,"recurring":false,"timeKind":"planned",
    "color":"#236aa8","icon":"calendar","status":"busy","version":1,
    "capabilities":{"view":true,"edit":true,"delete":true,"move":true,"resize":true,
      "complete":false,"checkIn":false,"focus":false,"openSource":true},
    "navigation":{"kind":"event","id":"1"}
  }]
}
~~~

定时 start/end 按显示区返回完整 RFC3339 区间，timezone 保留原时区。全天只给 startDate、endDate。跨天只返回一次，客户端切段时保留 key。单次键为 `event:<id>:single`，系列键为 `event:<id>:<YYYY-MM-DD>`。重复项 recurring 为 true，原生日程允许 move 和 resize。业务投影不授予这两种能力。status 为 busy 或 free。范围不带描述和地点。complete 仅表示所选已支持来源完整，超限返回错误。标题按纯文本渲染，capabilities 只辅助展示，服务端重新检查权限。

### P2 工作区查询

`GET /api/calendar/range?from=2024-02-29&until=2024-03-01&sources=event,task,habit,count,note,health,finance&calendarIds=` 关闭原生层并查询其他六层。`calendarIds` 仅约束 event。`layers` 只列请求来源。财务库未就绪时该层为 `unavailable`，`complete=false`，其余成功层为 `ok`。不会为读取初始化账本。`zone` 是请求或偏好时区，`zoneName` 是可以解析出的显示时区名，无法解析服务器 Local 时为空字符串。`now` 携带服务器在该显示区的偏移。

日期点使用 `allDay=true` 和 `startDate` 进入全天栏，无 `endDate`，可附业务钟点 `clock`。`timeKind` 可为 deadline、target、business、summary 或 planned，不计算占用时长。下例给出 P4 的真实任务截止标记。

~~~json
{"key":"task:1:deadline","source":"task","sourceId":"1","occurrenceId":"deadline",
 "startDate":"2024-02-29","clock":"15:30","title":"待办","timeKind":"deadline",
 "allDay":true,"recurring":false,"color":"","icon":"task","priority":3,"status":"pending","version":1,
 "capabilities":{"view":true,"edit":true,"delete":false,"move":false,"resize":false,
 "complete":true,"checkIn":false,"focus":true,"openSource":true},"navigation":{"kind":"task","id":"1"}}
~~~

`GET /api/calendar/density?year=2028&zone=Asia%2FShanghai&sources=event,task` 支持 1900–9998，使用同一来源和日历过滤。`days` 只列有条目的日期，缺省日期按零显示，跨天实例在相交的每天各算一次。节假日来自已有前端历书。以下为结构示例。

~~~json
{"instance":"example-instance","zone":"Asia/Shanghai","zoneName":"Asia/Shanghai",
 "now":"2028-02-29T09:00:00+08:00","complete":true,"layers":{"event":"ok","task":"ok"},
 "days":{"2028-02-28":1,"2028-02-29":2,"2028-03-01":1}}
~~~

`GET /api/calendar/day?date=2024-02-29&sources=task` 返回 `{"instance":"example-instance","rows":[...]}`。rows 沿用 records 记录结构，如数字 id、kind、title、date、time、body 及相应版本字段。只有 task、habit、note、health 可返回记录，空选择或仅选 event、count、finance 返回 `[]`。这是所选来源当日的完整记录集合，可能含正文。任务在 P4 改用任务详情接口。P5–6 新入口见下方各域接口。day 拒绝 knowledge，不将正文写入偏好。配对权限仍按设备检查，图层开关仅控制查询与显示。

### P4 任务接口

沿用同源请求保护与任务权限。本机或已配对设备可操作，未配对共享请求返回 401。示例 ID、实例和版本应替换为当前库回读值。请求体为 JSON，浏览器沿用 `api` 工具与 `X-Daybook` 请求头。

| 读取 | 响应与约束 |
|---|---|
| `GET /api/tasks/unscheduled?instance=example-instance&q=校对&listId=1&priority=3&limit=30` | `{instance,timezone,lists,items,nextCursor}`。只查未完成、未归档、未删除且无执行块的真实任务。有截止仍可入选。按 ID 降序，下一页传非空 `cursor`，默认 50，范围 1–100。搜索与清单、优先级沿用任务筛选。摘要不传正文内容 |
| `GET /api/tasks/17?instance=example-instance` | 原任务详情，含版本、状态、优先级、正文、开始和截止、兼容首段 `timeBlock`、`blockId` 和按 ID 排序的 `timeBlocks` 分段明细。`GET /api/tasks/17/children?instance=example-instance` 返回 `{instance,items}`，每项含 id、title、status、priority、version。`GET /api/tasks/17/repeat` 返回原系列信息 |
| `GET /api/tasks/calendar?from=2028-03-01&until=2028-03-02&instance=example-instance` | 保留原 `items`、`previews` 和快照字段，另有 `blocks`。每段一项，含任务摘要、`blockId`、`primaryBlock`、该段 `timeBlock` 和任务时区 RFC3339 的 `blockStart/blockEnd`。半开窗口最长 42 个自然日 |
| `GET /api/calendar/range?from=2028-03-01&until=2028-03-02&zone=Asia%2FShanghai&sources=task` | `task:17:target` 为开始、`task:17:deadline` 为截止，日期点不占时。首段键 `task:17:block`，其余 `task:17:block:<blockId>`，各自携带 blockId。执行段的 `timeKind=planned`、`allDay=false`、`start/end` 带显示区偏移，`timezone` 为计划时区。`task:17:preview:2` 的 `ordinal=2` 和 sourceId 指向当前真实项，虚拟项只读。`priority` 取 0–3，状态为 pending、doing、done |

`POST /api/tasks/17/time-block` 设置或替换 2028 年 3 月 1 日上海时间 11:00–11:45 的执行安排。开始、结束为整分钟 Unix 秒，须指定有效的具名时区或 UTC，拒绝 Local。时区内自 1900 年起，最晚结束于 9999 年首日零点。

~~~json
{"instance":"example-instance","requestId":"plan-17-1","version":4,"action":"set",
 "timeBlock":{"startAt":1835492400,"endAt":1835495100,"timezone":"Asia/Shanghai"}}
~~~

200 返回任务详情，以下仅摘取有关字段。截止日期和时间仍独立。

~~~json
{"id":17,"version":5,"title":"校对发布说明","status":"todo","priority":3,
 "dueDate":"2028-03-03","dueTime":"17:00",
 "timeBlock":{"startAt":1835492400,"endAt":1835495100,"timezone":"Asia/Shanghai"}}
~~~

同路径取消唯一执行段。成功返回版本 6 的任务，省略 `timeBlock`。多段时 `set`、`clear` 必传正整数 `blockId`，省略返回 409。新增分段用 `action=add` 并传 `timeBlock`，不传 ID。删除首段后旧键指向下一存续段，精确定位应使用 blockId。见[完整接口](../daybook-3-upgrade/17-待办日历与专注.md)。

~~~json
{"instance":"example-instance","requestId":"plan-17-2","version":5,"action":"clear"}
~~~

- `instance`、`version`、`requestId` 必填。输入不合法返回 400，任务删除后提交返回 404，已完成任务、版本或实例不匹配、请求号被其他内容使用返回 409。任务服务沿用 `task_requests`，同号同体且结果版本仍在时回读任务。后续已改动会拒绝旧回执重放。超时、丢响应或 5xx 保留原包重试，明确冲突后核对新版再操作。
- 完成沿用 `POST /api/tasks/17`，提交 `{"instance":"example-instance","requestId":"done-17","version":6,"status":"done"}`。恢复可提交 todo。原回执有 `undoToken` 时调用 `POST /api/tasks/batch` 的 undo 动作。排程自身不签发令牌。
- 点击专注才读 `GET /api/tasks/focus?instance=example-instance`。无活动会话时 `POST /api/tasks/focus`，提交 `{"instance":"example-instance","requestId":"focus-17","version":2,"action":"start","mode":"pomodoro","taskId":17}`。这里使用专注状态的版本，成功核对 `active.taskId` 后跳转。

## 原生日程失败与恢复

- 400 INVALID 为输入错误，RANGE_LIMIT 表示查询超限。外层解析、Guard 等错误可能只有 error。401 按配对流程重新绑定，403 LOCAL_ONLY 表示管理操作限本机，404 NOT_FOUND 表示目标缺失或不可见。
- 409 INSTANCE_CONFLICT 需重新核对库，VERSION_CONFLICT 需保留草稿并重读版本和影响数，DEFAULT_CALENDAR 需先更换默认，REQUEST_CONFLICT 表示该号已用于另一动作或内容。示例为 `{"error":"内容已变更，请重新读取","code":"VERSION_CONFLICT"}`。
- 提交前固定请求号与请求体。408、500、断网或响应丢失时，确认同一实例后原样重试。已提交的同号同内容返回原 id、version 和 replayed=true。对象已变或不可见会提示 refreshRequired=true，应重新读取。旧回执不能覆盖当前详情。成功后刷新失败只重试 GET。禁止套用健康离线队列或换号重复创建。

## Phase 5–6 来源与内容关联

范围与年密度可选 event、task、habit、focus、health、count、note、financeSummary、knowledge。旧 finance 投影与 financeSummary 互斥。仅 range 接受 showAmounts=0 或 1，默认隐藏，显示还需本机和账本未启用隐私。完整的日期、来源键、动作与删除规则见 [07](07-module-integration.md)。

- `GET /api/calendar/range?from=2028-02-29&until=2028-03-01&sources=habit,focus,health,count,financeSummary,note` 按选择返回统一 items。健康摘要不叠加习惯。专注按真实分段投影，开始仍经 tasks/focus，日程启动可带 `"event":{"id":"7","occurrenceId":"single","version":3}`。
- `GET /api/notes/detail?id=12&instance=example-instance` 返回 `{instance,note}`，note 为可编辑完整原件。自动保存走 save。原件删除后 404，实例不符 409。
- `GET /api/calendar/relations?instance=example-instance&id=7&occurrenceId=single` 仅查备忘录，另加 `&knowledge=1` 仅查知识库。可见目标返回 `{instance,relations:[{kind,targetInstance,targetId,title,version}]}`，知识库另含 bookId，version 为当前 revision。
- `GET /api/knowledge/scope` 返回 instanceId 和 userId。凡 knowledge 范围、密度、关联读写都需同实例的 X-KB-Instance。缺失或过期 409 SCOPE_CONFLICT，恢复占用 503。每日记录使用 `GET /api/calendar/range?from=2028-02-29&until=2028-03-01&sources=knowledge`，只读可见元数据。会议记录调用 knowledge/documents/create，携带 scope 两字段、bookId、title、body 和独立请求号。成功后才发关联命令。

`POST /api/calendar/relations/link` 以已有的备忘录与单次日程为例，数字编号在关联命令里使用字符串。

~~~json
{"instance":"example-instance","id":"7","occurrenceId":"single","version":3,"requestId":"bind-12","kind":"note","targetInstance":"example-instance","targetId":"12","targetVersion":2}
~~~

成功回执示例为 `{"instance":"example-instance","id":"7","version":4,"replayed":false,"refreshRequired":false}`。解除调用 `POST /api/calendar/relations/unlink`，改用当前日程 version、目标版本和新请求号。重复实例用原始起始日期。知识库改用 kind=knowledge、知识库实例、文档字符串编号和 revision。失效知识库项仅返回 kind、当前 targetInstance、unavailable=true 和 relationRef，解除改传 relationRef 并省略 targetId、targetVersion。进程重启或日程变更后重新取得失效引用。写入响应丢失时原包重发，禁止换号自动重建原件。

## 扩展接口与实现范围

| 候选接口 | 输入与结果 | 权限与阶段 |
|---|---|---|
| POST `/api/calendar/search`、GET `/api/calendar/analysis` | 范围筛选、稳定游标或日/周统计与完整性。关键词放请求体，搜索无写入 | P7 已实现。仅显式来源，知识库须通过实例校验，金额和正文不参与匹配 |
| POST `/api/calendar/ics/{preview,confirm,export}`、`/api/calendar/feeds/{create,revoke}` | 文件预览、选择导入、按日历导出或撤销。export 返回 text/calendar，使用现有认证头的专用下载封装 | 仅本机的三个 ics 接口已实现。feeds 与独立发布未实施 |
| GET `/api/calendar/ai/model`、POST `/api/calendar/ai/{preview,confirm}` | 读取本机目标、解析或重新校验、确认选择项 | P9 已实现。配置、草稿和业务版本复核见[使用与验收](12-ai-calendar.md) |

扩展来源须先按原域权限、可见性和就绪状态裁剪。键保留来源和角色，例如 task:42:deadline 与 task:42:block。日期点不补造结束时刻，timeKind 区分 planned、deadline、actual、target、business、preview。知识库保留自己的 scope 和独立请求。搜索游标应绑定条件及实例，正文、敏感金额和健康明细不得进入未授权摘要。例外、拆分与回执已原子提交。后续关联变化需纳入同一事务边界。旧业务写入仍走各自服务。

## 高级接口

以下路径相对 `/api/calendar/`。示例中的 `INSTANCE`、日历和日程 ID、版本、渠道、UID 及预览摘要应换成当前服务的真实值。写入成功后重新读取日程或范围。遇到回执未知时按相同请求号和相同请求体重试。版本过期或已有 UID 冲突时重新核对，禁止自动覆盖。

### 提醒与工作时间

`GET reminders?instance=INSTANCE&id=12&occurrenceId=single`，重复实例用原业务日期替换 single。配对端只读 `{instance,version,hasReminders}`。本机增加 `title,series,allDay,timezone,rules,times,channels,history`。times 与规则同序，history 为本次最近 16 条投递，字段为 channel、fireAt、state、attempts。日程详情有规则时带 hasReminders。配对端无权改删启用外发的日程，也不能预览其修改。原 `POST preview` 本机可返回 `reminderTimes`，为预览窗口内首个有效拟议实例按新时间换算的规则触发点，不承诺一定发送。

`POST reminders` 仅本机，沿用父日程版本和 calendar_requests。整组覆盖，`rules:[]` 清除，省略数组会拒绝。最多八条，minute / hour / day 分别最多 43200 / 720 / 30，零代表准时，全天当地钟点默认 09:00。

```json
{"instance":"INSTANCE","requestId":"rules-12-v3","id":"12","occurrenceId":"single","version":3,"rules":[{"value":10,"unit":"minute","clock":"09:00","channel":"email"},{"value":1,"unit":"day","clock":"08:15","channel":"email"}]}
```

成功回执形如 `{"instance":"INSTANCE","id":"12","version":4,"replayed":false}`。`POST preferences` 继续提交完整偏好和版本。workWeek 位 0–6 对应周一至周日，1–127。workStart 与 workEnd 为同日 HH:mm，结束须晚于开始，defaultMinutes 为 1–1440。

### 搜索与时间分析

`POST search` 是只读查询。当前窗口和翻页都重建授权投影，按日期、全天优先、起点和唯一键排序。范围 1–42 个显示日，until 排他。来源必填，逗号分隔，可选 event、task、habit、focus、count、note、health、financeSummary、knowledge。知识库沿用 X-KB-Instance 和原权限守卫。禁止使用旧 finance 明细名或请求显示金额。仅检索投影标题，关键词至多 200 字符。可组合 status、color、priority（0–3）、allDay、recurring。calendarIds 不传表示全部活动日历，空串表示不显示原生日程。

```json
{"instance":"INSTANCE","from":"2028-02-28","until":"2028-03-06","zone":"Asia/Shanghai","sources":"event,task","calendarIds":"1,2","keyword":"评审","allDay":false,"limit":30}
```

返回 `{instance,complete,layers,results:[{key,day,title,source,timeKind,start,clock,status}],next}`。limit 默认 30、上限 100。next 非空时作为 after 续页，游标条目已消失返回 409。分页不冻结数据库，排序发生变化时重新搜索。

`GET analysis?instance=INSTANCE&from=2028-02-28&until=2028-03-06&zone=Asia%2FShanghai&sources=event,task,focus,habit&calendarIds=1,2`。源默认 event,task，只接受这四类，必须选择计划来源。返回范围元信息、任务时区的 reviewToday、days、totals、byCalendar、taskSeconds、taskCount、doneCount、habits、habitDone。每天及 totals 均含 plannedSeconds、busySeconds、conflictSeconds、workSeconds、freeSeconds、focusSeconds。每天另有 date、free 和 conflicts，区间字段 start/end 为带偏移 RFC3339 字符串。未开启专注时前端标明未启用。口径见 [07](07-module-integration.md)。

### 本机文件交换

`POST ics/preview` 不写库。示例采用 UTF-8 文本与排他结束日期。

```json
{"instance":"INSTANCE","calendarId":"1","version":1,"content":"BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:review-2028\r\nSUMMARY:评审\r\nDTSTART;VALUE=DATE:20280229\r\nDTEND;VALUE=DATE:20280301\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"}
```

返回 `{digest,rows:[{uid,title,date,timing,keys,status,reason?}]}`。status 为 new、duplicate、conflict 或 unsupported。`POST ics/confirm` 向原样请求体加入 `{"digest":"预览返回值","requestId":"ics-2028-1","selected":["review-2028"]}` 的三个字段。确认时重新比较目标日历版本、摘要、所选完整系列与 UID，全部成功才提交，返回 `{digest,imported,replayed?}`。

`POST ics/export` 提交 `{"instance":"INSTANCE","calendarIds":["1"],"location":false,"description":false}`，返回 text/calendar，最多 100 个活动日历，默认不含地点、描述、提醒与关联内容。文件上限、规则和拒绝条件见 [验收报告](11-acceptance.md)。原订阅令牌与路由不变。

## Phase 9 本机智能日历

沿用同源、`X-Daybook: 1` 和库实例校验。共享入口即使已配对也返回 403。模型和预览都不缓存到浏览器离线队列。下面的实例、令牌和编号是接口示例，实际调用取自响应。

1. `GET /api/calendar/ai/model?instance=example-instance&zone=Asia%2FShanghai` 返回 `instance`、`model`（提供者、模型、主机和版本）、`modelToken`、`zone`、`taskZone`。仅读取配置，不调用模型。仅日历偏好为 Local 时接受客户端明确时区作为本次显示区。
2. `POST /api/calendar/ai/preview` 发送 `{"instance":"example-instance","modelToken":"目标令牌","text":"每周一九点开例会，共四次"}`。只在这一步向已核对的模型发送文本。
3. 本机修改复用 preview，发送 `{"instance":"example-instance","token":"预览令牌","intent":{"kind":"event","title":"例会","date":"2027-01-04","time":"10:00","duration":45,"frequency":"weekly","weekdays":[1],"count":4}}`。要求原意图类型，重算成功后旧预览不能再提交。
4. 预览公共字段为 `instance/model/zone/taskZone/token/expiresAt/intent/notes/lines/rows`。`notes` 展示假设，`lines` 为只读结果，`rows` 仅为可选业务变更，形如 `[{"id":"1","title":"例会","detail":"…","conflicts":[]}]`。行号只在这一份预览内有效。任务目标、版本、业务命令和配置指纹仅保留在服务端。
5. `POST /api/calendar/ai/confirm` 发送 `{"instance":"example-instance","token":"最新预览令牌","confirmed":true,"selected":["1"]}`。成功返回 `{"instance":"example-instance","ids":["42"],"replayed":false}`。相同选择原包重试返回同一组结果及 `replayed:true`。服务端以票据和行号生成独立领域 requestId。确认不接受正文、模型指令或业务 ID。

非法输入或无可用模型返回 400，无法可靠解析返回 422，版本变化、过期、新冲突或改变已确认选择返回 409。上游错误使用 modelapi 的脱敏状态。预览和模型票据在进程内各限 15 分钟，总计最多 128 项。过期、重启或被淘汰后不重建旧命令，先核实原业务记录。未收到确认回执时，在当前有效会话使用原包重试。
