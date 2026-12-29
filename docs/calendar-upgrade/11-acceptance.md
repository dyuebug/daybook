# 11 · Daybook 日历 Phase 7–8 最终验收

2026-12-29 · 基线 `9bef6c2` · Windows / Edge / SQLite · 本地工作树

**结论**　Phase 7 约定能力已通过专项验证，Phase 8 两种部署的本地验收通过。最终运行两套全业务回归、28 组日历浏览器回归、179 项 Node 测试、全仓 Go 测试和 vet、定向竞态检测。未接触正式数据，未发布或替换原程序。第三方投递、客户端互操作与真机仍待验证。

## 1. 已实现功能清单

| 能力 | 交付与证据 |
|---|---|
| 后台调度、多提醒、重复、改期与去重 | [调度](../../backend/internal/reminders/calendar.go)与旧记录并行，接原渠道。每个日程或系列最多八条，支持准时、分钟、小时、自然日和全天钟点。单次改期按新时刻，原键标识不变。取消、删除、归档与渠道移除都会核对待发。领取租约、回写校验及同号重试均有测试 |
| 范围搜索和业务来源筛选 | [搜索](../../backend/calendar_search.go)按可见来源、日期、日历、标题、优先级、颜色、状态、全天与重复查询。按键续页并定位最新实例。财务只搜脱敏摘要，知识库验证实例，正文不参与匹配 |
| 空闲、冲突和工作时间 | 本机可设置星期、起止和默认时长。[分析](../../backend/calendar_analysis.go)以实际秒裁剪跨日和夏令时，合并忙碌区间并识别冲突。隐藏日历不参与所选范围分析 |
| 时间分类、计划与实际、效率复盘 | 日程按所属日历归类，任务只计执行块，截止、开始和预览不占时间。实际专注单列，跨日按有效段切开。相关任务按真实 ID 去重，周习惯按周去重。复盘跳转指定历史日期 |
| 旧 ICS 与文件交换 | 旧订阅仍走原入口，验证新建原生日程没有进入旧 feed。本机 [ICS 导入导出](../../backend/calendar_ics.go) 支持预览、按 UID 选完整系列、确认、回执重放和受限下载。默认不含地点、说明、关联内容或提醒 |

## 2. 部分实现功能与支持范围

- ICS 限 UTF-8 文件 1 MiB、展开单行 128 KiB、500 个 UID、1000 个 VEVENT、例外校验展开预算 65536。导出最多选 100 个活动日历。支持全天 DATE、分钟精度定时、UTC 或可识别的 IANA TZID 输入、日周月年、INTERVAL、周 BYDAY、COUNT/UNTIL、匹配原键的 EXDATE 与 RECURRENCE-ID。单次定时导出 UTC。非 UTC 定时重复系列不能可靠附带 VTIMEZONE，导出会明确拒绝。跨日历母项与例外须全选。
- 不接受内嵌 VTIMEZONE、自定义时区、浮动时间、外部附件、闹钟和超出白名单的规则。无法可靠表达的组或文件会拒绝，不自动转平、不覆盖冲突。
- 提醒规则按系列维护，单次改期或取消影响本次投递。提案确认展示预览窗口首个有效拟议实例的触发点。每次范围查询至多 42 日及 10000 个投影，搜索每页默认 30、最多 100。计划与实际按所选时段比较，不计算逐任务工时归因。原生日程保存预览专查日程，含待办执行块的冲突在时间分析查看。

## 3. 未实现功能及原因

没有新建公开订阅凭据、外部双向同步或邀请流程。当前请求限定旧订阅兼容和本机文件交换，新增发布授权仍属 [D6 建议](10-decisions-and-risks.md)。没有为单个例外增设独立提醒规则，按原系列统一维护。没有独立常驻守护程序或新的离线写队列。按要求止于 Phase 8，没有开发 AI 功能。

## 4. 修改文件清单

按基线和本次工作树核对，共 61 个文件，其中新增 26 个。下表为目录及相对文件名，包含本报告。忽略的测试截图、临时程序和测试库未计入。

