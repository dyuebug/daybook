# 03 · 架构与文件变更地图

**Phase 1–4 已实现原生后端、工作区、日程交互和任务联动。**　使用 go.mod 声明的 Go 1.24.0 和 modernc.org/sqlite v1.38.2。沿用原生模块、CSS、embed、同源 HTTP 和 Playwright。无需新依赖、常驻 Node 进程或 CDN。

## P1–P4 运行路径

单程序和分离版共用 `App.api → calendarHTTP`。GET 在同一只读事务中绑定实例并读快照。范围查询先按白名单选择来源，`calendarSources` 注册 `event,task,habit,count,note,health,finance`，省略来源时仍只取 event。各 reader 接收同一个 tx、入口权限、自然日窗口与日历过滤，返回只依赖已读数据的投影函数。释放连接后再展开、按来源检查键前缀、去重，按展示日、全天优先、精确起点和键排序。详情在同一快照内按原键定位实例和例外。失败返回错误，不把缺失数据解释为无冲突。

POST preview 只读验证目标和例外映射，取候选后在事务外展开冲突。其他 POST 经过 Guard 后由 `calendar.Write` 负责动作授权、实例、指纹、版本、校验和事务。没有写入其他业务表。`internal/calendarschema` 供 storage 和备份 CLI 共用检查，不执行升级。经典页仍调用原 API。工作区按需读 `range` 或 `density`，用户点开原记录时才按单日、单来源读 `day`。日期点与密度详见[接口](05-api-design.md)。

`navigation.js` 在原有 shell 挂载 `mountCalendar`。`workspace.js` 负责路由、实例、请求、折叠和卸载，`panels.js` 组合工具栏、左侧选择和右侧历书。`range.js` 复用任务日期函数并维护一个可见窗口，`layout.js` 按日期切段、按周排带、给重叠时段分列。`views.js` 共享条目渲染与时间轴，视图不负责网络。`editor.js` 单独管理原生弹窗、版本与重试。`main.js` 保留旧记录分发、焦点和定时刷新。换层清空当前条目，换请求取消旧 GET，退出解绑监听并移除弹窗。

`backend/calendar_tasks.go` 在同一读事务中取开始、截止、执行块与任务域重复预览。任务预览在事务内展开，年视图通过 `CalendarPreviewDays` 和 `TimeBlockSpans` 取计数与端点。释放连接后按显示时区切段和合并。Daybook 3.0 Phase 10 起按任务 ID 和 blockId 区分各段，精确排程、忙闲分析和年密度均读取 task_segments，候选按兼容表排除已有分段的任务。任务详情通过任务 ID 单读，旧 `calendar/day` 保留兼容日期语义。待安排查询与主窗口分别取消过期请求。`tasks/time-block.js` 供两个工作区共用，任务完成、撤销和启动关联专注继续走任务接口。新增样式由 `index.html` 与 `tasks.css` 引入，`habit-sw.js` 外壳版本在 P4 为 v6，Daybook 3.0 Phase 10 为 v30。业务请求和离线队列规则不变。

## 目标读写边界（含后续阶段）

~~~text
#calendar → 独立工作区 → shared/api.js → webapi.Guard → backend.App.api
                                                  ├ calendar 原生读写
                                                  ├ 范围编排 → 任务/记录/账本只读适配
                                                  └ 原域命令 → 各自服务
知识库每日记录 → shared/api.js 的 knowledge/ 分支 → ServeKnowledge → 同屏合并
本地节假日、农历、历书 → 可见日期补充
本机 reminders.Run → Dispatch → 日程到期适配 → 既有渠道
旧 /calendar/{token} → 原 ServeFeed
新 /calendar/events/{token} → 独立白名单 → 原生日程读取 → ICS 编码
~~~

**包方向**　`backend` 负责装配和跨域读取。`internal/calendar` 只负责原生日历、规则、版本和投递候选，不反向导入 backend、tasks、records、finance、reminders 或 ical。各域的查询返回本域小型结构，在 backend 映射为统一 DTO。tasks 不依赖日历工作区，专注关联由装配层注入只读目标校验函数。reminders 可以消费 calendar 的候选。storage 管迁移，不从领域模块回调 Open。现有 `storage/sqlite.go:11` 已导入 finance，finance 适配器不得反向引入 storage。`records/query.go:9–11` 已依赖 tasks，不让 tasks 反向调用 records。

**一次范围读取**　校验入口、实例、自然日上限和来源白名单 → 过滤关闭/不可用层 → 同一短读事务中依次读取所需原生行及紧凑业务字段 → 关闭游标并释放连接 → 有界展开、裁剪、排序、去重 → 合并本地历表和有独立实例的知识库结果。任务真项与预览在同一任务快照计算。可独立降级的层返回状态，不吞掉身份失效、取消和数据库错误。知识库走独立请求，不能声称各请求具有全局原子快照。

`backend/internal/storage/sqlite.go:229–248,269–290` 限制单连接。事务内统一传 tx 或只读接口，禁止在 scan 中另查或持 tx 调用会 db.Begin 的服务。严禁并发等待同一连接、逐日 HTTP、逐条详情、持游标发网络。使用请求 context，中止过期范围。别用全部历史读出后前端筛选。初期仅内存保存当前范围，键含实例、权限、时区、日期、过滤、图层及金额策略。写入、切换实例、退出配对和跨日均失效。没有长期投影缓存和双向同步。

