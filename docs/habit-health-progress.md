# 习惯与健康阶段进度

## 2026-12-29 · 阶段 10 独立审查与验收

基于 `38732f2` 核查原始附件、需求、设计、源码、临时 SQLite 和正式页面。[最终验收报告](habit-health-acceptance.md)列出 31 项主验收、追加需求、修复、失败与复测、文件清单和手验边界。主表 30 项在所列环境通过，Android 实机布局待验。任意 API 地址、提醒历史和独立累计执行次数的差距见报告第 3 节。

修复离线测量跨日补传、计时冲突交接、落盘前离开提示、跨年周显式零、午夜跳时和异常清单安装。补齐模板确认与统计说明。任务迁移仍为 v9，IndexedDB 仍为 v1，外壳 v5。

Go 全量、vet、四包 race、144 项 Node 测试、合并和分离部署整站脚本均通过。另完成旧版 v7 → v9 两次启动、恢复到新目录再写入重启、断网刷新与冲突重放、v4 → v5 升级和两轮 96 组桌面移动布局模拟。未使用真实个人库或真实外发渠道。

## 2026-12-29 · 阶段 8 和 9 外观、移动安装和同步

基于 `ff11b3b` 修改正式页面。无新增依赖、后端接口或数据库迁移。SQLite 仍为任务版本 v9，IndexedDB 仍为 `daybook-habit` v1，静态外壳 v3 升至 v4。入口见[外观与桌面安装](habit-health-guide.md#外观与桌面安装)和[离线及冲突核对](habit-health-guide.md#离线打卡和待同步记录)。

### 文件与行为

| 位置 | 本次文件 | 改动 |
| --- | --- | --- |
| `frontend/` | `index.html`、`app/{main.js,shell.js,responsive.css}`、`shared/habit-appearance.{js,css}` | 模块页头、设置抽屉、12 组配色、固定明暗或跟随系统、跨标签外观偏好。离开模块移除主题和清单入口。 |
| `frontend/pages/` | `tasks/{habit-companion.js,habit-companion.css,habit-home.js,habit-home.css,habits.js,tasks.css}`、`habit-report/{awards.js,report.css}`、`health/health.css` | 原创芽芽六种状态、可关闭，完成和勋章仅执行一次 480ms 位移动画。卡片独立色、热图对勾、进度和计时排版。 |
| `frontend/` | `habit.webmanifest`、`habit-512.png`、`habit-sw.js`、`shared/habit-install.{js,css}` | 复用 192px 图标，512px 适配遮罩。安装邀请与浏览器菜单指引、独立启动配置、资源校验及旧壳回退。 |
| `frontend/shared/` | `habit-data.js`、`habit-db.js`、`habit-offline.js`、`habit-sync-panel.{js,css}` | 同步状态和原件对照。保留服务端或确认另记匹配的快捷增量。事务核对原队列序号、请求号和状态，拒绝过时操作，后续受阻项仍逐笔确认。 |
| `tools/` | `habit-companion.test.mjs`、`habit-{appearance,mobile,sync-panel,upgrade}-smoke.cjs` | 角色、主题、响应式、升级失败和成功、联网回放及冲突测试。 |
| `docs/` | `habit-health-{guide,progress,refactor-plan}.md` | 操作步骤、验收边界、证据和阶段表。 |

### 实测与修正

均使用临时 SQLite 和随机回环端口，使用 Playwright 驱动桌面 Edge，未操作真实服务。日志目录为 `artifacts/habit-phase89-1798474073271/`，下列截图目录也在本机 `artifacts/` 内。临时产物不随源码分发。

- `go build -o <临时目录>/final.exe .` 和 `go build -o <临时目录>/backup.exe ./cmd/daybook-backup` 成功。`go test -count=1 ./...`、`go vet ./...`、`node --test tools/*.test.mjs` 通过，Node 144 项通过，0 跳过。
- 运行 `node tools/<脚本名>-smoke.cjs <final.exe>`，下表 10 组均通过。导出脚本另传 `backup.exe`，升级脚本另传从 `ff11b3b` 取出的旧版 frontend 目录。

| 脚本名 | 实测结果 | 临时证据目录 |
| --- | --- | --- |
| habit-mobile | 六页 × 浅深 × 320×568、360×800、375×812、390×844、412×915、430×932、768×1024、1440×900，共 96 组。检查溢出、方格边界、触控、滚动到底、缩短视口、返回及请求数量。清单无安装条件错误，缓存 161 项公开静态资源。 | `mobile-after-9d8vlP` |
| habit-appearance | 12 色 × 两种手动模式、系统热切换、习惯独立色、切换不重读 API、持久化、800×360 横屏、六入口离线重开并联网返回。设置抽屉标题、说明、图标相对面板的最低抽样对比度 6.25∶1。减少动态效果时完成角色动画数为 0。 | `habit-appearance-fGYaPO` |
| habit-upgrade | 隐去 512px 图标触发升级失败，停服断网刷新可用旧壳。补回后升级并再次停服刷新，队列原包和其他缓存不变。恢复网络并同号重放后仍为两笔共 500 mL。 | `habit-upgrade-GsBHPs` |
| habit-sync-panel | 取消无写入，连续两次冲突、失效快照、丢响应重试后阅读仍为 14 页。饮水另记后重放仍 500 mL，体重 71 与 72 核对后保留 72，无覆盖请求。 | `habit-sync-panel-A9tc8M` |
| habit-offline、habit-mood-timer | 在线 250 mL 加离线 250 mL，重放后 500 mL。会话失效、存储写失败、实例隔离、心情与计时重开通过。 | `habit-offline-PWQfvt`、`habit-mood-timer-W6hKSO` |
| habit-home、health-integration | 零目标、布尔打卡、历史修改、撤销、健康关联、跨午夜、旧数据和双标签刷新通过。 | `habit-home-SB5fBL`、`health-integration-YjtuIE` |
| habit-report、habit-export | 跨年统计、勋章重算、导出、隔离恢复和重启后新写入通过。 | `habit-report-PdoTbO`、`habit-export-uohA4j` |

截图复核后修复了窄屏问候计数拆行、历史日期挤出进度环、运动卡计时和单位换行、离线页空导航留白。保留离屏热图卸载逻辑，测试仅对实际渲染的方格取色，同时核对所有习惯色。

尚未验证 Android 真机安装、系统桌面独立启动、实际输入法、安全区、物理返回及低端机帧率。离线重开只展示快捷页，完整统计和历史需联网。浏览器主动清除站点数据可能丢失本机未同步记录，服务端备份不含浏览器队列。

## 2026-12-28 · 阶段 6 和 7 报告、成就、导出与恢复

在 `ed15975` 上完善正式统计页，沿用 `#streak`、`#awards`、`#habit-notices` 及其后端规则。没有新增数据库迁移或依赖，仍为任务版本 v9。操作见[使用指南](habit-health-guide.md#周报月报与本机导出)和[停服备份与恢复](habit-health-guide.md#5-停服备份和恢复)，请求字段见[统计接口](habit-health-api.md#统计连续打卡与成就)。

### 实现及变更文件

| 范围 | 文件 | 内容 |
| --- | --- | --- |
| 统计 | `backend/internal/tasks/{habit_report.go,habit_report_data.go,http.go,habit_export.go}` | 共用计划期判定，增加周月历史锚点、完整上期对比、星期分布及同快照导出预览。 |
| 趋势 | `backend/internal/records/{health_http.go,health_summary.go}` | 同一读事务加载可见健康指标和五级心情的区间结果，复用健康页算法，省去明细和备注。 |
| 正式页面 | `frontend/pages/habit-report/{page.js,summary.js,report.css,export.js,export-data.js}`、`frontend/habit-sw.js` | 周月翻页、差值、健康和心情双图。预览确认后在本机生成 CSV 或 JSON。仅缓存公开静态资源，版本 3。 |
| 数据保护 | `cmd/daybook-backup/{main.go,files.go,inspect.go}` | 停服整目录备份、清单验证、只向新目录恢复。数据库检查只在临时副本上运行。 |
| 自动验证 | `backend/habit_recompute_test.go`、`backend/internal/tasks/{habit_report_test.go,habit_export_test.go}`、`backend/internal/records/health_summary_test.go`、`backend/internal/storage/backup_cli_test.go`、`tools/habit-export.test.mjs`、`tools/habit-export-smoke.cjs` | 单元测试、HTTP 重算、旧库和 WAL 恢复、双标签页、下载及恢复后重启。 |
| 文档 | `docs/habit-health-{api,data-model,guide,progress,refactor-plan}.md` | 接口、使用步骤、数据边界、进度和演练证据。 |

### 历史改动逐步核对

在两个独立测试中分别用手动事件及关联饮水原件，计划日期为 2024-12-30 至 2025-01-01，每天 500 mL。下表仅修改 12 月 31 日。检查首页 168 格、闰年 366 格、单项与全勤、分类、每日、周月及次月的上期对比、原件导出、勋章与角标。

| 操作 | 周完成度 | 周达标率 | 12 月完成度 | 当前连续 / 最长 / 累计 |
| --- | --- | --- | --- | --- |
| 首尾达标后补齐中间日 | 100% | 100% | 100% | 3 / 3 / 3 |
| 500 改为 250 mL | 83% | 67% | 75% | 1 / 1 / 2 |
| 修正为 500 mL | 100% | 100% | 100% | 3 / 3 / 3 |
| 撤销手动事件或删除关联测量 | 67% | 67% | 50% | 1 / 1 / 2 |
| 补录或恢复原件 | 100% | 100% | 100% | 3 / 3 / 3 |

连续 2、3 期的勋章失效后隐藏，再获得时 ID 不变并保持已读。重放旧的全部已读没有误读新成就。每步重放写请求后只保留应有数量的有效原件，关联记录没有产生额外手动事件。另一组阅读记录从 10 页改为 5 页再撤销，上周完成度 14% → 7% → 0%，上月 50% → 25% → 0%。

### 本轮验证

仅使用临时 SQLite、回环随机端口和合成数据。目录相对于本机 `artifacts/`。`habit-phase67-1798469464442` 中用 `go build -buildvcs=false` 分别构建项目根程序 `daybook.exe` 与 `./cmd/daybook-backup` 的 `backup.exe`。日志和截图留在本地，未提交。

| 执行项 | 结果及证据 |
| --- | --- |
| `go test -count=1 ./...`、`go vet ./...`、`node --test tools/*.test.mjs` | 退出码均为 0，Node 142 项通过、0 跳过。日志 `check0.log` 至 `check2.log`。另对历史重算执行三轮，对导出明细 10,000 与 10,001 笔、隐藏和无可见指标、错误实例、备注许可及 CSV 转义做定向检查。 |
| `habit-report-smoke.cjs` | `habit-report-3wLyv5`。8 种预设、自定义、分类和单项、跨年、周月年日历、勋章条件与去重、全部及单条已读、撤销断签及再次达标。 |
| `node tools/habit-export-smoke.cjs <daybook.exe> <backup.exe>` | `habit-export-3vq0H7`。实际下载默认 JSON 和含备注 CSV。修改选项、断网重连和跨标签历史修改会清除旧预览。昨天心情从 4 改 1 后，不整页重载，图点、平均值和新 JSON 同步。报告、导出、趋势及勋章响应均有 `no-store`。 |
| `TestDaybookBackupCLI` 和正式程序复验 | 临时 v7、v8、v9，覆盖 WAL 未写回、附件、配对、已读、损坏和覆盖拒绝。正式程序停服创建快照，在新目录恢复后重启，API 对比周月报、年历及连续、勋章和提醒、健康及心情趋势、事件与测量明细全部一致。恢复副本追加 250 mL 后再启动仍读取 500 mL。原备份再次验证成功。 |
| 其余 6 组浏览器回归 | `mobile-after-aQ5Sxx`、`habit-compat-v4KtaX`、`habit-home-WWR4Ux`、`habit-offline-BDLjJP`、`health-integration-Dsbtr3`、`habit-mood-timer-qQMviy`。移动布局和主题、旧入口、首页、离线重放、健康联动、心情及计时均通过。统计首次载入分别请求一次报告、角标、趋势。离线饮水重放仍为两笔共 500 mL。 |

首次正式恢复演练在 Windows 发布目录时一次出现拒绝访问。同一快照另选六个全新路径均成功，未确定具体占用进程。已在 Windows 权限错误时对发布步骤最多重试五次，每次先检查目标未出现。修改后完整演练多次成功。实看 360、390、412 px 的 Edge 手机视口，调整小屏预览换行、深色显示与历史周期选中状态。

**边界**　整库备份是可信本地明文目录，必须先停服，不包含浏览器草稿或待同步队列。导出每次可选择一个健康指标，明细合计上限 10,000 笔。没有使用真实个人库、真实外发渠道或 Android 真机，未做生产切换、断电演练或大规模压力测试。

## 2026-12-28 · 阶段 4 和 5 今日、健康、心情与计时

在 `0436a0b` 上继续完善正式页面 `/#habit` 和 `/#health`，复用现有 Go 统计与阶段 3 的离线写入协议。未引入依赖、独立演示页或新的流水表。操作入口见[使用指南](habit-health-guide.md#今日卡片心情和计时)，数据边界见[数据模型](habit-health-data-model.md)和[API](habit-health-api.md)。

### 实现与文件

| 范围 | 新增或修改文件 | 主要变化 |
| --- | --- | --- |
| 今日与打卡 | `frontend/pages/tasks/{habit-home.js,habit-home.css,habit-heatmap.js,habits.js,habit-measurements.js}` | 调整问候、健康概览和独立卡片，按宽度显示 12 至 24 周热力图。保留点格补录、局部更新和月历。增加待同步笔数、心情快选和计时入口。 |
| 健康与共用控件 | `frontend/pages/health/{page.js,view.js,trend.js,health.css}`，新增 `frontend/shared/{mood.js,mood.css,habit-timer.js,habit-timer.css}` | 五级心情支持同日多次、备注、编辑、删除、恢复、隐藏、目标和趋势。计时可暂停、继续、确认保存和放弃。已开始的计时记入开始日。 |
| 本机存储 | `frontend/shared/{habit-db.js,habit-offline.js}`、`frontend/habit-sw.js` | 快照只增补必要参数。健康页单独访问也可离线快记心情。活动计时草稿保存在本机，确认后与其他记录共用 IndexedDB 队列、版本校验和原号重放。公开资源缓存版本升至 2。 |
| 服务端 | `backend/internal/storage/sqlite.go`、`backend/internal/records/{health.go,health_http.go}`、`backend/internal/tasks/habit_home.go` | 维持 SQLite v9。启动事务初始化独立心情编码，保留用户同名自定义指标。校验 1 至 5 分，返回实际编码、所选日最近值与下一次午夜。关联运动只写健康原件。 |
| 测试与文档 | `backend/internal/{storage/habit_health_test.go,records/health_test.go,tasks/habit_home_test.go}`，新增 `tools/{habit-timer.test.mjs,habit-mood-timer-smoke.cjs}`，更新 `docs/habit-health-{refactor-plan,data-model,api,guide,progress}.md` | 覆盖旧编码冲突、重复启动、回滚、时间归属、同步重放、原件唯一性、三档触屏截图。 |

### 实测与修正

首轮发现同一分钟内先快选再通过表单新增心情时，表单默认时间仅保留分钟，使最近值仍指向前一笔。已改为未调整时间的当日新增按实际秒写入，手工补录与仅修改备注仍沿用原规则。重放测试按真实接口分别核对健康回执和习惯事件 ID、内容及数量。看图后调整了 360px 心情标题、热力图间距及暗色低进度对比度，计时产生的微小正进度显示为小于 1%。截图等待操作提示消失后再采集。

在仓库根目录执行 `go build -buildvcs=false -o "$dir/daybook.exe" .`。本轮 `$dir` 为 `artifacts/habit-phase45-1798465932787`，保存构建产物和回归日志。浏览器使用本机已有 Playwright 与 Edge，随机回环端口和独立临时 SQLite。以下证据目录相对于本机 `artifacts/`，不随源码提交。

| 执行项 | 结果和证据 |
| --- | --- |
| `go test -count=1 ./...`、`go vet ./...`、`node --test tools/*.test.mjs` | 全部退出 0。Node 140 项通过，0 跳过。日志 `check0.log` 至 `check2.log`。 |
| `node tools/habit-mood-timer-smoke.cjs "$dir/daybook.exe"` | `habit-mood-timer-cE66KJ`。心情 4 改 3，离线记 5，暂停后断网刷新、继续并保存 2 秒。再次刷新两笔原包一致，联网清队后重放仍只有一条手动事件。关联运动 1 秒换算 0.017 分钟，健康原件一条，手动事件零条，放弃无写入。 |
| 同一脚本的健康页与过期快照 | 新增心情 4 后概览和最近值均为 4。全新浏览器上下文仅访问健康页，断网刷新记 2，联网后按时间倒序为 2、4、5、3。单独模拟过期计划，可继续旧计时，放弃后禁止新开，队列为空。 |
| `habit-mobile-smoke.cjs` | `mobile-after-SiLIbg`。8 种视口、两种主题、6 个路由，检查滚动、布局、键盘、返回、接口次数和公开静态资源缓存。实看 360×800、390×844、412×915 首页和健康截图。 |
| `habit-offline-smoke.cjs` | `habit-offline-4JX57Y`。饮水在线 250 mL 加离线 250 mL，重放后仍为两笔共 500 mL。冲突、丢响应、无效回执、401、存储失败和实例隔离均通过。 |
| `habit-home-smoke.cjs`、`health-integration-smoke.cjs` | `habit-home-ZG7kpd`、`health-integration-TnDxrs`。首页脚本使用开发模式。热力图补录、修改撤销、健康双标签联动、跨夜睡眠和离线恢复通过。 |
| `habit-report-smoke.cjs`、`tasks-habits-smoke.cjs` | `habit-report-R6P20w`、`habit-compat-pTZ7zk`。统计、连续、跨年、勋章重算通过。用临时服务调用任务兼容脚本导出函数，9 种宽度双主题通过。 |

**验收边界**。可用附件中没有 HabitPath 原图，依据文字描述和正式页面的实际截图调整。未在 Android 真机验证系统输入法、后台冻结、安装和安全区。离线刷新依赖已准备好的 Service Worker 与安全上下文。计时依赖设备时钟，清除站点数据可能丢失草稿和待同步记录。未读取或修改真实个人数据库。

## 2026-12-28 · 阶段 3 离线记录与可靠同步

**已完成饮水链路并扩展到其他记录。** 沿用原有 Go 接口、SQLite v9、`task_requests` 及健康原件，未改生产库或新增依赖。本阶段按用户新要求允许最小快捷卡片及待同步原包持久化。见[使用说明](habit-health-guide.md#离线打卡和待同步记录)、[本机数据模型](habit-health-data-model.md#阶段-3-本机存储与同步)和[写入协议](habit-health-api.md#阶段-3-离线写入协议)。

### 饮水链路

先在开发模式用真实 Go API 创建目标 2000 mL、步长 250 mL 的习惯，建立 `water/sum` 关联，再由 Edge 390×844 触屏视口点击。首次脚本两次点击过近，命中 550 ms 防连点保护。保留产品行为，脚本等 600 ms 后首次完整通过，目录为 `artifacts/habit-offline-2qxhZi`。此后才接入其他记录。

最终重新编译内嵌版，在 `artifacts/habit-offline-9K05th` 复验。断网由 Playwright 切换浏览器上下文，独立 Node 客户端查询真实 Go 服务。

| 检查点 | 实际结果 |
| --- | --- |
| 在线增加 250 mL | 服务端一笔 250 mL，习惯 12.5%。 |
| 断网再加 250 mL | 一笔持久化待同步，未发第二笔 POST。服务端仍为一笔 250 mL。见 `offline.png`。 |
| 断网刷新 | 导航来自 Service Worker。队列逐字段相等，操作 ID 为 `93b3c711a8f31bb994cc8d691da1acb8`，离线页显示上次确认量及待同步量。见 `reload.png`。 |
| 恢复网络 | 自动发送与落盘原包相同的 POST，200 后队列清空。健康与习惯均为 500 mL、两笔、25%。见 `synced.png`。 |
| 再次提交同一原包 | `replayed=true`，返回原件 ID 3。仍为 500 mL、两笔、25%。 |

上述断言完成后，脚本继续使用同一合成库测试丢响应、不完整回执、401 和不同服务实例，最终达到 1500 mL。500 mL 对应指定链路的结束检查点。Go 独立测试在 500 mL 处关闭、重开临时 SQLite 并重放，验证两条健康原件、零条手动事件、两条成功回执。同号异内容和新号旧版本均为 409。

### 同步范围和变更文件

- 新增 `frontend/shared/habit-db.js`、`habit-data.js`、`habit-offline.js`、`habit-shell.js` 和 `frontend/habit-sw.js`。先提交本地事务，再按服务实例发送，收到完整回执后移除。保留冲突和依赖阻塞状态。
- 修改 `frontend/app/main.js`、`frontend/shared/api.js`、`frontend/pages/tasks/{habits.js,habit-home.css,habit-measurements.js}` 及 `frontend/pages/health/page.js`。接入首页饮水、手动事件、关联测量及测量增改删和恢复。定义、关联、目标设置仍需联网。
- 新增 `backend/habit_offline_test.go` 和 `tools/habit-offline-smoke.cjs`。更新 `tools/health-integration-smoke.cjs`、`tools/habit-mobile-smoke.cjs`，核对双标签页、拒绝覆盖、离线删除及恢复、静态缓存边界。
- 更新 `docs/habit-health-{requirements,refactor-plan,data-model,api,guide,progress}.md`。阶段 1、2 的代码和记录保留。

### 本阶段实测

仅使用临时目录、合成数据和随机回环端口。测试日志及隔离程序位于 `artifacts/habit-sync-1798464125466/`。构建命令为 `go build -buildvcs=false -o artifacts/habit-sync-1798464125466/daybook.exe .`。浏览器使用本机已有 Playwright 和 Edge，脚本参数为该程序路径。

| 测试 | 实际结果及证据 |
| --- | --- |
| `go test -count=1 ./...`、最终 `go test ./...`、`go vet ./...` | 两轮均为 16 个包通过，5 个包无测试文件，vet 无诊断。 |
| Go 专项 `-race` | `TestHabitOfflineDrinkReplayAfterRestart`、`TestHabitHealthHTTP`、`TestHealthConcurrentRetry` 通过。 |
| `node --test tools/*.test.mjs` | 135 通过，0 失败，0 跳过。 |
| `node tools/habit-offline-smoke.cjs <exe>` | 通过。断网刷新继续记录阅读 10+10 页、运动 20 分钟。异端先加 3 页后本地两笔分别冲突和阻塞，服务端仍为 23 页，其他运动正常提交。见 `conflict.png`。 |
| 同一脚本故障注入 | 真实写入后中断响应，刷新自动重放。空回执保留原包，退避后自动同步。模拟 401 暂停、重新认证后恢复。模拟 IndexedDB 写失败没有发送 POST。指向第二个真实临时实例未发送旧包，切回后只提交一次。 |
| `health-integration-smoke.cjs` | 通过。双标签页，饮水 2250→2500 mL，运动 20→35 分钟，编辑冲突保留另一端的 17 分钟，关联汇总 37 分钟。在线删除、离线恢复、离线删除后分别为 20、37、20 分钟。含旧记录、跨午夜睡眠、解除关联与五种布局。目录 `health-integration-8K4QUO`。 |
| `habit-home-smoke.cjs`、`habit-report-smoke.cjs` | 通过。覆盖打卡重试、事件编辑、零目标、布尔、跨年补录、连续中断、勋章与提醒。目录 `habit-home-aHgrpm`、`habit-report-CVwhM2`。 |
| `habit-mobile-smoke.cjs` | 通过。六个页面、八种视口、明暗模式，149 个公开静态文件。断网时 API、带授权头或业务标识、带查询参数请求均不命中缓存。目录 `mobile-after-IKLhfY`。 |
| `tasks-habits-smoke.cjs` | 单独加载该模块并向临时服务运行，九种宽度与两套主题通过，含旧入口、关联任务、重试、补录、恢复与删除。目录 `habit-compat-9FYKJz`。 |

### 验证边界

断网刷新需已安装静态资源及安全上下文。关闭浏览器后不承诺后台执行，联网重开同站点可恢复。服务器备份不包含浏览器未同步记录。版本冲突由用户核对处理，不做自动合并。未做 Android 真机、真实弱网、实际局域网 HTTPS 配对、浏览器驱逐存储或断电测试。未操作真实个人库，未提交或推送 Git。

## 2026-12-28 · 阶段 1、2 与指定的 Go API

**本轮完成。** 起点为 `eff8e22`。原方案的阶段 1 为审计与设计，阶段 2 为数据与 Go 核心。本次按用户要求同时验证写入及查询接口。基线已有 v8、v9 迁移、原始记录模型、健康联动和统计接口。本轮保留原实现，修复验证与统计缺陷，未追加迁移版本、依赖或页面。

仓库中已有[已确认方案](habit-health-refactor-plan.md)、[接口记录](habit-health-api.md)和[使用指南](habit-health-guide.md)。根目录未找到项目级 `AGENTS.md`，按本次提供的全局规则执行。需求、数据模型及本进度文件在起始工作区均缺失，本次依据原始需求、已确认方案和实际代码补建。

### 交付范围

| 模块 | 本轮核对的能力 |
| --- | --- |
| 阶段 1 | [验收条件](habit-health-requirements.md)、[原件与派生模型](habit-health-data-model.md)、数据迁移和恢复边界。 |
| 阶段 2 | 旧日汇总和四类健康原件兼容、习惯分类与排期、历史目标、逐笔增改撤销、暂停与跳过、正向和零上限、按日和按周计算、连续、时区及跨午夜睡眠。 |
| 健康联动 | 饮水、运动按相同单位累计，体重、血压按有效日记录。健康原件变化后按关联区间重新计算，拒绝重复来源。 |
| Go API | 沿用 `/api/info`、`/api/tasks/habits`、`/api/health`、`/api/tasks/insights` 和 `/api/tasks/habit-report`。保留兼容读写、事务、版本与请求号回执，未更名路由或字段。 |

### 复现和修复

| 影响 | 修复前证据 | 处理 |
| --- | --- | --- |
| 高 · 库结构及回填 | 临时库中 8 种缺列、缺内置指标或替换索引的损坏样例原可启动。注入错误的备注赋值标记也未被首次回填校验拒绝。 | 启动核对关键列、14 个内置编码、关键部分唯一索引的归属和属性。v8 首次回填增加备注标记、初始版本、健康副值、结束时刻及用药已读状态核对。正常脚本未观察到上述错误写入。 |
| 中 · 不可达目标 | `exists` 每日只计一次，却能设置每周 8 次。 | 拒绝新关联及目标变更中不可达的组合，包括已排定目标。失败回滚版本、目标和关联，不占用请求号。保留历史高目标，支持改名、下调、解除和重新关联。 |
| 中 · 周累计混合单位 | 周一 1 次、周二 30 分钟，两日查询均返回 31。 | `weekAmount` 按所选日单位分别返回 1、30。原来按各日目标达标的两天仍计 2 天。 |
| 中 · 零与缺失混淆 | 跨年周周三确认零仍算整周未记录；周四达标后周三的日格同时返回已完成和零贡献。 | 以周内有效记录区分明确零和缺失。跳过不计入记录。日格只看当日贡献，旧 `done/progress` 保留整周含义。 |

### 实际文件清单

- 修改存储与测试 · `backend/internal/storage/{sqlite.go,habit_health_test.go,tasks_test.go}`。
- 修改计算和写入 · `backend/internal/tasks/{habit.go,habit_stats.go,insight_habits.go,habit_health.go,habit_write.go}`。
- 修改业务测试 · `backend/internal/tasks/{habit_concurrency_test.go,habit_health_test.go,insight_habits_test.go}`。
- 修改文档 · `docs/habit-health-api.md`、`docs/habit-health-refactor-plan.md`。
- 新增文档 · `docs/habit-health-requirements.md`、`docs/habit-health-data-model.md`、`docs/habit-health-progress.md`。

### 实测记录

Windows amd64、Go 1.24.0。数据库测试使用内存或临时目录。测试数按不同命令分别记录，存在重叠。

| 命令或场景 | 结果 |
| --- | --- |
| `go test -count=1 ./...` 和最终 `go test ./...` | 两次均通过，16 个包通过，5 个包无测试文件。 |
| `go vet ./...` | 通过，无诊断。 |
| `go test -count=1 -json -run 'Test(Habit\|Health\|InsightHabit\|TaskV[789]\|TaskIncompleteSchema)' ./backend/...` | 88 个顶层测试通过，含后端 HTTP 4、records 21、reminders 1、storage 6、tasks 56。 |
| `go test -race -buildvcs=false -count=1 -timeout=240s ./backend/internal/tasks ./backend/internal/records ./backend/internal/storage ./backend` | 四包通过。补充未来目标和回滚测试后，对新增业务用例再次运行竞态检测通过。 |
| `node --test tools/*.test.mjs` | 已有测试 135 项通过，0 失败、0 跳过。未做页面或真机验收。 |
| 临时 SQLite 迁移及故障注入 | 覆盖 v8 回填中断回滚、重试、v9、重复启动、缺损结构、旧备注与健康值、自定义指标及隐藏内置指标保留。 |

**实际服务演练。** 从 `41918fa` 和当前工作区分别编译程序，通过随机回环端口在独立临时目录生成 v7 合成库。用旧接口写入 2024-02-29 体重 66 kg 和习惯打卡，停服复制备份，从副本升级。用新接口补录当天 08:00 的 60 kg，21:00 的 66 kg 保持为最新值，变化为 +6 kg，首页同为 66 kg。新程序共启动三次，迁移序列均为 1–9，原 ID 不变，事件、健康详情和成就行数分别稳定为 1、2、2。完整性及外键检查通过，原 v7 备份用旧程序成功重开并读回体重。

本机临时日志保存在 `artifacts/habit-phase12-1798463052641/`，含 `upgrade.log`、`focused.log`、`go.log`、`final.log`、`race.log`、`extraRace.log` 和 `node.log`。这些文件不属于源码交付。

### 升级边界与剩余限制

1. 已经是标准 v9 的库不需要再回填。旧库在获准升级前须停服备份完整数据目录及匹配程序，先在隔离副本启动并核对版本、原件、汇总与外键。恢复到另一空目录，单独保留升级后增量。见[升级及回退步骤](habit-health-api.md#数据升级与回退)。
2. 本轮未接触真实个人库。启动检查不能证明任意手改索引的完整表达式等价。遇到损坏、未知映射或历史含义不清时停止相关操作，不自动修库。历史日汇总不能还原逐笔时刻和真实次数。
3. 已有每周超过七次的存在性关联不自动降目标，仍需由使用者选择下调或解除。旧无请求号入口仍不能提供可靠重试去重。
4. 本轮止于后端及文档，未验证生产部署、安卓设备或浏览器界面。未提交或推送 Git。
