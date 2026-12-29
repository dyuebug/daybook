# Phase 03　测试执行报告

2026-12-29 · daybook-3-upgrade · `dffee07fe7213e48e94a97ff90b1e0753fdce3df` 上的未提交工作区 · 全局导航与页面布局重构 · [审查目录](README.md)

## 环境与读取说明

工作目录统一为 `E:\Code\ProjectsCode\WorkSpace\Codex\ToDoLists`，子程序由各脚本在独立目录拉起，随机回环端口、临时 SQLite、隔离浏览器和模拟服务。Windows amd64，Go 1.24.0，Node 22.22.0，Playwright 1.56.1，无头 Edge。时间取本机 2026-12-29。未使用用户程序和数据，未访问真实第三方。

- O 指 `artifacts/release-c2e4bed785ec4cf68ef4489acee75420`，v16，审查前工作区。R 指 `artifacts/release-94e8c36485b247619916160e08bd12c3`，v17，复审构建。D 指 `artifacts/_review03-dffee07`。下表把绝对目录缩写为 O、R、D，需替换为对应目录后执行。按参数向量记录，带竖线的 Go 正则是一个参数。
- D/runs.jsonl 为主审执行台账，每行对应 D/日志名.log。表按结束时间排序，也包含回放旧版以核实反例的命令。构建执行 scripts/build.cmd -Target all，未安装。test-release 在副本验证资源、清单、程序或版本不匹配时拒绝。另用 Python hashlib 复核 4 个 SHA256 和全部 359 个前端文件一致。
- 阶段脚本均用隔离数据。模型 409、目标后实例切换、设置 503、断开配对事件及回执中断为受控注入。双标签饮水冲突为真实服务返回 409。页面 local=false 为浏览器注入，服务权限另由 Go 共享访问测试验证。外部账号及生产网络未测。

## 结果

主审共 68 条，60 条退出 0。4 条旧构建故障复现按预期退出 1，4 条为扩展脚本调试失败，均保留原记录。最新对应测试全部通过。重复运行不计为新用例。

