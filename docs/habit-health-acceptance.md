# 习惯与健康 · 阶段 10 最终验收

2026-12-29（本机） · 基线 `38732f2` 加本轮工作区改动。以用户原始需求附件第十六节的 31 项为主表，另核对附件其他章节、后续阶段要求、[需求](habit-health-requirements.md)、[方案](habit-health-refactor-plan.md)、[数据模型](habit-health-data-model.md)和[接口](habit-health-api.md)。结论来自源码、真实程序、临时 SQLite、浏览器、网络请求和持久化结果。未读取个人库，未发出真实通知。测试生成的记录只在隔离服务内使用。

## 1. 风险与修复

| 严重程度 | 发现及影响 | 本轮处理和回归证据 |
| --- | --- | --- |
| 高 | 离线关联运动等快捷测量没有固定测量时刻。次日补传可能被拒绝，无法反映在昨天的统计中 | `habit-offline.js` 和 `habits.js` 在点击时固定时间，过期测量卡要求先更新计划。断网刷新、原页断网两条路径验证昨天 20 分钟且仅一笔，见 D。已有缺时间原包保持原样，不猜测时刻。 |
| 高 | 计时保存遇 409 后草稿卡在保存中，同步中心没有可核对记录 | `habit-data.js` 与 `habit-timer.js` 在 IndexedDB 成功后移交原包，冲突交给队列。X 验证另记一次、重放、提交中刷新、保留服务端、草稿不再出现。 |
| 高 | 点击后在等待跨标签锁或 IndexedDB 提交期间离页，旧整站用例漏掉一笔 250 mL | 写入落盘前临时注册离开提示，落盘后立即解除。S 主动持锁核对可取消的离开事件，放锁后等到 POST 即刷新，读取三笔 250、250、1000 mL。不能保证强退、忽略提示或系统杀进程前的未提交操作。 |
| 中 | 周目标整周只有一次显式零时，全勤日格误显示为未记录 | `habit_report_data.go` 使用周期记录标志。跨年周结算为已记录未达标，撤销后回到未记录，单项日格仍只反映当日。见 TestHabitAuditWeeklyZeroAndReplay。 |
| 中 | 午夜跳时可能把首页截止时间算到当天 23 点，过早阻止计时 | `habit_home.go` 复用 Days。TestHabitAuditHomeMidnightGap 验证圣保罗 2018-11-03 23:30 到下一自然日仍有 30 分钟。 |
| 中 | 清单请求返回 200 HTML 时仍可能激活不完整外壳 | `habit-sw.js` 安装时解析 JSON，检查启动地址及非空图标列表，静态缓存升至 v5。U 覆盖坏清单、缺图、旧版离线可用、正常升级及原号重放。 |
| 中 | 概览模板点选即创建，习惯新建页缺少要求的模板分类 | 概览改为预填编辑器，新建页提供 11 类预设及自定义，保存前不写入，不自动关联健康。H 和 S 验证取消及确认。 |
| 低 | 统计页未说明上限及未确认记录口径，旧主题测试偶发在模式切换前读色 | R 展开说明核对上限、零确认及未记录。S 等待实际模式生效，保留原有双背景色和布局断言。 |

## 2. 原始 31 项验收

下表证据代号对应第 4 节。Go 测试名可在源码和本轮 evidence.log 中直接检索。通过以所列输入和环境为限。

