# 01 · 全局日历现状审计

> 本文保留 Phase 0 的源码审计快照。Phase 1 新增独立后端，旧月历、任务日历和旧订阅继续走原路径。当前实现见[进度](09-progress.md)和[接口](05-api-design.md)。

**结论**　现有全局日历适合看“某天有哪些记录”。任务日历能调整任务起止和截止，ICS 只读发布一部分记录。三个入口各有数据契约。直接把任务日历搬到全局页会改变截止日期，把普通记录列表搬进时间轴又会漏掉跨日和虚拟实例。

审计基线为 `main / c558d9bf09a626dc7df7719a2a907088acf784d7`。最初状态含习惯、健康、冒烟测试和未跟踪的项目分析资料，复核时这些路径已无待提交差异，项目分析文档已被跟踪，变化原因未核实，写文档前 Git 干净。此次未提交、重置或暂存。下文行号均相对于仓库根目录。只读源码结论与[已运行测试](08-test-plan.md)分开。

## 一次进入 #calendar 的调用链

| 步骤 | 当前代码和实际行为 |
|---|---|
| 入口 | `frontend/app/shell.js:11–29` 放置侧栏、顶部搜索/新建和手机底栏。`frontend/shared/state.js:35–53` 的 `s.day/month/rows` 为共享状态。`frontend/app/navigation.js:218–247` 只识别裸 calendar，普通导航重置今天。直接给 calendar 加子路径目前会落回首页。 |
| 窗口 | `frontend/app/navigation.js:23–26,99–110` 的 `render` 递增 sequence，按月首所在周的周一计算 42 格。并行取选中日、首尾均含的 42 天指标、动态页面模块和倒数日，指标末日截到 9998-12-31。 |
| HTTP | `frontend/shared/api.js:143–147` 的 `records/metrics` 调 `GET /api/list?day=…&kind=&offset=0&q=` 和 `GET /api/metrics?from=…&to=…`。`backend/internal/records/http.go:21–66` 的 `ServeWithAccess` 分发。任何一项失败都可能阻止这次组合视图提交。 |
| 通用日查询 | `backend/internal/records/query.go:15–31,45–135` 的 `recordSource/list` 在账本 Ready 后改用真实交易投影，合成偏移 id，另传 financeID 对应的真实编号。未就绪时沿用旧收支。空 kind 读当日全部行和应执行习惯，带 body、金额和部分版本。只有非空 kind 才限 51 条。`kind=note` 是跨日列表，不能拿来替代当日查询。 |
| 范围指标 | `query.go:149–165` 的 `Metrics` 最多 367 个自然日，递归日期配合分类分组。非习惯按记录 date，习惯按计划和 checks 存在性。日查询用个人时区和 `HabitMetUntilSQL`，两者不保证复杂目标的完成口径相同。 |
| 倒数日 | `frontend/pages/countdown/api.js:5–36` 读取 `/api/countdowns`，404 兼容旧分页。`dates.js:94–110` 的 `calendarCounts` 从原日锚定，跳过归档，按窗口展开并保留 occurrenceDate。导航同时移除日记录和指标中的 count，再各合并一次。当前会取全量事件，不能再叠加另一份服务端投影。 |
| 提交与绘制 | `navigation.js:145–148` 在序号有效时设置 s.rows、shell 和视图。`frontend/pages/calendar/calendar.js:14–42,65–105` 的 `cell/details/calendar` 绘制分类圆点、休班、农历、节气、年进度、娱乐运势和当日议程。月格未逐项显示标题。`frontend/shared/record-row.js:22–48` 用 esc 转义记录并生成按数字 id 路由的操作。 |
| 操作与刷新 | `frontend/app/main.js:127–145,158–202,208–235` 按 s.rows.find 查 id，普通标记调 check，受管理习惯跳详情，翻月定位月首。`main.js:359–406` 处理 hash、卸载、可见性、窗口聚焦和 60 秒刷新。序号可拦旧 DOM，普通日历没有自己的请求取消、滚动恢复或编辑生命周期。 |

本地历表范围见 `docs/calendar.md` 与 `frontend/pages/calendar/{almanac,holidays,calendar-data}.js`。农历和节气覆盖 2024–2035，放假调休覆盖 2025–2027。未覆盖年份保留缺资料提示，不自行推断调休。`frontend/pages/home/overview.js` 和 `frontend/pages/stats/statistics.js:7–27` 仍使用原首页、统计路径，不能全局改变 list 或 metrics 的含义。

## 任务日历能复用到哪一步

