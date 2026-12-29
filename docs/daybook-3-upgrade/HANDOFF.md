# Daybook 3.0 阶段交接

## 2026-12-29　Phase 01 质量审查与修后独立复审

**CONDITIONAL_PASS。停止在 Phase 01，未启动 Phase 02。** [审查索引](reviews/README.md)汇集[矩阵](reviews/Phase-01-功能验收矩阵.md)、[台账](reviews/Phase-01-问题与修复记录.md)、[执行结果](reviews/Phase-01-测试执行报告.md)、[最终差异及回退](reviews/Phase-01-最终审查报告.md)和[人工清单](reviews/Phase-01-人工验收清单.md)。

- 分支 daybook-3-upgrade，审查 HEAD f283fc420198c34b92bd0b65dc6f1848a64c01d1。开始时干净，本次修复与文档均未暂存、未提交、未推送。无新增迁移，未替换正式程序。原 62 项仍为 VERIFIED 10、TODO 52。
- 74 个阶段检查点在注明的范围内通过，24 项发现有 20 项修复后复验。已补 QQ 撤权及凭据清理、首页重提与错日、微信组合失败与停止、版本与诊断、长金额等回归。旧交接中 QQ 连接留存的描述已由本次复测更新。
- 隔离批次 `artifacts/release-bb6bb78068ce4326bf16c035bf54b1c1`，3.0.0-dev、dirty=true、清单格式 2、外壳 v13。测试输出由 Git 忽略，换环境需重建，并重新校验。整批切换前须核实数据路径、旧服务和备份，禁止拼装或自动安装。
- 020–023 延期。倒数日保存结果不明须先核对，配对端保有逻辑恢复及删除权，主题和任务读取成本留后续。真实服务、手机、正式部署与长时限未验。请先复查工作区，确认接受限制，收到明确指令方可进入 02 全局 UI 设计系统与基础组件。

## 2026-12-29　Phase 01 完成，停止于本阶段

分支 `daybook-3-upgrade`，起点与交接 HEAD 均为 `944f14301fcab217592ec45b0443ed3a251102a0`。起始工作区干净，本次变更未暂存、未提交、未推送。未安装程序、未停用户服务、未动真实数据或历史迁移。任务 01.01–01.06 已按[验收记录](06-测试与验收策略.md)验证。共 10 项 VERIFIED、52 项 TODO。

**接手先读** [根规范](../../AGENTS.md)、[任务表](22-开发进度与任务清单.md)、[运行契约](07-可靠性与运行契约.md)、[性能报告](08-SQLite性能基线.md)及 [问题复核](23-已知问题与技术债.md)。重新核对分支、工作区和现有程序，避免覆盖本轮未提交改动。

- 本机三项诊断、六项内存作业、财务失败恢复、完整性检查时限、版本清单、前端取消与业务通知已接入。技术栈、主池单连接、原写协议和配对权限不变。离线外壳 v12。
- 隔离候选包 `artifacts/release-c4fc66e443d94bb2826d4cfc9556ff6f/`，版本 `3.0.0-dev`，构建时间 `2026-12-29T09:48:41Z`，dirty 为 true。目录由 Git 忽略，换机需重新构建。切换前核对原 `-data`，避免新工作目录产生空库。未在正式环境部署。
- 常规及竞态各 694 个顶层测试通过，4 个按需项另测通过。vet 和 Node 185 项通过。双部署浏览器、随机端口 HTTPS、版本错配与发布故障注入通过。测试环境异常与未测范围见 06。
- QQ 解绑或换绑后旧助手上下文仍可存在。配对有逻辑恢复和删除权限。倒数日重发能重复创建，后写覆盖旧页。不得自动重发结果未知的写入，授权语义需产品复审。真机、真实供应商与固定端口双击均未测。

