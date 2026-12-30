# 日序的调研、设计与实测

## 使用场景与选型

个人电脑承担存储和提醒，手机通过浏览器快速打卡。每次从「今日概览」进入，可以直接添加待办、标记完成、打卡习惯或加一杯水。参考 [Todoist 的今天视图](https://www.todoist.com/help/todoist/get-started/plan-your-day-with-the-today-view-UVUXaiSs) 和 [TickTick 的功能布局](https://ticktick.com/features)，把每日操作与历史查询分开。日序的首页按所选日期显示，过去未完成的任务可在待办管理中查看。

| 备选设计 | 收益 | 代价与决定 |
| --- | --- | --- |
| 静态网页和浏览器本地存储 | 单设备离线操作简单 | 关闭浏览器后的定时投递和多设备共用数据仍需另一个服务 |
| Go 服务、SQLite、原生 Web 界面 | 前后端可独立运行，也可合并为单个可执行文件，用现有浏览器，关闭页面后服务能继续调度 | 本版采用。电脑需要保持运行，手机使用时需要可达的 HTTPS 地址 |
| 独立数据库和消息服务 | 适合多用户、多写入节点与独立扩容 | 增加常驻进程和维护工作。如需多人协作，应同时重新设计身份与隔离 |

这是基于需求和运维成本的取舍。下方数据只测了当前实现，未对其他方案做同机性能排名。

## 记账本的 GitHub 调研与取舍

| 参考项目 | 借鉴的做法 | 日序中的实现 |
| --- | --- | --- |
| [Firefly III](https://github.com/firefly-iii/firefly-iii) | 分类、标签和收支报告 | 支出与收入按月分别汇总，点击分类筛选具体流水 |
| [Accountant24](https://github.com/machulav/accountant24) | 从聊天中的消费描述提取交易，支持本地处理 | 常见短句离线解析，复杂表达使用既有模型，保存前核对原文并返回回执 |
| [Actual Budget](https://github.com/actualbudget/actual) | 本地优先，数据由用户掌握 | 使用已有 SQLite 与配对权限，收支不进入公开订阅 |

仅借鉴使用方式，未引入这些项目的代码或运行依赖。现有[个人财务](finance.md)使用 finance 系列表，支持收支、转账、预算、储蓄和计划。原有 records 收支保留迁移与兼容读取路径，升级状态由财务模块检查。自动记账以计划和到期日去重，逐期提交。

## 运行边界

```text
浏览器 → 127.0.0.1:8765  cmd/frontend
                          ├─ 页面与资源 → frontend/
                          └─ /api/、/calendar/ → 127.0.0.1:8766  cmd/backend
                                                               └─ backend/ → SQLite、提醒、ICS
```

正式分离部署使用同一批次的两个程序和静态目录。版本核验、六类后台状态及本机诊断见[可靠性与运行契约](daybook-3-upgrade/07-可靠性与运行契约.md)。前端进程只读取界面文件并代理同源请求。代理保留 Host、Origin、X-Daybook 和配对头，逐段转发 QQ 绑定响应。后端独立运行时不依赖静态资源。根目录 `main.go` 使用 `internal/site` 将页面和同一套后端处理器组合为单程序，保留 `-dev` 和手机 HTTPS 入口。

| 路径 | 方法 | 用途 |
| --- | --- | --- |
| `/api/info`、`/api/list`、`/api/metrics` | GET | 服务时间与权限、记录、统计 |
| `/api/list?kind=ledger&day=YYYY-MM-DD` | GET | 该日所在自然月的账目，支持 direction、tag、q 和 offset，按日期、时间和编号倒序 |
| `/api/ledger?from=YYYY-MM-DD&to=YYYY-MM-DD` | GET | 两端均包含，最多 367 天，返回收支、结余、分类金额和笔数 |
| `/api/save`、`/api/check`、`/api/delete` | POST | 保存、打卡、删除 |
| `/api/settings` | GET、POST | 仅本机管理通知、目标、订阅和配对 |
| `/api/assistant` | GET、POST | 仅本机读取助手工作区、管理微信和 QQ 对话、模型服务、会话与导入资料 |
| `/api/qq/assistant` | POST | 仅本机设置、更新或清除助手凭据和可选的添加二维码 |
| `/api/qq/bind` | POST | 仅本机，按行返回 JSON 绑定事件 |
| `/calendar/{token}.ics` | GET | 按独立订阅令牌读取日历 |

所有 API 请求都需要 `X-Daybook: 1`。配对 HTTPS 端口还需要 `Authorization: Bearer <配对码>`。本机前端代理只连接回环地址，不能对外公开。分离部署时只发布 `frontend/` 里的文件，后端数据目录、证书和程序都留在站点根目录之外。

### 备忘录接口

沿用 `#note`、`records.kind='note'` 和通用记录 API。请求经上面的同源代理和同一套配对鉴权。本机回环端口没有用户登录，仅适合可信的个人电脑。安卓使用受信任的 HTTPS 站点和配对码。服务端检查浏览器 Origin 的主机与端口，不提供通配跨域访问。

| 接口 | 请求和返回 |
| --- | --- |
| `GET /api/list?kind=note&day=YYYY-MM-DD` | 保留有效的 day 参数，查询跨日期。可传 q（标题、正文、标签）、offset 和 folderId（省略表示全部，0 未分类，正整数指定文件夹）。置顶优先，同组按修改时间倒序。每次最多返回 51 条，最后一条判断是否还有下一页。 |
| `POST /api/save` | 沿用完整记录，kind 为 note，date 必填，title 可为空。可传 pinned、folderId。创建时可传唯一 requestId，响应丢失时用原标识和相同内容重试。更新传 id 和上次的 version。返回完整记录，created 和 updated 为 Unix 秒。 |
| `POST /api/delete` | 传 id 和当前 version 删除备忘录。 |
| `GET /api/note-folders` | 返回自建文件夹数组，每项含 id、name。 |
| `POST /api/note-folders/save` | 传 name 和 id（新建时省略或为 0，重命名时为正整数）。去除首尾空白后名称为 1–60 个字符，不可重名。返回文件夹。 |
| `POST /api/note-folders/delete` | 传 id。在同一事务中移除归属、增加相关记录版本并删除文件夹，不改变正文、置顶和修改时间。 |

新客户端随编辑和删除提交版本，旧版本与库内状态冲突时返回 HTTP 409。刚提交成功的相同快照允许重放。旧客户端省略 version 时沿用旧行为，省略 pinned、folderId 或 tag 时保留原值。全局搜索、日历及首页也返回备忘录元数据。助手文档仍按原标签检索。迁移细节见[升级说明](../README.md#从旧版升级)。

## 代码结构与依赖方向

浏览器和 Go 服务通过同源 HTTP 通信。分离版和单程序版共用业务包、URL、请求头和 JSON 字段。具体文件、扩展位置及验证命令见 [代码导读](implementation.md)。

```text
frontend/index.html
  └─ app/main.js → app/navigation.js → pages/ 下的页面
         └─ shared/api.js → /api/ 与 /calendar/

backend/server.go → routes.go
  ├─ webapi  校验来源、请求标识与配对码
  │   ├─ records    记录读写、打卡与统计
  │   ├─ assistant  本机助手、微信与 QQ 会话 → records、weixin、notify
  │   └─ reminders  本机设置、渠道与投递 → notify
  └─ ical    校验独立订阅令牌、分批编码
```

`storage` 管理 SQLite 连接与偏好，`credentials` 统一处理凭据 JSON。业务模块在各自包内维护 SQL，网络协议分别由 `notify`、`weixin` 封装。模块只接收需要的数据库句柄或发送函数，不依赖上层的 `backend.App`。

### 页面与记录

- `frontend/app/` 管理导航、弹窗、事件与定时刷新。`frontend/pages/` 按页面组织模板和操作。共用记录行、日期、请求和状态在 `frontend/shared/`。分类列表和搜索共享分页逻辑，笔记另有编辑器。日历与微信助手按需加载。
- `backend/internal/records` 统一校验字段。共有字段存入 records，习惯用 checks 的记录和日期作为组合主键，每日最多打卡一次。运动每次独立成行，amount 对运动、体重和饮水分别表示分钟、kg、mL。
- 日期、类别和待提醒记录分别有索引。分类与搜索每页展示 50 条，多读一条判断是否可翻页。日历获取 42 天摘要与选中日记录。统计按日、按类别聚合。子串搜索可能扫描正文，先测量实际查询开销再考虑全文索引。
- `backend/internal/ical/feed.go` 固定订阅开始时的最大记录 ID，按 ID 递增每次读取最多 128 条，释放连接后再写网络。新记录下次拉取可见，并发编辑或删除可能影响尚未读取的批次。

### 提醒与外部渠道

`backend/internal/reminders/scheduler.go` 启动时立即检查，此后每 20 秒检查一次。没有渠道时直接返回。按记录、日期、时刻和渠道去重，补查最近 10 分钟，每轮最多串行投递 32 条。失败后按 1 分钟、2 分钟的间隔再试，超过到期时间 30 分钟的待发任务会过期。已取出的一批任务可能与随后发生的打卡交错。

- `probe.go` 读取已保存配置，释放连接后调用单次发送器。同渠道同时只允许一次测试，结果直接返回页面，不进入队列。
- `qq_assistant.go` 维护受保护的本机凭据。解绑只移除接收目标。`qq_binding.go` 仅在绑定期间接收事件。内置模式测试通过后把目标保留在内存中 5 分钟，页面提交一次性凭证确认。配置、绑定、测试、确认和解绑共享 QQ 互斥控制。
- `channels.go` 解析投递配置。内置模式仅保存 AppID、目标类型、OpenID 和助手标志，发送时核对 AppID 并补齐密钥。自定义渠道兼容原有格式。QQ 群接收目标不授予群成员读写记录的权限。

### 微信与 QQ 助手

`backend/internal/assistant` 处理网页、微信与 QQ 共用的对话、指令、资料和待办。配置、会话存档与连接状态使用 prefs，任务和文档使用 records。扫码、模型推理和长轮询期间均不持有数据库连接。

`inbox.go` 和 `qq.go` 仅接受绑定人的私聊。QQ 接收在 `notify/qq_chat.go` 通过长连接运行，使用有限队列、心跳与重连。微信和 QQ 均先保存最近 256 个消息编号再执行指令，防止重投造成重复写入。若在持久化编号后意外退出，指令可能没有执行，需先查看记录再补发。QQ 群聊只可作为提醒目标，不能访问个人助手数据。用户停止 QQ 对话后，停止状态持久化，后端重启不会自行恢复。回复、提醒和接收生命周期独立管理。恢复流程与操作说明见 [助手说明](assistant.md) 和 [QQ 通知设置](notifications.md#日序小助手)。

## 本地使用边界

按 [SQLite 适用场景](https://www.sqlite.org/whentouse.html) 和 [WAL 文档](https://www.sqlite.org/wal.html)，数据库文件只放在服务电脑的本地磁盘。手机通过 API 共用数据。应用只开放一个数据库连接，数据库操作串行执行。缓存目标约 2 MiB，无法据此推算整个进程的内存上限。备份前停服务，保存完整数据目录。

本机端口信任本机用户。配对码授权远程设备读写全部记录，订阅令牌仅允许读取日历，两者分开重置。Windows 新保存的通知配置使用 [用户范围 DPAPI](https://learn.microsoft.com/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata)。记录和令牌依赖文件访问权限。请勿将管理端口代理到外网。

日历按 [RFC 5545](https://www.rfc-editor.org/rfc/rfc5545.html) 输出稳定 UID、全天 DATE、UTC 时间、每日重复规则和 UTF-8 折行。定时习惯按首次 UTC 时刻重复，夏令时切换后客户端显示的当地时间可能变化。服务端通知始终按电脑本地时钟判断。日历订阅只读，不回写完成状态。

## 性能复测

下表记录拆分前的单程序版，不能用于估算双进程的总内存。环境为 Windows amd64、Ryzen 9 9950X、Go 1.24.0。使用 README 的正式构建命令生成 11,189,248 字节的程序。运行下面两条命令，第二条可重复三次，每次使用新测试库。

```powershell
go test -run '^$' -bench BenchmarkMetrics -benchmem -count=3 ./backend
node tools/smoke.cjs
```

| 测量项 | 第 1 次 | 第 2 次 | 第 3 次 |
| --- | ---: | ---: | ---: |
| 30 天统计单次平均耗时（ms） | 6.198 | 6.169 | 6.161 |
| Go 分配量（B/次） | 11659 | 11657 | 11658 |
| 空首页工作集（MiB） | 13.95 | 13.98 | 14.20 |
| 空首页私有内存（MiB） | 16.32 | 16.40 | 16.89 |
| 完成浏览器操作后工作集（MiB） | 17.29 | 17.32 | 17.99 |
| 完成浏览器操作后私有内存（MiB） | 19.07 | 19.42 | 20.59 |

统计基准在 30 天内均匀放入 10,000 条饮水记录，仅计数据库查询和结果映射，不含造数、网络和渲染。浏览器测试单独使用小型样本，读取 Windows 服务进程的两个时点，不含 Edge、Node 或操作系统文件缓存的额外开销。以上结果不能代表长期峰值、真实网络、手机硬件或多用户负载。

验证包含 Go 单元与集成测试、HTTPS 本地配对与撤销、跨批日历、模拟通知、Edge 桌面与手机尺寸交互。实际手机的证书信任、第三方日历刷新和真实群聊或邮件送达仍取决于部署环境与账户。

## Phase 07 统一 AI 智能中枢

本机 App 通过 `/api/agent` 将当前身份、实例、领域接口和模型服务注入 `backend/internal/agent`。计划占用、网络推断、候选复核、领域提交与回执保存分开执行。任务、日历、记录、财务各自负责约束。`internal/agentschema` 为应用启动和整目录备份共用的独立 v1 结构检查。原微信、QQ 等渠道没有取得该接口权限。见[业务授权与持久化](daybook-3-upgrade/14-统一AI智能中枢.md)。
