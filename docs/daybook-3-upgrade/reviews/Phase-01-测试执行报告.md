# Phase 01 测试执行报告

2026-12-29（北京时间） · 首轮审查与修复后复审 · 分支 `daybook-3-upgrade` · HEAD `f283fc420198c34b92bd0b65dc6f1848a64c01d1` · 开始时无暂存、未暂存或新增文件。结论针对本轮未提交工作区，范围与运行证据见[审查索引](README.md)。

## 执行边界与批次

工作目录 `E:\Code\ProjectsCode\WorkSpace\Codex\ToDoLists`，Windows amd64、Go 1.24、Node 22、Edge、PowerShell。测试进程在独立临时目录与随机回环端口运行，合成数据、模拟传输，未接入正式数据、账号或外发服务。所有路径以仓库根为基准。下列目录和截图由 Git 忽略，换环境需重跑。测试用例代码与本报告保留。

- D 代表 `artifacts/_rev01-f283-1815`。主审命令在 D/runs.jsonl，每次执行的输出在 D/标签.log。附表按执行完成时间排列。Go 以顶层 Test 名统计，子测试不重复计算。跳过的项目不计入通过。
- R1、R2、R3 分别为 `artifacts/release-067418f364d740c98d87ce2bd423ab06`、`artifacts/release-2dc8bea13ef44ddc8f6a63fddb5f58be`、`artifacts/release-bb6bb78068ce4326bf16c035bf54b1c1`。R2 完成二审后台及异步修正，R3 增加账本样式修复。S 表示相应批次 daybook.exe，F 表示依次传 daybook-backend.exe 和 daybook-frontend.exe。
- R3 构建时间 2026-12-29T10:45:08Z，版本 3.0.0-dev，dirty=true，资源摘要 `fb367a4165c6eeb77fb5907126825a54caf8e8ca24411094d2a4ee591ea83b87`。四个二进制各自摘要见该目录 manifest.json，独立清单摘要见 manifest.sha256。未安装或覆盖任何正式程序。

## 运行结果

