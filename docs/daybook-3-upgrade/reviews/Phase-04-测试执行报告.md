# Phase 04　测试执行报告

2026-12-29 · daybook-3-upgrade · 293b68d0ac5c1458c99c5808bf694e93025889c4 · 开始时未暂存 61、未跟踪 22、暂存 0。范围为设置中心及其依赖。

## 运行边界

仓库根目录 E:/Code/ProjectsCode/WorkSpace/Codex/ToDoLists。Windows amd64、Go 1.24.0、Node v22.22.0、Edge 159.0.4402.78、Playwright 项目依赖。所有下列命令均从仓库根执行。程序用独立临时目录和回环端口 0，服务端和浏览器隔离。未读正式 data、未停用户程序、未部署、未用真实外部服务。模拟只在测试。测试时核查 tools/package.json、各入口及其引用的服务启动、路径、网络与清理代码。测试子进程的 TEMP、TMP 和 GOTMPDIR 指向本次工作目录，去除真实 WAL 路径。未调整系统环境。

本机证据根为 artifacts/_review04-293b68d，以下用 D 代称。日志文件名为标识加 .log，runs.jsonl 为原始命令数组、退出码和秒数。基线见 D/status.txt、baseline.json、before。目录 A 为 artifacts/release-7c76f3b4fb594488b2c88cf85006bf19，旧 v18。B 为 artifacts/release-4aa2b3e51a474e369d149875cf484484，第一轮修复。C 为 artifacts/release-56f71166a93342afb39c41a60a3ae6eb，复审 v19。V 为 artifacts/release-94e8c36485b247619916160e08bd12c3，旧 v17。下表以上述代号替代绝对目录。S 是相应目录的 daybook.exe，BF 是同目录的 daybook-backend.exe 和 daybook-frontend.exe 两个独立参数。开发态 --dev 或 --source 读取工作区资源。node --test 的展开清单见原始日志。表中退出 0 表示本行通过，1 表示该次失败，末次结果另列。不得用总行数代替独立测试数。

## 结果与重测

|范围|运行结果与失败处理|
|---|---|
|最终批次|68 条 -final 中 67 条初次通过。旧主题重载在 6 秒内未完成，另两次同样超时。两份诊断副本均能通过，但 v19 探针观测到 reload 发起后才 popstate。补菜单退栈及背景解锁断言后原上限下连续三次通过。见 017。最终 68 项均有通过证据|
|第一批|69 条 -rev，单程序 smoke 和两模式 review03-drafts 失败。首屏助手忽略提前点击，旧测试的实例模拟不同步。补受控阻塞、错配拒绝、正确实例回读，两个模式均复验。其余 66 条通过。Go 代码与最终批一致，专项无需重复统计|
|主审增量|before 八条断言失败，after 通过。second-before 两条断言失败，second-dev 通过。提取共享夹具后的六条 -check、五个偏好往返两条 -links 和外观、隐私扩展 scope 两条均通过。详见 007–013。诊断探针非正式测试|
|Go|全量 27 个包，20 包有用例并通过，7 包无测试文件。顶层 723 通过、0 失败、4 个按需跳过。TestSQLiteBaseline、TestIntegrityScale、TestKnowledgeQueryScale、TestTransferScale 另跑均通过。go vet 全仓通过。四包完整 -race 通过，未跑其余包竞态|
|Node|全量 203 项中 202 通过、1 跳过。dialog-browser 带程序参数补跑 1/1，controls 浏览器 13/13 包含重复范围，不相加|
|构建与离线|3.0.0-dev，dirty=true，C 清单提交 293b68d，资源标识 e3bf682849dab6ecfe156c2726396d06477fe6ed0d16c8c6fe284b6aa4859fb8。4 个 exe SHA-256 和 370 个前端文件逐字节验证。错配、篡改副本、v17 和 v18 到 v19、安装失败回退、离线重放保持 500 mL 均通过|
|写入复核|review04-write 依次拒绝空、负、零、小数、50001，接受 1、50000。两次 requestSubmit 后只新增一次 POST，后端已写时中断回执，提示未知，刷新为 3434。Python sqlite3 以 mode=ro 读仅本轮 settings-review-FzJvnx 与 settings-review-C4nWAs 下 daybook.db，SELECT value FROM prefs WHERE key='goal' 均为 3434，task_meta 按 list_id 分组均仅清单 2 一条。PRAGMA integrity_check 均 ok，foreign_key_check 均 0 行|
|备份|review04-restore 的临时目录 review04-restore-AsV40E。停测试进程后执行 daybook-backup create、verify、restore 到新目录。恢复目标 2345、策略关闭 48 小时保留 5 份、归档 ID 相同。副本改为 2567，同 requestId 的饮水两次提交仅新增一条。重启副本仍两条，源仍一条，再核验通过|
|权限|单程序临时自签 HTTPS 实测未配对 401、配对 200、九个受限读取 403、轮换后 401。TestManagementAccess、TestKnowledgeBackupAccess 等核对服务端权限、恢复、旧实例与删除。未覆盖实际局域网与手机信任链|