**写路径**　前端按 source 和 capability 选择命令。原生日程走 calendar，任务排程及专注走 tasks，打卡和健康走原接口，备忘录用 writingSession，知识库保留 scope/revision，账务进入原编辑器。后端独立校验。跨域“创建再关联”先取原服务的确定回执，第二步失败显示已创建的对象并仅重试关联。专注启动例外，因活动会话唯一，必须在创建事务内绑定真实 session_id。

## 按阶段变更文件

以下路径均为仓库相对路径，花括号表示同目录各文件。P1–P4 列实际文件，P5 起为候选。测试和专项脚本见[验证记录](08-test-plan.md)。

| 阶段 | 现有文件修改点 | 新增或拟新增文件 |
|---|---|---|
| P1 | `backend/routes.go` 在通用 records 之前分发，`backend/internal/storage/sqlite.go` 显式装配，`cmd/daybook-backup/inspect.go` 纳入新域 | `backend/calendar_http.go`、`backend/calendar_range.go`、`backend/internal/calendar/{service,calendars,events,time,recurrence,query}.go`、`internal/calendarschema/check.go`、`backend/internal/storage/calendar.go`、`migrations/001_calendar.sql`（位于 storage 下） |
| P2 | `frontend/app/{navigation,main}.js`、`frontend/index.html`、`frontend/pages/{calendar/calendar,countdown/page}.js`、`backend/calendar_{http,range}.go`、`backend/internal/calendar/{time,query}.go`、`backend/internal/records/query.go` | `frontend/pages/calendar/{workspace,panels,range,layout,views,editor}.js` 和 `{workspace,views,editor}.css`、`backend/calendar_points.go`、`backend/calendar_workspace_test.go` |
| P3 | `backend/calendar_{http,range}.go`、`backend/internal/calendar/{events,query,recurrence,service}.go`、`backend/internal/storage/calendar.go`、`internal/calendarschema/check.go`、`cmd/daybook-backup/inspect.go`、`frontend/pages/calendar/{workspace,views,layout,editor}.js` 与配套样式 | `frontend/pages/calendar/{editor-rule,gesture-time,gestures}.js`、`backend/internal/calendar/{exceptions,preview}.go`、`backend/internal/storage/migrations/002_calendar_recurrence.sql` |
| P4 | `backend/internal/tasks/{http,calendar,mutation,model,query,write}.go`、`storage/sqlite.go`、备份 CLI、全局和待办日历、待办详情 | `backend/calendar_tasks.go`、`backend/internal/tasks/{time_blocks,children}.go`、`012_record_task_blocks.sql`、`frontend/pages/calendar/{task-panel,task-detail}.js`、`frontend/pages/tasks/time-block.js` 与配套样式 |
| P5 | `backend/internal/tasks/{focus_http,habit,insight_focus}.go`、`frontend/pages/tasks/{habits,focus,efficiency}.js`、`frontend/app/main.js`、`frontend/shared/habit-data.js`。复用 countdate，不改农历表 | `backend/internal/tasks/calendar_activity.go`、`backend/internal/records/calendar_activity.go`、`003_calendar_focus.sql`、`frontend/pages/calendar/activity.js` |
| P6 | `backend/internal/records/http.go`、`backend/internal/knowledge/http.go` 与 daily.go、`frontend/pages/ledger/ledger.js`、`frontend/app/main.js` 复用 note 编辑入口 | `backend/internal/finance/calendar.go`、`backend/internal/records/calendar_notes.go`、`004_calendar_relations.sql`、`frontend/pages/calendar/relations.js` |
| P7 | `backend/internal/reminders/scheduler.go`、`backend/routes.go`、`frontend/pages/settings/channels.js`，保留旧 feed 行为 | `backend/internal/reminders/calendar.go`、`backend/internal/ical/{events,import}.go`、`backend/internal/calendar/{reminders,analysis}.go`、`005_calendar_delivery.sql`、`frontend/pages/calendar/{search,review,exchange}.js` |
| P8 | `frontend/pages/calendar/calendar.css`、`frontend/app/responsive.css`、`tools/{smoke,ledger-smoke,countdown-smoke}.cjs`，检查分离反代与 embed | `frontend/pages/calendar/mobile.js`、`tools/calendar-mobile-smoke.cjs` |
| P9 | `backend/routes.go` 仅本机持有短期预览。复用 assistant 配置和 modelapi，模型时限最多 25 秒，HTTP 操作最多 35 秒 | `backend/calendar_ai*.go`、`backend/internal/{assistant,tasks}/calendar_ai*.go`、`frontend/pages/calendar/assistant.js`、`tools/calendar-ai-smoke.cjs` |

SQL 简写均在 `backend/internal/storage/migrations/`。每阶段同步增加同包 *_test.go、tools 单测与浏览器断言，见[验证计划](08-test-plan.md)。`shared/state.js` 保留 meta 和旧状态，不扩展 s.rows 为多域容器。`shared/api.js` 已接受 signal，优先包装复用。`app/dialog.js`、`shared/forms.js`、`shared/ui.js` 先复用，只有通用契约确需变动才改。首页、统计、旧订阅、知识库正文编辑、健康离线存储与通知发送器不做大规模重构。

## 切换方式

先落可独立测试的原生 API。P2 以旧页作为缺失新接口时的兼容入口，按已接入的来源逐个切换。同一来源同一帧只选一条路径。旧月历仍可单独返回，明确其原有隐私范围，不能把旧 list/metrics 当作敏感层关闭后的后台数据源。若后续来源未就绪，保留显式旧月历入口和原模块入口，新工作区不显示无效操作。依本轮要求 P2 已默认启用工作区，旧月历在 `#calendar/classic`，P5–6 继续核对各域语义。回退按[迁移边界](04-data-model.md)执行。
