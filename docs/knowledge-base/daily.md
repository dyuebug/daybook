# 第七阶段 · 每日笔记

[知识库入口](../knowledge.md) · [快速笔记](notes.md) · [文档链接](links.md) · [日历界面](../../frontend/pages/knowledge/daily.js) · [服务端](../../backend/internal/knowledge/daily.go)

## 使用方式

先创建一本知识库。首页点「打开今天」进入今天的正式文档，点「每日笔记」打开日历。库内目录也有日历入口。阅读每日笔记时点正文上方的日期，可以回到当天所在月份。日历标出已有日记的日期。切换月份、点选日期或昨天、今天、明天只预览选择，点「新建笔记」或「打开笔记」才会进入文档。

通过日历右上角设置选择新日记的知识库、时区和 Markdown 模板。未设置时使用排序最靠前的可见知识库。默认模板包含今日计划任务框、工作记录、学习内容、临时想法、遇到的问题、今日总结和明日计划。可恢复默认模板，也可留空。模板按 UTF-8 最多 16 KiB。下面是一份简短的自定义模板。

```markdown
# {{date}} {{weekday}}

## 今日计划

- [ ]

## 今日总结
```

指定 2026-04-01 时，标题行展开为「# 2026-04-01 星期三」。日记创建于「每日笔记 / 2026 / 04 / 2026-04-01」。同名目录取排序最靠前的可见目录。变更设置只影响之后的新建操作。文档支持普通编辑、历史、草稿、附件、标签和双向链接。日历上的搜索按钮限定每日笔记，可搜索标题、日期、正文、库名和标签。

## 日期和一致性

- 当前为单人实例，所有配对端共用一份设置。服务端以当前时刻按配置时区计算今天。配置留空时用浏览器报告的 IANA 时区，客户端也没提供时用服务端 Local。可显式设置 Asia/Shanghai 等时区以统一不同设备的日期。明确选择的日期直接采用 YYYY-MM-DD，年月日不经过 UTC 午夜转换。快速笔记的日期筛选仍按浏览器本地创建日期。
- [迁移 008](../../backend/internal/storage/migrations/008_knowledge_daily.sql) 创建 `kb_daily_notes(day TEXT PRIMARY KEY, node_id TEXT UNIQUE)`，node_id 外键指向文档。全实例同一天只有一个绑定，不根据同名文档猜测。设置表 `kb_daily_settings` 仅一行，记录 book_id、timezone、template 和 revision。保存设置必须携带读取时的修订号。
- 打开操作先在共享 SQLite 事务内取得写锁，查日期对应的当前库和节点。不存在才逐级建目录、创建文档并记录日期，失败一起回滚。改名、跨库移动、切换默认库不会丢失绑定。日历隐藏回收站项。若当天有已删除文档或整库被删除，打开会返回冲突，须先恢复原内容。新设置不会改动旧正文。
- 本阶段只增加日期与文档关联，未扫描或自动接管用户已有的同名普通文档。备份和回退使用[整份数据目录](../knowledge.md#升级与安全回滚)，包括数据库和附件。单篇或关联 ZIP 无法恢复日期绑定、设置及回收站。

## API

沿用 `/api/knowledge/` 前缀、`X-Daybook: 1` 和配对认证。POST 请求体为 JSON。

| 方法 | 路径 | 参数和结果 |
| --- | --- | --- |
| GET | `daily?zone=Asia%2FShanghai` | zone 可省略。返回 today、settings、defaultTemplate |
| GET | `daily/month?month=2026-04` | 返回当月可见日记的 date、title 对象数组，按日期升序 |
| POST | `daily/open` | `{"date":"2026-04-01","zone":"Asia/Shanghai"}`。日期省略时打开今天，返回 id、bookId、date |
| POST | `daily/settings` | 传 bookId、timezone、template、revision，返回保存后的设置及新 revision |
| GET | `search?scope=daily&q=2026-04` | 使用[现有搜索参数](search.md)，仅返回可见的每日笔记，附带 day |

非法日期、时区、模板或无可用目标库返回 400。设置过期返回 409 REVISION_CONFLICT，重新读取后核对再提交。当日绑定已隐藏返回 409 DAILY_HIDDEN。请求超时可用同一明确日期重试，跨午夜时避免直接重试空日期。

## 第七阶段验收

在仓库根目录执行。浏览器脚本使用隔离目录、真实 HTTP 和现有的 tools 浏览器测试环境。传入已构建的对应程序路径，或直接运行 `node tools/knowledge-smoke.cjs` 使用脚本的默认构建流程。

```powershell
go test -count=1 -timeout 120s ./...
go vet ./...
go test -count=1 -v ./backend/internal/knowledge -run '^Test(Daily|KnowledgeNotes|Note|Link)'
node tools/knowledge-smoke.cjs ./daybook.exe
node tools/knowledge-smoke.cjs ./daybook-backend.exe ./daybook-frontend.exe
node tools/knowledge-save-smoke.cjs ./daybook.exe
```

[日期测试](../../backend/internal/knowledge/daily_test.go)覆盖跨年、闰日、夏令时、无效日期和时区、16 个请求同时打开、改名移动、删除恢复、设置冲突、日期搜索与注入故障回滚。[浏览器流程](../../tools/knowledge-journal-smoke.cjs)接入知识库完整测试，覆盖下列手动验收路径。

1. 首页 Alt+N 或触摸「写一条」，输入中文 Markdown，等本地草稿提示后刷新。重新新增并恢复，关闭后再次恢复，检查没有重复的同一份草稿。添加标签、图片、TXT，保存并置顶，编辑并按标签或正文筛选。
2. 删除笔记并从回收站恢复。转换为正式文档，检查标签、附件、创建时间和原笔记。通过全局搜索回到原笔记，点「打开文档」应定位到同一篇。
3. 在日历设置中试用超限模板，确认警告后换为有效模板。选择时区和库，切换昨天、明天及闰日，核对新文档、目录和日历标记。用日历搜索打开。重复打开今天应只有一篇。
4. 在文档中用中文输入法输入 `[[` 和目标名。组词期间应保留光标，提交后选择章节，保存并进入阅读。查看预览、跳转、反向引用位置和含引用 ZIP。补充同名、移库、删除与恢复见[链接验收](links.md#验收)。

### 2026-12-26 验证记录

在 Windows 隔离构建目录和临时 SQLite 库验证，未替换运行中的程序，未迁移用户数据。

| 检查 | 结果 |
| --- | --- |
| Go 1.24.0 全仓测试和 go vet | 通过，含[从 005 升至 008 及重复初始化](../../backend/internal/storage/knowledge_test.go)、旧文档链接回填和事务回滚 |
| 前端 Node 测试 | 28 项通过，无跳过 |
| scripts/build.ps1 -NoStop -Target all | 后端、前端、单程序 Release 构建通过 |
| 知识库浏览器回归 | 单程序和前后端分离均通过 Edge 1440×900 与 360×740 触摸模拟，含草稿恢复后关闭重开、中文模板超限、章节补全和关联 ZIP |
| 自动保存与项目回归 | knowledge-save-smoke.cjs 和 smoke.cjs 通过，外部通知采用项目已有模拟 |

桌面浏览器的 360px 触摸和 composition 事件属于模拟。Android 真机仍需使用系统输入法测试候选词、软键盘遮挡、系统返回、相册和相机授权、WebView 下载及后台被系统终止后的草稿恢复。