## 资源与性能

time18 和 time19 使用同一脚本、单程序、独立临时库，预置一条自定义清单和目标。五轮交替先后，均完成。冷样本从首次访问到概览九字段返回，不含启动进程。热样本在常规与概览间往返，每轮 20 次，从发起 Hash 导航到九字段就绪，含自动化等待。按从小到大第 50 和 95 个值取分位。

|版本|五次首开 ms|热样本|P50 / P95 / 最大 ms|请求|
|---|---|---|---|---|
|v18|229、271、279、315、296|100|20 / 24 / 43|六个概览来源每轮各 21 次|
|v19|278、241、315、321、295|100|20 / 29 / 45|同上，无重复请求增长|

未证实持续性性能退化。SQLite 3.50.3、WAL、外键开、busy 5000、maxOpen 1。串行和混合各三轮每轮 200 操作均零错误。串行无等待，混合等待 240、236、243 次，累计约 3.049、1.935、1.784 秒。混合查询 75 样本 P50/P95 为 2.528/6.638 ms，事务 2.580/6.638 ms，日历 8.083/58.309 ms，待办 6.750/64.724 ms，知识库 10.711/66.257 ms。知识库 100、1000、5000、10000 合成规模各测查询、完整性或传输，万条恢复样本 4920.35 ms。与其他测试并行，未作容量承诺。未进行长时间堆剖析。

## 截图与人工查看

artifacts/phase-review/phase-04/ 内，损坏归档前后为 data-AgadWR/broken-only.png 和 data-uedb0B/broken-only.png。C 另有 data-8wsHMn、channels-CfWu79、center-single-DkpcdA、center-split-wj30lZ。共用夹具复测截图为 center-single-ghs7QM 与 center-split-hzESdR。查看桌面常规、手机深色长选项、QQ 弹窗及归档前后，正常与异常证据分开。实际宽高为 360×800、390×844、430×932、768×1024、1024×768、1280×800、1366×768、1440×900、1920×1080、844×390，另测 1400/1399、1151/1150、981/980、801/800、741/740、621/620 各宽度配高 800。每模式 22×11，另测 320、375 和 2 倍 CSS 缩放。任一组合页面或关键控件越界即失败。无脚本异常。模拟 IME、触屏与 CSS 缩放不能替代真实中文软键盘、浏览器原生缩放和读屏。

## 并行专项记录

下列专项日志与主审日志分开，重跑结果已在上表统计，不再相加。

