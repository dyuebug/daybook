# 05 · 日历 API 与集成示例

## Phase 1 已注册接口

单程序和分离版共用 `/api/calendar/` 前缀。下表为相对路径。所有请求都带 `X-Daybook: 1`，浏览器使用同源请求，配对入口另带 `Authorization: Bearer <配对码>`。沿用 Protect、webapi.Guard 和 [App.api](../../backend/routes.go)。旧 `/calendar/{token}` 继续提供原订阅内容，不发布新日程。

| 方法与路径 | 输入 | 结果和权限 |
|---|---|---|
| GET `calendars` | 可选 includeArchived=0 或 1 | 默认列活动日历，仅本机可查归档 |
| GET `preferences` | 无业务参数 | 本机和配对读取偏好及版本 |
| POST `calendars/create`、`calendars/update` | name、color、description、sortOrder，更新加 id、version | 仅本机。只编辑活动日历 |
| POST `calendars/archive`、`calendars/restore` | id、version，归档另带列表中的 eventCount | 仅本机。默认不可归档。归档保留日程，恢复后重新可见 |
| POST `preferences` | version 和完整偏好，不带 id 或 canManage | 仅本机，默认 ID 必须指向活动日历 |
| GET `events/detail` | id，可选 occurrenceId | 本机和配对。取母项和指定实例，归档或软删后不可见 |
| POST `events/create`、`events/update` | 完整可写字段，更新加 id、version 和适用的 scope | 本机和配对。可改期、转换全天或移到另一活动日历，保留 uid |
| POST `events/delete` | id、version 和适用的 scope | 本机和配对。软删并递增版本 |
| GET `range` | 必填 from、until，可选 zone、sources、calendarIds | 本机和配对。当前生产仅注册 event |

GET 可附 `instance` 核对原库，拒绝未知或重复参数。POST 使用 application/json，不接受查询参数或未知字段，最多 128 KiB。写入必带 `instance` 和 `requestId`，前者取自 `GET /api/info` 或日历 GET，后者为 1–128 个英文字母、数字、下划线、点、冒号或连字符。示例中的库实例、请求号、ID、时间和版本请换成实际值。ID 为不带前导零的正十进制字符串，version 为正整数。

### 日历与偏好

`GET /api/calendar/calendars` 在新库本机的响应如下。eventCount 统计未软删母项，一个系列计一条。列表按活动优先、sortOrder、id 排列。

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

`GET /api/calendar/events/detail?id=1` 返回母项。createdAt 和 updatedAt 为 Unix 秒。追加 `&occurrenceId=single` 则另有 occurrence 对象，含该次的 allDay、起止日期、定时字段和 rule。重复项用原时区起始日期查询，如 `occurrenceId=2026-07-22`。不存在的实例返回 404。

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

按修改前的对象确定 scope。单次可省略或传 one。重复项修改或删除必须显式 series，暂不接收 following 或实例级修改。复制请向 create 发送可写字段和新请求号，生成独立 ID 和 UID。下例向 `POST /api/calendar/events/delete` 删除刚才的整组。

~~~json
{"instance":"example-instance","requestId":"event-3","id":"1","version":2,"scope":"series"}
~~~

### 范围与统一展示结构

在上例创建后、更新前请求 `GET /api/calendar/range?from=2026-07-13&until=2026-07-20&zone=Asia%2FShanghai&sources=event&calendarIds=1`。范围左闭右开 1–42 个自然日。省略 zone 用偏好。省略 sources 取 event，显式 `sources=` 关闭全部来源。省略 calendarIds 查活动日历，显式 `calendarIds=` 不查原生日程。列表用英文逗号分隔，最多 256 项，不可重复。当前不接受 task、hideAmounts 或其他未注册筛选。

