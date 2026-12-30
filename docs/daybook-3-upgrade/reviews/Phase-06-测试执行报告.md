# Phase 06　测试执行报告

2026-12-30 · 第一轮独立审查及修复后第二轮复核 · `daybook-3-upgrade` / `991b68b238e6bbec775a30ac1cd8bafd2ce7c6ed` + 未提交的 Phase 06 工作区。原有 24 项内容修改、21 个未跟踪文件，暂存为空。结论 **CONDITIONAL_PASS**。

## 环境和参数

执行目录 `E:\Code\ProjectsCode\WorkSpace\Codex\ToDoLists`。Go 1.24.0 windows/amd64，Node 22.22.0，Playwright 驱动 Edge。全新临时浏览器上下文、回环随机端口、临时 SQLite 和合成数据。只停止本次子进程。模拟外部服务、HTTP 延迟和回执异常只用于测试。所有日志名相对 A。以下大写占位符按字面替换，D 为两个参数。

- A = `artifacts/phase-review/phase-06`
- O = `artifacts/release-63d1a89ca577455a882e832e2df5ee5e/daybook.exe`
- S = `artifacts/release-f1945727abf54c2dbea498df6e2c741e/daybook.exe`
- D = `artifacts/release-f1945727abf54c2dbea498df6e2c741e/daybook-backend.exe artifacts/release-f1945727abf54c2dbea498df6e2c741e/daybook-frontend.exe`
- V = `artifacts/phase-review/phase-06/dev-1798565510314/daybook-backend.exe artifacts/phase-review/phase-06/dev-1798565510314/daybook-frontend.exe --dev`，仅中间诊断

## 首次复现与修复后验证

|实际命令|初跑退出及原因|复测与证据|
|---|---|---|
|`node tools/palette06-smoke.cjs O`|0，既有冒烟未暴露新问题|review-preflight.log，补 Q/R/U/W|
|`node tools/review06-capture.cjs O`|1，9 个失败断言，含预填、日期、数量、可见性及非法编号|capture-r1-final-before.log。参数 V 修复后 0，capture-r1-final-after.log，最终 Q 两部署均 0|
|`node tools/review06-locate.cjs O` 分步加入断言|1，重试后旧错、超过 12 秒、损坏响应误判删除，独立注入 401 也失败|review-locate-before.log、review-locate-malformed-evidence.log、review-locate-pair.log。参数 V 后 0，review-locate-final.log，最终 R 再验|
|`go test ./backend -run "^TestDiscover(LongBodyHighlight\|OvernightSummary)" -count=1 -v -timeout 90s`|1，两项失败，截词及跨日摘要|sources-red.log，修复后 G 全过|
|`node tools/review06-ui.cjs before O`|0 仅采样，57 场景记录 8 异常|ui-before-recheck.log 及 ui-before/measurements.json|
|`node tools/review06-ui.cjs dev V`|复看首轮截图发现字段绘制越过操作栏，补命中断言。复跑 1，搜索 401 提示仍不对|ui-dev-recheck.log，再修后 U 通过|
|U `node tools/review06-ui.cjs after S`|0，57 场景，0 异常|ui-after-review.log，含 12 次打开关闭、重试定位、焦点与按钮命中|
|W `node tools/review06-workspaces.cjs before O` 及 `node tools/review06-workspaces.cjs after S`|各 0，旧版只采样高亮和日期，新版断言 200 字和区间|review-ws-before-history.log、review-ws-after-history.log。13 工作区、长文展开、两条重叠跨日、原件、快捷新增、刷新、旧搜索、前进后退|

上一行中的 before 与 after 使用各自独立数据库。复跑图像脚本时会更新同名文件，须另存本轮证据或使用新轮次目录。正则中的竖线为 Markdown 转义，实际参数不含反斜线。

## 后端、前端和构建

|命令|结果与退出状态|证据|
|---|---|---|
|G `go test ./backend -run "^TestDiscover" -count=1 -v -timeout 90s`|0，11 项，2.016 秒，含万条与查询计划|sources-final.log|
|G `go test -race ./backend -run "^TestDiscover(Records\|GuardAndBounds\|CalendarVisibility\|CalendarWindowBoundary\|FinancePrivacyAndChoices\|KnowledgeScope\|Cancelled\|LongBodyHighlight\|OvernightSummary)" -count=1 -v -timeout 90s`|0，9 项，7.064 秒，未做全仓竞态|sources-race.log|
|`go test -count=1 -timeout 240s ./...`|0，20 个有测试包通过|review-final-go.log|
|`go vet ./...`|0，无诊断|review-final-vet.log|
|N `node --test tools/*.test.mjs`|0，224 通过，0 失败，1 需程序参数，已单独通过|review-final-node.log|
|`scripts\build.cmd -Target all -NoStop`|0，单程序、后端、分离前端、备份工具均在新目录|review-build.log|
|`powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/verify-release.ps1 -Release artifacts/release-f1945727abf54c2dbea498df6e2c741e`|0，四个产物同批哈希通过|review-verify.log|

## 最终批次浏览器回归