|命令或证据|范围、初次退出与原因|修复后|
|---|---|---|
|node tools/review04-channels.cjs A/S|1，旧目标及渠道均 200|独立 go build -o D/rev-channels/daybook.exe . 后同脚本和 phase04-channels 均 0，C 两模式 0|
|go test -count=1 ./backend/internal/reminders -run TestSettingsGuardedWrites|1，缺失行、跳过版本更新仍成功|早期 TestQQReminder 检出同名 qq 键，改用 channel.qq。go test -count=1 ./backend/internal/reminders 及 go test -count=1 ./backend/internal/reminders ./backend -run 'Test(Settings\|Channel\|Management\|QQ\|Pause)' 均 0|
|D/assistant/tests.txt，包含每条子命令和退出码|pre-go 1，原不识别实例。pre-browser、pre-instance、pre-welcome2 各 1，见 004–006。pre-welcome 1 为测试上下文初始化问题|post-go、post-browser、post-welcome、go-test、models 全部 0，C 的 W 与 M 两模式 0|
|node tools/phase04-data.cjs A/S|data-pre 1，损坏归档遗漏。直接 go build -buildvcs=false 的分离版 data-split 1，缺注入显示版本警告|data-post 0。scripts/build.cmd -Target all 生成 1e1fc3e7f75748939125b18e907521f3，双端 data-final 和恢复均 0，C 再验 0|
|go test -count=1 ./backend -run 'TestSystem\|TestSettingsStorage\|Test.*Backup.*Access' -v|data-go 5 项|退出 0|

## 主审逐命令执行表

主审 169 条记录，包括故障复现和多轮重复。表中标识同时指明场景与日志文件。每行退出码和耗时按原记录写入。scale-rev 子进程额外传 KB_TRANSFER_SCALE=1。出现 1 的八次记录见上方复测说明。