~~~json
{
  "instance":"example-instance","zone":"Asia/Shanghai","now":"2026-07-14T09:00:00+08:00",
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

定时 start/end 按显示区返回完整 RFC3339 区间，timezone 保留原时区。全天只给 startDate、endDate。跨天只返回一次，客户端切段时保留 key。单次键为 `event:<id>:single`，系列键为 `event:<id>:<YYYY-MM-DD>`。重复项 recurring 为 true，move、resize 为 false。status 为 busy 或 free。范围不带描述和地点。complete 仅表示所选已支持来源完整，超限返回错误。标题按纯文本渲染，capabilities 只辅助展示，服务端重新检查权限。

## 失败与恢复

- 400 INVALID 为输入错误，RANGE_LIMIT 表示查询超限。外层解析、Guard 等错误可能只有 error。401 按配对流程重新绑定，403 LOCAL_ONLY 表示管理操作限本机，404 NOT_FOUND 表示目标缺失或不可见。
- 409 INSTANCE_CONFLICT 需重新核对库，VERSION_CONFLICT 需保留草稿并重读版本和影响数，DEFAULT_CALENDAR 需先更换默认，REQUEST_CONFLICT 表示该号已用于另一动作或内容。示例为 `{"error":"内容已变更，请重新读取","code":"VERSION_CONFLICT"}`。
- 提交前固定请求号与请求体。408、500、断网或响应丢失时，确认同一实例后原样重试。已提交的同号同内容返回原 id、version 和 replayed=true。对象已变或不可见会提示 refreshRequired=true，应重新读取。旧回执不能覆盖当前详情。成功后刷新失败只重试 GET。禁止套用健康离线队列或换号重复创建。

## 后续设计，未注册

| 候选接口 | 输入与结果 | 权限与阶段 |
|---|---|---|
| GET `/api/calendar/density` | year、zone、同一来源过滤，仅返回日计数和重要日标记 | P2 年视图，不返回标题、金额、描述或文档 |
| POST `/api/calendar/preview` | 只读验证候选、来源版本、冲突、拆分和影响范围。返回 warnings 与影响摘要 | P3。冲突可带确认继续，不能覆盖版本冲突 |
| GET `/api/tasks/unscheduled`、POST `/api/tasks/{id}/time-block` | 清单、优先级、搜索、游标，或 set/clear、实际区间、version、instance、requestId | P4 两个工作区共用 tasks.route 和命令，不写 due |
| GET `/api/notes/detail`、GET `/api/knowledge/daily/range` | 按 note id 取单条完整可编辑记录。知识库独立按窗口返回 date、bookId、nodeId、title 及合法 scope | P6 各归原服务，先复核已有等价端点。知识库必须沿 knowledge 路径 |
| POST `/api/calendar/search`、GET `/api/calendar/analysis` | 范围筛选、稳定游标或日/周统计与完整性。关键词放请求体，搜索无写入 | P7，敏感层不读不搜。知识库单独查询合并 |
| POST `/api/calendar/ics/{preview,confirm,export}`、`/api/calendar/feeds/{create,revoke}` | 文件预览、选择导入、按日历导出或撤销。export 返回 text/calendar，使用现有认证头的专用下载封装 | P7 建议仅本机。GET `/calendar/events/{token}` 独立发布 |
| POST `/api/calendar/ai/{preview,confirm}` | 输入意图和必要时间上下文，预览结构化草稿。确认核对草稿、当前版本、模型配置和冲突后派发正式命令 | P9 仅本机，无直接模型写入口 |

扩展来源须先按原域权限、可见性和就绪状态裁剪。键保留来源和角色，例如 task:42:deadline 与 task:42:block。日期点不补造结束时刻，timeKind 区分 planned、deadline、actual、target、business、preview。知识库保留自己的 scope 和独立请求。搜索游标应绑定条件及实例，正文、敏感金额和健康明细不得进入未授权摘要。P3 的例外、拆分及关联变化需与母项版本和回执原子提交。旧业务写入仍走各自服务。