| 日志名及测试范围 | 命令 | 退出 | 秒 | 结果、失败原因与复测 |
|---|---|---:|---:|---|
| target | `go test -count=1 -timeout=5m -json -run 'Health\|Shared\|Pair\|Access\|Instance\|Replay\|Permission\|RequestID\|Version\|Conflict' ./backend ./backend/internal/records ./backend/internal/webapi ./backend/internal/tasks` | 0 | 2.79 | 通过 |
| race | `go test -race -count=1 -timeout=6m -run 'Health\|Shared\|Pair\|Access\|Instance\|Replay\|Permission\|RequestID\|Version\|Conflict' ./backend ./backend/internal/records ./backend/internal/webapi ./backend/internal/tasks` | 0 | 27.42 | 通过 |
| sqlite-review | `go test -count=1 -timeout=5m -v ./backend -run '^TestSQLiteBaseline$' -args -sqlite-baseline` | 0 | 7.02 | 通过 |
| history-before | `node tools/phase03-review.cjs O/daybook.exe` | 1 | 5.27 | 旧版丢分页位置、提醒遮挡。audit 和 edge3 双模式复测通过 |
| scale-review | `go test -count=1 -timeout=5m -v ./backend/internal/knowledge -run '^Test(IntegrityScale\|KnowledgeQueryScale\|TransferScale)$' -args -kb-query-scale` | 0 | 12.26 | 通过 |
| history-dev | `node tools/phase03-review.cjs O/daybook-backend.exe O/daybook-frontend.exe --dev` | 0 | 5.36 | 通过 |
| build-audit | `cmd.exe /d /c scripts/build.cmd -Target all` | 0 | 7.2 | 通过 |
| navigation-layout-smoke-audit | `node tools/navigation-layout-smoke.cjs R/daybook.exe` | 0 | 6.06 | 通过 |
| navigation-layout-smoke-split-audit | `node tools/navigation-layout-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 8.09 | 通过 |
| navigation-pages-smoke-audit | `node tools/navigation-pages-smoke.cjs R/daybook.exe` | 0 | 40.36 | 通过 |
| navigation-pages-smoke-split-audit | `node tools/navigation-pages-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 40.66 | 通过 |
| review03-detail-audit | `node tools/review03-detail.cjs R/daybook.exe` | 0 | 3.67 | 通过 |
| review03-detail-split-audit | `node tools/review03-detail.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 2.97 | 通过 |
| phase03-review-audit | `node tools/phase03-review.cjs R/daybook.exe` | 0 | 6.68 | 通过 |
| phase03-review-split-audit | `node tools/phase03-review.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 7.07 | 通过 |
| review03-drafts-audit | `node tools/review03-drafts.cjs R/daybook.exe` | 0 | 5.18 | 通过 |
| review03-drafts-split-audit | `node tools/review03-drafts.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 5.32 | 通过 |
| design-smoke-audit | `node tools/design-smoke.cjs R/daybook.exe` | 0 | 19.45 | 通过 |
| design-smoke-split-audit | `node tools/design-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 19.32 | 通过 |
| race-audit | `go test -race -count=1 -timeout=6m -run 'Health\|Shared\|Pair\|Access\|Instance\|Replay\|Permission\|RequestID\|Version\|Conflict' ./backend ./backend/internal/records ./backend/internal/webapi ./backend/internal/tasks` | 0 | 27.29 | 通过 |
| phase01-review-audit | `node tools/phase01-review.cjs R/daybook.exe` | 0 | 24.01 | 通过 |
| phase01-review-split-audit | `node tools/phase01-review.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 24.3 | 通过 |
| restore | `python -X utf8 D/new-restore.py` | 0 | 0.82 | 通过 |
| calendar-workspace-smoke-audit | `node tools/calendar-workspace-smoke.cjs R/daybook.exe` | 0 | 14.96 | 通过 |
| calendar-workspace-smoke-split-audit | `node tools/calendar-workspace-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 14.81 | 通过 |
| knowledge-smoke-audit | `node tools/knowledge-smoke.cjs R/daybook.exe --acceptance` | 0 | 6.48 | 通过 |
| knowledge-smoke-split-audit | `node tools/knowledge-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe --acceptance` | 0 | 6.52 | 通过 |
| countdown-smoke-audit | `node tools/countdown-smoke.cjs R/daybook.exe` | 0 | 10.89 | 通过 |
| countdown-smoke-split-audit | `node tools/countdown-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 11.18 | 通过 |
| detail-smoke-audit | `node tools/detail-smoke.cjs R/daybook.exe` | 0 | 3.9 | 通过 |
| review03-layout-audit | `node tools/review03-layout.cjs R/daybook.exe` | 0 | 70.92 | 通过 |
| detail-smoke-split-audit | `node tools/detail-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 4.18 | 通过 |
| review03-layout-split-audit | `node tools/review03-layout.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 69.75 | 通过 |
| routing-smoke-audit | `node tools/routing-smoke.cjs R/daybook.exe` | 0 | 7.96 | 通过 |
| routing-smoke-split-audit | `node tools/routing-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 7.84 | 通过 |
| phase02-review-audit | `node tools/phase02-review.cjs R/daybook.exe` | 0 | 3.83 | 通过 |
| page-lifecycle-smoke-audit | `node tools/page-lifecycle-smoke.cjs R/daybook.exe` | 0 | 2.4 | 通过 |
| phase02-review-split-audit | `node tools/phase02-review.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 4.17 | 通过 |
| habit-appearance-smoke-audit | `node tools/habit-appearance-smoke.cjs R/daybook.exe` | 0 | 7.68 | 通过 |
| legacy-theme-smoke-audit | `node tools/legacy-theme-smoke.cjs R/daybook.exe` | 0 | 9.86 | 通过 |
| habit-offline-day-smoke-audit | `node tools/habit-offline-day-smoke.cjs R/daybook.exe` | 0 | 2.19 | 通过 |
| habit-offline-smoke-audit | `node tools/habit-offline-smoke.cjs R/daybook.exe` | 0 | 11.9 | 通过 |
| habit-upgrade-smoke-16-audit | `node tools/habit-upgrade-smoke.cjs R/daybook.exe O/frontend --bad-manifest` | 0 | 8.46 | 通过 |
| controls-audit | `node tools/controls.test.mjs --browser` | 0 | 1.14 | 通过 |
| dialog-audit | `node tools/dialog-browser.test.mjs R/daybook.exe` | 0 | 3.2 | 通过 |
| health-integration-smoke-audit | `node tools/health-integration-smoke.cjs R/daybook.exe` | 0 | 26.72 | 通过 |
| models-audit | `node tools/assistant-models-smoke.cjs` | 0 | 4.55 | 通过 |
| release-audit | `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-release.ps1 -Release R` | 0 | 12.21 | 通过 |
| node-audit | `node --test tools/almanac.test.mjs tools/calendar-editor-rule.test.mjs tools/calendar-finance.test.mjs tools/calendar-layout.test.mjs tools/calendar-range.test.mjs tools/calendar-task.test.mjs tools/controls.test.mjs tools/countdown-dates.test.mjs tools/countdown-milestones.test.mjs tools/countdown-time-grid.test.mjs tools/countdown-workdays.test.mjs tools/dialog-browser.test.mjs tools/dialog.test.mjs tools/finance-calculator.test.mjs tools/finance-periods.test.mjs tools/finance-reports.test.mjs tools/habit-companion.test.mjs tools/habit-export.test.mjs tools/habit-timer.test.mjs tools/holidays.test.mjs tools/knowledge-ai-stream.test.mjs tools/knowledge-ai-writing.test.mjs tools/knowledge-contracts.test.mjs tools/knowledge-format.test.mjs tools/knowledge-graph-layout.test.mjs tools/knowledge-history.test.mjs tools/knowledge-slash.test.mjs tools/knowledge-templates.test.mjs tools/knowledge-uploads.test.mjs tools/navigation-layout.test.mjs tools/page-lifecycle.test.mjs tools/task-time-block.test.mjs tools/tasks-board-grid.test.mjs tools/tasks-board-model.test.mjs tools/tasks-calendar-grid.test.mjs tools/tasks-calendar-plan.test.mjs tools/tasks-calendar-time.test.mjs tools/tasks-drafts.test.mjs tools/tasks-focus.test.mjs tools/tasks-matrix.test.mjs tools/tasks-query.test.mjs` | 0 | 0.62 | 通过 |
| models-split-audit | `node tools/assistant-models-smoke.cjs --split` | 0 | 5.79 | 通过 |
| vet-audit | `go vet ./...` | 0 | 5.07 | 通过 |
| go-audit | `go test -count=1 -timeout=6m -json ./...` | 0 | 18.62 | 通过 |
| smoke-split-audit | `node tools/smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 214.56 | 通过 |
| smoke-audit | `node tools/smoke.cjs R/daybook.exe` | 0 | 215.19 | 通过 |
| phase03-review-edge | `node tools/phase03-review.cjs R/daybook.exe` | 1 | 5.79 | 测试用单页上下文不能开第二标签，改用共享上下文。edge2 过此步，edge3 全过 |
| phase03-review-split-edge | `node tools/phase03-review.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 1 | 6.06 | 测试用单页上下文不能开第二标签，改用共享上下文。edge2 过此步，edge3 全过 |
| habit-mobile-smoke-audit | `node tools/habit-mobile-smoke.cjs R/daybook.exe` | 0 | 12.94 | 通过 |
| knowledge-mobile-smoke-audit | `node tools/knowledge-mobile-smoke.cjs R/daybook.exe` | 0 | 13.72 | 通过 |
| phase03-review-edge2 | `node tools/phase03-review.cjs R/daybook.exe` | 1 | 6.2 | 辅助客户端给旧支出接口附加请求号，400。按旧契约省略，edge3 全过 |
| phase03-review-split-edge2 | `node tools/phase03-review.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 1 | 6.31 | 辅助客户端给旧支出接口附加请求号，400。按旧契约省略，edge3 全过 |
| knowledge-mobile-smoke-split-audit | `node tools/knowledge-mobile-smoke.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 13.66 | 通过 |
| phase03-review-edge3 | `node tools/phase03-review.cjs R/daybook.exe` | 0 | 6.11 | 通过 |
| phase03-review-split-edge3 | `node tools/phase03-review.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 6.29 | 通过 |
| review03-drafts-before | `node tools/review03-drafts.cjs O/daybook.exe` | 1 | 3.92 | 旧版七项失败。双 audit 通过 |
| review03-detail-before | `node tools/review03-detail.cjs O/daybook.exe` | 1 | 6.67 | 旧版丢字段、解绑、跨步拒绝失败。双 audit 通过 |
| review03-layout-before | `node tools/review03-layout.cjs O/daybook.exe` | 1 | 76.53 | 旧版焦点、偏好、底栏失败。双 audit 通过 |
| phase03-review-reverse | `node tools/phase03-review.cjs R/daybook.exe` | 0 | 6.49 | 键盘双向及全部 H 用例通过 |
| phase03-review-split-reverse | `node tools/phase03-review.cjs R/daybook-backend.exe R/daybook-frontend.exe` | 0 | 6.57 | 键盘双向及全部 H 用例通过 |