下列 18 次独立执行均返回 0，无失败项。界面范围详见[最终报告](Phase-06-最终审查报告.md)。

|代号|命令|范围|退出与结果|日志|
|---|---|---|---|---|
|P|`node tools/palette06-smoke.cjs S`|中文、特殊字符、19 条分页、乱序、失败恢复、设置、主题、收藏、触控与组合事件|0，通过|palette06-smoke-single-review.log|
|P|`node tools/palette06-smoke.cjs D`|中文、特殊字符、19 条分页、乱序、失败恢复、设置、主题、收藏、触控与组合事件|0，通过|palette06-smoke-split-review.log|
|C|`node tools/capture06-smoke.cjs S`|十一种真实表单、选区、写后回读、双击、丢响应、409、401|0，通过|capture06-smoke-single-review.log|
|C|`node tools/capture06-smoke.cjs D`|十一种真实表单、选区、写后回读、双击、丢响应、409、401|0，通过|capture06-smoke-split-review.log|
|L|`node tools/locate06-smoke.cjs S`|七领域、14 次重核，删除、隐藏、范围变动、最近文档、重复实例|0，通过|locate06-smoke-single-review.log|
|L|`node tools/locate06-smoke.cjs D`|七领域、14 次重核，删除、隐藏、范围变动、最近文档、重复实例|0，通过|locate06-smoke-split-review.log|
|Q|`node tools/review06-capture.cjs S`|预填退出、离线边界、同号一次写入、伪成功、横屏反馈|0，通过|review06-capture-single-review.log|
|Q|`node tools/review06-capture.cjs D`|预填退出、离线边界、同号一次写入、伪成功、横屏反馈|0，通过|review06-capture-split-review.log|
|R|`node tools/review06-locate.cjs S`|第二页同名长文、焦点、超时、重试、损坏响应、401|0，通过|review06-locate-single-review.log|
|R|`node tools/review06-locate.cjs D`|第二页同名长文、焦点、超时、重试、损坏响应、401|0，通过|review06-locate-split-review.log|
|B|`node tools/smoke.cjs S`|新旧 CRUD、十类记录、任务、日历、模拟 QQ 和五渠道、重载|0，通过|smoke-single-review.log|
|B|`node tools/smoke.cjs D`|新旧 CRUD、十类记录、任务、日历、模拟 QQ 和五渠道、重载|0，通过|smoke-split-review.log|
|B|`node tools/page-lifecycle-smoke.cjs S`|切页、保留输入、合并刷新、回读|0，通过|page-lifecycle-smoke-single-review.log|
|B|`node tools/navigation-pages-smoke.cjs D`|1366、375、768、320 宽各 25 个顶层页和三条子路由|0，通过|navigation-pages-smoke-split-review.log|
|B|`node tools/calendar-workspace-smoke.cjs S --mobile`|移动日历|0，通过|calendar-workspace-smoke-single-review.log|
|B|`node tools/dialog-browser.test.mjs S`|Node 跳过的实际弹窗测试，1/1|0，通过|dialog-browser.test-single-review.log|
|B|`node tools/home-workbench-smoke.cjs D`|首页空库、大列表、双布局、草稿和队列|0，通过|home-workbench-smoke-split-review.log|
|B|`node tools/phase04-settings.cjs D`|设置 11 分类，四宽度及共享权限|0，通过|phase04-settings-split-review.log|

## T 持久化和离线恢复

W 首次 after 创建的 `artifacts/settings-review-YSXDpQ` 已停服。用 `node -` 通过子进程以 `S -port 0 -data artifacts/settings-review-YSXDpQ` 重启，POST discover 读取到唯一目标，退出 0，见 review-restart.log。用 `python -X utf8 -` 以 SQLite mode=ro 查询 quick_check、foreign_key_check、records 中对应 kind=note 和合成正文的数量，退出 0，分别为 ok、空、1，见 review-db.log。

`node A/restore-check.cjs` 退出 0，见 review-backup.log。仅针对以上合成源目录，执行同批 daybook-backup.exe 的 `create -backup B -data 源`、`verify -backup B` 和 `restore -backup B -data 新目录`。B 与新目录分别为 A/db-check-sEmvAe 下的 backup、restored。任务数据库 v10，4 个文件和目录，完整性、外键、业务摘要均通过。恢复后启动回读、写入新备忘录、再启动，两次均各得原始和新增记录一条。未测试生产目录及真实附件规模。

## 性能与覆盖边界

混合 10000 条短样本，来源顺序为待办、日程、备忘录、文档、笔记、倒数日、财务。各来源 20/20 召回，分页 7+7+6，无重复。单日首 8 项热读，11 组各 10 次平均耗时的中位数依次为 0.764、6.554、0.768、1.453、0.266、0.537、1.172 ms。计时不含 HTTP、220 ms 防抖或绘制。无同条件充分统计支持速度提升结论。

浏览器触屏、Meta 键、组合输入为模拟。未运行真机、真实微信或模型、生产外网共享、真实历史数据迁移、冷库高并发、全量内存泄漏分析。故障注入不能证明生产网络质量。详见[人工步骤](Phase-06-人工验收清单.md)。