1. `backend/routes.go:67–70` → `backend/internal/tasks/http.go:82,145–149` → `calendar.go:35–72` 的 `calendarContext`。`GET /api/tasks/calendar?from=…&until=…&instance=…` 只接受 1–42 个自然日的左闭右开区间。instance 有值则核对。单事务返回 instance、snapshot、timezone、today、now、nowUnix、items 和 previews。`http.go:259` 的 workspaceState 是连接相关快照，不能当事件版本。
2. `backend/internal/storage/migrations/003_record_tasks.sql:38` 的 task_meta 关联 records。start_date/time、due_date/time、all_day、estimate_minutes、priority、status、parent_id、series_id、version 已存在。`tasks/dates.go:10–41,75–140,174` 按个人墙钟解释，全天末日包含在内。Legacy 优先截止再开始。`tasks/write.go:180–235` 回写 records 兼容字段。全局旧查询因而不能代表完整任务跨度。
3. `tasks/calendar.go:75–106` 的 calendarScheduled 分支利用 task_by_due 处理双端相交和无截止的起点，排除归档和软删，保留已完成。双端到午夜不再占次日，单点午夜截止仍属于次日。`calendar.go:108–202` 有界展开活动系列的只读预览，按 seriesId 和 ordinal 区分。预览 sourceId 指向当前头项，不能冒充新任务。`calendar.go:202–229` 清空预览正文、跳过已实现的日期并限制预览总量为十万条。
4. `006_record_repeat.sql:2–24` 定义 task_series、task_occurrences。`tasks/repeat.go:135–222` 与 `repeat_dates.go:18–93` 负责计划/完成模式、后继、撤销与提醒继承。完成前的虚拟日期可能变化。不可预写一批任务或套用新日程规则。
5. `frontend/pages/tasks/calendar.js:10–136,236–379` 已有月、周、日、七天列表、清单/标签/完成过滤、待排期、冲突提示和加载取消。`paintQueue` 按未完成且无开始和截止时刻选入，优先级用于排序。只有截止时刻的未安排任务会漏选。`calendar-time.js:9–40`、`calendar-grid.js:20–168`、`calendar-gestures.js:3–108` 可提取周一对齐、月末夹取、分栏、跨日、15 分钟吸附和边缘滚动。单时刻估时或一小时占位不代表真实占用。`calendar.js:78–88` 对超过 42 天的冲突实时复核仅覆盖前 42 天，剩余依赖已加载任务。
6. `calendar-plan.js:145–237` 将拖动结果写成 start/due，清除会清两端且可能关闭提醒。`backend/internal/tasks/schedule_batch.go:54` 也改变日期。`mutation.go:62–186`、`batch.go:42–74`、`undo.go:9–69` 使用 version、task_requests、task_batches 和有限字段的撤销快照。旧单项部分允许省略请求号，批量和重复有更严格要求。30 秒撤销不恢复排期。前端已有不确定结果原请求重试与成功后刷新失败分流。

## 订阅、身份与部署

- `main.go:16` 内嵌 frontend。`cmd/frontend/main.go:38` 与 `internal/site/site.go:13–15` 支持分离版同源转发。`backend/routes.go:38–55` 注册独立 `GET /calendar/{token}` 和受 Guard 保护的 GET/POST /api/。`backend/internal/webapi/access.go:12–34` 检查存在的 Origin 与 Host、X-Daybook 和非本机 Bearer 配对。`/api/info` 在 `routes.go:100–113` 区分服务器今天、习惯个人今天、instance 和账本显示设置。配对不等于本机管理员。
- `backend/internal/ical/feed.go:18–95` 按 prefs.feed 校验可选 .ics 后缀，固定最大记录号与任务时区，每批 128 条。排除收支、习惯、健康、归档倒数日和不可见或无日期任务。`records/record.go:41–47` 对笔记使用类别标题。任务时刻按任务时区，其余按服务端本地时间。读取的是持久记录，未走网页聚合。`ical/ical.go:55–131` 输出稳定 UID、DTSTAMP、SUMMARY、DATE 或 UTC 开始，编码器有 Daily 分支，当前 feed 不填。没有独立日程、结束区间、系列例外和导入。
- `backend/server.go:62,86–98` 打开库并让本机实例启动提醒。`backend/internal/reminders/scheduler.go:55–68,99–178` 在启动和每 20 秒调度，先处理专注、习惯和任务，再检查渠道。旧 deliveries 外键为 records，不能直接使用原生日程 ID。

## 证据取舍

已核对 `README.md`、`docs/architecture.md`、`docs/calendar.md`、`docs/project-analysis/` 的 README 和 01–20 中相关章节，包括 API、数据库、流程、部署、质量、二开与未决事项。仓库无项目级 AGENTS.md，按会话指令执行。项目分析 README 标注较早提交 38732f2。旧 architecture 对收支存储、习惯订阅的介绍与当前 query/feed 有差异，以当前代码为准。数据库装配详见[数据模型](04-data-model.md)，其余业务路径见[联动](07-module-integration.md)。未读取用户数据、配置或实际令牌。