| 目录 | 文件 |
|---|---|
| `backend` | `calendar_analysis.go`（新增）、`calendar_analysis_test.go`（新增）、`calendar_finance_test.go`、`calendar_focus_test.go`、`calendar_health_test.go`、`calendar_http.go`、`calendar_ics.go`（新增）、`calendar_ics_test.go`（新增）、`calendar_range.go`、`calendar_relations_knowledge_test.go`、`calendar_reminder.go`（新增）、`calendar_reminder_test.go`（新增）、`calendar_search.go`（新增） |
| `backend/internal/calendar` | `exchange.go`（新增）、`preview.go`、`query.go`、`reminders.go`（新增）、`service.go`、`time.go` |
| `backend/internal/ical` | `exchange_test.go`（新增）、`export.go`（新增）、`import.go`（新增） |
| `backend/internal/reminders` | `calendar.go`（新增）、`calendar_test.go`（新增）、`scheduler.go` |
| `backend/internal/storage` | `backup_cli_test.go`、`calendar.go`、`calendar_test.go` |
| `backend/internal/storage/migrations` | `005_calendar_reminders.sql`（新增） |
| `cmd/daybook-backup` | `inspect.go` |
| `docs/calendar-upgrade` | `04-data-model.md`、`05-api-design.md`、`06-ui-interactions.md`、`07-module-integration.md`、`08-test-plan.md`、`09-progress.md`、`10-decisions-and-risks.md`、`11-acceptance.md`（新增） |
| `frontend/app` | `main.js`、`navigation.js` |
| `frontend` | `habit-sw.js`、`index.html` |
| `frontend/pages/calendar` | `editor.js`、`exchange.css`（新增）、`exchange.js`（新增）、`panels.js`、`planning.css`（新增）、`planning.js`（新增）、`reminders.css`（新增）、`reminders.js`（新增）、`source-dialog.js`、`workspace.js` |
| `frontend/pages/stats` | `insights.js` |
| `frontend/pages/tasks` | `efficiency.js` |
| `frontend/shared` | `api.js` |
| `internal/calendarschema` | `check.go` |
| `tools` | `calendar-exchange.cjs`（新增）、`calendar-mobile.cjs`（新增）、`calendar-planning.cjs`（新增）、`calendar-reminders.cjs`（新增）、`calendar-workspace-smoke.cjs` |

## 5. 数据库升级说明

日历迁移 v4 → v5，任务仍为 v10，静态外壳 v9 → v10。原迁移事务创建 `calendar_event_reminders`、`calendar_deliveries`、唯一索引、队列索引和两个渠道触发器。旧日程无自动外发，原任务日期、执行块、日程、历史与关联不回填。重连渠道会停用相应规则，需本机重新确认。

