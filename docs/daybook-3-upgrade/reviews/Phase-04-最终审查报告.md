# Phase 04　最终审查报告

2026-12-29 · daybook-3-upgrade · 293b68d0ac5c1458c99c5808bf694e93025889c4 · 开始时未暂存 61、未跟踪 22、暂存 0。范围为设置中心及其依赖。

## 结论

**CONDITIONAL_PASS**。在 Windows 隔离环境下，04.01–04.04 保持 VERIFIED。按[需求矩阵](Phase-04-功能验收矩阵.md)，99 个检查点中 95 项 VERIFIED，真实账号与真机四项 BLOCKED，其余状态均 0。未发现未解决的 P0、P1 或影响核心业务的 P2。当前没有正式发布结论。停在 Phase 04。进入 Phase 05 首页工作台全面升级前，需要用户接受上述边界、约定实机与账号复核安排并另行授权。

依据原始 Phase 04 要求、当前审查附件、项目规范、总计划、11 迁移清单、06、22–24、交接和上一阶段验收。没有根级 DAYBOOK_3_UPGRADE.md。Git 历史为 66c8891、f2f340a、dffee07、293b68d，最后一项是导航阶段。当前阶段是其后的工作区变化。开工时的 83 个文件与开发交付清单交叉核对，未凭 Git 推断个人作者。未提交、推送或操作正式运行环境。

## 产品和界面

|使用情景|实际路径及观察|
|---|---|
|首次与普通用户|#settings 进入概览，看模型、微信、队列和备份。点快捷入口一次到对应分类。保存状态、连接、平台受理分别陈述|
|历史与大量数据|先写旧配置 2234，再从根页、分类读取。预存签名留空保留。102 行跨页、202 行待办与万条知识库另测。未接触个人历史库|
|高频与键盘|输入关键词加回车到控件。未加载的清单先定位行，完成后仅在原焦点还在时接管。高频保存与同值请求分别实测|
|取消和误输入|目标错误值不发请求。连接草稿的四个出口统一确认。取消后不清空编辑，接受后清理敏感输入|
|移动与可访问性|桌面三列，窄屏显示分类或详情，长中文和混排使用真实 select。深浅、紧凑、大字和键盘触控实测。未证实设置区有新横溢，无新增 CSS 修补|
|弱网与冲突|先让后端写成功再丢弃响应，保留输入、提示未知。其他页改变目标、渠道、欢迎语或实例时旧编辑拒绝覆盖。备份异常独立反馈|

## 影响与回归

|变更及依赖链|风险和第二轮实证|
|---|---|
|Hash → main、navigation → center 与各业务挂载|旧地址及 11 分类、25 个顶层页、深链、详情、前进后退、主页草稿、旧响应及编辑焦点。连接弹窗与设置共用一次离开确认，继续保留旧编辑器策略|
|共享外观、快捷入口、日期、默认清单 → 记录、日历、待办、专注、统计|经典和新版月格、任务独立周首、实际任务归属、收集箱优先、快捷键、导航和历史主题。没有变更账期、专注结算、任务排程或重复规则|
|设置表单 → 本机路由 → reminders → prefs、health_metrics、channels|语义按动作保留，实例和编辑起点可选。版本与配置同事务，缺行失败回滚。渠道测试先取配置再投递，无新增跨网络事务。饮水联动、习惯、首页、离线队列和提醒回归|
|模型、角色、微信、QQ → assistant、credentials、notify|核对默认项、密钥状态、同版本另一实例、角色并发、身份修订与测试防重。首次请求页面切换改用最新页签。真实外部服务禁用，模型不可用时仍可从业务页面操作|
|隐私和数据 → 财务、知识库与诊断|财务隐私开关保存回读和重载遮罩、账本 ZIP 与导入恢复，文档附件、双链、离线草稿及逻辑恢复。后台作业、异常归档与容量汇总均有独立失败处理|
|缓存和构建 → 单程序、分离版、共享与离线壳|原访问校验保留。v17 和 v18 升级到 v19，旧离线请求包未改。新页面须配同批后端。未更改启动器、连接池、微信协议或历史迁移|

对聊天、渠道、模型和数据异步行为复核挂载实例、取消、超时、离页订阅、回执和整页重绘。第一轮修复后，第二轮又检出首次助手页签点击及异常渠道摘要、旧测试实例夹具、重载时序问题，均复测。未发现生产代码新增临时成功响应。未做无限时长的监听器与内存分析。借用原业务编辑器的项目按入口和表中交互验收，未声明所有业务子功能及所有浏览器逐项穷举。

## 故障分级与限制

[问题与修复记录](Phase-04-问题与修复记录.md) 含 6 项 P1、7 项 P2 和 2 项 P3，全部 VERIFIED。另 015 和 016 属 IMPROVEMENT，分别跟踪未升级标签及配对知识库授权，不擅自收缩既有权限。请按[人工清单](Phase-04-人工验收清单.md)核实名单外的真实环境。真实 AI 计费、外部送达、证书链、真机输入和系统通知均不得据此宣称通过。生产恢复也未执行。

