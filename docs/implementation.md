# 日序代码导读

读代码时可沿着一条用户操作，从浏览器事件走到数据库，再看返回值如何更新页面。[架构说明](architecture.md) 列出了运行模式、访问权限和接口清单。

## 从页面找到代码

[入口](../frontend/index.html) 直接加载原生 JavaScript 模块。URL 中的 hash 是页面键，键名、标题、图标和记录类别见 [state.js](../frontend/shared/state.js)。页面目录由下面的表定位。

| 页面键 | 源码目录 | 主要职责 |
| --- | --- | --- |
| `home` | [home](../frontend/pages/home/) | 当天概览、快捷输入、习惯模板、饮水进度 |
| `task`、`habit`、`focus`、`insights` | [tasks](../frontend/pages/tasks/) | 任务工作区、习惯与专注、复盘 |
| `health`、`count` | [health](../frontend/pages/health/)、[countdown](../frontend/pages/countdown/) | 健康工作区、倒数日与里程碑 |
| `search` 和旧记录入口 | [records](../frontend/pages/records/) | 共用列表、搜索与兼容表单 |
| `note` | [notebook](../frontend/pages/notebook/) | 备忘录文件夹、列表搜索、编辑器与自动保存 |
| `calendar` | [calendar](../frontend/pages/calendar/) | 月历、节气、假期与离线数据，更新方式见 [日历维护](calendar.md) |
| `stats` | [stats](../frontend/pages/stats/) | 时间范围、分类摘要和趋势 |
| `settings` | [settings](../frontend/pages/settings/) | [设置中心](daybook-3-upgrade/11-设置中心与配置迁移.md)、设备偏好、权限过滤、连接、数据与本机诊断 |
| `assistant` | [assistant](../frontend/pages/assistant/) | 助手七个标签页、表单、草稿和登录轮询 |

[main.js](../frontend/app/main.js) 通过 `data-act` 分派点击，通过表单 ID 分派提交。[navigation.js](../frontend/app/navigation.js) 使用[页面读取作用域](../frontend/shared/async.js)管理取消、代次和在途请求，工作区保留自己的刷新与销毁协议。离开助手会注销监听并停止轮询。[dialog.js](../frontend/app/dialog.js) 在替换或关闭弹窗时释放绑定请求。

共享组件放到 [shared](../frontend/shared/)。例如 `record-row.js` 供概览、列表和月历使用，`images.js` 供微信和 QQ 绘制二维码。渲染用户输入前调用 `ui.js` 的 `esc` 或设置 `textContent`。通用布局与响应式规则在 `app/`，专属样式与页面同目录，加载顺序由 HTML 决定。

## 从一次操作跟到实现

### 保存与打卡

1. 例如在首页通过通用编辑器提交记录，[editor.js](../frontend/pages/records/editor.js) 将输入转成记录，[api.js](../frontend/shared/api.js) 发出 `POST /api/save`。请求带 `X-Daybook`，配对端还带本次会话的授权头。
2. [routes.go](../backend/routes.go) 区分本机和配对入口。[access.go](../backend/internal/webapi/access.go) 检查来源与配对码，[json.go](../backend/internal/webapi/json.go) 拒绝未知字段、多段 JSON 和过大请求。普通请求上限 128 KiB，助手 POST 上限 3 MiB，供图片编码使用。
3. [records/http.go](../backend/internal/records/http.go) 解码具体请求。[record.go](../backend/internal/records/record.go) 验证类别、时间、标题与数值。[write.go](../backend/internal/records/write.go) 新增时返回 ID，更新时限制原类别，避免把习惯开始日推到历史打卡之后。
4. `POST /api/check` 在一次事务内检查类型并写入。待办和用药更新记录状态，习惯增删指定日期的打卡行。[query.go](../backend/internal/records/query.go) 按所选日期计算习惯是否完成。列表空结果为 `[]`，分类查询最多返回 51 行，界面显示 50 行。
5. 备忘录在 [writer.js](../frontend/pages/notebook/writer.js) 中防抖后串行提交。成功时只确认发出时的快照，用返回的 ID 和版本接着提交后续输入。网络中断时重放未确认的快照。切换前等待保存，失败时保留编辑器。[notes.go](../backend/internal/records/notes.go) 在事务中同步正文和元数据，旧库迁移和重试见[接口回归测试](../backend/notes_test.go)。

### 提醒与订阅