等待用户明确指令，未启动 Phase 02。[完整文件清单](#phase-01-文件清单)附在文末。以下保留上次交接快照。

## 2026-12-29　Phase 00 已完成，等待 Phase 01 指令

仓库 ToDoLists，分支 `daybook-3-upgrade`，HEAD `931c0e1e694361616619b3635149430cdb4206d6`。起始工作区干净。相对 `fced8e9c38b229c81336a551463934f560e00dd4` 仅多一次历史分析文档提交。未刷新远端，未将 Git 版本当作现有运行程序版本。

### 已交付

- 新建根 [AGENTS.md](../../AGENTS.md) 与 [升级目录 15 份中文文档](README.md)。未改业务代码、原计划、历史迁移、正式程序或用户数据。无暂存、提交或推送。
- [审计](01-现有项目审计报告.md) 覆盖 26 域、18 项架构和 6 项历史问题。[进度](22-开发进度与任务清单.md) 中 00.01–00.04 为 VERIFIED，其余 58 项均为 TODO，Phase 01 尚未启动。
- [隔离复测](06-测试与验收策略.md) 17 个有测试的 Go 包通过，677 个顶层测试通过，默认跳过的 3 个规模测试独立通过。vet、全量 race、4 个构建、Node 179/179、Edge 脚本 46/46 通过。Node 首次因临时副本缺 Prettier 失败，补齐本地依赖后复测通过。
- 文档交付检查覆盖新增文件清单、UTF-8 无 BOM、相对链接、表格结构、模块编号、任务字段及依赖、源码路径与行号范围。历史说明保留原文，已知偏差见 [D03–D05](23-已知问题与技术债.md)。

### 接手时先看

1. 先核对授权与 [规范](../../AGENTS.md)，运行 `git status --short --branch`、`git rev-parse HEAD`、`git diff --stat`、`git diff --cached --stat`。若仍未提交，当前新增文件属于应保留的既有成果。后续变化以新工作区实查为准。
2. 取得 Phase 01 指令后，按 [01.01–01.06](22-开发进度与任务清单.md) 建立新对照。建议先从财务调度错误观测开始，独立核查知识库超时和多目标安装回退。单连接从测量开始，切页、离线、QQ 解绑和配对备份按动作做隔离回归，再校正旧说明。
3. 每项先补失败用例，记录旧行为、落地范围、回归证据和未验证项。写入应核对原件、版本、回执和最终笔数。更新 06、22、23、24 和本页，阶段完结停止等待。

### 风险与边界

已确认调度错误被忽略和完整性检查时限不一致。混装属于结构风险，尚未复现。万篇知识库夹具实测有等待，无法推断用户卡顿。日历乱序与习惯跨日专项已通过，跨页和跨缓存版本组合仍待验证。不能由这些结果推断漏账、数据损坏或越权。

没有授权真实迁移、恢复、停止用户服务、覆盖正式产物或发布。未验证真机、真实渠道、外部模型和生产负载。日志位置和复跑命令见 [06](06-测试与验收策略.md)。下阶段详细设计待对应指令后补充。

## Phase 01 文件清单

按交接时 Git 工作区统计，共 69 个文件，修改 42 个，新增 27 个。忽略目录中的临时产物单列于验收记录。

| 目录 | 修改 | 新增 |
|---|---|---|
| . | [README.md](../../README.md)、[Start-Daybook.cmd](../../Start-Daybook.cmd)、[main.go](../../main.go) | — |
| backend | [routes.go](../../backend/routes.go)、[server.go](../../backend/server.go) | [backup_access_test.go](../../backend/backup_access_test.go)、[countdown_replay_test.go](../../backend/countdown_replay_test.go)、[sqlite_baseline_test.go](../../backend/sqlite_baseline_test.go)、[system.go](../../backend/system.go)、[system_test.go](../../backend/system_test.go) |
| backend/internal/assistant | [http.go](../../backend/internal/assistant/http.go)、[inbox.go](../../backend/internal/assistant/inbox.go)、[qq.go](../../backend/internal/assistant/qq.go)、[wechat.go](../../backend/internal/assistant/wechat.go)、[wechat_test.go](../../backend/internal/assistant/wechat_test.go) | [qq_access_test.go](../../backend/internal/assistant/qq_access_test.go) |
| backend/internal/finance | [migration.go](../../backend/internal/finance/migration.go)、[planning.go](../../backend/internal/finance/planning.go) | [scheduler_test.go](../../backend/internal/finance/scheduler_test.go) |
| backend/internal/jobs | — | [jobs.go](../../backend/internal/jobs/jobs.go)、[jobs_test.go](../../backend/internal/jobs/jobs_test.go) |
| backend/internal/knowledge | [backup_service.go](../../backend/internal/knowledge/backup_service.go) | [backup_status_test.go](../../backend/internal/knowledge/backup_status_test.go) |
| backend/internal/reminders | [scheduler.go](../../backend/internal/reminders/scheduler.go) | — |
| backend/internal/webapi | [access.go](../../backend/internal/webapi/access.go) | — |
| cmd/backend | [main.go](../../cmd/backend/main.go) | — |
| cmd/daybook-backup | [main.go](../../cmd/daybook-backup/main.go) | — |
| cmd/frontend | [main.go](../../cmd/frontend/main.go)、[main_test.go](../../cmd/frontend/main_test.go) | [integrity_test.go](../../cmd/frontend/integrity_test.go)、`cmd/frontend/resources.go`（审查时迁至 [internal/buildinfo](../../internal/buildinfo/resources.go)） |
| docs | [architecture.md](../../docs/architecture.md)、[assistant.md](../../docs/assistant.md)、[implementation.md](../../docs/implementation.md) | — |
| docs/daybook-3-upgrade | [00-项目升级总计划.md](../../docs/daybook-3-upgrade/00-项目升级总计划.md)、[03-系统架构规划.md](../../docs/daybook-3-upgrade/03-系统架构规划.md)、[06-测试与验收策略.md](../../docs/daybook-3-upgrade/06-测试与验收策略.md)、[22-开发进度与任务清单.md](../../docs/daybook-3-upgrade/22-开发进度与任务清单.md)、[23-已知问题与技术债.md](../../docs/daybook-3-upgrade/23-已知问题与技术债.md)、[24-设计决策与变更记录.md](../../docs/daybook-3-upgrade/24-设计决策与变更记录.md)、[HANDOFF.md](../../docs/daybook-3-upgrade/HANDOFF.md)、[README.md](../../docs/daybook-3-upgrade/README.md) | [07-可靠性与运行契约.md](../../docs/daybook-3-upgrade/07-可靠性与运行契约.md)、[08-SQLite性能基线.md](../../docs/daybook-3-upgrade/08-SQLite性能基线.md) |
| frontend | [habit-sw.js](../../frontend/habit-sw.js) | — |
| frontend/app | [main.js](../../frontend/app/main.js)、[navigation.js](../../frontend/app/navigation.js) | — |
| frontend/pages/countdown | [api.js](../../frontend/pages/countdown/api.js) | — |
| frontend/pages/habit-report | [page.js](../../frontend/pages/habit-report/page.js) | — |
| frontend/pages/health | [page.js](../../frontend/pages/health/page.js) | — |
| frontend/shared | [api.js](../../frontend/shared/api.js)、[habit-data.js](../../frontend/shared/habit-data.js)、[health-sync.js](../../frontend/shared/health-sync.js) | [async.js](../../frontend/shared/async.js)、[changes.js](../../frontend/shared/changes.js) |
| internal/apierror | — | [error.go](../../internal/apierror/error.go)、[error_test.go](../../internal/apierror/error_test.go) |
| internal/buildinfo | — | [info.go](../../internal/buildinfo/info.go)、[info_test.go](../../internal/buildinfo/info_test.go) |
| internal/httpserver | [server.go](../../internal/httpserver/server.go) | — |
| scripts | [build.cmd](../../scripts/build.cmd)、[build.ps1](../../scripts/build.ps1) | [probe-service.ps1](../../scripts/probe-service.ps1)、[test-build-failures.ps1](../../scripts/test-build-failures.ps1)、[test-release.ps1](../../scripts/test-release.ps1)、[verify-release.ps1](../../scripts/verify-release.ps1) |
| tools | — | [page-lifecycle-smoke.cjs](../../tools/page-lifecycle-smoke.cjs)、[page-lifecycle.test.mjs](../../tools/page-lifecycle.test.mjs)、[tasks-load-perf.cjs](../../tools/tasks-load-perf.cjs) |