追加的 reverse 两轮在 edge3 基础上分别按 Enter 固定和取消固定、上移和下移、隐藏和显示，保存后重读本地值。目录 history-single-yFcFFo、history-split-Gzxt5m。另有一次外层 Python 拼接命令在解析阶段失败，修正换行后执行，无业务写入，不计为已启动测试。

### 独立分项复现与开发中间检查

在同一工作目录另行执行的子项，下列为独立回报的证据，未叠加进主审计数。以主审重跑的两个打包模式为最终判断。

| 命令 | 范围及结果 | 退出 / 后续 |
|---|---|---|
| `node tools/review03-detail.cjs O/daybook.exe` | 旧版四例失败 detail-Pi2nrX | 1，修后独立构建 detail-cd25jo 为 0 |
| `node tools/review03-detail.cjs artifacts/_review03-detail-build/daybook.exe` 和 `node tools/detail-smoke.cjs artifacts/_review03-detail-build/daybook.exe` | 修复及原详情回归通过 | 各 0 |
| `go test -count=1 ./backend/internal/records` | 通过，含旧指纹兼容。见 artifacts/_review03-detail-build/records2.log | 0 |
| `node tools/review03-drafts.cjs O/daybook.exe` | 旧版七例失败 drafts-fzgTTK | 1，工作区分离前端 drafts-cwVxkX 通过 |
| `node tools/review03-layout.cjs O/daybook.exe` | 旧版四断言失败 layout-DKcalS | 1，工作区分离前端 layout-YiV5Uf 通过 |
| 分离开发中间检查，完整参数未留档 | 仅保留上列截图索引，不用于签收。实际双部署命令见主表 review03-drafts 和 review03-layout | 以主表为准 |

