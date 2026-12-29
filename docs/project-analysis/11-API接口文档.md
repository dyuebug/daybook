# 11 API接口文档

[返回导航](README.md) · [版本与边界](20-分析进度与待确认事项.md)

## 使用约定

以下为同源 HTTP 接口。表格列出常用 GET 和 POST，按实际分派整理，动态段写成 `{id}`。同一路径的不同 action 合并说明。字段示例用于阅读契约，标识和时间须取自当前工作区。

- `/api/` 要求 `X-Daybook: 1`。若提供 Origin，解析后的 Host 必须与请求 Host 相同。本机保护层接受带端口的 localhost 或 127.0.0.1。共享监听还要求 `Authorization: Bearer <配对码>`。不要把真实配对码写进文档、截图或 URL。
- JSON 客户端通常用 GET 读取，带对象时 POST。上传用 FormData，下载按二进制读取。`webapi.Decode` 拒绝未知字段和多份 JSON。成功可以直接返回数组或对象，`webapi.Result` 在成功值为空时补 `{"ok":true}`。
- `GET /calendar/{token}` 使用独立订阅凭据，客户端生成 `.ics` 后缀，服务端去掉该后缀后比对。无需配对头。见 [`backend/internal/ical/feed.go:19`](../../backend/internal/ical/feed.go#L19)。
- 请求头与错误见 [`backend/internal/webapi/access.go:11`](../../backend/internal/webapi/access.go#L11)、[`backend/internal/webapi/json.go:26`](../../backend/internal/webapi/json.go#L26)，浏览器封装见 [`frontend/shared/api.js:33`](../../frontend/shared/api.js#L33)。

### 最小只读探测

```http
GET /api/info HTTP/1.1
Host: 127.0.0.1:8765
X-Daybook: 1
```

先核对 `local` 和 `instance`，再取 `today`、`clock`、`habitToday`、`habitTimezone`。服务端本地日期与个人时区日期可能不同。还返回 `goal`、`habitHealthVersion`、`ledgerPrivacy`、`ledgerPrecision`。分离前端能打开而此请求返回 502 时，应先检查其代理上游。

### 索引范围

以下 6 组共有 **212 个路径模式，230 个 GET 或 POST 组合**。全局日历 26 个路径，记录与健康含倒数日共 22 个路径，任务 24 个，账务 38 个，知识库 96 个，环境与管理 6 个。表内路径可直接搜索。这里不把 HEAD、查询参数变化、不同 action 或日历订阅重复计数。

## 全局日历与智能日历

本组走 [`routes.go:61`](../../backend/routes.go#L61) 的独立前缀，保留 `X-Daybook`、Origin 和共享配对检查。表中 GET 的源码位置指向查询参数白名单或专用处理器，POST 指向命令分派。普通读请求和预览的上下文期限为 10 秒。日历 POST 不附带查询串。

| 方法 | 请求路径 | 分派源码 |
|---|---|---|
| POST | `/api/calendar/ai/confirm` | [calendar_ai.go:181](../../backend/calendar_ai.go#L181) |
| GET | `/api/calendar/ai/model` | [calendar_ai.go:172](../../backend/calendar_ai.go#L172) |
| POST | `/api/calendar/ai/preview` | [calendar_ai.go:174](../../backend/calendar_ai.go#L174) |
| GET | `/api/calendar/analysis` | [calendar_http.go:128](../../backend/calendar_http.go#L128) |
| GET | `/api/calendar/calendars` | [calendar_http.go:122](../../backend/calendar_http.go#L122) |
| POST | `/api/calendar/calendars/archive` | [internal/calendar/service.go:81](../../backend/internal/calendar/service.go#L81) |
| POST | `/api/calendar/calendars/create` | [internal/calendar/service.go:79](../../backend/internal/calendar/service.go#L79) |
| POST | `/api/calendar/calendars/restore` | [internal/calendar/service.go:83](../../backend/internal/calendar/service.go#L83) |
| POST | `/api/calendar/calendars/update` | [internal/calendar/service.go:79](../../backend/internal/calendar/service.go#L79) |
| GET | `/api/calendar/day` | [calendar_http.go:130](../../backend/calendar_http.go#L130) |
| GET | `/api/calendar/density` | [calendar_http.go:129](../../backend/calendar_http.go#L129) |
| POST | `/api/calendar/events/create` | [internal/calendar/service.go:73](../../backend/internal/calendar/service.go#L73) |
| POST | `/api/calendar/events/delete` | [internal/calendar/service.go:75](../../backend/internal/calendar/service.go#L75) |
| GET | `/api/calendar/events/detail` | [calendar_http.go:124](../../backend/calendar_http.go#L124) |
| POST | `/api/calendar/events/update` | [internal/calendar/service.go:73](../../backend/internal/calendar/service.go#L73) |
| POST | `/api/calendar/ics/confirm` | [calendar_ics.go:38](../../backend/calendar_ics.go#L38) |
| POST | `/api/calendar/ics/export` | [calendar_ics.go:50](../../backend/calendar_ics.go#L50) |
| POST | `/api/calendar/ics/preview` | [calendar_ics.go:38](../../backend/calendar_ics.go#L38) |
| GET / POST | `/api/calendar/preferences` | [calendar_http.go:123](../../backend/calendar_http.go#L123)、[internal/calendar/service.go:85](../../backend/internal/calendar/service.go#L85) |
| POST | `/api/calendar/preview` | [calendar_http.go:42](../../backend/calendar_http.go#L42) |
| GET | `/api/calendar/range` | [calendar_http.go:127](../../backend/calendar_http.go#L127) |
| GET | `/api/calendar/relations` | [calendar_http.go:126](../../backend/calendar_http.go#L126) |
| POST | `/api/calendar/relations/link` | [internal/calendar/service.go:77](../../backend/internal/calendar/service.go#L77) |
| POST | `/api/calendar/relations/unlink` | [internal/calendar/service.go:77](../../backend/internal/calendar/service.go#L77) |
| GET / POST | `/api/calendar/reminders` | [calendar_http.go:125](../../backend/calendar_http.go#L125)、[internal/calendar/service.go:87](../../backend/internal/calendar/service.go#L87) |
| POST | `/api/calendar/search` | [calendar_search.go:26](../../backend/calendar_search.go#L26) |

### 先确定查询窗口和返回范围

```http
GET /api/calendar/range?from=2026-12-28&until=2027-01-04&zone=Asia%2FShanghai&sources=event,task,focus HTTP/1.1
Host: 127.0.0.1:8765
X-Daybook: 1
```

这是跨年的 7 天窗口，包含 12 月 28 日，不含 1 月 4 日。普通明细按自然日限制为 1 至 42 天，年度密度单独使用 year。首次读取可不传 instance，之后带回当前值以检测切库。无效、重复和未知参数会被拒绝。见 [`time.go:54`](../../backend/internal/calendar/time.go#L54) 和 [`calendar_http.go:120`](../../backend/calendar_http.go#L120)。

| 接口后缀 | 主要输入 | 应如何消费结果 |
|---|---|---|
| calendars、preferences | 前者可传 includeArchived=1，仅本机可含归档 | 先读 canManage、defaultCalendarId、timezone、工作周与默认时长。服务端仍验证权限 |
| range | from、until、zone、sources、calendarIds、showAmounts | 省略 sources 默认 event，显式空值表示空选择。检查 complete 与 layers，缺失图层不能解释为业务量为零。items 按 key 去重，最多 10,000 条 |
| density、analysis | density 用 year，analysis 用 from/until，两者可选 zone、sources、calendarIds | 年度返回 days 计数。分析默认 event,task，按天和 totals 返回计划、忙碌、重叠、空闲与专注秒数 |
| day | date、sources | 按启用来源读取 task、habit、note 和部分健康记录。knowledge 被拒绝，知识库正文另走本域 |
| events/detail | id，可选 occurrenceId | 详情区分主事件与选中实例 |
| relations | instance、id、occurrenceId，按需带 knowledge=1 | 默认查询备忘录关联，知识库关联另查。见 [`calendar_relations.go:19`](../../backend/calendar_relations.go#L19) |
| reminders | id、occurrenceId，单次日程也传实例键 | 共享端只回实例、版本和是否有提醒。见 [`calendar_reminder.go:11`](../../backend/calendar_reminder.go#L11) |
| search | POST 传 instance、from、until、非空 sources，可加 keyword、priority、status、color、allDay、recurring、limit 和 after | 搜索显示标题等可见字段，拒绝 finance。默认 30，最多 100，下一页把 next 作为 after。旧游标消失需重新查询 |

来源键为 `event,task,habit,focus,count,note,health,knowledge,financeSummary,finance`。两种账务来源互斥。金额需本机、非年度密度、显式 `showAmounts=1` 且账本未启用隐私保护。涉及知识库的读取、搜索与关系操作还需核对 `X-KB-Instance`。见 [`calendar_range.go:91`](../../backend/calendar_range.go#L91)、[`calendar_range.go:145`](../../backend/calendar_range.go#L145)、[`calendar.go:37`](../../backend/internal/finance/calendar.go#L37)、[`api.js:24`](../../frontend/shared/api.js#L24)。

### 原生日程、重复与重放

`POST /api/calendar/events/create` 的全天示例如下。instance 与 calendarId 换成实际读取值，每次新意图使用独立请求号。

```json
{
  "instance": "<当前实例>",
  "requestId": "demo-calendar-001",
  "calendarId": "1",
  "title": "项目评审",
  "allDay": true,
  "startDate": "2027-01-06",
  "endDate": "2027-01-07",
  "busy": true
}
```

1. 全天用排他结束日。定时日程另用 startTime、endTime、timezone，必要时带偏移量。rule 包括 frequency、interval、weekdays、count、until 等字段。重复编辑按 one、following、series 选择作用范围，选中实例用 occurrenceId 定位。拆分后的新段可能得到新的 id 和版本 1。见 [`events.go:54`](../../backend/internal/calendar/events.go#L54)、[`recurrence.go:13`](../../backend/internal/calendar/recurrence.go#L13)。
2. 手动 `preview` 包装 operation（events/create 或 events/update）、command 和可选 visibleCalendarIds。检查 conflicts、checkedUntil、limited、split 与 preservedExceptions。预览本身不提交，确认后再调用原写接口。见 [`preview.go:34`](../../backend/internal/calendar/preview.go#L34)。
3. 命令通用头含 instance、requestId。创建省略 id 和 version，修改用规范正整数字符串 id 及当前正版本，偏好更新不带 id。请求号为 1 至 128 位字母、数字、下划线、点、冒号或短横线。成功回执含 instance、id、version、replayed、refreshRequired。响应丢失时原包重发，若需刷新则重读原件。见 [`service.go:70`](../../backend/internal/calendar/service.go#L70) 和 [`service.go:145`](../../backend/internal/calendar/service.go#L145)。
4. 日历管理、偏好写入和设置提醒限本机。归档需核对 eventCount，默认日历先切换。已配对设备可操作日程和关联，但不能改删带外发提醒的日程。关联命令另看 kind、targetId、targetInstance、targetVersion、relationRef，提醒用 occurrenceId 和 rules。见 [`relations.go:14`](../../backend/internal/calendar/relations.go#L14)、[`reminders.go:129`](../../backend/internal/calendar/reminders.go#L129)。

普通日历错误由 [`calendar_http.go:85`](../../backend/calendar_http.go#L85) 映射为 400 INVALID / RANGE_LIMIT、403 LOCAL_ONLY、404 NOT_FOUND。409 要区分 INSTANCE_CONFLICT、VERSION_CONFLICT、REQUEST_CONFLICT 和 DEFAULT_CALENDAR。中断可返回 408，部分专用接口只返回 error。

### ICS 文件交换

仅本机，POST JSON 封装上限 3 MiB，内容文件另限 1 MiB，操作上下文为 15 秒。preview 传 instance、calendarId、目标日历 version 和 content，得到 digest 与 rows。confirm 保留同一份内容和目标，附 digest、requestId、selected（所选 UID 列表）。导入按组校验，上限 500 组。export 用 instance、calendarIds、location、description，成功返回 `text/calendar` 附件。与公开给订阅客户端的令牌路径分开。见 [`calendar_ics.go:25`](../../backend/calendar_ics.go#L25)、[`import.go:14`](../../backend/internal/ical/import.go#L14)、[`exchange.go:198`](../../backend/internal/calendar/exchange.go#L198)。

### 智能日历的确认协议

| 阶段 | 调用与输入 | 返回和限制 |
|---|---|---|
| 获取模型 | GET ai/model，传 instance 和可选 zone | modelToken、model、zone、taskZone 与 instance。共享入口拒绝 |
| 首次理解 | POST ai/preview 传 instance、modelToken、text | 返回 token、expiresAt、intent、notes、lines 和 rows。只读结果不提交。文本上限 6000 字节 |
| 本机调整 | 再 POST ai/preview，传 instance、token、同类 intent，不混入 text 或 modelToken | 本地重算，使用新预览的 token。换意图重新发起理解 |
| 确认所选 | POST ai/confirm 传 instance、token、confirmed=true、selected | 选 1 至 20 个互不重复的行 ID 字符串。事务内复核并写入，返回 instance、ids、replayed |

模型令牌与预览在本机进程内保存，签发后有效期 15 分钟，最多保留 128 项，满时可能提前淘汰。相同有效 token 与同一选择集合可重取结果，不能改选后复用已提交的凭据。重启、过期或响应不明时先查实际日程和任务。409 常需重做预览，422 表示意图无法接受。模型自身调用至多 25 秒，外层智能日历操作为 35 秒。见 [`calendar_ai.go:72`](../../backend/calendar_ai.go#L72)、[`calendar_ai.go:235`](../../backend/calendar_ai.go#L235)、[`calendar_ai.go:305`](../../backend/calendar_ai.go#L305)、[`calendar_ai.go:65`](../../backend/internal/assistant/calendar_ai.go#L65)。

## 记录与健康

| 方法 | 请求路径 | 分派源码 |
|---|---|---|
| POST | `/api/check` | [records/http.go:106](../../backend/internal/records/http.go#L106) |
| GET | `/api/countdowns` | [records/countdown_http.go:17](../../backend/internal/records/countdown_http.go#L17) |
| POST | `/api/countdowns/categories/delete` | [records/countdown_http.go:57](../../backend/internal/records/countdown_http.go#L57) |
| POST | `/api/countdowns/categories/reorder` | [records/countdown_http.go:62](../../backend/internal/records/countdown_http.go#L62) |
| POST | `/api/countdowns/categories/save` | [records/countdown_http.go:51](../../backend/internal/records/countdown_http.go#L51) |
| POST | `/api/countdowns/delete` | [records/countdown_http.go:57](../../backend/internal/records/countdown_http.go#L57) |
| GET | `/api/countdowns/image` | [records/countdown_http.go:40](../../backend/internal/records/countdown_http.go#L40) |
| POST | `/api/countdowns/milestones` | [records/countdown_http.go:25](../../backend/internal/records/countdown_http.go#L25) |
| POST | `/api/countdowns/milestones/save` | [records/countdown_http.go:31](../../backend/internal/records/countdown_http.go#L31) |
| POST | `/api/countdowns/reorder` | [records/countdown_http.go:62](../../backend/internal/records/countdown_http.go#L62) |
| POST | `/api/countdowns/save` | [records/countdown_http.go:44](../../backend/internal/records/countdown_http.go#L44) |
| POST | `/api/countdowns/work-calendar` | [records/countdown_http.go:19](../../backend/internal/records/countdown_http.go#L19) |
| POST | `/api/delete` | [records/http.go:131](../../backend/internal/records/http.go#L131) |
| GET / POST | `/api/health` | [records/http.go:30](../../backend/internal/records/http.go#L30) |
| GET | `/api/ledger` | [records/http.go:67](../../backend/internal/records/http.go#L67) |
| GET | `/api/list` | [records/http.go:32](../../backend/internal/records/http.go#L32) |
| GET | `/api/metrics` | [records/http.go:65](../../backend/internal/records/http.go#L65) |
| GET | `/api/notes/detail` | [internal/records/http.go:49](../../backend/internal/records/http.go#L49) |
| GET | `/api/note-folders` | [records/http.go:52](../../backend/internal/records/http.go#L52) |
| POST | `/api/note-folders/delete` | [records/http.go:60](../../backend/internal/records/http.go#L60) |
| POST | `/api/note-folders/save` | [records/http.go:54](../../backend/internal/records/http.go#L54) |
| POST | `/api/save` | [records/http.go:69](../../backend/internal/records/http.go#L69) |

`GET /api/list?day=2026-12-25&kind=note` 返回记录数组。筛选还支持 `q`、`offset`、`folderId`、`direction`、`tag`。日期、文件夹和记录类别的匹配以 [`backend/internal/records/query.go:47`](../../backend/internal/records/query.go#L47) 为准。`metrics` 与 `ledger` 接收 `from` 和 `to`。

**分页和日期**　day 必须是有效日期。未指定 kind 时查询选中日相关记录，kind=ledger 按所在月读取。kind=note 按笔记类别筛选，不能把 day 理解为只读当天笔记。非空 kind 的 SQL 使用 LIMIT 51 和 offset，界面每页 50 条，多出的一条可用于判断是否还有下一页。参见 [排序及分页](../../backend/internal/records/query.go#L159) 和 [页面容量](../../frontend/shared/state.js#L34)。

**从日历回查备忘录**　GET `/api/notes/detail` 只接受 id 和 instance 两项，各出现一次。在同一快照检查库实例并读取 note，成功返回 instance 与 note，实例变化为 409，记录已删除为 404。见 [`notes_detail.go:14`](../../backend/internal/records/notes_detail.go#L14)。

**备忘录示例**。先从文件夹列表取得有效 ID，以下假设为 1。向 `POST /api/save` 发送以下对象。

```json
{"kind":"note","date":"2026-12-25","body":"  第一行\n  第二行  ","folderId":1,"pinned":true,"requestId":"create-1"}
```

保存结果有 `id`、`version`、`folderId` 和 `pinned`。同一次创建重试保留 requestId。再次编辑要带返回的 id 和 version。删除备忘录走 `/api/delete` 的 version 分支，旧任务和习惯分别用 taskVersion、habitVersion。`/api/check` 接收 id、date、done，不能同时提供两个业务版本。见 [`backend/notes_test.go:93`](../../backend/notes_test.go#L93)、[`backend/internal/records/http.go:106`](../../backend/internal/records/http.go#L106)。

**健康**。GET 查询涉及 `from/to`、`metric`、`view`、`id`、`offset`、`instance`。POST 校验 instance、requestId，按 action 处理 drink、create、update、delete、read、restore、metric 等。应区分数值 amount、secondary 与时刻 measuredAt、endAt。成功结果可含 `affectedHabits`、`affectedDates`、`replayed`，据此决定刷新范围。修改饮水目标要求本机。见 [`backend/internal/records/health_http.go:36`](../../backend/internal/records/health_http.go#L36)、[`backend/internal/records/health_http.go:296`](../../backend/internal/records/health_http.go#L296)。

**倒数日**。保存事件与保存分类使用不同结构。删除传 id，排序传 ids 数组，里程碑总开关用 enabled。图片走专用读取，避免套用普通 JSON 解码。见 [`backend/internal/records/countdown_http.go:17`](../../backend/internal/records/countdown_http.go#L17)。

## 待办、专注和习惯

| 方法 | 请求路径 | 分派源码 |
|---|---|---|
| GET / POST | `/api/tasks` | [tasks/http.go:67](../../backend/internal/tasks/http.go#L67) |
| POST | `/api/tasks/ai` | [backend/routes.go:65](../../backend/routes.go#L65) |
| GET / POST | `/api/tasks/alerts` | [tasks/http.go:79](../../backend/internal/tasks/http.go#L79) |
| GET / POST | `/api/tasks/awards` | [tasks/http.go:97](../../backend/internal/tasks/http.go#L97) |
| POST | `/api/tasks/batch` | [tasks/http.go:73](../../backend/internal/tasks/http.go#L73) |
| GET | `/api/tasks/unscheduled` | [internal/tasks/http.go:85](../../backend/internal/tasks/http.go#L85) |
| GET | `/api/tasks/{id}/children` | [internal/tasks/http.go:160](../../backend/internal/tasks/http.go#L160) |
| POST | `/api/tasks/{id}/time-block` | [internal/tasks/http.go:225](../../backend/internal/tasks/http.go#L225) |
| GET | `/api/tasks/calendar` | [tasks/http.go:82](../../backend/internal/tasks/http.go#L82) |
| GET / POST | `/api/tasks/catalog` | [tasks/http.go:76](../../backend/internal/tasks/http.go#L76) |
| GET / POST | `/api/tasks/focus` | [tasks/http.go:91](../../backend/internal/tasks/http.go#L91) |
| GET | `/api/tasks/habit-export` | [tasks/http.go:94](../../backend/internal/tasks/http.go#L94) |
| GET | `/api/tasks/habit-report` | [tasks/http.go:94](../../backend/internal/tasks/http.go#L94) |
| GET / POST | `/api/tasks/habits` | [tasks/http.go:100](../../backend/internal/tasks/http.go#L100) |
| GET | `/api/tasks/insights` | [tasks/http.go:106](../../backend/internal/tasks/http.go#L106) |
| GET / POST | `/api/tasks/layout` | [tasks/http.go:88](../../backend/internal/tasks/http.go#L88) |
| GET | `/api/tasks/links` | [tasks/http.go:103](../../backend/internal/tasks/http.go#L103) |
| POST | `/api/tasks/lists` | [tasks/http.go:70](../../backend/internal/tasks/http.go#L70) |
| GET / POST | `/api/tasks/{id}` | [tasks/http.go:114](../../backend/internal/tasks/http.go#L114) |
| GET / POST | `/api/tasks/{id}/alerts` | [tasks/http.go:118](../../backend/internal/tasks/http.go#L118) |
| POST | `/api/tasks/{id}/copy` | [tasks/http.go:118](../../backend/internal/tasks/http.go#L118) |
| POST | `/api/tasks/{id}/delete` | [tasks/http.go:118](../../backend/internal/tasks/http.go#L118) |
| GET / POST | `/api/tasks/{id}/repeat` | [tasks/http.go:118](../../backend/internal/tasks/http.go#L118) |
| POST | `/api/tasks/{id}/restore` | [tasks/http.go:118](../../backend/internal/tasks/http.go#L118) |

`{id}` 只接受十进制正整数的规范写法。GET 集合通常含 items、more、instance，紧凑后续页可省略目录数据。同步标识命中且满足活动范围与首页条件时返回 `unchanged:true` 和时间、快照字段，不要用空数组替换已有列表。见 [`backend/internal/tasks/http.go:305`](../../backend/internal/tasks/http.go#L305)。

| 目的 | 输入与消费规则 | 依据 |
|---|---|---|
| 局部编辑 | POST 单项，传当前 version、instance、requestId 和要改的字段。省略与显式清空有区别 | [`backend/internal/tasks/mutation.go:15`](../../backend/internal/tasks/mutation.go#L15) |
| 重放复制 | 例 `POST /api/tasks/42/copy`，体为 `{"version":4,"requestId":"copy1"}`。仅当对应任务和版本有效时成立。重试应得到同一副本 | [`backend/tasks_api_test.go:93`](../../backend/tasks_api_test.go#L93) |
| 习惯工作区 | GET 可筛 date、view、category、id、compact、notices、offset、instance。写入走同一路径，结果跟随读取范围 | [`backend/internal/tasks/habit_http.go:33`](../../backend/internal/tasks/habit_http.go#L33) |
| 成就与统计 | awards 写操作为 read 或 readAll。habit-export 仍由报告处理器构造数据，HTTP 外层返回 JSON | [`backend/internal/tasks/habit_achievements_http.go:74`](../../backend/internal/tasks/habit_achievements_http.go#L74)、[`backend/internal/tasks/habit_report.go:168`](../../backend/internal/tasks/habit_report.go#L168) |
| 任务 AI | 专用入口先于通用 tasks 分派。本机注入助手，共享不注入。过期的预览要重新生成 | [`backend/internal/tasks/ai_http.go:62`](../../backend/internal/tasks/ai_http.go#L62) |

### 任务排程辅助接口

- GET unscheduled 可传 instance、listId、priority、q、cursor 和 limit（默认 50，范围 1 至 100）。返回 items、lists、timezone、instance、nextCursor。末页游标为空。见 [`time_blocks.go:187`](../../backend/internal/tasks/time_blocks.go#L187)。
- GET {id}/children 只传 instance，检查父项可见性后取直接活动子项。见 [`children.go:10`](../../backend/internal/tasks/children.go#L10)。
- POST {id}/time-block 传 instance、requestId、version、action。set 附 timeBlock，内含严格递增的整分钟 Unix 秒 startAt、endAt 和明确 timezone，不能用 Local。clear 不携带时间块。已完成任务的执行计划只读。该操作保留原任务起止、截止、估时与专注记录。见 [`time_blocks.go:32`](../../backend/internal/tasks/time_blocks.go#L32)。

## 账务

| 方法 | 请求路径 | 分派源码 |
|---|---|---|
| POST | `/api/finance/account/adjust` | [finance/http.go:174](../../backend/internal/finance/http.go#L174) |
| POST | `/api/finance/account/save` | [finance/http.go:168](../../backend/internal/finance/http.go#L168) |
| POST | `/api/finance/advisor` | [backend/routes.go:89](../../backend/routes.go#L89) |
| GET | `/api/finance/backup` | [finance/http.go:273](../../backend/internal/finance/http.go#L273) |
| POST | `/api/finance/batch` | [finance/http.go:137](../../backend/internal/finance/http.go#L137) |
| POST | `/api/finance/budget/delete` | [finance/http.go:198](../../backend/internal/finance/http.go#L198) |
| POST | `/api/finance/budget/save` | [finance/http.go:206](../../backend/internal/finance/http.go#L206) |
| POST | `/api/finance/category/merge` | [finance/http.go:186](../../backend/internal/finance/http.go#L186) |
| POST | `/api/finance/category/save` | [finance/http.go:179](../../backend/internal/finance/http.go#L179) |
| POST | `/api/finance/confirm` | [backend/routes.go:89](../../backend/routes.go#L89) |
| POST | `/api/finance/delete` | [finance/http.go:131](../../backend/internal/finance/http.go#L131) |
| GET | `/api/finance/export` | [finance/http.go:264](../../backend/internal/finance/http.go#L264) |
| POST | `/api/finance/import/commit` | [finance/http.go:248](../../backend/internal/finance/http.go#L248) |
| POST | `/api/finance/import/preview` | [finance/http.go:248](../../backend/internal/finance/http.go#L248) |
| POST | `/api/finance/import/undo` | [finance/http.go:254](../../backend/internal/finance/http.go#L254) |
| POST | `/api/finance/migrate` | [finance/http.go:234](../../backend/internal/finance/http.go#L234) |
| POST | `/api/finance/parse` | [backend/routes.go:89](../../backend/routes.go#L89) |
| GET | `/api/finance/report` | [finance/http.go:124](../../backend/internal/finance/http.go#L124) |
| POST | `/api/finance/restore` | [finance/http.go:131](../../backend/internal/finance/http.go#L131) |
| POST | `/api/finance/restore-backup` | [finance/http.go:282](../../backend/internal/finance/http.go#L282) |
| POST | `/api/finance/rule/delete` | [finance/http.go:198](../../backend/internal/finance/http.go#L198) |
| POST | `/api/finance/rule/save` | [finance/http.go:192](../../backend/internal/finance/http.go#L192) |
| POST | `/api/finance/save` | [finance/http.go:126](../../backend/internal/finance/http.go#L126) |
| GET | `/api/finance/savings` | [finance/http.go:95](../../backend/internal/finance/http.go#L95) |
| GET | `/api/finance/savings/history` | [finance/http.go:98](../../backend/internal/finance/http.go#L98) |
| POST | `/api/finance/savings/move` | [finance/http.go:109](../../backend/internal/finance/http.go#L109) |
| POST | `/api/finance/savings/save` | [finance/http.go:104](../../backend/internal/finance/http.go#L104) |
| POST | `/api/finance/schedule/delete` | [finance/http.go:198](../../backend/internal/finance/http.go#L198) |
| POST | `/api/finance/schedule/save` | [finance/http.go:218](../../backend/internal/finance/http.go#L218) |
| POST | `/api/finance/settings` | [finance/http.go:224](../../backend/internal/finance/http.go#L224) |
| GET | `/api/finance/state` | [finance/http.go:114](../../backend/internal/finance/http.go#L114) |
| GET | `/api/finance/subscriptions` | [finance/http.go:81](../../backend/internal/finance/http.go#L81) |
| POST | `/api/finance/subscriptions/resolve` | [finance/http.go:89](../../backend/internal/finance/http.go#L89) |
| POST | `/api/finance/subscriptions/save` | [finance/http.go:84](../../backend/internal/finance/http.go#L84) |
| POST | `/api/finance/template/delete` | [finance/http.go:198](../../backend/internal/finance/http.go#L198) |
| POST | `/api/finance/template/save` | [finance/http.go:212](../../backend/internal/finance/http.go#L212) |
| GET | `/api/finance/transaction` | [finance/http.go:118](../../backend/internal/finance/http.go#L118) |
| GET | `/api/finance/transactions` | [finance/http.go:116](../../backend/internal/finance/http.go#L116) |

普通财务入口在未就绪时只放行迁移路径。settings、migrate、导入、导出及备份恢复含本机检查。迁移要求明确确认。普通 send 错误可返回 400，不能仅以 403 判别功能权限。见 [`backend/internal/finance/http.go:72`](../../backend/internal/finance/http.go#L72)、[`backend/internal/finance/http.go:224`](../../backend/internal/finance/http.go#L224)。

- 查询单笔使用 id，报表使用 from/to，删除与恢复传 id 和 version。分类合并要区分源 id 与 targetId。
- `parse`、`confirm`、`advisor` 的 POST 由顶层提前转给助手。解析输入为 `{"text":"午餐 25 元"}`，需核对草稿后再确认。确认入口限制 1 至 8 笔新收支，成功返回 count。共享端和本机可用的模型能力需区分。见 [`backend/internal/assistant/draft_http.go:22`](../../backend/internal/assistant/draft_http.go#L22) 与 [`backend/internal/assistant/advisor.go:300`](../../backend/internal/assistant/advisor.go#L300)。

## 知识库

| 方法 | 请求路径 | 分派源码 |
|---|---|---|
| POST | `/api/knowledge/ai/ask` | [knowledge/ai.go:59](../../backend/internal/knowledge/ai.go#L59) |
| GET | `/api/knowledge/ai/document` | [knowledge/ai_documents.go:39](../../backend/internal/knowledge/ai_documents.go#L39) |
| POST | `/api/knowledge/ai/generate` | [knowledge/ai.go:71](../../backend/internal/knowledge/ai.go#L71) |
| GET | `/api/knowledge/ai/policies` | [knowledge/rag_data.go:38](../../backend/internal/knowledge/rag_data.go#L38) |
| POST | `/api/knowledge/ai/policy` | [knowledge/rag_data.go:40](../../backend/internal/knowledge/rag_data.go#L40) |
| POST | `/api/knowledge/ai/retrieve` | [knowledge/ai.go:59](../../backend/internal/knowledge/ai.go#L59) |
| GET / POST | `/api/knowledge/ai/session` | [knowledge/rag_data.go:33](../../backend/internal/knowledge/rag_data.go#L33)、[knowledge/rag_data.go:36](../../backend/internal/knowledge/rag_data.go#L36) |
| GET | `/api/knowledge/ai/sessions` | [knowledge/rag_data.go:31](../../backend/internal/knowledge/rag_data.go#L31) |
| GET / POST | `/api/knowledge/ai/settings` | [knowledge/ai.go:62](../../backend/internal/knowledge/ai.go#L62)、[knowledge/ai.go:64](../../backend/internal/knowledge/ai.go#L64) |
| POST | `/api/knowledge/ai/summary` | [knowledge/ai_documents.go:42](../../backend/internal/knowledge/ai_documents.go#L42) |
| POST | `/api/knowledge/ai/tags` | [knowledge/ai_documents.go:46](../../backend/internal/knowledge/ai_documents.go#L46) |
| POST | `/api/knowledge/ai/template` | [knowledge/ai_documents.go:44](../../backend/internal/knowledge/ai_documents.go#L44) |
| POST | `/api/knowledge/ai/test` | [knowledge/ai.go:68](../../backend/internal/knowledge/ai.go#L68) |
| GET | `/api/knowledge/attachment` | [knowledge/http.go:66](../../backend/internal/knowledge/http.go#L66) |
| GET | `/api/knowledge/attachments` | [knowledge/http.go:64](../../backend/internal/knowledge/http.go#L64) |
| POST | `/api/knowledge/attachments/delete` | [knowledge/http.go:72](../../backend/internal/knowledge/http.go#L72) |
| GET | `/api/knowledge/attachments/file` | [knowledge/http.go:201](../../backend/internal/knowledge/http.go#L201) |
| GET | `/api/knowledge/attachments/refs` | [knowledge/http.go:70](../../backend/internal/knowledge/http.go#L70) |
| POST | `/api/knowledge/attachments/upload` | [knowledge/http.go:198](../../backend/internal/knowledge/http.go#L198) |
| GET | `/api/knowledge/backups` | [knowledge/backup_http.go:201](../../backend/internal/knowledge/backup_http.go#L201) |
| POST | `/api/knowledge/backups/create` | [knowledge/backup_http.go:217](../../backend/internal/knowledge/backup_http.go#L217) |
| POST | `/api/knowledge/backups/delete` | [knowledge/backup_http.go:231](../../backend/internal/knowledge/backup_http.go#L231) |
| GET | `/api/knowledge/backups/download` | [knowledge/backup_http.go:146](../../backend/internal/knowledge/backup_http.go#L146) |
| POST | `/api/knowledge/backups/policy` | [knowledge/backup_http.go:208](../../backend/internal/knowledge/backup_http.go#L208) |
| POST | `/api/knowledge/backups/preview` | [knowledge/backup_http.go:242](../../backend/internal/knowledge/backup_http.go#L242) |
| POST | `/api/knowledge/backups/project` | [knowledge/backup_http.go:219](../../backend/internal/knowledge/backup_http.go#L219) |
| POST | `/api/knowledge/backups/restore` | [knowledge/backup_http.go:242](../../backend/internal/knowledge/backup_http.go#L242) |
| GET | `/api/knowledge/book` | [knowledge/http.go:78](../../backend/internal/knowledge/http.go#L78) |
| GET | `/api/knowledge/books` | [knowledge/http.go:74](../../backend/internal/knowledge/http.go#L74) |
| POST | `/api/knowledge/books/archive` | [knowledge/http.go:54](../../backend/internal/knowledge/http.go#L54) |
| POST | `/api/knowledge/books/delete` | [knowledge/http.go:98](../../backend/internal/knowledge/http.go#L98) |
| POST | `/api/knowledge/books/restore` | [knowledge/http.go:100](../../backend/internal/knowledge/http.go#L100) |
| POST | `/api/knowledge/books/save` | [knowledge/http.go:96](../../backend/internal/knowledge/http.go#L96) |
| GET | `/api/knowledge/daily` | [knowledge/daily.go:76](../../backend/internal/knowledge/daily.go#L76) |
| GET | `/api/knowledge/daily/month` | [knowledge/daily.go:55](../../backend/internal/knowledge/daily.go#L55) |
| POST | `/api/knowledge/daily/open` | [knowledge/daily.go:72](../../backend/internal/knowledge/daily.go#L72) |
| POST | `/api/knowledge/daily/settings` | [knowledge/daily.go:74](../../backend/internal/knowledge/daily.go#L74) |
| GET | `/api/knowledge/document` | [knowledge/http.go:82](../../backend/internal/knowledge/http.go#L82) |
| POST | `/api/knowledge/documents/create` | [knowledge/http.go:104](../../backend/internal/knowledge/http.go#L104) |
| GET | `/api/knowledge/documents/export` | [knowledge/http.go:204](../../backend/internal/knowledge/http.go#L204) |
| POST | `/api/knowledge/documents/restore-version` | [knowledge/http.go:108](../../backend/internal/knowledge/http.go#L108) |
| POST | `/api/knowledge/documents/save` | [knowledge/http.go:106](../../backend/internal/knowledge/http.go#L106) |
| POST | `/api/knowledge/favorites/set` | [knowledge/personal.go:15](../../backend/internal/knowledge/personal.go#L15) |
| POST | `/api/knowledge/folders/create` | [knowledge/http.go:102](../../backend/internal/knowledge/http.go#L102) |
| GET | `/api/knowledge/graph` | [knowledge/http.go:50](../../backend/internal/knowledge/http.go#L50) |
| GET | `/api/knowledge/history` | [knowledge/http.go:84](../../backend/internal/knowledge/http.go#L84) |
| GET | `/api/knowledge/home` | [knowledge/personal.go:11](../../backend/internal/knowledge/personal.go#L11) |
| POST | `/api/knowledge/import/apply` | [knowledge/import_http.go:33](../../backend/internal/knowledge/import_http.go#L33) |
| POST | `/api/knowledge/import/preview` | [knowledge/import_http.go:34](../../backend/internal/knowledge/import_http.go#L34) |
| GET | `/api/knowledge/import/progress` | [knowledge/import_http.go:24](../../backend/internal/knowledge/import_http.go#L24) |
| GET | `/api/knowledge/integrity` | [knowledge/backup_http.go:38](../../backend/internal/knowledge/backup_http.go#L38) |
| GET | `/api/knowledge/links` | [knowledge/links.go:15](../../backend/internal/knowledge/links.go#L15) |
| POST | `/api/knowledge/links/organize` | [knowledge/http.go:48](../../backend/internal/knowledge/http.go#L48) |
| GET | `/api/knowledge/links/search` | [knowledge/links.go:17](../../backend/internal/knowledge/links.go#L17) |
| GET | `/api/knowledge/node` | [knowledge/http.go:80](../../backend/internal/knowledge/http.go#L80) |
| POST | `/api/knowledge/nodes/copy` | [knowledge/http.go:112](../../backend/internal/knowledge/http.go#L112) |
| POST | `/api/knowledge/nodes/delete` | [knowledge/http.go:118](../../backend/internal/knowledge/http.go#L118) |
| POST | `/api/knowledge/nodes/move` | [knowledge/http.go:114](../../backend/internal/knowledge/http.go#L114) |
| POST | `/api/knowledge/nodes/rename` | [knowledge/http.go:110](../../backend/internal/knowledge/http.go#L110) |
| POST | `/api/knowledge/nodes/reorder` | [knowledge/http.go:116](../../backend/internal/knowledge/http.go#L116) |
| POST | `/api/knowledge/nodes/restore` | [knowledge/http.go:120](../../backend/internal/knowledge/http.go#L120) |
| GET | `/api/knowledge/note` | [knowledge/notes.go:41](../../backend/internal/knowledge/notes.go#L41) |
| GET | `/api/knowledge/notes` | [knowledge/notes.go:39](../../backend/internal/knowledge/notes.go#L39) |
| POST | `/api/knowledge/notes/convert` | [knowledge/notes.go:51](../../backend/internal/knowledge/notes.go#L51) |
| POST | `/api/knowledge/notes/delete` | [knowledge/notes.go:47](../../backend/internal/knowledge/notes.go#L47) |
| POST | `/api/knowledge/notes/pin` | [knowledge/notes.go:45](../../backend/internal/knowledge/notes.go#L45) |
| POST | `/api/knowledge/notes/restore` | [knowledge/notes.go:49](../../backend/internal/knowledge/notes.go#L49) |
| POST | `/api/knowledge/notes/save` | [knowledge/notes.go:43](../../backend/internal/knowledge/notes.go#L43) |
| GET | `/api/knowledge/personal` | [knowledge/personal.go:13](../../backend/internal/knowledge/personal.go#L13) |
| POST | `/api/knowledge/pins/reorder` | [knowledge/personal.go:19](../../backend/internal/knowledge/personal.go#L19) |
| POST | `/api/knowledge/pins/set` | [knowledge/personal.go:17](../../backend/internal/knowledge/personal.go#L17) |
| GET | `/api/knowledge/portable` | [knowledge/portable.go:333](../../backend/internal/knowledge/portable.go#L333) |
| GET | `/api/knowledge/portable/tree` | [knowledge/portable.go:328](../../backend/internal/knowledge/portable.go#L328) |
| POST | `/api/knowledge/recent/clear` | [knowledge/personal.go:23](../../backend/internal/knowledge/personal.go#L23) |
| POST | `/api/knowledge/recent/visit` | [knowledge/personal.go:21](../../backend/internal/knowledge/personal.go#L21) |
| GET | `/api/knowledge/recycle` | [knowledge/recycle.go:29](../../backend/internal/knowledge/recycle.go#L29) |
| POST | `/api/knowledge/recycle/impact` | [knowledge/recycle.go:35](../../backend/internal/knowledge/recycle.go#L35) |
| POST | `/api/knowledge/recycle/purge` | [knowledge/recycle.go:37](../../backend/internal/knowledge/recycle.go#L37) |
| POST | `/api/knowledge/recycle/restore` | [knowledge/recycle.go:33](../../backend/internal/knowledge/recycle.go#L33) |
| GET | `/api/knowledge/recycle/view` | [knowledge/recycle.go:31](../../backend/internal/knowledge/recycle.go#L31) |
| GET | `/api/knowledge/scope` | [knowledge/http.go:76](../../backend/internal/knowledge/http.go#L76) |
| GET | `/api/knowledge/search` | [knowledge/discovery.go:23](../../backend/internal/knowledge/discovery.go#L23) |
| POST | `/api/knowledge/search/rebuild` | [knowledge/discovery.go:25](../../backend/internal/knowledge/discovery.go#L25) |
| GET | `/api/knowledge/stats` | [knowledge/http.go:52](../../backend/internal/knowledge/http.go#L52) |
| GET | `/api/knowledge/tags` | [knowledge/discovery.go:13](../../backend/internal/knowledge/discovery.go#L13) |
| POST | `/api/knowledge/tags/delete` | [knowledge/discovery.go:19](../../backend/internal/knowledge/discovery.go#L19) |
| POST | `/api/knowledge/tags/merge` | [knowledge/discovery.go:21](../../backend/internal/knowledge/discovery.go#L21) |
| POST | `/api/knowledge/tags/save` | [knowledge/discovery.go:15](../../backend/internal/knowledge/discovery.go#L15) |
| POST | `/api/knowledge/tags/set` | [knowledge/discovery.go:17](../../backend/internal/knowledge/discovery.go#L17) |
| GET | `/api/knowledge/templates` | [knowledge/http.go:56](../../backend/internal/knowledge/http.go#L56) |
| POST | `/api/knowledge/templates/delete` | [knowledge/http.go:60](../../backend/internal/knowledge/http.go#L60) |
| POST | `/api/knowledge/templates/favorite` | [knowledge/http.go:62](../../backend/internal/knowledge/http.go#L62) |
| POST | `/api/knowledge/templates/save` | [knowledge/http.go:58](../../backend/internal/knowledge/http.go#L58) |
| GET | `/api/knowledge/trash` | [knowledge/http.go:94](../../backend/internal/knowledge/http.go#L94) |
| GET | `/api/knowledge/tree` | [knowledge/http.go:92](../../backend/internal/knowledge/http.go#L92) |
| GET | `/api/knowledge/version` | [knowledge/http.go:86](../../backend/internal/knowledge/http.go#L86) |

### 文档并发和恢复

1. 先 GET scope、books 和 tree，tree 的 bookId 指向知识库。GET document 使用 id。历史版本读取另须 revision。
2. 创建示意 `{"bookId":"<已有书库ID>","title":"原文","body":"初稿"}`。编辑时发送 `{"id":"<文档ID>","revision":1,"title":"修订","body":"新正文"}`，revision 取上一次读取结果。两个请求基于同一修订并发提交，只应有一个成功，见 [`backend/knowledge_test.go:202`](../../backend/knowledge_test.go#L202)。
3. 普通知识库请求绑定 `X-KB-Instance`。错误实例或恢复后遗漏该头的普通 POST 会被拒绝。导入进度有独立快捷读取分支。遇到 SCOPE_CONFLICT 保留草稿，重新确认工作区。参见 [`backend/internal/knowledge/backup_http.go:53`](../../backend/internal/knowledge/backup_http.go#L53)。
4. 备份列表返回 items、policy、local。preview 与 restore 支持已存 id 或上传单个 file，恢复使用预览与确认信息。项目快照与 integrity 检查要求本机，后者可传 `checksum=1`。详见 [`backend/internal/knowledge/backup_http.go:101`](../../backend/internal/knowledge/backup_http.go#L101) 和 [`backend/internal/knowledge/integrity.go:74`](../../backend/internal/knowledge/integrity.go#L74)。

### 传输方式

知识库 ai 子路径要求本机。流式生成使用 `text/event-stream`，客户端累积 delta，收 done 结束，收 error 或缺少完成标识均按失败处理。图片与文件读取、文档导出、备份下载和便携包须按文件处理。附件上传、导入与 JSON 写入有独立边界。见 [`frontend/shared/api.js:82`](../../frontend/shared/api.js#L82)、[`backend/internal/knowledge/import_http.go:24`](../../backend/internal/knowledge/import_http.go#L24)。

## 环境、助手与渠道

| 方法 | 请求路径 | 分派源码 |
|---|---|---|
| GET / POST | `/api/assistant` | [backend/routes.go:120](../../backend/routes.go#L120) |
| GET / POST | `/api/assistant/models` | [backend/routes.go:120](../../backend/routes.go#L120) |
| GET | `/api/info` | [backend/routes.go:106](../../backend/routes.go#L106) |
| POST | `/api/qq/assistant` | [backend/routes.go:126](../../backend/routes.go#L126) |
| POST | `/api/qq/bind` | [backend/routes.go:126](../../backend/routes.go#L126) |
| GET / POST | `/api/settings` | [backend/routes.go:126](../../backend/routes.go#L126) |

除 info 外，本组要求本机。助手主入口按 action 再分登录、连接、模型服务、会话、聊天和文件等操作，见 [`backend/internal/assistant/http.go:100`](../../backend/internal/assistant/http.go#L100)。QQ 绑定有等待和增量展示过程，客户端见 [`frontend/shared/api.js:162`](../../frontend/shared/api.js#L162)。不应把绑定等待等同于一般 JSON 保存。

## 大小限制和错误处理

| 解码路径 | 请求体上限或策略 |
|---|---|
| 通用 webapi.Decode | 默认 128 KiB，助手主 POST 3 MiB，任务 batch 和 layout 各 1 MiB |
| finance.decode | 默认 128 KiB，save 4 MiB，导入预览与提交 12 MiB，restore-backup 86 MiB。见 [`backend/internal/finance/http.go:29`](../../backend/internal/finance/http.go#L29) |
| knowledge.post | 默认 128 KiB，节点与置顶排序 2 MiB，文档创建/保存、速记与模板保存为 6 × maxBody + 128 KiB。正文 maxBody 为 2 MiB，不能把编码余量当成正文额度。见 [`backend/internal/knowledge/http.go:19`](../../backend/internal/knowledge/http.go#L19)、[`backend/internal/knowledge/model.go:14`](../../backend/internal/knowledge/model.go#L14) |

| 观察 | 处理 |
|---|---|
| 400、413 | 复核 JSON 字段、日期、业务条件和大小。不同解码器的超限状态不同 |
| 401、403 | 分别核对配对、来源、请求头与本机权限。外层 Host 拒绝可能返回纯文本 |
| 404、409 | 确认资源是否存在、版本和实例是否变化。知识库还要看 code，例如 TREE_CONFLICT、REVISION_CONFLICT、RESTORE_CONFLICT |
| 408、500、502、503、504 | 区分请求取消、内部错误、代理断连、繁忙和模型超时。写入结果不明时先核对持久化或按现有幂等协议重放 |

## 分析依据

速查表由 [`backend/routes.go:60`](../../backend/routes.go#L60) 与各包的方法分支交叉整理。分支链接定位具体结构或二次分派。任务错误见 [`backend/internal/tasks/http.go:47`](../../backend/internal/tasks/http.go#L47)，知识库错误见 [`backend/internal/knowledge/http.go:151`](../../backend/internal/knowledge/http.go#L151)。这是静态接口索引及重点契约，未逐接口实发，也没有展开每种 action 的全部可选字段。调用点另见 [14-前后端调用关系](14-前后端调用关系.md)。

上一篇 [10-后端服务说明](10-后端服务说明.md) · 下一篇 [12-数据库设计](12-数据库设计.md)
