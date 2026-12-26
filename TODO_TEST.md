# 待办测试、升级和恢复

## 数据安全

开发只使用 `testing.T.TempDir()`、内存 SQLite 或新建的 `artifacts/` 目录。测试数据由用例合成，不连接正式渠道或调用真实模型。不要把测试程序指向个人 `data/`，也不要直接启动未带 `-data` 参数的测试后端。新程序打开既有库即可能执行迁移。

### 正式升级前备份

1. 确认实际启动参数和工作目录，找到后端使用的完整 `-data` 目录。默认相对路径是 `data`。保留当前版本可执行程序和同版 frontend 资源。
2. 安排停机后退出单程序版和所有指向该目录的后端，确认无写入。备份整个目录到独立、受保护的位置，包括 daybook.db、存在的 -wal、-shm、assets 和其他文件。财务或知识库单模块导出不足以替代整目录备份。
3. 核对备份文件清单及大小。不要把含个人记录、配对信息或凭据的备份提交到 Git。Windows 凭据可能依赖原用户的 DPAPI 环境。
4. 若授权使用真实副本，另建演练目录，保留原备份不动。隔离外部网络和消息渠道，避免重放提醒。优先使用仅调用 storage.Open 的迁移检查，不启动带后台任务的完整服务。核对记录数量、ID、日期、状态、提醒与投递历史、外键及数据库完整性。

### 恢复

停掉新版服务，保留故障目录供排查。将完整升级前备份复制到另一个空目录，勿把新旧库和 WAL 混用。用匹配的旧版程序和前端指向恢复目录，校验数据后再恢复服务。不要仅降级程序继续使用新版库，否则旧版可能重新显示软删任务。恢复旧快照无法包含升级后的新增记录，存在新写入时先保护故障目录并评估补录。

## 可复现命令

在仓库根目录执行。Go 测试自建隔离库，无需提前启动日序。编译输出使用全新的子目录，不停止或替换现有程序。

```powershell
go test -buildvcs=false -count=1 -timeout=180s -cover ./...
go vet -buildvcs=false ./...
go test -race -buildvcs=false -count=1 -timeout=180s ./backend/internal/tasks ./backend/internal/storage ./backend/internal/records ./backend/internal/ical ./backend/internal/reminders ./backend/internal/assistant ./backend
go test -buildvcs=false -count=1 -run '^TestTaskQueryPlan$' -v ./backend/internal/tasks

$stage = Join-Path (Get-Location) ("artifacts/tasks-check-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $stage
go build -buildvcs=false -trimpath -o (Join-Path $stage 'backend.exe') ./cmd/backend
go build -buildvcs=false -trimpath -o (Join-Path $stage 'frontend.exe') ./cmd/frontend
go build -buildvcs=false -trimpath -o (Join-Path $stage 'single.exe') .
node tools/smoke.cjs (Join-Path $stage 'backend.exe') (Join-Path $stage 'frontend.exe')
```

竞态检测需要可用的 C 编译器。浏览器回归复用 tools 内已有 Playwright 和 Edge。脚本使用随机端口、模拟渠道以及新建的 smoke 数据目录。不要使用默认构建脚本替换正在运行的正式程序来做这一轮验证。

## 第二阶段验收矩阵

| 用例文件 | 通过条件 |
|---|---|
| backend/internal/storage/tasks_test.go | 空库仅一个收集箱、版本 1、外键可用。替换底层连接后外键和忙等待仍生效。拒绝错误分类关联和非法状态。 |
| 同上，旧库 | 合成 5 条旧任务和 1 条习惯，三次打开。原 records 与基准双向 EXCEPT 无差异。待办均入收集箱，历史时间为空，投递保留，标签无重复，用户改动不被二次回填。 |
| 同上，失败 | 在回填后注入失败，元数据和迁移记录一起回滚。解除故障可重试，未来版本拒绝打开。 |
| backend/internal/tasks/tasks_test.go | 仅标题创建、部分更新、旧编辑器往返、版本冲突、软删恢复、分类组合筛选、非法标签事务回滚、子任务层级及并发更新。 |
| backend/internal/tasks/dates_test.go | 无日期、全天、时刻和时间段，闰年、跨年、夏令时缺口和重叠、23/25 小时自然日、日期上界及个人时区。 |
| backend/internal/tasks/query_plan_test.go | 1 万条合成记录执行 EXPLAIN QUERY PLAN，检查默认和清单手动排序使用有序索引，无共享记录表全扫描。 |
| backend/tasks_compat_test.go | 旧保存、完成、助手和重复删除。归档及软删后搜索、列表、统计、提醒和订阅不可见。跨 128 条无日期记录仍可导出有效事件。任务个人时区与其他业务本机时区相互隔离。 |