### 覆盖与例外

Go 全量按无斜杠的顶层 Test 统计，运行 715，通过 711，默认跳过 4。TestSQLiteBaseline、TestIntegrityScale、TestKnowledgeQueryScale、TestTransferScale 显式开启通过，计时在第一轮，未当作新构建性能。20 个包通过，7 个包无测试。定向 -race 仅覆盖筛选命中的用例，webapi 在此过滤下无用例。Node 默认 201 中通过 200，原生弹窗需明确指定程序而跳过，dialog-audit 已单跑通过。另有 controls 浏览器检查。go vet 通过。无实机、真实服务、生产数据或长时间稳定性证明。

- N 在 1366 浅、375 深、768 浅、320 浅下逐个点击 25 键及 3 子入口，检查标题、内容、活动状态、助手返回。R 验证原地址与 30 次切换 30 次列表读取。S 两套综合约 215 秒，含任务排程、专注、复盘、财务、知识与记录等，见各自原日志。K 另测日历、知识库验收与移动输入降级。
- V 每模式 51 条 PASS。九档 360×800、390×844、430×932、768×1024、1024×768、1280×800、1366×768、1440×900、1920×1080。另测 844×390、320×568 及 1400/1399、1151/1150、981/980、801/800、741/740、621/620 各高 810。每档只断言公共外壳和编辑器，不外推到全部业务组合。design-smoke 另测主题密度、CSS 200% 缩放及表单操作。原生缩放待验。
- D 真实写后断开响应，以相同请求包重放只增一版。E 旧附加字段、断开配对、跨步后退。F 单模式 7 例。H 102 行按 50/50/2 共 102 个唯一 ID。实际双标签冲突保留另一输入。混排标题及 12345678.91 元支出从 list 读回，360 和 1366 无根容器横向溢出。
- T 使用 D/new-restore.py 创建临时目录，O 创建闰日旧记录并拒绝新包 400。R 单程序更新、错实例 409、混合字段 400、同号重放、同号异包及旧版本 409。停本测试子进程后用只读 SQLite 检查 records 的正文、提醒、距离、能量及数值，health_details 版本 1→2，task_requests 对应成功键数 0→1。执行 daybook-backup create、verify、restore 至新目录后分离版修改，单程序重启副本版本 3、键数 2，源库仍为 2 和 1。四次 integrity_check 均 ok，foreign_key_check 无行。临时库不保留。数据库版本 v10，无新迁移。
- v16→v17 缺资源和清单错误均保留旧缓存及待同步包，正式切换后原包同步同号重放总量仍 500 mL。未模拟生产磁盘故障。Go 原有迁移用例随全量运行，未取用户历史库。

