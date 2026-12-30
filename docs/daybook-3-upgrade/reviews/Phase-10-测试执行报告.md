# Phase 10 · 测试执行报告

2026-12-30（UTC+8） · 第 1 轮审查与修复后独立复核 · daybook-3-upgrade @ f77306e6f0629a2e189d35b96a62193b7127812f 加未提交工作区。限待办、日历、专注与受影响入口。

## 环境和复现约定

工作目录为仓库根目录 E:\Code\ProjectsCode\WorkSpace\Codex\ToDoLists。Windows amd64，Go 1.24.0，Node v22.22.0，Playwright 控制 Edge 159.0.4402.78。所有进程用独立临时目录、合成 SQLite、随机回环端口和临时浏览器上下文。只有本地模型替身和模拟失败。未打开生产库或接入真实通知。工作区包含未提交修改，不能仅凭 Git HEAD 重现。

- A0 为 artifacts/release-2c3ed4c2a1d7401c8efbc5df5361b838，审查前程序和前端快照。
- A1 为 artifacts/release-376ef0e7be244374a90ca735fc80f33e，首轮修复后隔离构建。
- A2 为 artifacts/release-d923eb04a0f94176b053e3bb12db1beb，第二轮修复后的最终构建。下方 S 替换为 A2/daybook.exe，P2 替换为 A2/daybook-backend.exe A2/daybook-frontend.exe。
- 证据目录为 artifacts/phase-review/phase-10/。final-*.log 记录最终 43 次主回归退出状态；build-final.log 记录构建与哈希。more-*、zoom-*、settled-* 为追加测试，保留首次非零退出。data-audit/ 为迁移与回读复查。构建与截图不加入 Git。

## 命令与断言

下表一行多个参数表示逐个单独执行。未另注明的最终命令均退出 0。脚本只在对应前置条件下运行。

| 代号 | 命令 | 最终结果和证据 |
|---|---|---|
| 构建 | `scripts/build.cmd -Target all -NoStop` | A1、A2 通过，四目标校验，未替换已安装程序 |
| G | `go test -count=1 ./...` | 31 包，21 有测试并通过，10 无测试。任务、日历、时区、并发、模板及兼容性 |
| 静态 | `go vet ./...` | 无报告 |
| 并发 | `go test -race -count=1 ./backend/internal/tasks ./backend -run 'Focus\|Segment\|Block\|CalendarAI\|TaskRelation\|TaskTemplates\|TaskDocument\|MultiBlock'` | 两包通过，data-audit/race.log。表格中的竖线是正则选择符 |
| Node | `node --test tools/*.test.mjs` | 236 项，235 通过，0 失败，1 跳过。需手动传入独立程序 |
| 原生弹窗 | `node tools/dialog-browser.test.mjs S` | 上一行跳过项单独运行 1/1 通过，组合输入、嵌套及持久化 |
| U | `node tools/review10-tasks.cjs S` 及 P2 | 长标题、依赖、模板、断网、400、丢回执、焦点、同名取消、原件和尺寸，主回归两模式通过 |
| C | `node tools/review10-calendar.cjs S` 及 P2 | 三列五卡、跨日、键盘、触摸、503、批量写回、撤销。追加图层故障后两模式通过，more-calendar 与 more-split-calendar |
| V | `node tools/review10-focus.cjs S --after` 及 `node tools/review10-focus.cjs P2` | 暂停与切换、长记录、备注回读、Esc、首屏触达 |
| E | `node tools/execution10.cjs S` 及 P2 | 任务动态、跨日、文档关联与切断、专注秒数及读取失败 |
| R | `node tools/relations10.cjs S` 及 P2 | 等待数 1→0、模板写后失联重试一份、任务数 5→7、清单复制和子项 |
| B | `node tools/calendar-segments10.cjs S` 及 P2 | 第二段移动一小时，延长半小时，待办日历再延长 15 分钟，单删后首段不变，批量改期与撤销 |
| F | `node tools/tasks-focus10.cjs S` 及 P2 | 计时切换、跨页、失败重试、选日、中断与估时 |
| P | `node tools/execution10-recovery.cjs S` | 停服创建、校验和恢复，重放未多写。再延长第二段 600 秒后重开，版本只进一次，截止和估时保持。A2 目录 artifacts/execution10-restore-xnNvmC |
| H | `node tools/home-priorities-smoke.cjs S` | 持久化、冲突、改期、375px、专注双击、防重与完成 |
| W | `node tools/calendar-workspace-smoke.cjs S`，再分别加 --tasks、--planning、--interactions、--mobile、--focus、--reminders、--exchange、--knowledge、--ai | 默认及 9 个参数组全部通过。多来源、原生日程、重复范围、触控、ICS、智能确认。仅本地替身 |
| A | `node artifacts/phase-review/phase-10/data-audit/activity.cjs` | A0 后端不变。55 次状态更新，59 条按 50+9 连续读取，同号 5 次写入一段，缺目标和陈旧请求 409，删除首段后次段编号保持。此脚本仅在本地证据目录 |
| 性能 | `node tools/tasks-load-perf.cjs S` | 见下表，Node SQLite 实验特性警告，退出 0 |