[server.go](../backend/server.go) 只给本机实例创建长期运行的助手和提醒服务。调度器通过 [Run](../backend/internal/reminders/scheduler.go)，通过 [渠道配置](../backend/internal/reminders/channels.go) 还原凭据，再调用启动时注入的发送函数。微信使用助手连接，其他渠道进入 [notify](../backend/internal/notify/)。失败原因先脱敏，再与投递状态同事务保存。设置页通过 [settings.go](../backend/internal/reminders/settings.go) 读取最近一次状态。

[SQLite](../backend/internal/storage/sqlite.go) 只开放一个连接。列表使用 `storage.Query`，行映射函数只读当前行。若需再次查询或调用网络，先取完结果并关闭游标。[订阅导出](../backend/internal/ical/feed.go) 按批释放连接。订阅和通知共用 `records.PublicTitle`，只向外展示待办、习惯、倒数日的原始标题。

### 助手与会话

网页由 [http.go](../backend/internal/assistant/http.go) 处理，微信由 [inbox.go](../backend/internal/assistant/inbox.go) 接收，QQ 长连接与消息生命周期由 [qq.go](../backend/internal/assistant/qq.go) 管理，传输适配位于 [qq_chat.go](../backend/internal/notify/qq_chat.go)。三个入口通过 [session.go](../backend/internal/assistant/session.go) 串行修改对话。网页遇到正在处理的消息会提示稍后重试。归档正文和索引同事务写入。

[commands.go](../backend/internal/assistant/commands.go) 管理助手目录、帮助与指令分发。[tasks.go](../backend/internal/assistant/tasks.go) 解析日期和提醒，完成指令只允许修改待办。[documents.go](../backend/internal/assistant/documents.go) 限定助手文档标签，按命中位置取摘录。[model.go](../backend/internal/assistant/model.go) 处理 Ollama 与 OpenAI 兼容模型调用，[model_service.go](../backend/internal/assistant/model_service.go) 校验、保护并读取服务配置，附件内容只作为资料。微信连接恢复与提醒授权见 [wechat.go](../backend/internal/assistant/wechat.go)，QQ 私聊绑定恢复与提醒分离见 [qq.go](../backend/internal/assistant/qq.go)。

[actions.go](../backend/internal/assistant/actions.go) 在本地指令之后识别自然语言操作候选，只把当前消息与本地时间发给模型。模型返回单个结构化动作，后端验证动作类型、日期、时间、标题和正文后执行。待办通过 `saveTask` 与指令共用校验，笔记通过 `importDocument` 写入。扩展操作时同步更新动作结构、提示词、校验和执行分支，以及失败、不写入和多渠道去重测试。意图提取不使用历史对话或文档节选，附件仍不进入操作执行。

## 扩展与验证

| 变更 | 同步修改 | 重点验证 |
| --- | --- | --- |
| 新页面 | 在 `pages/` 下建目录，在 `shared/state.js` 登记键名，由 `app/navigation.js` 加载，按需更新导航和 HTML 样式引用 | 直接访问 hash、切换页面、过期请求和窄屏 |
| 新记录类别 | 明确单位与完成语义，更新 `records` 校验、列表与统计，以及前端标签、编辑器和记录行 | 保存、打卡、分页、统计、对外标题是否需要隐藏 |
| 新渠道 | 在 `notify` 增加校验与单次发送，接入 `reminders` 和设置页 | 用模拟响应验证并发、超时、脱敏和重试 |
| 新助手指令 | 更新 `commands.go` 的帮助与分发，业务逻辑放在对应文件 | 网页与微信一致、越权操作被拒绝、重投不重复写入 |

在仓库根目录先运行以下检查。完整构建与两种部署方式的浏览器回归命令见 [README](../README.md#开发与验证)。

```powershell
go test -count=1 ./...
go vet ./...
node --test tools/almanac.test.mjs tools/holidays.test.mjs
```

支持竞态检测的环境还可执行 `go test -race ./...`。Go 测试使用临时数据库，浏览器脚本使用 `artifacts/` 下的隔离数据。模拟客户端可验证本地行为，第三方送达与实际手机证书信任需要独立验证。

## 智能工作区的调用链

`frontend/pages/assistant/workspace.js` 通过共享 api 访问 `GET /api/agent`、`GET /api/agent?requestId=…` 与 `POST /api/agent`。后端入口 `backend/agent_http.go` 只允许本机，`internal/agent` 位于 backend 下，planner 校验候选，store 占用操作编号，engine 调用 App 的 Prepare、Execute。发送、修改、确认、取消各用独立 requestId，重试复用同一请求。设置中心复用 `/api/assistant/models` 并增 routes 和 probe 操作。完整[参数、状态、迁移及兼容协议](daybook-3-upgrade/14-统一AI智能中枢.md)。