| 序号 | 验收项 | 状态 | 实际证据 |
| --- | --- | --- | --- |
| 1 | 原项目启动 | 已完成且验证通过 | S 内嵌版启动、读写、刷新，临时目录与动态端口 |
| 2 | 前后端独立运行 | 已完成且验证通过 | S 两进程经同源代理完成整站测试 |
| 3 | 旧习惯显示 | 已完成且验证通过 | L 旧打卡转为一条 legacy_daily，两次启动后原 ID、日汇总和热图达标状态一致 |
| 4 | 旧健康显示 | 已完成且验证通过 | L 旧用药、体重、运动、饮水的 5 条原件逐条比对，正式页面按 ID 查到历史 |
| 5 | 每天喝水 2000 mL | 已完成且验证通过 | H 验证模板值，O 经 API 创建每日目标并关联饮水 |
| 6 | 八次各 250 mL 达标 | 已完成且验证通过 | TestHabitEventsCorrectionAndUndo 第八笔达到 2000 |
| 7 | 超额进度封顶 | 已完成且验证通过 | 同一测试第九笔完成度为 100% |
| 8 | 超额原量保留 | 已完成且验证通过 | 第九笔后 2250 mL，健康联动见 TestHabitHealthHTTP |
| 9 | 修改和撤销 | 已完成且验证通过 | 撤销第九笔、第一笔改 100，结果 1850 mL、92.5%，H 另测页面 |
| 10 | 同日布尔不重复达标 | 已完成且验证通过 | TestHabitBooleanRepeatedAndNoteReplay、H 检查有效事件数 |
| 11 | 戒烟目标 0 | 已完成且验证通过 | H、TestHabitScoringExplicitZero，零确认和超限分别判定 |
| 12 | 未记录不可算戒烟成功 | 已完成且验证通过 | TestHabitRepeatZeroAndRevoke、TestHabitScoringWeekdayAndLimit |
| 13 | 指定星期休息日不断签 | 已完成且验证通过 | TestHabitScoringWeekdayAndLimit、TestHabitReportBackfillEditBreak |
| 14 | 每周 N 次 | 已完成且验证通过 | TestHabitReportWeekly、TestHabitScoringWeeklyContributions、跨年显式零与撤销 |
| 15 | 历史补录同步热图和统计 | 已完成且验证通过 | H、R、TestHabitHistoryRecomputeHTTP 同测手动事件、健康投影 |
| 16 | 同日多次体重 | 已完成且验证通过 | J 保留 62、63 kg，均值 62.5，称重习惯只贡献一次 |
| 17 | 成对血压 | 已完成且验证通过 | J 拒绝缺项，122/80 以同一原件回读 |
| 18 | 23:00 到次日 07:00 | 已完成且验证通过 | TestHealthSleepMidnightAndDST、TestHealthSummaryTotals，跨年 480 分钟归醒来日 |
| 19 | 健康联动不重复 | 已完成且验证通过 | J、T、TestHealthLinkProjectionLifecycle，运动来自同一原件，无额外手动事件 |
| 20 | 修改健康同步习惯 | 已完成且验证通过 | J 两标签改日、删除、恢复、解除，过去日期保留 |
| 21 | 目标变更保留历史 | 已完成且验证通过 | TestHabitGoalUnitAndScheduleHistory、TestHabitReportHistoricalScheduleAndGoal |
| 22 | 快速点击及重试 | 已完成且验证通过 | H、O、TestHealthConcurrentRetry，检查 POST、原事件数、同号回执和总量 |
| 23 | 跨月、跨年和闰年 | 已完成且验证通过 | TestHabitHealthHTTP、TestHabitReportWindows、R 跨年五天及整周归属 |
| 24 | 用户时区日期 | 已完成且验证通过 | L 强制浏览器和服务不同日，核对日期框、当日热图和健康历史。另测重复小时与跳时 |
| 25 | 热图计划日与非计划日 | 已完成且验证通过 | H 保存工作日模板，逐格核对最近七日状态和无障碍标签 |
| 26 | 勋章不重复 | 已完成且验证通过 | R、TestHabitAuditDeleteReplayAfterRestart，重算复用 ID 及已读状态，另查 SQLite |
| 27 | Android 手机布局 | 已完成但需手动验证 | M 为桌面 Edge 模拟，真机 Chrome、输入法、系统返回和安全区待验 |
| 28 | 浅色、深色 | 已完成且验证通过 | A 测 12 色 × 2 模式、跟随系统及独立色，M 检查布局 |
| 29 | 异常有明确提示 | 已完成且验证通过 | H、J、O、X 覆盖加载失败、重试、401、409、异常回执和存储写失败 |
| 30 | 迁移失败可恢复 | 已完成且验证通过 | TestTaskV8HabitHealthMigration 注入回填失败，核对事务回滚、修复后重开；B 隔离恢复 |
| 31 | 其他原有功能 | 已完成且验证通过 | S 两种部署均覆盖原站主要流程，外部渠道与模型使用模拟服务，真投递另列手验 |

