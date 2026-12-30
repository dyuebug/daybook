# Phase 07 测试执行报告

2026-12-30 · 第 1 轮 · daybook-3-upgrade · HEAD 3c73801c324f648fdbc17677cfca111f0ce392e1。审前工作区有 31 项跟踪修改、23 个未跟踪文件，无暂存。范围为 Phase 07 统一 AI 智能中枢和受影响入口。

## 环境和基线

Windows、Go 1.24.0、Node 22.22.0、Playwright 驱动 Edge 159.0.4402.78。临时数据库、随机回环端口与模拟身份。服务响应仅用本机模拟或故障注入，不访问真实模型、微信、QQ 或用户库。真实应用走原领域接口。未安装到正式目录。日志根目录 R 为 `artifacts/phase-review/phase-07/review-1798606111653/`。原有差异 original.diff，未跟踪文件及修改前内容以 original/ 和 sha.json 为准。

前后均运行 `scripts\build.cmd -Target all -NoStop`，见 before.log、after.log。前批次为 release-b60f4b01c98f48af9fba020bbaa3aa16，首轮修后批次为 release-a13ec769ddc34a82bb8cddfc77c517c3。后者经 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/verify-release.ps1 -Release artifacts/release-a13ec769ddc34a82bb8cddfc77c517c3` 复核通过，见 verify.log。程序带未提交工作区标识，不能只按 HEAD 重建。

补测仅改任务日期后切页，`node tools/review07-ui.cjs artifacts/release-a13ec769ddc34a82bb8cddfc77c517c3/daybook.exe` 断言失败（date-red.log）。补齐日期判断后以相同构建命令重建，并运行 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/verify-release.ps1 -Release artifacts/release-47b07b7dbec048b484849f4b0631d8df`，通过（final-build.log、final-verify.log）。最终批次为 `artifacts/release-47b07b7dbec048b484849f4b0631d8df`，下述浏览器和恢复命令以新目录替换首轮修后目录，改前目录保持不变。最终日志前缀为 final-single-、final-split- 加脚本名，独立运行的存储、离线、弹窗和 Node 用例为 final-storage、final-offline-upgrade、final-sr-dialog-browser 和 final-node。

## 服务与脚本

|执行命令|结果|R 内日志|
|---|---|---|
|<code>go test -v -count=1 -timeout 180s ./backend/internal/agent ./backend/internal/assistant ./backend/internal/storage ./backend -run 'TestAgent&#124;TestStrictModel&#124;TestModel&#124;TestDaybookBackupCLI'</code>|32 个顶层测试通过。矩阵中的 Go 用例可按 Test 前缀查找|targeted.log|
|`go test -count=1 -timeout 180s ./...`|21 个有测试的包通过|fullgo.log|
|`go vet ./...`|退出 0|fullvet.log|
|<code>go test -race -count=1 -timeout 180s ./backend/internal/agent ./backend/internal/assistant ./backend -run 'TestAgent&#124;TestStrictModel&#124;TestModel'</code>|三个包指定用例通过，非全仓竞态检查|race.log|
|`node --test tools/*.test.mjs`|225 中 224 通过、0 失败、1 项需要程序路径|node.log|
|`node tools/dialog-browser.test.mjs artifacts/release-a13ec769ddc34a82bb8cddfc77c517c3/daybook.exe`|单独补跑上项，1 通过|sr-dialog-browser.log|
|`node tools/habit-upgrade-smoke.cjs artifacts/release-a13ec769ddc34a82bb8cddfc77c517c3/daybook.exe artifacts/release-b60f4b01c98f48af9fba020bbaa3aa16/frontend --bad-manifest`|v24 → v25，资源失败、错误清单仍可离线使用，队列保留，恢复后同号同步健康、习惯各 500 mL|offline-upgrade.log|
|`node tools/review07-storage.cjs artifacts/phase-review/phase-07/storage-head-1798606215818/old artifacts/release-a13ec769ddc34a82bb8cddfc77c517c3`|旧库、回退、恢复写入、大历史、完整性通过。Node SQLite 提示实验性接口|storage.log|

## 两种部署

下表中 P 分别替换为 `artifacts/release-a13ec769ddc34a82bb8cddfc77c517c3/daybook.exe` 和 `artifacts/release-a13ec769ddc34a82bb8cddfc77c517c3/daybook-backend.exe artifacts/release-a13ec769ddc34a82bb8cddfc77c517c3/daybook-frontend.exe`，每行分别执行一次，全部退出 0。单程序另在 review07-ui 和 review07-compat 末尾加 `--after`，review07-models 加 `--shots`。改前使用 `artifacts/release-b60f4b01c98f48af9fba020bbaa3aa16/daybook.exe` 配合这三个脚本的 `--before`。脚本使用既有 Playwright 模块，按本机安装位置传入 NODE_PATH。