G 中 M 指 backend/internal/storage/tasks_test.go:389 的 TestTaskV11InterruptAndRetry，K 指 backend/calendar_segments_test.go:64 的 TestSegmentsFreeUnionAndStaleSchedule。G 时间块、依赖、模板、专注分别见 backend/internal/tasks 下 time_blocks_test.go、relations_test.go、focus_distribution_test.go 与 focus_test.go。G 日历含 backend/calendar_*test.go 及 internal/calendar 的测试。未配对 401、错误知识库实例 409 与只返回引用见 backend/calendar_segments_test.go。未做正式环境权限测试。

### 旧任务脚本与回归

以下用实际执行的 Node 包装方式。第一个命令中的 b 分别替换为 b、4、5、6a、6b、efficiency、focus、insights、9-writes、9-gestures，对应矩阵 L 加后缀。每次均新建隔离库。workspace 要求 B 数据，必须在同一运行中先执行 B。

```powershell
node -e "require('./tools/review04-fixture.cjs')(({browser,url})=>require('./tools/tasks-b-smoke.cjs')(browser,url))" extra S
node -e "require('./tools/review04-fixture.cjs')(async ({browser,url})=>{for(const n of ['b','9-workspace']) await require('./tools/tasks-'+n+'-smoke.cjs')(browser,url)})" extra S
node -e "require('./tools/review04-fixture.cjs')(({browser,url,dir})=>require('./tools/tasks-ai-smoke.cjs')(browser,url,dir))" extra S
```

10 个独立入口、串联工作区、模拟任务 AI 全部通过，分别见 final-old-*、final-workspace、final-task-ai。覆盖标签与过滤、提醒、双页计时、四种待办日历视图、看板、四象限、移动返回、失联重试、撤销、手势与复盘。专注历史 36 组布局，复盘 4 区 × 9 宽度 × 2 主题。

### 前测、非零退出与复跑

- 前测在 U、C 的程序参数前添加 --before 并使用 A0/daybook.exe，V 则在 A0/daybook.exe 后添加 --before。前测用于采集缺陷。旧 V 在设置 Esc 后等待 7 秒超时，退出 1，截图已生成。修复后 V 两模式退出 0。U 旧版错误在视口外、改名被覆盖，后测加入强断言。
- U 最初在跨页列表直接定位不可见项超时。调整合成顺序为先建 201 项，再建目标及前置，看板按所属清单筛选。原件断言保留。初修 A1、最终 A2 均通过。
- A1 单独在空库调用 9-workspace 退出 1，仅有 offset 0。按原注释先执行 B 后，A0、A1、A2 均通过 0、200、0 分页重读。未改原脚本。old-9-workspace.log、old-workspace-before/after.log、final-workspace.log 可对照。
- 二轮对 A1 加同名模板断言，tasks-extra-baseline.log 退出 1。补编号后开发分离与 A2 双模式通过。A0 两个分离程序后追加 --dev 表示加载工作区前端。
- 追加重排测试先因折叠导航内按钮隐藏退出 1，改为点开真实清单导航。首次缩放复跑单程序通过、分离版切日历等待超时。窄屏模板和抽屉各有临时历史项，修订用例按层关闭并等历史状态复位，保留所有断言。settled-single、settled-split、settled-split-repeat 均退出 0，三个页面在 1093×614、911×512、683×384（125%、150%、200% 等效视口）无所查横溢。独立的快速地址跳转与回退竞态未据此排除。

## 运行性能

Edge 159，三次 readyMs，取中位数。不同进程并发执行，结果仅供本机合成库参考，不能推断优化幅度或正式用户延时。

| 任务数 | 三轮毫秒 | 中位数 | API 次数 | 分页 | 响应字节 | DOM 行 |
|---:|---|---:|---:|---:|---:|---:|
| 200 | 307 / 226 / 222 | 226 | 3 | 1 | 92356 | 100 |
| 2000 | 283 / 243 / 237 | 243 | 12 | 10 | 926257 | 100 |
| 10000 | 411 / 367 / 359 | 367 | 52 | 50 | 4643140 | 100 |

A 的 55 次连续状态变化约 98 ms，单次样本。大列表 DOM 有上限，网络页数仍增长。未测生产分布、长时内存曲线、真机帧率和低速网络吞吐。

## 截图与人工边界

artifacts/phase-review/phase-10/ui-before/ 与 ui-after/ 以文件名配对，tasks 33、calendar 12、focus 14，各 59 张。测试使用同一数据生成逻辑、页面状态、主题和视口。真实计时、时钟和短暂提示时间可不同，不做逐像素相同承诺。任务 203 条、长标题及长正文、三段、依赖和八模板。日历 2028-02-29 共 15 任务、5 段。专注使用真实计时及暂停记录。

| 视口 | 对数 |
|---|---:|
| 390×844 | 13 |
| 667×375 | 1 |
| 844×390 | 11 |
| 768×1024 | 6 |
| 1024×720 | 4 |
| 1024×768 | 1 |
| 1366×768 | 11 |
| 1440×900 | 6 |
| 1920×1080 | 6 |

实体 Android、iOS、浏览器菜单缩放、旧二进制与离线安装仍需[人工复验](Phase-10-人工验收清单.md)。