[表结构与恢复说明](04-data-model.md#v5-实际升级与撤回边界)　使用匹配版本 CLI 先备份并校验。恢复原快照不会主动升级，首次新版启动才迁移。回退需原程序和升级前完整快照，注意单独保留升级后写入。切勿手工降版本。

## 6. 新增 API

| 方法 | 相对 `/api/calendar/` 路径 | 权限与响应 |
|---|---|---|
| GET | `reminders` | 按 ID 与 occurrenceId 查询。本机含规则、触发点、渠道和历史，配对只含 instance、version、hasReminders |
| POST | `reminders` | 本机完整替换，空数组清除。父日程版本和 requestId 同事务校验 |
| POST | `search` | 只读，明确选择来源。返回 results、next、complete、layers、instance |
| GET | `analysis` | 只读，返回 days、totals、分类、任务与习惯统计、复盘截止日 |
| POST | `ics/preview`、`ics/confirm`、`ics/export` | 仅本机。依次返回分组与摘要、确认回执、text/calendar 文件 |

原 `events/detail`、`range`、`preview` 增加提醒标识、能力裁剪或触发时间提示。工作时间使用原 `preferences`。完整请求与响应见 [API 示例](05-api-design.md#高级接口)。

## 7. 已运行测试和实际结果

按 [复现命令](08-test-plan.md#phase-7-和-phase-8-实际执行)执行。只使用隔离目录和随机回环端口，外部通知与模型按原有工具隔离。Edge 自动操作真实页面，测试记录由 API 或测试夹具写入临时库。

| 检查 | 结果 |
|---|---|
| Phase 7 专项 | storage、reminders、calendar、ical、backend 五包筛选通过。日历 Node 31/31。单程序 planning、reminders、exchange 通过后进入 Phase 8 |
| Go 全仓 | `go test -count=1 -timeout=300s ./...`、`go vet ./...` 退出 0。17 个包有用例，7 个包无独立测试文件。CLI 由存储测试实调 |
| 定向竞态 | `-race` 在 backend、calendar、ical、reminders、storage 五包通过。补充健康、财务、知识库隐私断言后再次全仓、vet 和定向竞态通过 |
| Node | tools 下全部 *.test.mjs，179 通过、0 失败、0 跳过 |
| 全业务 Edge | `tools/smoke.cjs` 单程序、分离版均退出 0，修复后重新构建并再次通过。最终截图在 artifacts/smoke-oM0qZy 与 artifacts/smoke-Gk5KEA。首页、经典日历、搜索、设置、五种模拟通知渠道、备忘录写作、个人记账、待办工作区和任务日历、习惯、专注、复盘、重新加载及移动端均有覆盖 |
| 日历 Edge | 最终两种部署各运行 workspace、interactions、tasks、habit、focus、health、count、finance、note、knowledge、planning、exchange、reminders、mobile，合计 28/28 通过 |
| 习惯与健康 | 独立运行 habit-upgrade 两次，另运行 habit-report、habit-mobile、habit-home、health-integration、habit-offline、habit-offline-day、habit-sync-panel、habit-sync-audit、habit-export、habit-mood-timer、habit-appearance、habit-legacy，14 次均退出 0。覆盖统计、历史、健康关联、离线跨日和冲突重放。旧 v9 外壳升级至 v10，故障清单回退后 500 mL 只同步一次 |
| 知识库 | knowledge-smoke、knowledge-mobile-smoke、knowledge-save-smoke 均退出 0。覆盖中文组词、断网重试、双标签版本冲突、草稿恢复和移动布局。日历专项另外覆盖换库、失效关联和 revision |
| 倒数日 | countdown、countdown-milestones、countdown-time-grid、countdown-workdays 四个独立 smoke 脚本退出 0。验证生日、里程碑、闰日、午夜、工作日、懒渲染和重进 |
| 权限与数据 | 真实 HTTP 路由含本机、未配对 401、配对限制 403、实例及版本 409，含 TLS 配对测试。搜索不得返回金额、交易私密名称、药名、隐藏体重、知识库正文，缺少或过期知识库实例拒绝。读前后账本一致，自动记账未过账 |
| 迁移与历史 | 空库、重复启动、损坏及未来版本拒绝、失败回滚、WAL 备份通过。`9bef6c2` 程序创建上海时区跨年日程，旧 CLI 备份经新 CLI 校验恢复仍为 v4，新后端两次启动至 v5，原请求重放仍一条日程、一份回执、零规则和投递，完整性与外键检查通过。`41918fa` 旧任务 v7 到 v10 保留历史 |

### 发现与修复

1. 触控回归在日历搜索内按 Ctrl+K 实际复现双弹窗。全局快捷键守卫已覆盖整个工作区的已打开对话框。保留失败复现和原断言，验证关闭后仍能全局查找真实任务。
2. 配对端对启用提醒的日程仍收到可拖动标记。按候选 ID 一次查询裁剪编辑、移动、缩放、删除能力。预览与真实写入分别拒绝，权限接口测试通过。
3. 改期提示只说明会重算。现在复用服务端提醒规则，在预览展示带偏移的触发点。浏览器确认预览不写、保存后新时刻可回读、手机重载可清空规则。
4. 首次新增 DST 测试错误地直接初始化嵌入字段，已改用实际偏好结构。现有有效断言未删减。升级故障注入时出现预期资源请求中断，知识库测试出现 Node SQLite 实验性提示。对应脚本均通过。

## 8. 未执行测试

未使用正式用户库、生产服务、真实通知收件人或外部模型。未做实体 Android、iOS、WebView、Safari 或 Firefox 验证，未在真实局域网设备配对，未将 ICS 交给外部日历客户端导入。未执行全仓竞态、大规模压力、持续数日的跨重启投递和所有可选脚本的穷举。

## 9. 桌面与移动端验证结果

双部署均通过 1920×1080、1440×900、1366×768、1024×768、768×1024、390×844、360×800。桌面检查月、周、日、三日、四日、年和列表，覆盖滚动、长标题、重叠、跨月拖入、缩放、日期导航及延迟旧响应。任务回归覆盖拖动后回读、双向定位、截止不变、专注、完成和撤销。

Edge 触控模拟补测 360×800 → 800×360 → 390×844。连续进出三次后仅一份对话框，单次搜索和保存各一个请求。切换横竖屏后能定位、编辑、拒绝放弃草稿、保存并刷新回读，旧订阅不含原生日程。移动专项记录的页面与控制台错误为零。独立习惯和知识库另含 320 像素窄屏。没有用桌面模拟替代真机结论。

本机截图目录 `C:/Users/yanc/.codex/visualizations/2026/12/28/01a2bda4-1f54-74b2-8c01-b4f7ca1bd1f0/calendar/phase8`。两种部署各 123 张通过用例截图，共 246 张。`mobile-first/failure.png` 为首次快捷键失败现场，单独保留。复核可从 workspace、mobile、planning、reminders、exchange 及其 split- 对应目录开始。运行日志和验证用程序位于临时目录 `C:/Users/yanc/AppData/Local/Temp/db-calendar-d8cf25d7a35b4a699f3ad307b7af61b2`，可能被系统清理。

## 10. 已知风险

外发与本地回执不能原子提交。在途请求无法撤回，未知状态应核对收件端。后端关闭期间无投递，超出 10 分钟补查窗口可能漏发，待发超 30 分钟过期。渠道重连须重新确认。搜索分页期间条目可能改变排序，应重搜。隐藏图层不会计入分析，显示区与任务时区的日界可能不同。大量长系列可能触发范围或展开上限。

## 11. 后续优化建议

先在实体手机与受控测试渠道复验输入法、滚动、跨日和回执异常，再用第三方客户端验证已支持的 ICS 子集。单独评估可验证的 VTIMEZONE 导出、超大数据量下的查询与队列耗时。新增公开订阅应先确认授权范围、吊销和缓存策略。保持 AI 阶段未启动。