**主表合计**　30 项已完成且验证通过，1 项已完成但需手动验证。第 31 项只涵盖已执行的站内回归。其他功能缺口单列如下，不并入这 31 项。

## 3. 完整需求与后续阶段核对

| 功能 | 状态 | 核查范围与限制 |
| --- | --- | --- |
| 旧结构、事务、唯一约束、索引 | 已完成且验证通过 | L、TestTaskV8HabitHealthConstraints、TestTaskV9AwardsMigration、TestHabitConcurrentEditorsAndRollback。旧请求号可重放，无新增迁移 |
| 批量读取、重算与并发 | 已完成且验证通过 | TestHabitHomeQueryPlan、TestHabitScoringQueryPlan、TestHabitHealthZeroQueryPlan、TestHealthConcurrentRetry、四包 race。按页取数，关联写入仍随关联数增长 |
| 真实大库长期性能 | 已完成但需手动验证 | 合成库覆盖查询计划及并发，未量化多年历史全量回算、写锁等待或低端设备长列表帧率 |
| Go、SQLite、原生页面、原路由和会话 | 已完成且验证通过 | S 的两种启动、鉴权与旧入口回归。J 检查页面跨源请求，M 检查静态缓存。未添加框架、CDN、第三方上传或外部依赖 |
| 可配置 API 地址 | 部分完成 | `frontend/shared/api.js` 使用同源 /api/，`cmd/frontend/main.go` 支持 -api-port 转发到本机其他端口。无任意后端主机、浏览器 URL 前缀选项。保留原认证边界 |
| 个人首页、导航、快捷入口 | 已完成且验证通过 | H、M 核对问候、今日完成率与剩余、心情及健康概览、独立图标颜色、数量目标单位、连续、快捷及更多、全部／待完成／已完成／分类筛选 |
| 习惯定义、管理与执行周期 | 已完成且验证通过 | H、S、TestHabitOrderAndDeletion、TestHabitWeekdaysHistoryAndArchive 等覆盖数量、布尔、限制、戒除、时长、日期、每日／星期／每周、暂停、归档、排序、软删和恢复 |
| 模板与个人配置 | 已完成且验证通过 | H 核对 11 类及自定义、取消无副作用、保存工作日计划，S 另验概览模板。图标、分类、默认步长、颜色、目标随表单提交 |
| 提醒时间、开关和时区 | 已完成且验证通过 | TestHabitReminderDSTAndConcurrentDispatch、TestHabitReminderTimezoneAndCompletion、TestHabitEditPreservesValidNotices。站内提醒，睡眠或关页无准时投递保证 |
| 卡片热图与详情 | 已完成且验证通过 | `habit-heatmap.js` 按宽度显示 12–24 周，最近在右。H、M 测切换周首日、图例、日期标签、按键、触摸、月历、补改撤销和返回。R 测年度视图，Go 测未来、暂停、跳过和计划外 |
| 健康原有记录与指标设置 | 已完成且验证通过 | L、J 覆盖用药及服用切换、运动、体重、饮水和自定义项目，目标与范围、隐藏、历史分页、编辑、删除及恢复 |
| 体重、血压、步数、睡眠、运动、饮水联动 | 已完成且验证通过 | J、O、D、T 及 TestHealthLinkProjectionLifecycle。体重及血压按有效测量存在判断，累计项按原件求和，解除保留既往关联，无按名称自动关联 |
| 身高与派生 BMI、腰围、体脂、心率、血糖逐项录入和图形 | 已完成但需手动验证 | 源码存在指标与通用表单，BMI 在体重历史展示。未逐一执行每个指标的完整页面流程 |
| 健康统计 | 已完成且验证通过 | J、R、TestHealthReportTrends、TestHealthSummaryReadings、TestHealthSummaryTotals 核对区间、逐笔与日合计、最近值、变化、均值、极值及缺测日。可选择近 7／30 天或自定义起止。无诊断推断 |
| 心情与趋势 | 已完成且验证通过 | T、B 验证快捷记录、同日多次、修改、跨标签历史修正与导出更新 |
| 计时器 | 已完成且验证通过 | T、X 验证暂停、继续、重载、放弃不写入、超日不新开、入队交接、冲突、另记和原包重放 |
| 统计和图表 | 已完成且验证通过 | R、B 覆盖今天、昨天、本周、上周、本月、上月、今年、去年、自定义。5 期 3 项达标、1 项 75%、1 项 0%，达标率 60%、平均 75%。核对进度环、勾选、单项、分类、每日柱图、按星期分布及健康折线，空数据和错误重试 |
| 独立的累计执行次数 | 尚未完成 | `habits-view.js` 显示同单位累计量，`calendar.js` 显示累计达标期，均不能替代原始执行笔数。旧日汇总无法还原当天真实次数，未推算或新增口径 |
| 连续和年度热图 | 已完成且验证通过 | R、TestHabitReportBackfillEditBreak、TestHabitAwardsWeekAndFullDay。周月年、12 个月、前后切换、全部／单项／分类、当前与最长、累计完成、断签补录和撤销。周习惯使用周单位 |
| 勋章和已读状态 | 已完成且验证通过 | R、TestHabitAwardsAllMilestones 验首枚、连续 2／3／7／14／30／100／365、累计 10／50／100、全勤。历史重算、重新达成、获得日期、角标和已读保持 |
| 提醒中心 | 部分完成 | R 核对今日待完成、勋章通知、只看未读、逐条及全部已读。`awards.js` 未集中展示已完成计划及跨日提醒投递历史 |
| 周报、月报和导出 | 已完成且验证通过 | B、TestHabitExportConsentAndLimit 验证历史切换、预览失效、CSV／JSON、敏感项默认不选、主动导出和 no-store |
| 离线卡片、IndexedDB 与 Outbox | 已完成且验证通过 | O 验证 250 + 250 → 断网刷新 → 联网两笔 500 → 原号重放仍为 500 mL。另验顺序、冲突阻塞、断响应、401、缺回执、存储失败无 POST、两个服务实例隔离。离线重开提供快捷页，完整统计需联网 |
| 冲突中心、删除与恢复 | 已完成且验证通过 | P、X、D 验证同项连续冲突、核对取消、保留服务端无覆盖请求、另记重放、离线修改遇远端删除、恢复后再删。普通表单即时拒绝在原页处理 |
| 外观、独立习惯色及陪伴人物 | 已完成且验证通过 | A 验证 24 种组合、系统变化、偏好保留、SVG、关闭与减少动效、离开后清理，抽样最小对比度约 6.25。外观和周首日为本机偏好 |
| PWA 静态外壳、升级和同步状态 | 已完成且验证通过 | M、A、U 覆盖 192／512 图标、独立窗口配置、安装引导、离线六路由、161 个公开静态资源、敏感请求绕过及升级失败回退。未缓存健康 API 响应 |
| 触控、返回、抽屉与布局模拟 | 已完成且验证通过 | M 两轮各 96 组，缩短视口、数值键盘属性、表单保留、逐层返回、焦点、底部安全距离、请求计数、页面切换和无整页刷新 |
| Android 安装、系统返回、输入法及手机局域网 | 已完成但需手动验证 | 没有连接真机。未验证 WebView、主屏实装、系统手势、中文输入法、真实证书配对及弱网切换 |
| 停服备份、校验和隔离恢复 | 已完成且验证通过 | B、TestDaybookBackupCLI 实际恢复至新目录，含 WAL、附件、拒绝覆盖和损坏校验，重启后新写入仍存在 |
| 原项目回归 | 已完成且验证通过 | S 覆盖原十类记录、概览、日历、搜索、设置、任务、专注、统计、笔记、倒数日、财务、订阅、QQ 与通知模拟。未连接外部账号或生产服务 |