|日志标识与范围|实际命令|退出码|耗时秒|
|---|---|---|---|
|before|<code>node tools/review04-center.cjs A/daybook.exe</code>|1|3.87|
|after|<code>node tools/review04-center.cjs A/daybook-backend.exe A/daybook-frontend.exe --dev</code>|0|2.91|
|layout-dev|<code>node tools/review04-layout.cjs A/daybook-backend.exe A/daybook-frontend.exe --dev</code>|0|8.05|
|build-rev|<code>cmd.exe /d /c scripts/build.cmd -Target all</code>|0|6.86|
|review04-channels-rev|<code>node tools/review04-channels.cjs B/daybook.exe</code>|0|2.37|
|review04-channels-split-rev|<code>node tools/review04-channels.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|3.28|
|review04-center-rev|<code>node tools/review04-center.cjs B/daybook.exe</code>|0|5.95|
|review04-center-split-rev|<code>node tools/review04-center.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|8.97|
|review04-layout-rev|<code>node tools/review04-layout.cjs B/daybook.exe</code>|0|13.6|
|review04-layout-split-rev|<code>node tools/review04-layout.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|13.42|
|phase04-wechat-rev|<code>node tools/phase04-wechat.cjs B/daybook.exe</code>|0|8.77|
|phase04-settings-rev|<code>node tools/phase04-settings.cjs B/daybook.exe</code>|0|23.19|
|phase04-wechat-split-rev|<code>node tools/phase04-wechat.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|6.52|
|phase04-data-rev|<code>node tools/phase04-data.cjs B/daybook.exe</code>|0|4.54|
|phase04-data-split-rev|<code>node tools/phase04-data.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|5.42|
|phase04-channels-rev|<code>node tools/phase04-channels.cjs B/daybook.exe</code>|0|5.79|
|phase04-settings-split-rev|<code>node tools/phase04-settings.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|25.78|
|phase04-channels-split-rev|<code>node tools/phase04-channels.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|6.64|
|phase04-shared-rev|<code>node tools/phase04-shared.cjs B/daybook.exe "C:/Program Files/Git/usr/bin/openssl.exe"</code>|0|5.61|
|smoke-rev|<code>node tools/smoke.cjs B/daybook.exe</code>|1|51.16|
|navigation-layout-smoke-rev|<code>node tools/navigation-layout-smoke.cjs B/daybook.exe</code>|0|10.73|
|navigation-layout-smoke-split-rev|<code>node tools/navigation-layout-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|10.1|
|sqlite-rev|<code>go test -count=1 -v -timeout=6m ./backend -run ^TestSQLiteBaseline$ -args -sqlite-baseline</code>|0|12.65|
|phase03-review-rev|<code>node tools/phase03-review.cjs B/daybook.exe</code>|0|9.29|
|scale-rev|<code>go test -count=1 -v -timeout=8m ./backend/internal/knowledge -run ^Test(IntegrityScale&#124;KnowledgeQueryScale&#124;TransferScale)$ -args -kb-query-scale</code>|0|24.48|
|phase03-review-split-rev|<code>node tools/phase03-review.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|9.03|
|review03-drafts-rev|<code>node tools/review03-drafts.cjs B/daybook.exe</code>|1|16.29|
|navigation-pages-smoke-rev|<code>node tools/navigation-pages-smoke.cjs B/daybook.exe</code>|0|47.41|
|navigation-pages-smoke-split-rev|<code>node tools/navigation-pages-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|46.98|
|review03-drafts-split-rev|<code>node tools/review03-drafts.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|1|15.8|
|review03-detail-rev|<code>node tools/review03-detail.cjs B/daybook.exe</code>|0|3.84|
|review03-detail-split-rev|<code>node tools/review03-detail.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|3.7|
|design-smoke-rev|<code>node tools/design-smoke.cjs B/daybook.exe</code>|0|19.13|
|design-smoke-split-rev|<code>node tools/design-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|18.14|
|review03-layout-rev|<code>node tools/review03-layout.cjs B/daybook.exe</code>|0|78.83|
|phase01-review-rev|<code>node tools/phase01-review.cjs B/daybook.exe</code>|0|24.0|
|review03-layout-split-rev|<code>node tools/review03-layout.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|76.0|
|second-before|<code>node tools/review04-center.cjs B/daybook.exe</code>|1|4.84|
|calendar-workspace-smoke-rev|<code>node tools/calendar-workspace-smoke.cjs B/daybook.exe</code>|0|18.69|
|calendar-workspace-smoke-split-rev|<code>node tools/calendar-workspace-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|18.37|
|phase01-review-split-rev|<code>node tools/phase01-review.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|25.95|
|knowledge-smoke-rev|<code>node tools/knowledge-smoke.cjs B/daybook.exe --acceptance</code>|0|7.42|
|knowledge-smoke-split-rev|<code>node tools/knowledge-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe --acceptance</code>|0|7.76|
|detail-smoke-rev|<code>node tools/detail-smoke.cjs B/daybook.exe</code>|0|5.64|
|detail-smoke-split-rev|<code>node tools/detail-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|5.58|
|countdown-smoke-rev|<code>node tools/countdown-smoke.cjs B/daybook.exe</code>|0|15.31|
|countdown-smoke-split-rev|<code>node tools/countdown-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|17.0|
|phase02-review-rev|<code>node tools/phase02-review.cjs B/daybook.exe</code>|0|6.71|
|routing-smoke-rev|<code>node tools/routing-smoke.cjs B/daybook.exe</code>|0|15.18|
|routing-smoke-split-rev|<code>node tools/routing-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|15.34|
|phase02-review-split-rev|<code>node tools/phase02-review.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|7.94|
|page-lifecycle-smoke-rev|<code>node tools/page-lifecycle-smoke.cjs B/daybook.exe</code>|0|4.05|
|habit-offline-day-smoke-rev|<code>node tools/habit-offline-day-smoke.cjs B/daybook.exe</code>|0|3.68|
|habit-appearance-smoke-rev|<code>node tools/habit-appearance-smoke.cjs B/daybook.exe</code>|0|11.29|
|legacy-theme-smoke-rev|<code>node tools/legacy-theme-smoke.cjs B/daybook.exe</code>|0|20.32|
|habit-offline-smoke-rev|<code>node tools/habit-offline-smoke.cjs B/daybook.exe</code>|0|13.56|
|controls-rev|<code>node tools/controls.test.mjs --browser</code>|0|1.56|
|smoke-split-rev|<code>node tools/smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|251.7|
|dialog-rev|<code>node tools/dialog-browser.test.mjs B/daybook.exe</code>|0|4.83|
|second-dev|<code>node tools/review04-center.cjs B/daybook-backend.exe B/daybook-frontend.exe --dev</code>|0|5.48|
|race-rev|<code>go test -race -count=1 -timeout=4m ./backend ./backend/internal/reminders ./backend/internal/assistant ./cmd/frontend</code>|0|189.91|
|habit-upgrade-smoke-17-rev|<code>node tools/habit-upgrade-smoke.cjs B/daybook.exe V/frontend --bad-manifest</code>|0|11.68|
|models-rev|<code>node tools/assistant-models-smoke.cjs</code>|0|4.62|
|release-rev|<code>powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-release.ps1 -Release B</code>|0|13.65|
|node-rev|<code>node --test tools/almanac.test.mjs tools/calendar-editor-rule.test.mjs tools/calendar-finance.test.mjs tools/calendar-layout.test.mjs tools/calendar-range.test.mjs tools/calendar-task.test.mjs tools/controls.test.mjs tools/countdown-dates.test.mjs tools/countdown-milestones.test.mjs tools/countdown-time-grid.test.mjs tools/countdown-workdays.test.mjs tools/dialog-browser.test.mjs tools/dialog.test.mjs tools/finance-calculator.test.mjs tools/finance-periods.test.mjs tools/finance-reports.test.mjs tools/habit-companion.test.mjs tools/habit-export.test.mjs tools/habit-timer.test.mjs tools/holidays.test.mjs tools/knowledge-ai-stream.test.mjs tools/knowledge-ai-writing.test.mjs tools/knowledge-contracts.test.mjs tools/knowledge-format.test.mjs tools/knowledge-graph-layout.test.mjs tools/knowledge-history.test.mjs tools/knowledge-slash.test.mjs tools/knowledge-templates.test.mjs tools/knowledge-uploads.test.mjs tools/navigation-layout.test.mjs tools/page-lifecycle.test.mjs tools/settings-center.test.mjs tools/task-time-block.test.mjs tools/tasks-board-grid.test.mjs tools/tasks-board-model.test.mjs tools/tasks-calendar-grid.test.mjs tools/tasks-calendar-plan.test.mjs tools/tasks-calendar-time.test.mjs tools/tasks-drafts.test.mjs tools/tasks-focus.test.mjs tools/tasks-matrix.test.mjs tools/tasks-query.test.mjs</code>|0|0.64|
|models-split-rev|<code>node tools/assistant-models-smoke.cjs --split</code>|0|6.1|
|health-integration-smoke-rev|<code>node tools/health-integration-smoke.cjs B/daybook.exe</code>|0|29.31|
|vet-rev|<code>go vet ./...</code>|0|7.86|
|restore-rev|<code>node tools/review04-restore.cjs B</code>|0|1.87|
|habit-upgrade-smoke-18-rev|<code>node tools/habit-upgrade-smoke.cjs B/daybook.exe A/frontend --bad-manifest</code>|0|13.39|
|go-rev|<code>go test -count=1 -timeout=6m -json ./...</code>|0|23.47|
|build-final|<code>cmd.exe /d /c scripts/build.cmd -Target all</code>|0|9.87|
|review04-channels-final|<code>node tools/review04-channels.cjs C/daybook.exe</code>|0|3.62|
|review04-channels-split-final|<code>node tools/review04-channels.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|4.18|
|review04-center-final|<code>node tools/review04-center.cjs C/daybook.exe</code>|0|9.53|
|review04-center-split-final|<code>node tools/review04-center.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|11.9|
|knowledge-mobile-smoke-rev|<code>node tools/knowledge-mobile-smoke.cjs B/daybook.exe</code>|0|20.94|
|habit-mobile-smoke-rev|<code>node tools/habit-mobile-smoke.cjs B/daybook.exe</code>|0|21.4|
|review04-layout-final|<code>node tools/review04-layout.cjs C/daybook.exe</code>|0|18.31|
|review04-layout-split-final|<code>node tools/review04-layout.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|18.28|
|knowledge-mobile-smoke-split-rev|<code>node tools/knowledge-mobile-smoke.cjs B/daybook-backend.exe B/daybook-frontend.exe</code>|0|21.57|
|phase04-wechat-final|<code>node tools/phase04-wechat.cjs C/daybook.exe</code>|0|10.64|
|phase04-settings-final|<code>node tools/phase04-settings.cjs C/daybook.exe</code>|0|30.04|
|phase04-data-final|<code>node tools/phase04-data.cjs C/daybook.exe</code>|0|4.75|
|phase04-wechat-split-final|<code>node tools/phase04-wechat.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|10.14|
|phase04-data-split-final|<code>node tools/phase04-data.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|4.94|
|phase04-settings-split-final|<code>node tools/phase04-settings.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|26.81|
|phase04-channels-final|<code>node tools/phase04-channels.cjs C/daybook.exe</code>|0|6.49|
|phase04-channels-split-final|<code>node tools/phase04-channels.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|6.24|
|navigation-layout-smoke-final|<code>node tools/navigation-layout-smoke.cjs C/daybook.exe</code>|0|8.45|
|navigation-layout-smoke-split-final|<code>node tools/navigation-layout-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|9.09|
|review04-write-final|<code>node tools/review04-write.cjs C/daybook.exe</code>|0|2.75|
|phase03-review-final|<code>node tools/phase03-review.cjs C/daybook.exe</code>|0|10.22|
|review04-write-split-final|<code>node tools/review04-write.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|3.3|
|phase03-review-split-final|<code>node tools/phase03-review.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|9.08|
|review03-drafts-final|<code>node tools/review03-drafts.cjs C/daybook.exe</code>|0|5.92|
|review03-drafts-split-final|<code>node tools/review03-drafts.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|5.67|
|navigation-pages-smoke-final|<code>node tools/navigation-pages-smoke.cjs C/daybook.exe</code>|0|46.98|
|navigation-pages-smoke-split-final|<code>node tools/navigation-pages-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|46.56|
|review03-detail-final|<code>node tools/review03-detail.cjs C/daybook.exe</code>|0|3.5|
|review03-detail-split-final|<code>node tools/review03-detail.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|3.66|
|design-smoke-final|<code>node tools/design-smoke.cjs C/daybook.exe</code>|0|18.29|
|design-smoke-split-final|<code>node tools/design-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|17.77|
|review03-layout-final|<code>node tools/review03-layout.cjs C/daybook.exe</code>|0|75.54|
|phase01-review-final|<code>node tools/phase01-review.cjs C/daybook.exe</code>|0|24.43|
|review04-center-check|<code>node tools/review04-center.cjs C/daybook.exe</code>|0|4.96|
|review04-center-split-check|<code>node tools/review04-center.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|5.22|
|review03-layout-split-final|<code>node tools/review03-layout.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|78.51|
|review04-layout-check|<code>node tools/review04-layout.cjs C/daybook.exe</code>|0|11.0|
|calendar-workspace-smoke-final|<code>node tools/calendar-workspace-smoke.cjs C/daybook.exe</code>|0|17.99|
|phase01-review-split-final|<code>node tools/phase01-review.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|27.43|
|knowledge-smoke-final|<code>node tools/knowledge-smoke.cjs C/daybook.exe --acceptance</code>|0|7.67|
|calendar-workspace-smoke-split-final|<code>node tools/calendar-workspace-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|18.52|
|knowledge-smoke-split-final|<code>node tools/knowledge-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe --acceptance</code>|0|8.14|
|review04-layout-split-check|<code>node tools/review04-layout.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|14.41|
|review04-write-check|<code>node tools/review04-write.cjs C/daybook.exe</code>|0|3.91|
|detail-smoke-final|<code>node tools/detail-smoke.cjs C/daybook.exe</code>|0|6.73|
|review04-write-split-check|<code>node tools/review04-write.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|3.72|
|countdown-smoke-final|<code>node tools/countdown-smoke.cjs C/daybook.exe</code>|0|17.46|
|detail-smoke-split-final|<code>node tools/detail-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|5.87|
|countdown-smoke-split-final|<code>node tools/countdown-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|17.64|
|phase02-review-final|<code>node tools/phase02-review.cjs C/daybook.exe</code>|0|7.34|
|routing-smoke-split-final|<code>node tools/routing-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|13.24|
|routing-smoke-final|<code>node tools/routing-smoke.cjs C/daybook.exe</code>|0|13.85|
|phase02-review-split-final|<code>node tools/phase02-review.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|6.73|
|page-lifecycle-smoke-final|<code>node tools/page-lifecycle-smoke.cjs C/daybook.exe</code>|0|3.89|
|habit-offline-day-smoke-final|<code>node tools/habit-offline-day-smoke.cjs C/daybook.exe</code>|0|3.66|
|habit-appearance-smoke-final|<code>node tools/habit-appearance-smoke.cjs C/daybook.exe</code>|0|13.02|
|review04-center-links|<code>node tools/review04-center.cjs C/daybook.exe</code>|0|6.6|
|habit-offline-smoke-final|<code>node tools/habit-offline-smoke.cjs C/daybook.exe</code>|0|14.34|
|review04-center-split-links|<code>node tools/review04-center.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|5.87|
|smoke-final|<code>node tools/smoke.cjs C/daybook.exe</code>|0|254.43|
|smoke-split-final|<code>node tools/smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|255.2|
|legacy-theme-smoke-final|<code>node tools/legacy-theme-smoke.cjs C/daybook.exe</code>|1|23.13|
|controls-final|<code>node tools/controls.test.mjs --browser</code>|0|1.9|
|dialog-final|<code>node tools/dialog-browser.test.mjs C/daybook.exe</code>|0|4.37|
|habit-upgrade-smoke-17-final|<code>node tools/habit-upgrade-smoke.cjs C/daybook.exe V/frontend --bad-manifest</code>|0|11.61|
|models-final|<code>node tools/assistant-models-smoke.cjs</code>|0|5.57|
|release-final|<code>powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-release.ps1 -Release C</code>|0|14.94|
|node-final|<code>node --test tools/almanac.test.mjs tools/calendar-editor-rule.test.mjs tools/calendar-finance.test.mjs tools/calendar-layout.test.mjs tools/calendar-range.test.mjs tools/calendar-task.test.mjs tools/controls.test.mjs tools/countdown-dates.test.mjs tools/countdown-milestones.test.mjs tools/countdown-time-grid.test.mjs tools/countdown-workdays.test.mjs tools/dialog-browser.test.mjs tools/dialog.test.mjs tools/finance-calculator.test.mjs tools/finance-periods.test.mjs tools/finance-reports.test.mjs tools/habit-companion.test.mjs tools/habit-export.test.mjs tools/habit-timer.test.mjs tools/holidays.test.mjs tools/knowledge-ai-stream.test.mjs tools/knowledge-ai-writing.test.mjs tools/knowledge-contracts.test.mjs tools/knowledge-format.test.mjs tools/knowledge-graph-layout.test.mjs tools/knowledge-history.test.mjs tools/knowledge-slash.test.mjs tools/knowledge-templates.test.mjs tools/knowledge-uploads.test.mjs tools/navigation-layout.test.mjs tools/page-lifecycle.test.mjs tools/settings-center.test.mjs tools/task-time-block.test.mjs tools/tasks-board-grid.test.mjs tools/tasks-board-model.test.mjs tools/tasks-calendar-grid.test.mjs tools/tasks-calendar-plan.test.mjs tools/tasks-calendar-time.test.mjs tools/tasks-drafts.test.mjs tools/tasks-focus.test.mjs tools/tasks-matrix.test.mjs tools/tasks-query.test.mjs</code>|0|0.7|
|models-split-final|<code>node tools/assistant-models-smoke.cjs --split</code>|0|6.72|
|health-integration-smoke-final|<code>node tools/health-integration-smoke.cjs C/daybook.exe</code>|0|31.4|
|vet-final|<code>go vet ./...</code>|0|8.25|
|restore-final|<code>node tools/review04-restore.cjs C</code>|0|2.22|
|phase04-shared-final|<code>node tools/phase04-shared.cjs C/daybook.exe "C:/Program Files/Git/usr/bin/openssl.exe"</code>|0|2.94|
|habit-upgrade-smoke-18-final|<code>node tools/habit-upgrade-smoke.cjs C/daybook.exe A/frontend --bad-manifest</code>|0|13.55|
|go-final|<code>go test -count=1 -timeout=6m -json ./...</code>|0|23.46|
|habit-mobile-smoke-final|<code>node tools/habit-mobile-smoke.cjs C/daybook.exe</code>|0|14.38|
|knowledge-mobile-smoke-final|<code>node tools/knowledge-mobile-smoke.cjs C/daybook.exe</code>|0|15.06|
|knowledge-mobile-smoke-split-final|<code>node tools/knowledge-mobile-smoke.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|14.14|
|legacy-theme-smoke-one|<code>node tools/legacy-theme-smoke.cjs C/daybook.exe</code>|1|17.98|
|legacy-theme-smoke-two|<code>node tools/legacy-theme-smoke.cjs C/daybook.exe</code>|1|19.38|
|probe19|<code>node D/probe.cjs C/daybook.exe</code>|0|9.47|
|probe18|<code>node D/probe.cjs A/daybook.exe</code>|0|12.81|
|legacy-theme-smoke-stable1|<code>node tools/legacy-theme-smoke.cjs C/daybook.exe</code>|0|11.85|
|legacy-theme-smoke-stable2|<code>node tools/legacy-theme-smoke.cjs C/daybook.exe</code>|0|9.04|
|legacy-theme-smoke-stable3|<code>node tools/legacy-theme-smoke.cjs C/daybook.exe</code>|0|12.46|
|time18|<code>node tools/review04-center.cjs A/daybook.exe --timings</code>|0|1.64|
|time19|<code>node tools/review04-center.cjs C/daybook.exe --timings</code>|0|2.07|
|scope|<code>node tools/review04-center.cjs C/daybook.exe</code>|0|5.21|
|scope-split|<code>node tools/review04-center.cjs C/daybook-backend.exe C/daybook-frontend.exe</code>|0|5.33|
|time19-1|<code>node tools/review04-center.cjs C/daybook.exe --timings</code>|0|1.71|
|time18-1|<code>node tools/review04-center.cjs A/daybook.exe --timings</code>|0|2.04|
|time18-2|<code>node tools/review04-center.cjs A/daybook.exe --timings</code>|0|2.2|
|time19-2|<code>node tools/review04-center.cjs C/daybook.exe --timings</code>|0|2.5|
|time19-3|<code>node tools/review04-center.cjs C/daybook.exe --timings</code>|0|2.19|
|time18-3|<code>node tools/review04-center.cjs A/daybook.exe --timings</code>|0|2.17|
|time18-4|<code>node tools/review04-center.cjs A/daybook.exe --timings</code>|0|2.24|
|time19-4|<code>node tools/review04-center.cjs C/daybook.exe --timings</code>|0|2.42|