|命令|通过的场景|日志，双模式前缀 sr-、dr-|
|---|---|---|
|`node tools/review07-ui.cjs P`|8 项基线偏差归零，脚本异常 0。触控示例、组合输入事件、Tab、Esc、Ctrl+Enter、双击单发、旋转、100 条历史、冲突留稿、异常回执回查、确认后任务数 1|review07-ui.log|
|`node tools/review07-models.cjs P`|分配回读、保存、冲突、断网、重读、32 项、末行操作、焦点、44px 热区|review07-models.log|
|`node tools/review07-compat.cjs P`|系统 v1、合成长文本不解释 HTML，反复进出 12 次各 12 次会话和模型读取，另测稳定配色|compat.log、colors.log|
|`node tools/agent07-smoke.cjs P`|历史、编辑、取消、停止、丢响应回查、同号重试、版本冲突与旧入口|agent07-smoke.log|
|`node tools/models07-smoke.cjs P`|场景分配、未保存保护、窄屏深色、能力探测与统计持久化|models07-smoke.log|
|`node tools/phase04-settings.cjs P`|11 类设置，1366、768、375、320，配对端不请求管理接口|phase04-settings.log|
|`node tools/phase04-wechat.cjs P`|模拟微信、QQ 入口、冲突、渠道测试防重、离页取消、模型错误与未知回执|phase04-wechat.log|
|`node tools/smoke.cjs P`|桌面和移动主烟测，十类 CRUD、编辑、搜索、统计、日历、任务 AI、习惯、专注、消息及通知|single-main.log、split-main.log|

## 首跑异常与复测

1. 新增 `go test -count=1 -timeout 90s ./backend -run '^TestAgentReview'` 首次暴露 4 组行为偏差。修后运行 `go test -count=3 -timeout 90s ./backend/internal/agent ./backend -run 'TestAgent|TestStrictModel'` 并复跑上述专项、全量与竞态。
2. 临时源快照被 Go 递归枚举，首次全量测试和 vet 退出 1（allgo.log、vet.log）。仅在临时快照根加独立 go.mod 隔离，原命令复跑退出 0。没有排除项目包。恢复脚本首次误用 tasks/lists 返回 404，改用实际 tasks/catalog 后复跑成功。
3. ui-before.log 记录 8 项偏差，涉及小屏布局、双向旋转、键盘、空白、失效编辑和旧草稿。模型页另有焦点与反馈偏差。前后截图位于 `artifacts/phase-review/phase-07/ui-before/`、`ui-after/`，各 46 张同名图。使用同脚本、同视口、合成输入及相同操作阶段，时间、标识和构建号可不同。reply.png 通过一次性替换读取响应提供合成长回复，用于纯文本展示检查。初次抓图碰到主题切换中间帧，补等主题及动画结束，并核对 --paper 和 --ink 后重拍。基线和双模式的 *-colors.log 均证实稳定值与色板相符。未修改应用主题来适应截图。
4. 覆盖 360×800、390×844、430×932、768×1024、1024×768、1280×800、1366×768、1440×900、1920×1080、740×360、844×390。另查 1400/1399、1151/1150、981/980、801/800、761/760、741/740、621/620 宽度边界。浅深色、紧凑、舒适、大字按场景抽查，未做全部笛卡尔组合。CDP 1.5 倍仅检查 visualViewport.scale。移动视口为模拟。

## 恢复和性能

以 HEAD 归档单独编译 Phase 06 后端与备份工具，旧归档用新版恢复、启动升级。建已确认及待确认任务，再备份恢复，原号重放仍一条。确认待办后重启共两条。扩至 1002 计划、1004 操作，核对完整性与外键。最后用旧工具恢复旧备份。未让旧程序写新库。

最终批次的两种部署各执行上述 8 项，16 次退出码均为 0。仅改日期、导入资料和旧对话的离开保护均通过。工作区脚本均为 0 偏差、0 控制台异常。离线、备份、Node 和弹窗独立复跑通过，Node 的独立浏览器项仍须另传程序参数。

|回环 GET，毫秒|首次|热请求 40 次 P50|P95|
|---|---:|---:|---:|
|2 个计划|1.12|0.74|1.34|
|1002 个计划取最近 100|4.32|2.49|3.19|
|1002 个计划按请求号回查|0.87|0.37|0.66|
|最终批次 2 个计划|1.06|0.81|1.16|
|最终批次 1002 个计划取最近 100|4.01|2.08|2.63|
|最终批次 1002 个计划按请求号回查|0.56|0.39|0.56|

最终批次 100 条刷新单次计时为单程序 60 ms、分离 47 ms。主烟测结束工作集分别为 40.82 和 37.54 MiB。

首轮 100 条刷新单次记录为改前 48 ms、改后单程序 50 ms、分离 51 ms。主烟测结束服务工作集分别 41.18、37.66 MiB。并行测试有干扰，不能据此认定提速、退化或长期无泄漏。实际外部服务、物理设备和生产部署见[人工清单](Phase-07-人工验收清单.md)。