|范围|执行及结果|首次问题、处置与复测|
|---|---|---|
|Go 全量|普通含覆盖 test4 用时 19.18 秒，竞态 race4 用时 165.90 秒。各 713 项中 709 通过、4 跳过、0 失败。vet4 通过。apierror 语句覆盖 100%、jobs 76.9%、cmd/frontend 47.7%、buildinfo 38.5%|test 与 race 各 704 通过、4 跳过、1 失败。TestWechatSessionWriteFailure 暴露游标恢复掩盖业务失败，拆分结果后两种全量均通过，随后补测至最终计数|
|按需测试|TestSQLiteBaseline 普通及 race 均通过。TestIntegrityScale、TestKnowledgeQueryScale、TestTransferScale 使用子进程 KB_TRANSFER_SCALE=1 和 -kb-query-scale 通过|上述四个为默认跳过项。万篇搜索中位 5.571 ms，备份 1013.32 ms、恢复 3145.56 ms。5000 和 10000 篇大导出按预期拒绝 413|
|慢请求|TestIntegrityDeadlines 长模式通过，命令 47.23 秒|46 秒请求越过普通写时限，直连、代理、校验开关和取消按断言通过。未实际等待业务 300 秒上限|
|权限及重放|QQ 与系统 HTTP 定向先失败，修复后通过。TestQQSessionSecretRetention 注入失败验证 500 与回滚|首次 red 观察到旧 QQ 写任务和 405 文本。green 因旧自然语言夹具只设置内存会话失败，改临时真实绑定后 qqfixed 通过。清密钥两项断言由失败变通过|
|前端|node-css 共 186 项全部通过。生命周期浏览器专项先失败后通过，额外重复三次|模拟旧响应、失联、空对象、通知重绘、切日失败、迟到弹窗。写后刷新失败、已入库丢回执、明确拒绝分别回读 1、1、0。重绘重按回车由 2 条变 1 条|
|发布|R3 四目标及 test-release 均通过，故障脚本通过。旧格式 1 兼容。源码页面探测正确为 0，错配为 2|早期 PowerShell 找不到 Get-FileHash，改用脚本已有摘要实现。手工组合探测受执行策略限制，改用隔离脚本复测。清单时间、dirty、开发资源、异常版本和纯 API 误认均先失败后通过。篡改副本、第二目标失败和目录冲突均拒绝，原件保留|
|综合回归|R2 单程序/分离 204.28/204.33 秒。R3 分别 204.18/203.69 秒，均 0|首轮分离复盘预期 2 实得 3。核对临时库，前项提醒样本在复盘跨分钟时过期，改为投递断言后按版本完成并回读。复盘断言不变|
|专项回归|R2 两种部署日历、倒数日、知识库 acceptance 通过。单程序生命周期、健康、习惯外观、跨日、离线、旧外壳升级通过。R3 重跑 v11/v12→v13，均 0|缺资源与错误清单回退保留队列，重连后饮水 500 mL，重复回放不增量。知识库仅覆盖所列专项|
|独立页面|R3 单程序 20.77 秒、分离 22.56 秒，均 0|审查夹具初版定位屏外入口、错误计入预期 400、默认页面上下文无法开第二标签，分别修正入口、限定保存响应、显式新建上下文。额外账本夹具曾因新类别被取消及选错下拉失败，改用正确账户与可用类别。旧 R2 的 360 宽两项断行，R3 两模式三档逐项通过|
|HTTPS 与恢复|临时 Python 脚本 access-2、restore-2 分别退出 0|保存临时脚本首次缺换行，解析阶段退出 1，修正重跑。临时证书只信任测试回环。未配对 401，配对后诊断 403，撤销后提交 401，列表无变化。逻辑备份按原权限，本机方能创建整库快照。R3 单程序写 1 条停服，CLI create、verify、restore 到空白新路径各 0，分离模式回读并新增，重启单程序回读 2 条，原库重开 1 条|

## 补充定向命令

