# Phase 08 测试执行报告

2026-12-30 · daybook-3-upgrade · fd9db19 的未提交工作区。Windows amd64，Go 1.24.0，Node 22.22.0，Playwright 与 Edge。基线 B 为 artifacts/release-c194dabc0edf4c52be0d10ccca9ae203。修复版 R 为 artifacts/release-b81a9d166e7a46a59395c6b0ee3c5515。下表将 S 展开为 R/daybook.exe，D 展开为 R/daybook-backend.exe 和 R/daybook-frontend.exe 两个参数。

## 命令与结果

| 命令 | 证据及结果 |
|---|---|
| `go test -count=1 -timeout 240s ./...` | 通过。临时 SQLite，覆盖业务包、旧库兼容、备份与权限既有用例 |
| `go vet ./...` | 通过 |
| `go test -race -count=1 -timeout 240s ./backend ./backend/internal/agent ./backend/internal/assistant ./backend/internal/weixin -run 'Wechat\|MessageIdentity\|TestAgent\|TestStrictModelIntent'` | 四包通过。耗时分别 27.818、1.052、16.843、1.058 秒，属于测试耗时 |
| `go test -race -count=1 -timeout 180s ./backend/internal/assistant ./backend/internal/weixin` | 两包通过 |
| `go test -count=1 -timeout 120s -v ./backend ./backend/internal/assistant ./backend/internal/weixin ./backend/internal/reminders -run 'Wechat\|Weixin\|MessageIdentity\|TestAgent\|QQ'` | 最终 77 个顶层用例通过，日志 special.log。中间开发复跑数不累加 |
| `node --test tools/*.test.mjs` | 225 项，224 通过，1 项依赖指定程序，单列补跑 |
| `scripts/build.cmd -Target all -NoStop` | R 下前后端、单程序、备份工具四目标及校验通过，未替换正式文件 |
| `scripts/verify-release.ps1 -Release R` | 独立复核四目标产物通过 |
| `node tools/dialog-browser.test.mjs S` | 1/1 通过。独立程序开发模式，弹窗组合输入、冲突、嵌套返回、持久化和焦点 |
| `node tools/phase04-wechat.cjs S` 和 `node tools/phase04-wechat.cjs D` | 两种模式通过。模拟扫码、配对码、提醒、测试防重、冲突与 QQ 入口 |
| `node tools/phase08-wechat.cjs S` 和 `node tools/phase08-wechat.cjs D` | 两种模式通过。开关、无权限起始、取消离开、冲突、断网、错误回执、双击、历史转义、结束会话、撤权。截图分别在 wechat-9kzXB2 和 wechat-NFVLY6 |
| `node tools/phase08-ui.cjs --before B/daybook.exe`、`node tools/phase08-ui.cjs S`、`node tools/phase08-ui.cjs D` | 三组通过。同场景目录 ui-before、ui-after、ui-split 各 41 张。检查目录和 metrics.json，三组 41 个名称、宽高和主题一致，页面和容器横向溢出最大 0 px |
| `git diff --check` | 通过。未跟踪文件另查 UTF-8、文档链接和新测试格式 |

## 复现与证据边界

所有截图位于 `artifacts/phase-review/phase-08/`，包含 comparison.png 对照图和 layouts.png 布局概览。运行截图脚本会重建同名场景，后续轮次应另存目录。使用项目 review04-fixture，独立数据目录、随机回环端口、空浏览器上下文和受限路由。未绑定读取真实后端，绑定、冲突、网络失败和 100 条历史由测试响应提供，禁止外发。工作区通过本地规则真实创建待确认计划、取消和回查。会话短码、实际生成时间随独立数据库变化，不作为像素判据。

- 320×640 大字号、390×844 手机竖屏、844×390 横屏、768×1024 平板、1024×680 窄屏、1366×768、1440×900、1920×1080。覆盖浅深主题和横竖切换，非每一尺寸的所有主题组合。
- 同输入比较。保存冲突时焦点由 BODY 改为 OUTPUT。成功颜色由深色危险色 rgb(255,166,158) 变为 rgb(135,220,176)。免打扰搜索由 settings-wechat 定位至 wechat-session。清空开始时间再关闭时段由空串恢复为 22:00。
- 使用实际 10 秒轮询，延迟 GET 返回，在等待时从刷新按钮移至搜索框或历史摘要，随后改变消息状态触发重绘。两次焦点保留断言在基线均为 false，最终单程序和分离版均为 true。
- 首轮未等待正确的加载文案导致测试超时，已兼容读取与刷新提示。第二轮发现 Windows 的 node.exe 被误计为应用，已修正参数范围并重跑全部三组，报告采用最终结果。时间敏感的前后对照不做整图一致性承诺。
- 微信重复、并发、重启和版本冲突由模拟传输和业务层测试分别验证。中断场景通过临时库关闭重开与处理器替身完成，未强杀正式进程。无新增迁移，未执行用户库或整目录上线恢复。没有真实微信、QQ、外部模型或通知调用。
- 未测真机键盘、系统级辅助技术、浏览器菜单缩放、真实媒体模型闭环和长期高负载。未做性能提速承诺。见[人工清单](Phase-08-人工验收清单.md)。
