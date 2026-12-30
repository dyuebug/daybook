# Phase 09 测试执行报告

2026-12-30 · daybook-3-upgrade，HEAD a9e9f2989b4ae24949a9c987fe553cd68c324a52 上的未提交代码。工作目录为仓库根目录。Windows amd64，Go 1.24、Node 22.22.0、Playwright 1.56.1、Edge 159.0.4402.78。仅使用临时 SQLite、合成记录、随机回环端口、临时浏览器上下文和模拟发送器。无正式目录或对外投递。

## 执行清单

以下 O 为 artifacts/release-8f2388353fae42c1af375305d7674dd3，B 为 artifacts/release-1db1aa8b59984510b6f2e9ed6a6731df。S 代表 B/daybook.exe，D 代表两个参数 B/daybook-backend.exe B/daybook-frontend.exe。日志与截图相对 artifacts/phase-review/phase-09/。各条最终退出码均为 0。生产代码构建完成后仅追加测试、报告和交接内容。

| 命令 | 实际结果 | 日志 |
|---|---|---|
| go test -count=1 ./... | 21 个有测试的包通过，含迁移、权限、跨日、重试、回滚、备份及真实 10 秒模拟发送超时 | goFinal.log |
| go vet ./... | 无诊断 | vetFinal.log |
| `go test -race -count=1 -timeout 150s -run 'Test(Automation\|Notifications\|Preferences09\|ConcurrentSnapshot)' ./backend ./backend/internal/assistant ./backend/internal/jobs` | 三包通过，含五路并发抢占 | raceFinal.log |
| node --test tools/*.test.mjs | 232 项，231 通过，0 失败，1 需单独指定二进制 | nodeFinal.log |
| node tools/dialog-browser.test.mjs S | 独立执行上述跳过项，1/1 通过 | dialogFinal.log |
| scripts/build.cmd -Target all -NoStop | 同批四目标及清单校验通过，未替换正式程序 | buildFinal.log |
| node tools/review09-ui.cjs O/daybook.exe before | 改前观察模式，记录原有缺陷，不将原缺陷当作通过 | before.log |
| node tools/review09-ui.cjs S after 和 node tools/review09-ui.cjs D split | 页内操作、历史、键盘、离线、故障、晚到、焦点和布局断言通过 | afterFinal.log、uisplitFinal.log |
| node tools/phase09-notifications.cjs S 及同命令 D | 详情、延后、全部已读、任务完成、删除保留原件、规则预览、丢响应原请求重试、启停改删回读 | singleFinal.log、splitFinal.log |
| node tools/preferences09-smoke.cjs S 及同命令 D | 7 类偏好、冲突、丢响应、禁用删除清空、表单与快捷新增 | prefsFinal.log、prefsplitFinal.log |
| node tools/automation09-restart.cjs S | 下一 UTC 分钟实际执行站内晨报。进程重启仅一个周期、一次尝试、同 ID 且仍已读 | restartFinal.log |
| node tools/preferences09-recovery.cjs S | 同目录备份程序停测试进程后 create、verify、restore 至空目录。回读规则，重放仍版本 1，写 425 mL 后重启版本 2 | recoveryFinal.log |

## 初次失败与复测

- 原始全量 Go 通过，但不包含新增边界。专项红测和复验见[问题单](Phase-09-问题与修复记录.md)。本轮首次调用重启脚本未传程序路径，ENOENT 退出 1，补齐参数后两批通过。初次长标题超 120 字被拒绝，脚本退出 1，改用限制内样本，服务端校验保留。
- 首轮将状态移到按钮附近后按钮被底栏部分覆盖，追加可视区检查。二轮发现设备提示和空态并存，继续修正并复测。过程构建 release-0374d7f9ce9e4846b1e632f7a7cc0cd9 不作为最终包。
- 默认 Git 检查一度把大量工作区 CRLF 报作空白，按此次基线使用 git -c core.autocrlf=true diff --check。未批量转换文件或改全局配置。专项指令见问题单。

## 截图与实际操作

ui-before 和 ui-after 各 26 张同名图。24 张来自 review09-ui，另两张 prefs-meeting-390 和 prefs-meeting-1366 来自专项隔离构建。ui-split 含 24 张。每组使用同种子和同视口，运行时设备时钟、实例号与试验时间可能不同。复看原图和拼图，metrics.json 为布局、导航、焦点和请求计数。另有 single-eYIv9z、split-KM3U1a、preferences-qdOeBs、preferences-kdg2Pv 的业务截图。

| 场景 | 视口与结果 |
|---|---|
| 首页铃铛、加载、空库、读取失败及重试 | 1440×900、1366×768、390×844。使用请求拦截延迟首读、主动断开，重试读真实接口 |
| 详情、长标题、大批量、任务原件 | 320×640、390×844、844×390、1024×720、1366×768、1920×1080。实际创建 61 条带提醒任务，展开到 61 条，打开指定标题。新页面返回保留 task 和 pending。待处理筛选单独注入两种读取状态，原始状态转换另由 Go 验证 |
| 新建、授权、预览、保存、历史、恢复 | 1440×900、768×1024、390×844、1366×768、1024×720。真实保存和回读。retry 图只注入失败与恢复历史来验证展示，后端用模拟时钟和发送器独立验证。三个敏感模板只同意普通微信授权时未保存 |
| 偏好、快捷日程、渠道设置和同步弹窗 | 844×390、1366×768、390×844。暗色和浅色，断网与联网、触屏点击、Esc、浏览器前进后退、Enter、输入、取消和重新读取正常 |

三组都经过慢请求切区和四轮重新进入。每个接口恰好 4 次读取，保留一个活动面板，无脚本异常及非资源类控制台错误。主动中断引起的资源加载报错单独处理。测试夹具阻止 Service Worker，未证明正式缓存切换或离线冷启动。没有将视口模拟等同于系统缩放或实体手机。

## 性能和数据边界

同台机器每组最后一次热刷新，从点击到出现显示更多的耗时依次为 53、54、55 ms，含 Playwright 调度。单次样本不推断趋势、P50 或 P95。TestNotificationsLargeInbox 的一次独立临时库测量为 1000 条投递，读取含解码约 6.7 ms，全部已读含解码约 26.0 ms，标记与原投递各 1000 行。未测万级历史、连接等待分位或长期内存。

TestNotificationUpgrade 通过模拟旧结构、故障回滚、保留实例、重复打开、拒绝未知版本及缺失索引。TestAutomationReviewTimeout 等待真实发送上下文到期，一小时后再次扫描仍一次，unknown 且 nextAt=0。取数的 5 秒限制经代码复核，未单独耗尽。模拟账号权限和本机/共享 API 通过，平台签收和真机仍见[人工清单](Phase-09-人工验收清单.md)。