## 4. 可复核的执行记录

Windows amd64，Go 1.24.0，Node 22.22.0，已有 Playwright 1.58.2 和 Edge 159.0.4402.78。独立临时目录、随机回环端口、隔离浏览器配置。以下日志位于本机 `artifacts/habit-stage10-1798475513660/`，专项截图与 SQLite 位于每个日志首行指明的 `artifacts/` 子目录。它们是本次运行产物，不随源码提交。

| 命令 | 实际结果 |
| --- | --- |
| `go test ./...` 和 `go test -count=1 ./...` | 均退出 0，16 包通过、6 包无测试文件。go-last.log、go-final.log |
| `go vet ./...` | 退出 0，无诊断。vet-last.log |
| `go test -count=1 -race ./backend/internal/tasks ./backend/internal/records ./backend/internal/storage ./backend` | 四包通过。race-final.log |
| `go test -count=1 -v ./backend/internal/storage ./backend/internal/records ./backend/internal/tasks ./backend -run 'Habit\|Health\|TaskV8\|TaskV9\|DaybookBackup\|MoodMetric'` | 102 个顶层测试通过，包含全量测试已有用例，不另累加。evidence.log |
| `node --test tools/*.test.mjs` | 144 项通过，失败、跳过均为 0。node-last.log |

