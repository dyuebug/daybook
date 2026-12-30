# Phase 11 测试执行报告

2026-12-30 · daybook-3-upgrade · 7989d4e 加未提交开发工作区。Windows，Go 1.24.0，Node 22.22，Playwright 1.56.1，Edge 159.0.4402.78。所有本轮服务在随机回环端口，使用临时目录、SQLite、合成数据和隔离浏览器上下文。微信仅模拟授权与消息，无外部发送。

## 执行命令及证据

以下日志默认位于 `artifacts/phase-review/phase-11/`。命令从仓库根目录运行，浏览器参数缩写如下。基线来自本阶段开发构建，非 Git HEAD。最终构建未覆盖已安装程序，公开缓存外壳 v33。

```powershell
$old = 'artifacts/release-52a26195cdbf49f1a500bfc150f674a2/daybook.exe'
$dir = 'artifacts/release-dc9c05dfd6534c4c8ad640768ee4b77e'
$app = "$dir/daybook.exe"
$back = "$dir/daybook-backend.exe"
$web = "$dir/daybook-frontend.exe"
```

| 真实命令 | 结果 | 日志 |
|---|---|---|
| `scripts/build.cmd -Target all -NoStop` | 构建与校验成功，成品 frontend 与源码目录对应文件一致 | audit-build.log |
| `go test ./... -count=1 -timeout=240s` | 21 个有测试的包通过 | audit-go3.log |
| `go vet ./...` | 退出 0，无诊断 | audit-vet3.log |
| `go test -race ./backend -run '^TestLink\|^TestWechat11' -count=1 -timeout=150s -v` | 20 个主测试通过，含五请求并发 | audit-race3.log |
| `go test ./backend ./backend/internal/storage -run '^TestLink\|^TestWechat11\|^TestDaybookBackupCLI$' -count=1 -timeout=150s -v` | 23 个主测试通过，另含六个结构拒绝子项，实际 CLI 恢复后写入并重开 | audit-data3.log |
| `node --test tools/*.test.mjs` | 240 项中 239 通过，1 项需显式传入可执行文件 | audit-node.log |
| `node tools/dialog-browser.test.mjs $app` | 上述跳过项另跑 1/1 | audit-dialog2.log |
| `node tools/links11.cjs $app` 和 `node tools/links11.cjs $back $web` | L 两组通过，项目、目标、标签、恢复、任务原件 | audit-single-links11.log、audit-split-links11.log |
| `node tools/inbox11.cjs $app` 和 `node tools/inbox11.cjs $back $web` | B 两组通过，双击、中文组合、离页、转换中断与重放 | audit-single-inbox11.log、audit-split-inbox11.log |
| `node tools/entries11.cjs $app` 和 `node tools/entries11.cjs $back $web` | E 两组通过，账单、任务、笔记与文档反查，日历及四类定位 | audit-single-entries11.log、audit-split-entries11.log |
| `node tools/review11-ui.cjs --before $old` 和 `node tools/review11-ui.cjs $back $web` | W 旧版记录 11 处断言差异，修复版无失败。含五种模板、四类收集、编辑重载、冲突、慢读和大字紧凑 | audit-baseline6.log、audit-work6.log |
| `node tools/review11-inbox.cjs --before $old` 和 `node tools/review11-inbox.cjs $app` | I 旧版记录问题，新版通过，最终等旧节点移除后新按钮聚焦 | review11-inbox-before.log、audit-reg-review11-inbox.log |
| `node tools/review11-entries.cjs --before $old` 和 `node tools/review11-entries.cjs $app` | F 旧版动态首屏裁切 10 项，新版 0 项，分页首条聚焦且迟到响应不抢焦点 | entry-before.log、audit-final-review11-entries.log |
| `node tools/navigation-pages-smoke.cjs $back $web` | 1366、375 深色、768、320 各 30 个顶层页、3 条子路由、搜索与助手返回 | audit-navigation2.log |
| `node tools/phase08-wechat.cjs $app` | 默认权限、冲突、回执、撤销与离页通过 | audit-reg-phase08-wechat.log |
| `node tools/relations10.cjs $app` | 旧依赖、模板套用与复制、丢响应重试通过 | audit-reg-relations10.log |
| `node tools/habit-offline-smoke.cjs $app` | 离线恢复、IndexedDB 写失败、双实例隔离通过 | audit-offline2.log |

## 两轮验证和失败记录

第一轮先以旧单程序复现，再用原后端与分离前端加 `--dev` 载入工作区源码。早期相同 Hash 不触发重新加载，脚本改为同址显式刷新。中途前端模块尚未导出 readError 导致入口回归失败，补齐导出后复跑通过，见 entry-regression.log、entry-regression-final.log。审查脚本首次误等“占用”，实际冲突为“标签名已使用”，audit-before-work.log、audit-dev-work.log 均超时。更正匹配后保留输入、解锁、重试和持久化断言。旧版脚本的退出成功仅代表采集完成。

第二轮使用最终构建。初次导航、离线及独立弹窗调用的临时路径变量错误，三个进程未启动，保留 audit-navigation.log、audit-offline.log、audit-dialog.log。传入上述实存产物重跑通过。重新观察后收紧收集焦点检查，横屏截图等待关闭图标绘制，增补五种模板、项目编辑、分类、自定义周期和预算回查。原开发记录与旧日志保留。详见[数据复核](Phase-11-数据与接口复核.md)。

## 视觉与样本

同名对照在 `ui-before/` 和 `ui-after/`，每边 72 张。work 37、entry 24、inbox 11。按宽高分为 390×844 共 29、844×390 共 7、768×1024 共 5、1024×720 共 2、1366×768 共 14、1440×900 共 9、1920×1080 共 4、320×640 共 2。两侧使用相同合成场景和视口，自动 ID、创建时间、当前时间线和本机空间数据允许变化。人工抽看关键画面，脚本逐组检查布局、可见性或焦点。没有逐像素相等要求。

- W 使用 57 个项目、6 个任务、80 行说明及同名标签。最终一次计时从访问到首批记录可见，首个 1920 视口 119 ms，其余 14–33 ms。含导航、浏览器调度与缓存，仅作本机抽样。未测真实设备帧率、内存或高并发容量。
- F 使用 22 个同前缀项目、两条重叠会议、一条跨午夜值班，模拟延时与 HTTP 503。I 使用 51 个候选项目、长标题、60 组说明与断网、409。数据专项使用 1,001 条记录。
- 单程序附图目录 `links-2p2Dlr`、`inbox-pJ3d2t`、`entries-2uXCYV`。分离附图目录 `links-MM70K0`、`inbox-tcOjWu`、`entries-k0vnI7`。导航附图在仓库 `artifacts/navigation-pages-ulHFCW/`。
- 模拟触屏、切换字体、密度与视口并不能验证真机键盘、浏览器原生缩放、系统读屏或 iOS WebView。未使用真实微信、正式数据和历史程序交叉运行。