## 性能

同机同脚本前半段，独立进程。冷测从 goto 至首行可见各 1 次，不含进程启动。热测为 40 次饮水与体重交替，API 为另发的 40 次成功列表读取。P50/P95 为最近秩，毫秒。旧版在后续历史断言失败，前段请求成功。首轮并发 audit 受其他套件影响，下表取增加键盘双向断言之前的 edge3，非严格同负载基准。

| 版本 | 冷测 | 切页 P50 / P95 | API P50 / P95 | 页面列表 GET |
|---|---:|---|---|---:|
| O 单程序 | 224 | 65.39 / 77.90 | 1.76 / 2.18 | 40 |
| R 单程序 | 230 | 64.86 / 82.47 | 1.85 / 2.17 | 40 |
| R 分离 | 250 | 62.88 / 78.19 | 1.97 / 2.61 | 40 |

未证明提速或显著退化。12 次布局弹窗开合后按钮数不变。SQLite 3.50.3、WAL、外键开启、最大连接 1。三轮串行和三轮混合各 200 操作，错误 0。串行等待 0，混合累计等待次数各 236、238、241，累计时长 1.055、1.099、0.942 秒。混合各类 n=75，查询与事务 P50/P95 均 1.537/2.517，日历 4.587/20.356，任务 4.005/31.273，知识 7.087/31.199，报告 14.011/38.786。独立万篇知识检索中位 5.428，备份约 1010，恢复约 3102。未改连接策略，未逐条统计 SQL 或做长时堆采样。

## 证据目录

截图位于 artifacts/phase-review/phase-03，下列为最小复核集。截图不含真实业务数据，均为本机忽略产物，另可按表重新生成。before 代表原构建，部分原构建反例在修复后再次重放。

| 专项 | 旧单程序 | 新单程序 | 新分离版 |
|---|---|---|---|
| 详情 | detail-r7EOu8 | detail-OZ9bmQ | detail-SZUaeU |
| 草稿 | drafts-nW8TS3 | drafts-ykl1oR | drafts-omdlw9 |
| 视口 | layout-xllX3Z | layout-32yAwZ | layout-lIF2Dl |
| 历史 | history-single-6VwtGW | history-single-SDM9Ym | history-split-9BjIzn |

抽看桌面与深色手机首页、编辑器、知识库、失效详情、长金额、late-alert 修复前后。D/sample.png 为部分原图拼接，原始图按目录核实。导航全页截图另见 navigation-pages-smoke 两份日志首行。