下列浏览器脚本均用 Node 运行，目录为 `tools/`，下表脚本名省略 `.cjs`。单程序使用 `go build -o <exe> .`，分离版和备份工具分别构建 `./cmd/backend`、`./cmd/frontend`、`./cmd/daybook-backup`。专项脚本首参为测试程序，特殊参数另列。

| 代号 | 脚本 | 退出 0 的日志 |
| --- | --- | --- |
| S | smoke，分别传单程序、后端与前端两个程序 | single4.log、split4.log |
| L | habit-legacy，先传由 41918fa 构建的旧版，再传当前版，需 sqlite3 | legacy5.log |
| H / J | habit-home、health-integration | home5.log、health-integration-final.log |
| O / D | habit-offline、habit-offline-day | habit-offline-final.log、day3.log |
| T / X / P | habit-mood-timer、habit-sync-audit、habit-sync-panel | habit-mood-timer-final.log、audit3.log、habit-sync-panel-final.log |
| R / B | habit-report、habit-export，后者另传备份 CLI | report4.log、habit-export-final.log |
| A / M | habit-appearance、habit-mobile | habit-appearance-final.log、mobile5.log、mobile6.log |
| U | habit-upgrade，另传 38732f2 的 frontend 目录和 --bad-manifest | upgrade5.log |

**失败与重跑**　最初 single.log、split.log 暴露离页前未提交。single2.log 触发系统模式切换时序问题。mobile4.log 在返回后立即核对焦点失败。临时跟踪观察到旧热图节点已脱离布局，下一帧新节点获得同日焦点，跟踪循环另有一次弹窗协议错误，不计作通过。移动测试复用现有双帧布局等待后保留精确焦点断言，mobile5、mobile6 连续通过。清单故障注入会出现资源加载取消，U 同时验证旧外壳能启动、队列未变。最后补充统计说明后，重新构建单程序和前端，复跑 S、H、L、M、R、U。其余专项使用本轮补说明之前的构建。