旧编辑器专项用例位于 `tools/tasks-smoke.cjs`，由 `tools/smoke.cjs` 调用。使用 1366px 桌面和 390px 模拟触控窗口执行完整读写流程，切换九个宽度和两种系统配色偏好检查布局。测试使用真实隔离后端，断网与配对失效通过拦截单次请求模拟，409 由另一请求并发完成同一任务触发。

## 第二阶段执行记录

在 Windows、Go 1.24.0 上完成。仅使用内存、临时库和 artifacts 下的合成数据，未迁移正式数据库。

| 检查 | 结果 |
|---|---|
| 全仓 Go 测试和 vet | 通过。tasks 语句覆盖率 82.3%，storage 70.9%。 |
| 竞态检测 | 上述 7 个包通过。两个相同版本并发更新时恰好一个成功、一个返回版本冲突。 |
| 查询计划 | 默认、清单、父任务、状态、标签、截止日期分别使用 task_by_order、task_by_list、task_by_parent、task_by_status、task_by_tag、task_by_due。按标签或日期筛选后再按手动顺序展示仍需临时排序。此检查不代表正式库的延迟或容量测试。 |
| 三个构建目标 | 后端、独立前端和单程序版均编译成功，只输出至隔离目录。 |
| 分离版 Edge 回归 | tools/smoke.cjs 通过，覆盖桌面和移动尺寸、记录、助手、账本、日历、设置、搜索、统计及模拟渠道。 |
| 单程序版 Edge 补充验证 | 1366px 与 390px 的无日期任务创建、编辑、刷新、完成、撤销完成、删除及下表专项断言均通过。 |

## 第二阶段独立复查

下列检查均已在隔离环境通过。实际数据库结构仍为任务版本 1，本次复查未修改迁移脚本。

| 项目 | 复现方法及通过条件 |
|---|---|
| 迁移保护 | 在临时库移除创建触发器后重新打开，拒绝继续写入。正常库重复启动、旧数据比对和故障回滚仍通过。 |
| 落盘与恢复 | 建立带清单、标签、日期的任务，改备注并完成，关闭重开。软删、恢复后各重开一次，核对所有任务属性和原完成时间。 |
| 兼容与并发 | 创建及列表返回 taskVersion。编辑、勾选和删除的过期请求返回 409，原数据不变。不提供版本的旧请求仍可用。非标准标签编辑不丢失，主动移除后不会重新出现。 |
| 时区 | UTC 排期切到纽约夏令时缺口后仍能改标题及完成，拒绝对此无效时刻新开提醒。助手测试跨日、回拨、相对日期与账本隔离。ICS 130 条跨页导出中途切换时区，本次保持一致，下次生效。提醒回切时区后重试，32 条未来任务不阻塞用药通知。 |
| 编辑器 | 错误日期或缺失提醒时间不请求保存和设置。断网、401、409 保留当前表单。延迟响应不会关闭下一条草稿，首页提交期间输入的下一条标题在列表刷新后仍保留。 |
| 适配 | 320、360、390、412、480、768、1024、1366、1920px 均检查浅色和深色偏好下页面宽度及编辑器边界。核对待办列表及弹窗计算背景色，回首页恢复原配色。 |

## 人工验收边界

使用单独的空数据目录验证 Android 真机输入法、软键盘、返回键和触控。手动切换明暗模式检查文字、焦点及原生日期控件。在授权副本上验证真实历史数据，在专用测试渠道上验证实际送达。当前配对失效或版本冲突时可先复制输入，重载后没有跨刷新草稿恢复。真实库、外部渠道和真机不在本次自动化覆盖范围内。

## 后续验收

新工作区交付后再覆盖 320、360、390、412、480、768、1024、1366、1920px，检查键盘、返回栈、手势、滚动、焦点和缩放。使用 Android 真机单独核验软键盘与后台恢复。模拟通知和模型结果不能代替真实渠道送达或模型质量测试。