仍从仓库根运行。下表记录独立复审时的定向执行，和主审全量有重叠，不加到总通过数中。PS 前缀为 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File`。含竖线的测试表达式用引号。

|命令|范围、失败与最终退出状态|
|---|---|
|`go test -count=1 -timeout=60s ./backend/internal/finance ./backend/internal/reminders ./backend/internal/assistant -run '^Test(SchedulerCancelBlockedReadiness\|RunStopsBeforeNextDelivery\|WechatRestoreReadFailure\|WechatCursorRetry\|WechatReceiverRestartIdle)$'`|就绪阻塞、投递取消、恢复游标与重新监听，复现后修复，1→0|
|`go test -count=1 -timeout=60s ./backend/internal/assistant -run '^TestWechat(SessionWriteFailure\|StopJoinsReceiver)$'`|会话保存及退出顺序，1→0|
|`go test -race -count=5 -timeout=3m ./backend/internal/assistant -run '^TestWechat'`|微信模拟，0|
|`go test -race -count=5 -timeout=2m ./backend/internal/finance ./backend/internal/reminders -run '^Test(Scheduler\|RunStops)'`|调度与取消，0|
|`go test -count=1 ./cmd/frontend -run 'Test(MalformedVersionResponse\|VersionResponseRequiresUpstreamApproval)'`|异常响应及上游授权，1→0|
|`go test ./internal/buildinfo -run TestCompareWorktreeState`|工作区标识差异，1→0，另由全量复核|
|`node --test tools/page-lifecycle.test.mjs`|解析后取消，1→0，7 项通过|
|`node tools/page-lifecycle-smoke.cjs S`|跨页、重复点击及异常回执，1→0，脚本使用开发资源|
|`pwsh ./scripts/build.ps1 -Target single -DebugBuild -NoStop` 和 `pwsh ./scripts/build.ps1 -Target frontend`|单目标、兼容开关，均 0|
|`PS scripts/test-release.ps1 -Release artifacts/release-3a2185bf5c0148ceb4300862b28fb4a8`|旧格式测试适配后 0，只有格式 2 提供新增清单完整性校验|
|`daybook-backup.exe create -data source -backup snapshot`、`verify -backup snapshot`、`restore -data copy -backup snapshot`|D/restore.py 在新临时目录调用 R3 工具，均 0。按 ID 和标题核对恢复库及原库|

## 性能复测

使用[原夹具](../08-SQLite性能基线.md)，SQLite 3.50.3、WAL、外键 1、busy_timeout 5000 ms、cache_size -2048、主池 1。串行、混合各 3 轮，每轮 200 个观察值，八项各 75 样本，错误 0。下列均为毫秒。等待为连接池累计值，事务与子查询有重叠，不能相加解释端到端时间。

|操作|串行 P50|串行 P95|混合 P50|混合 P95|
|---|---:|---:|---:|---:|
|开始事务|0|0|0|5.032|
|事务内查询|1.575|2.669|1.534|2.466|
|持有事务|1.716|2.669|1.539|2.510|
|日历|2.006|3.139|5.038|23.977|
|任务|1.547|2.684|4.546|27.688|
|知识检索|1.541|2.517|6.720|44.696|
|报表|2.039|3.172|13.738|45.006|
|导入|24.492|45.325|31.238|46.589|

串行等待为 0，混合每轮 239/240/240 次，累计 3.3896912 秒。各库最终 825 笔与分录对账通过。万条任务首屏仍只展示 100 行。以下来自 tasks-load-perf，不同负载均为新建的合成库。

|任务数|三轮就绪时间 ms|API 数 / 页数|响应字节|堆 KiB|
|---:|---|---|---:|---|
|200|337 / 254 / 226|3 / 1|92,356|2343–2344|
|2000|279 / 246 / 243|12 / 10|926,257|3173|
|10000|464 / 423 / 444|52 / 50|4,643,140|6662|

无用户设备对照、长期内存曲线、生产写入或独占机器负载。不能由此断定性能退化或增加连接。

## 页面证据

截图根 `artifacts/phase-review/phase-01/`。R3 的 `single-VJWkBb/`、`split-ssvYrm/` 各 79 张，含首页、健康、习惯报告各 22 种尺寸及 CSS 125% 缩放，空态、明暗弹窗、服务异常、冲突、知识库两密度与三档账本。9 种基准尺寸为 360×800、390×844、430×932、768×1024、1024×768、1280×800、1366×768、1440×900、1920×1080，附 844×390 横屏及 620/621、740/741、800/801、980/981、1150/1151、1399/1400 两侧。自动检查整页宽度，人工抽查截图。R2 的 `single-FXNypH/ledger-360.png` 为修复前，`extra-rL3Tdp/scale.png` 为额外 1.25 页面缩放。输入法为合成事件，浏览器触摸为模拟。Node 内置 SQLite 有实验性告警，预期保存 400 和 503 未掩盖其他异常。真机、真实账号和未运行场景见[人工清单](Phase-01-人工验收清单.md)。

## 主审执行明细

使用实际参数归一化显示，星号表示运行时传入本机展开的测试文件列表。命令按相同脚本和不同标签逐次留档。0 表示对应执行通过，1 表示该次失败，原因和重测见上表。命令中含括号或竖线的参数作为单个字符串传入。临时脚本与中间构建只在本机证据目录。

|标签|实际命令|退出码|秒|
|---|---|---:|---:|
|prebuild|`go build -buildvcs=false -o D/base.exe .`|0|5.63|
|precheck|`go test -count=1 -run TestSystemDiagnostics\|TestQQBindingLifecycle\|TestCountdownReplay\|TestScheduler\|TestIntegrityDeadlines ./backend/... ./cmd/frontend`|0|3.71|
|red|`go test -count=1 -timeout=30s -run TestQQRevoked\|TestSystemMethods ./backend ./backend/internal/assistant`|1|1.47|
|green|`go test -count=1 -timeout=60s -run TestQQ\|TestRestoreQQ\|TestSystem\|TestSettings ./backend ./backend/internal/assistant ./backend/internal/reminders ./cmd/frontend`|1|2.43|
|qqfixed|`go test -count=1 -timeout=60s -run TestQQ\|TestRestoreQQ\|TestSystem\|TestSettings ./backend ./backend/internal/assistant ./backend/internal/reminders ./cmd/frontend`|0|2.24|
|sqlite|`go test ./backend -run ^TestSQLiteBaseline$ -count=1 -v -args -sqlite-baseline`|0|6.45|
|kb|`go test -v -count=1 -timeout=8m ./backend/internal/knowledge -run ^Test(IntegrityScale\|KnowledgeQueryScale\|TransferScale)$ -args -kb-query-scale`|0|13.36|
|ui0|`node tools/phase01-review.cjs D/base.exe`|1|10.49|
|ui1|`node tools/phase01-review.cjs D/base.exe`|1|14.07|
|vet|`go vet ./...`|0|5.1|
|test|`go test -json -count=1 -cover -timeout=6m ./...`|1|26.04|
|node|`node --test tools/*.test.mjs`|0|0.85|
|slow|`go test -count=1 ./cmd/frontend -run TestIntegrityDeadlines -args -long-integrity`|0|47.79|
|ui2|`node tools/phase01-review.cjs D/base.exe`|0|16.26|
|build|`cmd.exe /d /c scripts/build.cmd -Target all`|0|7.15|
|race|`go test -race -json -count=1 -timeout=8m ./...`|1|183.8|
|vet2|`go vet ./...`|0|7.35|
|release|`powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-release.ps1 -Release R1`|0|21.66|
|test2|`go test -json -count=1 -cover -timeout=6m ./...`|0|32.3|
|node2|`node --test tools/*.test.mjs`|0|0.85|
|failures|`powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-build-failures.ps1`|0|37.79|
|slow2|`go test -count=1 ./cmd/frontend -run TestIntegrityDeadlines -args -long-integrity`|0|51.66|
|knowledge-smoke|`node tools/knowledge-smoke.cjs R1/daybook.exe --acceptance`|0|7.28|
|knowledge-smoke-split|`node tools/knowledge-smoke.cjs R1/daybook-backend.exe R1/daybook-frontend.exe --acceptance`|0|7.33|
|calendar-workspace-smoke|`node tools/calendar-workspace-smoke.cjs R1/daybook.exe`|0|17.48|
|calendar-workspace-smoke-split|`node tools/calendar-workspace-smoke.cjs R1/daybook-backend.exe R1/daybook-frontend.exe`|0|17.74|
|page-lifecycle-smoke|`node tools/page-lifecycle-smoke.cjs R1/daybook.exe`|0|2.59|
|habit-offline-day-smoke|`node tools/habit-offline-day-smoke.cjs R1/daybook.exe`|0|2.71|
|countdown-smoke|`node tools/countdown-smoke.cjs R1/daybook.exe`|0|13.3|
|countdown-smoke-split|`node tools/countdown-smoke.cjs R1/daybook-backend.exe R1/daybook-frontend.exe`|0|13.33|
|habit-offline-smoke|`node tools/habit-offline-smoke.cjs R1/daybook.exe`|0|13.41|
|habit-appearance-smoke|`node tools/habit-appearance-smoke.cjs R1/daybook.exe`|0|7.7|
|habit-upgrade-smoke944f143|`node tools/habit-upgrade-smoke.cjs R1/daybook.exe D/944f143/frontend --bad-manifest`|0|11.19|
|habit-upgrade-smokef283fc4|`node tools/habit-upgrade-smoke.cjs R1/daybook.exe D/f283fc4/frontend --bad-manifest`|0|10.93|
|health-integration-smoke|`node tools/health-integration-smoke.cjs R1/daybook.exe`|0|29.68|
|qqsecret-red|`go test -count=1 ./backend/internal/assistant -run TestQQSessionSecretRetention`|1|1.24|
|smoke-split|`node tools/smoke.cjs R1/daybook-backend.exe R1/daybook-frontend.exe`|1|187.92|
|race2|`go test -race -json -count=1 -timeout=8m ./...`|0|198.04|
|smoke|`node tools/smoke.cjs R1/daybook.exe`|0|201.83|
|qqsecret|`go test -count=1 -run TestQQ\|TestRestoreQQ ./backend/internal/assistant ./backend/internal/reminders`|0|1.8|
|build-final|`cmd.exe /d /c scripts/build.cmd -Target all`|0|7.94|
|release-final|`powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-release.ps1 -Release R2`|0|19.86|
|vet3|`go vet ./...`|0|5.36|
|node3|`node --test tools/*.test.mjs`|0|0.95|
|test3|`go test -json -count=1 -cover -timeout=6m ./...`|0|27.1|
|phase01-review3|`node tools/phase01-review.cjs R2/daybook.exe`|1|18.28|
|calendar-workspace-smoke-split-final|`node tools/calendar-workspace-smoke.cjs R2/daybook-backend.exe R2/daybook-frontend.exe`|0|17.4|
|calendar-workspace-smoke-final|`node tools/calendar-workspace-smoke.cjs R2/daybook.exe`|0|17.49|
|knowledge-smoke-final|`node tools/knowledge-smoke.cjs R2/daybook.exe --acceptance`|0|7.35|
|knowledge-smoke-split-final|`node tools/knowledge-smoke.cjs R2/daybook-backend.exe R2/daybook-frontend.exe --acceptance`|0|7.51|
|countdown-smoke-final|`node tools/countdown-smoke.cjs R2/daybook.exe`|0|11.57|
|countdown-smoke-split-final|`node tools/countdown-smoke.cjs R2/daybook-backend.exe R2/daybook-frontend.exe`|0|11.96|
|page-lifecycle-smoke-final|`node tools/page-lifecycle-smoke.cjs R2/daybook.exe`|0|2.93|
|habit-offline-day-smoke-final|`node tools/habit-offline-day-smoke.cjs R2/daybook.exe`|0|2.7|
|habit-offline-smoke-final|`node tools/habit-offline-smoke.cjs R2/daybook.exe`|0|13.31|
|habit-appearance-smoke-final|`node tools/habit-appearance-smoke.cjs R2/daybook.exe`|0|8.77|
|phase01-review4a|`node tools/phase01-review.cjs R2/daybook.exe`|0|23.79|
|phase01-review4b|`node tools/phase01-review.cjs R2/daybook-backend.exe R2/daybook-frontend.exe`|0|24.1|
|health-integration-smoke-final|`node tools/health-integration-smoke.cjs R2/daybook.exe`|0|30.8|
|habit-upgrade-smoke944f143-final|`node tools/habit-upgrade-smoke.cjs R2/daybook.exe D/944f143/frontend --bad-manifest`|0|10.51|
|habit-upgrade-smokef283fc4-final|`node tools/habit-upgrade-smoke.cjs R2/daybook.exe D/f283fc4/frontend --bad-manifest`|0|9.61|
|tasks-load-perf|`node tools/tasks-load-perf.cjs R2/daybook.exe`|0|5.26|
|sqlite-final|`go test ./backend -run ^TestSQLiteBaseline$ -count=1 -v -args -sqlite-baseline`|0|8.0|
|race3|`go test -race -json -count=1 -timeout=8m ./...`|0|197.69|
|smoke-final|`node tools/smoke.cjs R2/daybook.exe`|0|204.28|
|smoke-split-final|`node tools/smoke.cjs R2/daybook-backend.exe R2/daybook-frontend.exe`|0|204.33|
|format|`node tools/node_modules/prettier/bin/prettier.cjs --no-semi --single-quote --print-width 120 --write tools/phase01-review.cjs`|0|0.25|
|vet4|`go vet ./...`|0|4.69|
|test4|`go test -json -count=1 -cover -timeout=6m ./...`|0|19.18|
|phase01-review-final|`node tools/phase01-review.cjs R2/daybook.exe`|0|22.76|
|phase01-review-split-final|`node tools/phase01-review.cjs R2/daybook-backend.exe R2/daybook-frontend.exe`|0|20.31|
|api|`go test -count=1 -race ./internal/apierror ./backend/internal/reminders`|0|42.11|
|sqlite-race|`go test -race ./backend -run ^TestSQLiteBaseline$ -count=1 -v -args -sqlite-baseline`|0|142.39|
|long4|`go test -count=1 ./cmd/frontend -run TestIntegrityDeadlines -args -long-integrity`|0|47.23|
|extra|`node D/extra.cjs`|1|7.66|
|extra2|`node D/extra.cjs`|1|4.04|
|race4|`go test -race -json -count=1 -timeout=8m ./...`|0|165.9|
|kb4|`go test -v -count=1 -timeout=8m ./backend/internal/knowledge -run ^Test(IntegrityScale\|KnowledgeQueryScale\|TransferScale)$ -args -kb-query-scale`|0|12.89|
|extra3|`node D/extra.cjs`|1|7.23|
|extra4|`node D/extra.cjs`|1|4.04|
|extra5|`node D/extra.cjs`|0|2.47|
|phase01-review-long-red|`node tools/phase01-review.cjs R2/daybook.exe`|1|20.08|
|build-css|`cmd.exe /d /c scripts/build.cmd -Target all`|0|7.39|
|release-css|`powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-release.ps1 -Release R3`|0|11.68|
|phase01-review-css|`node tools/phase01-review.cjs R3/daybook.exe`|0|20.77|
|phase01-review-split-css|`node tools/phase01-review.cjs R3/daybook-backend.exe R3/daybook-frontend.exe`|0|22.56|
|node-css|`node --test tools/*.test.mjs`|0|0.63|
|habit-upgrade-smoke944f143-css|`node tools/habit-upgrade-smoke.cjs R3/daybook.exe D/944f143/frontend --bad-manifest`|0|10.48|
|habit-upgrade-smokef283fc4-css|`node tools/habit-upgrade-smoke.cjs R3/daybook.exe D/f283fc4/frontend --bad-manifest`|0|10.0|
|restore|`python -X utf8 D/restore.py`|1|0.07|
|access|`python -X utf8 D/access.py`|1|0.06|
|restore-2|`python -X utf8 D/restore.py`|0|0.66|
|access-2|`python -X utf8 D/access.py`|0|0.51|
|smoke-split-css|`node tools/smoke.cjs R3/daybook-backend.exe R3/daybook-frontend.exe`|0|203.69|
|smoke-css|`node tools/smoke.cjs R3/daybook.exe`|0|204.18|

## 静态复核与交付检查

在仓库根执行 `git diff --check`、`gofmt -l`（本轮存在的变动 Go 文件）均退出 0 且无输出。原生 Git 的 `git status --porcelain -uall` 与报告 60 个路径逐项一致，`git diff --cached --name-only` 为空。对新增与修改文本使用 Python UTF-8 严格解码、BOM 和控制字符扫描，核对本地文档链接、74 个唯一检查点、24 个问题及测试名称。首次发现历史交接指向迁移前的 resources.go，保留原路径说明并链接新位置。将按需测试日志也纳入证据检查后，引用全部匹配。2026-12-29 18:56（北京时间）复核通过。