**只读数据库复核**　停服后对 `habit-export-kxahxE/restored/daybook.db` 和 `habit-report-gCfLuz/daybook.db` 执行 sqlite3 -readonly。两库 integrity_check 均为 ok，foreign_key_check 均为零行。分别有 4、20 条勋章，按 record_id、code、rule_version 分组重复均为 0。恢复库任务迁移 1 至 9 连续，records 中 habit 1、health 8、water 8，另有 7 条 habit_events 和 16 条 health_details。B 对照恢复前后的原始记录、报告、趋势、日历和勋章，再写入并重启复查。

**视觉证据**　M 分别以 320×568、360×800、375×812、390×844、412×915、430×932、768×1024、1440×900 检查习惯、健康、统计、连续、勋章、提醒。已抽看 `mobile-after-eXcDjP/` 中 habit-360-light.png、habit-390-dark.png、health-412-light.png 和 `habit-home-Sc5nht/template-320.png`。最终复测目录为 `mobile-after-21puG1/`、`habit-home-Tosbzg/`。未取得原 HabitPath 截图文件，未作逐图一致性验收。

## 5. 本轮文件与交接

| 类别 | 新增或修改的实际路径 |
| --- | --- |
| Go | 修改 `backend/internal/tasks/habit_home.go`、`habit_report_data.go`，同目录新增 `habit_audit_test.go` |
| 页面 | 修改 `frontend/app/main.js`、`frontend/pages/tasks/habits-form.js`、`frontend/pages/tasks/habits.js`、`frontend/pages/habit-report/summary.js` |
| 同步与外壳 | 修改 `frontend/shared/habit-data.js`、`frontend/shared/habit-offline.js`、`frontend/shared/habit-timer.js`、`frontend/habit-sw.js` |
| 新增用例 | `tools/habit-legacy-smoke.cjs`、`tools/habit-offline-day-smoke.cjs`、`tools/habit-sync-audit-smoke.cjs` |
| 修改用例 | `tools/` 下的 `habit-home-smoke.cjs`、`habit-mobile-smoke.cjs`、`habit-report-smoke.cjs`、`habit-upgrade-smoke.cjs`、`smoke.cjs`、`tasks-habits-smoke.cjs` |
| 文档 | 新增 `docs/habit-health-acceptance.md`，修改同目录的 `habit-health-progress.md`、`habit-health-guide.md`、`habit-health-refactor-plan.md` |

任务数据库仍为 v9，浏览器 daybook-habit 仍为 v1，静态外壳 v4 → v5。没有增加 API、依赖或数据库结构变更。升级、回滚、分离启动和局域网配对见[使用指南第 4 至 7 节](habit-health-guide.md#4-数据库升级步骤)。真实部署前先让各设备同步并处理冲突，停服后备份完整目录，校验后在全新目录恢复演练。服务器备份不含浏览器中的队列和草稿。

### 仍需手动验收

- [ ] 在获授权的真实库副本上核对最早日期、备注、原件 ID、目标历史与提醒。遇到非标准结构、缺失映射或校验不符时保留现场，停止升级。
- [ ] 在 Android Chrome 通过可信 HTTPS 配对，实装桌面入口，冷启动并切换横竖屏，检查系统手势、中文输入法、字体放大、安全区、最后一张卡和抽屉保存按钮。
- [ ] 用隔离账号或临时服务测试飞行模式、进程回收和网络切换。分开记录点按后尚未持久化与已显示待同步两种情形，恢复后按原件数与请求号核对。不要清除待同步站点数据。
- [ ] 核对身高变化后的历史 BMI、体脂、腰围、心率和血糖的单位、上下限与趋势，复核低端设备滚动、角色动效和长历史写入等待时间。
- [ ] 外部投递及真实模型调用如有需要另行授权。本轮只测本机服务和模拟渠道。