[逐命令与实测](Phase-04-测试执行报告.md) 记录各轮退出码和证据。最终批次 56f71166a93342afb39c41a60a3ae6eb，68 项初跑 67 项通过，主题脚本修后连续三次通过。实测热切换中位数均为 20 ms，P95 从 24 到 29 ms，未定位可重复的额外概览请求。未变更 SQLite 单连接或牺牲原有校验。

## 数据与回退

无新 schema 和历史迁移变动，沿用 prefs 添加可选修订键。按原业务执行全量旧库测试和独立恢复，未运行生产升级。设置并非普遍提供 requestId 去重，写入结果未知应先回读，通知须查接收方，不能直接再发。旧页省略字段不享有完整保护。离线饮水同号重放在恢复副本上实测。

1. 尚未安装本次程序。需要撤销代码时以 D/before 及 baseline.json 区分本轮增量，逐文件比对，保留后续人工修改。不要重置整个工作区。
2. 部署演练先确认草稿和待同步队列，核对暂停渠道并在必要时手工断开，避免旧程序忽略暂停标志。经授权停服后独立封存并核验，使用同批旧程序和资源，刷新客户端，核验版本、授权和提醒。
3. 数据异常时保留原目录，停服恢复到另一个新目录。先做回读、重启与追加验证，再由用户决定是否切换。浏览器草稿和离线队列不包含在整目录备份中。

## 本轮逐文件差异

以开工快照为准。D 为 artifacts/_review04-293b68d。原开发期 83 个路径见 [11](../11-设置中心与配置迁移.md)。下表中“既有变更”指在 83 项上追加修复，“原跟踪”指复审前无本阶段改动，“新建”仅指本轮新增。

共 53 个路径，其中新增 13 个，修改 40 个。

|路径|来源|类别|
|---|---|---|
|README.md|既有变更|文档|
|backend/internal/assistant/connections_test.go|既有变更|测试|
|backend/internal/assistant/http.go|既有变更|后端|
|backend/internal/assistant/model_http.go|既有变更|后端|
|backend/internal/assistant/session.go|原跟踪|后端|
|backend/internal/reminders/channels.go|既有变更|后端|
|backend/internal/reminders/probe.go|原跟踪|后端|
|backend/internal/reminders/qq_assistant.go|原跟踪|后端|
|backend/internal/reminders/qq_binding.go|原跟踪|后端|
|backend/internal/reminders/service.go|既有变更|后端|
|backend/internal/reminders/settings.go|既有变更|后端|
|backend/internal/reminders/settings_guard.go|新建|后端|
|backend/internal/reminders/settings_guard_test.go|新建|测试|
|docs/assistant.md|既有变更|文档|
|docs/daybook-3-upgrade/06-测试与验收策略.md|既有变更|文档|
|docs/daybook-3-upgrade/07-可靠性与运行契约.md|既有变更|文档|
|docs/daybook-3-upgrade/11-设置中心与配置迁移.md|既有变更|文档|
|docs/daybook-3-upgrade/22-开发进度与任务清单.md|既有变更|文档|
|docs/daybook-3-upgrade/23-已知问题与技术债.md|既有变更|文档|
|docs/daybook-3-upgrade/24-设计决策与变更记录.md|既有变更|文档|
|docs/daybook-3-upgrade/HANDOFF.md|既有变更|文档|
|docs/daybook-3-upgrade/README.md|既有变更|文档|
|docs/daybook-3-upgrade/reviews/Phase-04-人工验收清单.md|新建|文档|
|docs/daybook-3-upgrade/reviews/Phase-04-功能验收矩阵.md|新建|文档|
|docs/daybook-3-upgrade/reviews/Phase-04-最终审查报告.md|新建|文档|
|docs/daybook-3-upgrade/reviews/Phase-04-测试执行报告.md|新建|文档|
|docs/daybook-3-upgrade/reviews/Phase-04-问题与修复记录.md|新建|文档|
|docs/daybook-3-upgrade/reviews/README.md|原跟踪|文档|
|docs/notifications.md|既有变更|文档|
|frontend/app/main.js|既有变更|前端|
|frontend/app/navigation.js|既有变更|前端|
|frontend/habit-sw.js|既有变更|前端|
|frontend/pages/assistant/assistant.js|既有变更|前端|
|frontend/pages/settings/catalog.js|既有变更|前端|
|frontend/pages/settings/center.js|既有变更|前端|
|frontend/pages/settings/channels.js|既有变更|前端|
|frontend/pages/settings/data.js|既有变更|前端|
|frontend/pages/settings/models.js|既有变更|前端|
|frontend/pages/settings/notifications.js|既有变更|前端|
|frontend/pages/settings/qq-binding.js|原跟踪|前端|
|frontend/pages/settings/settings.js|既有变更|前端|
|tools/legacy-theme-smoke.cjs|原跟踪|测试|
|tools/phase04-data.cjs|既有变更|测试|
|tools/phase04-settings.cjs|既有变更|测试|
|tools/phase04-wechat.cjs|既有变更|测试|
|tools/review03-drafts.cjs|原跟踪|测试|
|tools/review04-center.cjs|新建|测试|
|tools/review04-channels.cjs|新建|测试|
|tools/review04-fixture.cjs|新建|测试|
|tools/review04-layout.cjs|新建|测试|
|tools/review04-restore.cjs|新建|测试|
|tools/review04-write.cjs|新建|测试|
|tools/smoke.cjs|原跟踪|测试|
