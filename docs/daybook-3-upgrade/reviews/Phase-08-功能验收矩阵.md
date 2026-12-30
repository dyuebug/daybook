# Phase 08 微信智能助手功能验收矩阵

审核日 2026-12-30。基于 daybook-3-upgrade 分支 fd9db19 的未提交阶段改动。按[阶段需求](../15-微信智能助手.md)拆分验收点，编号末两段对应本表章节和行号，与开发进度中的工作包分开计数。

共 **103** 项。VERIFIED 92，PARTIAL 3，IMPLEMENTED 1，FAILED 0，BLOCKED 1，DEFERRED 6，NOT_STARTED 0，NOT_APPLICABLE 0。按每行“当前结果”唯一计数。VERIFIED 限定于对应列的条件及测试环境。模拟收发和直接调用中枢分别验证，未证明真实微信端到端。

## 证据口径

- “设置”指本机 `#settings/wechat`，也可从 `#assistant` 的连接页进入。“微信设置”指 `GET/POST /api/assistant?view=wechat`。“私聊”指已绑定的微信会话，不开放浏览器执行入口。“中枢”指 `WechatHandle → handleWechat → agent.Engine.Handle`，由 `backend/routes.go` 注入。
- 路径以 `backend/` 为根。assistant、agent、finance 子包在 `backend/internal/`，settings 在 `frontend/pages/`。所有中枢业务均复用 assistant_plans 与 assistant_actions，表内另列主要读写表。策略、会话、最近历史及去重摘要沿用 prefs，策略设置不写业务记录。
- 本轮运行 `go test -count=1 -timeout 120s -v ./backend ./backend/internal/assistant ./backend/internal/weixin ./backend/internal/reminders -run 'Wechat|Weixin|MessageIdentity|TestAgent|QQ'`，四包 77 个顶层用例通过。单独运行 `go test -count=1 -timeout 90s -v ./backend/internal/weixin`，8 个用例通过，含与前者重叠的编号测试。阶段修复中短句撤销、非法改价、跳过结果和长回执曾失败，表内取修复后复跑结果。
- 证据中 08 或 Tools 开头补前缀 TestWechat，其余 Go 名称补 Test。见 `backend/wechat_{agent,tools,review}_test.go`、`backend/internal/assistant/*_test.go` 和 `backend/internal/weixin/*_test.go`。工具清单为 `wechat_rules.go` 的 wxUnsafe 与 `wechat_tools*.go` 分派静态核对。
- 浏览器指 `tools/phase08-wechat.cjs`、`tools/phase08-ui.cjs` 和 `tools/phase04-wechat.cjs`。未绑定状态读取隔离后端，绑定和保存通过模拟响应验证交互。单独标注 Go 测试的设置项只验证相应接口或策略，不推论用户已在真机操作。真实通信须按[人工清单](Phase-08-真实微信人工验收清单.md)另行授权后验证。

## 一、通信能力

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.01.01 | 扫码连接 | 核实连接协议 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 扫码返回并轮询绑定状态 | VERIFIED | Login、SettingsWechatIdentityAndTestMessage | 只验证模拟 iLink |
| 08.01.02 | 私聊身份 | 只接受已绑定的非群用户消息 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 其他发送者、群聊不得产生业务记录 | VERIFIED | DirectMessages、WechatDurableDeliveryAndRevocation | 依赖平台提供真实身份 |
| 08.01.03 | 编号解析 | 优先 message_id，缺失或零时可用 client_id | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 大整数精度保留，拒绝无效编号 | VERIFIED | MessageIdentity | 两类编号不能混用 |
| 08.01.04 | 消息接收 | 读取更新和正文 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 有效用户消息进入处理，保留备忘录空白 | VERIFIED | UpdatesPreserveNoteWhitespace、WechatSession | 旧测试回调与业务测试分层 |
| 08.01.05 | 消息回复 | 按会话上下文发送 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 发送失败有状态且不重写业务 | VERIFIED | WechatDurableDeliveryAndRevocation | 本地发送结果不等于终端送达 |
| 08.01.06 | 会话恢复 | 恢复账号和游标 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 失败可重试，停止时退出接收器 | VERIFIED | WechatCursorRetry、WechatStopJoinsReceiver、WechatRestoreReadFailure | 真实凭据失效待测 |
| 08.01.07 | 主动消息 | 测试和提醒限定已绑定对话 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 无上下文拒绝，已绑定向目标发送 | VERIFIED | SettingsWechatIdentityAndTestMessage、WechatReminderPrivacyAndQuiet | 窗口和限额待核 |
| 08.01.08 | 旧指令 | 核对帮助、任务、备忘录和收支别名 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 保留常用命令的解析和授权 | PARTIAL | wechat_rules.go、15 文档 | 旧助手聊天及顾问能力未全部映射 |
| 08.01.09 | 真实通信 | 核实平台扫码、稳定编号、重投及主动窗口 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 真机完成收发并核对记录 | BLOCKED | 人工清单 | 无真实账号测试授权 |

## 二、身份和策略

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.02.01 | 独立主体 | 微信不得继承本机权限 | assistant/wechat_policy.go、wechat.go | 设置 | 微信设置 | prefs、提醒渠道 | 微信会话、提醒 | 变更主体后拒绝旧计划 | VERIFIED | 08PermissionsAndConflict、WechatRevokeWhileProcessing | 微信与本机隔离 |
| 08.02.02 | 总开关 | 本机独立启停 | assistant/wechat_policy.go、wechat.go | 设置 | 微信设置 | prefs、提醒渠道 | 微信会话、提醒 | 绑定后未启用时无业务写入 | VERIFIED | WechatDurableDeliveryAndRevocation | 扫码不等同授权 |
| 08.02.03 | 模块授权 | 各模块单独启停 | assistant/wechat_policy.go、wechat.go | 设置 | 微信设置 | prefs、提醒渠道 | 微信会话、提醒 | 无提醒权限拒绝带提醒写入，未知授权拒绝 | VERIFIED | 08PermissionsAndConflict、WechatPolicyBoundaries | 未穷举所有授权组合 |
| 08.02.04 | 内容脱敏 | 隐藏敏感内容 | wechat_reply.go、assistant/inbox.go | 私聊 | 中枢 | 计划、回执、prefs | agent、微信会话 | 预览隐藏商户，仍显示待确认总额，主动提醒脱敏 | VERIFIED | 08PartialAndMask、WechatReminderPrivacyAndQuiet | 允许查询的标题可能仍显示 |
| 08.02.05 | 会话期限 | 限制补充、确认与撤销时间 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 过期上下文不能撤销原写入 | VERIFIED | 08RestartAndUndo、08ModelPolicy | 默认 30 分钟 |
| 08.02.06 | 历史保留 | 按天清理消息和计划 | assistant/wechat_policy.go、wechat.go | 设置 | 微信设置 | prefs、提醒渠道 | 微信会话、提醒 | 历史超期剔除，去重摘要保留 | PARTIAL | WechatPolicyBoundaries、agent.PruneWechat 静态核对 | 新消息触发，闲置无定时保证 |
| 08.02.07 | 取消授权 | 撤权使在途处理和旧确认失效 | assistant/wechat_policy.go、wechat.go | 设置 | 微信设置 | prefs、提醒渠道 | 微信会话、提醒 | 旧主体不再写任务或发送旧回复 | VERIFIED | WechatRevokeWhileProcessing、08PermissionsAndConflict | 已提交业务不会自动撤销 |
| 08.02.08 | 解除绑定 | 移除连接和提醒关联 | assistant/wechat_policy.go、wechat.go | 设置 | 微信设置 | prefs、提醒渠道 | 微信会话、提醒 | 断开后不再报告已绑定 | VERIFIED | SettingsWechatIdentityAndTestMessage | 独立于关闭业务 |

## 三、十项真实业务

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.03.01 | 饮水 | 喝水300毫升 | wechat_tools.go | 私聊 | 中枢 | records、health_details | 健康 | 新增一次 300 毫升并回读进度和目标 | VERIFIED | ToolsHealth、08RestartAndUndo | 以健康日期统计 |
| 08.03.02 | 体重 | 今天体重68.5公斤 | wechat_tools.go | 私聊 | 中枢 | records、health_details | 健康 | 记录 weight、kg 和测量时间 | VERIFIED | ToolsHealth、08Common | 当前指标范围为体重 |
| 08.03.03 | 习惯 | 今天阅读30分钟 | wechat_tools_match.go、wechat_tools.go | 私聊 | 中枢 | habit_meta、habit_events | 习惯 | 匹配已有习惯并写入 30000，拒绝零值 | VERIFIED | 08Habit、ToolsHabitFocusCountdown | 须核对单位 |
| 08.03.04 | 创建待办 | 明天下午三点提醒我交电费 | wechat_tools.go | 私聊 | 中枢 | records | 任务、提醒 | 确认后真实任务含次日 15 点提醒 | VERIFIED | 08Common、08PermissionsAndConflict | 复用任务通知渠道 |
| 08.03.05 | 任务查询 | 今天还有哪些任务没有完成 | wechat_tools.go | 私聊 | 中枢 | records | 任务、提醒 | 读取实际未完成项并排除明日 | VERIFIED | 08Common | 按任务时区 |
| 08.03.06 | 备忘录 | 记一下，快递放在物业 | wechat_tools.go | 私聊 | 中枢 | records | 备忘录 | 写入原 records 的 note | VERIFIED | 08Common、08PermissionsAndConflict | 保留 #note |
| 08.03.07 | 财务 | 午餐25元，咖啡18元 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 预览 43 元，确认后两笔 | VERIFIED | 08PartialAndMask、08Finance | 按笔独立提交 |
| 08.03.08 | 日历查询 | 明天有什么安排 | wechat_tools_calendar.go | 私聊 | 中枢 | calendar_events、calendar_event_reminders | 日历、提醒、任务 | 按授权返回日程，有任务权限才附任务 | VERIFIED | 08Common、ToolsCalendarAndTask、ToolsTimeBoundaries | 日历和任务分别取日期 |
| 08.03.09 | 专注 | 开始25分钟专注 | wechat_tools.go | 私聊 | 中枢 | focus_sessions | 专注 | 计时 1500 秒，仅一条运行中 | VERIFIED | 08Common、ToolsHabitFocusCountdown | 已有计时拒绝重开 |
| 08.03.10 | 倒数日 | 距离生日还有多少天 | wechat_tools_match.go | 私聊 | 中枢 | records、countdown_meta | 倒数日 | 读取真实条目，按自然日返回天数 | VERIFIED | 08Common、ToolsHabitFocusCountdown | 同名先选 |

## 四、多轮对话

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.04.01 | 缺参补充 | 信息不全时继续提问 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 补充 250 毫升和 68.5 公斤后再写入 | VERIFIED | 08RestartAndUndo | 不可猜测 |
| 08.04.02 | 改价 | 午饭35元后改成38 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 草稿金额修订，未确认无流水 | VERIFIED | 08Finance | 只改草稿 |
| 08.04.03 | 追加 | 再加奶茶15 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 共两笔 53 元，确认后两笔分录 | VERIFIED | 08Finance | 确认前余额不应变化 |
| 08.04.04 | 无效改价 | 修改或追加金额不合法 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 保留 35 元草稿，改正后仅存 3800 分 | VERIFIED | 08InvalidFinanceEdit | 本轮回归 |
| 08.04.05 | 删除草稿项 | 按编号移除其中一笔 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 删除后预览不含被删项 | VERIFIED | 08Finance | 不删除已入账项 |
| 08.04.06 | 候选选择 | 同名先询问 | wechat_tools_match.go、wechat_tools.go | 私聊 | 中枢 | habit_meta、habit_events | 习惯 | 阅读同名时不写，选择后按目标写入 | VERIFIED | 08Habit、ToolsHabitFocusCountdown | 候选数量受限 |
| 08.04.07 | 取消 | 取消当前操作 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 取消后再次确认无新增 | VERIFIED | 08Finance | 不撤销已提交业务 |
| 08.04.08 | 确认 | 明确确认最新计划 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 确认已修改草稿后总额 5300 分 | VERIFIED | 08Finance | 重新核实主体 |
| 08.04.09 | 回查 | 查询上一条结果 | wechat_reply.go、assistant/inbox.go | 私聊 | 中枢 | 计划、回执、prefs | agent、微信会话 | 返回已有回执，不重新过账 | VERIFIED | 08Finance | 确认后回查两笔 |

## 五、复合计划

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.05.01 | 编号计划 | 明日会议、提前提醒、打车、周五任务 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 产生四项编号预览，不预写 | VERIFIED | 08Compound | 最多五步 |
| 08.05.02 | 日程 | 明早九点安排客户会议 | wechat_tools_calendar.go | 私聊 | 中枢 | calendar_events、calendar_event_reminders | 日历、提醒、任务 | 真实日程时间和目标正确 | VERIFIED | ToolsCalendarAndTask、08FullCompound | 依日历时区 |
| 08.05.03 | 提醒 | 提前半小时提醒 | wechat_tools_calendar.go | 私聊 | 中枢 | calendar_events、calendar_event_reminders | 日历、提醒、任务 | 附加 30 分钟提醒且不重复 | VERIFIED | ToolsCalendarAndTask、08FullCompound | 依赖日程 |
| 08.05.04 | 全部执行 | 确认全部 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 两项日历请求、一笔 3500 分和周五任务 | VERIFIED | 08FullCompound | 模拟渠道 |
| 08.05.05 | 子集执行 | 只执行第1和第4项 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 只写日程与任务，拒绝单选从属提醒 | VERIFIED | 08Compound | 使用预览编号 |
| 08.05.06 | 取消记账 | 移除财务项 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 修订后预览不含账单 | VERIFIED | 08Compound | 核对最新编号 |
| 08.05.07 | 修改会议 | 改为十点半 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 待确认日程修订为 10:30 | VERIFIED | 08Compound | 只改草稿 |
| 08.05.08 | 整体取消 | 全部取消 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 终止待执行计划 | VERIFIED | 08Compound | 不代表跨域回滚 |
| 08.05.09 | 部分提交 | 逐项返回实际结果 | wechat_reply.go、assistant/inbox.go | 私聊 | 中枢 | 计划、回执、prefs | agent、微信会话 | 提醒失败保留日程，后续零账单零任务 | VERIFIED | 08PartialAndMask | 出现未知结果需查账 |
| 08.05.10 | 跳过项 | 跳过不计作成功 | wechat_reply.go、assistant/inbox.go | 私聊 | 中枢 | 计划、回执、prefs | agent、微信会话 | 一项跳过一项失败时整体失败，业务零写 | VERIFIED | 08SkippedNotSucceeded | 本轮回归 |
| 08.05.11 | 长回执 | 保留末项及确认提示 | wechat_reply.go、assistant/inbox.go | 私聊 | 中枢 | 计划、回执、prefs | agent、微信会话 | 五项长中文不丢末项、合计和操作提示 | VERIFIED | 08LongReceipts | 本轮回归 |

## 六、执行边界

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.06.01 | 谨慎模式 | 写入前确认 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 饮水停在待确认 | VERIFIED | 08PermissionsAndConflict | 默认模式 |
| 08.06.02 | 均衡模式 | 授权简单记录可自动执行 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 备忘录直接保存 | VERIFIED | 08PermissionsAndConflict | 仅饮水、备忘录 |
| 08.06.03 | 便捷模式 | 低风险单项自动执行 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 授权饮水与体重可执行 | VERIFIED | 08RestartAndUndo、08Common | 非所有单项均可直写 |
| 08.06.04 | 财务入账 | 必须确认 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 未确认零写，重复确认不追加 | VERIFIED | 08Finance | 包含金额修订 |
| 08.06.05 | 重要任务修改 | 修改前确认 | wechat_tools.go | 私聊 | 中枢 | records | 任务、提醒 | 确认前任务已变化时拒绝覆盖 | VERIFIED | 08PermissionsAndConflict | 适用于已接入任务操作 |
| 08.06.06 | 外发提醒 | 授权后仍需确认 | wechat_tools.go | 私聊 | 中枢 | records | 任务、提醒 | 未授权拒绝，授权后预览再写任务 | VERIFIED | 08Common、08PermissionsAndConflict | 渠道变化须核对 |
| 08.06.07 | 复合写入 | 必须确认 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 四步停在待确认 | VERIFIED | 08Compound、08FullCompound | 跨域非原子 |
| 08.06.08 | 转账 | 账户转账记录须确认 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 开放前保持无可执行工具 | DEFERRED | 工具清单 | 当前不支持 |
| 08.06.09 | 改期 | 已保存日程改期须确认 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 开放前保持无可执行工具 | DEFERRED | 工具清单 | 仅支持计划中的时间调整 |
| 08.06.10 | 重复范围 | 重复事件变更须确认 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 开放前保持无可执行工具 | DEFERRED | 工具清单 | 当前不支持 |
| 08.06.11 | 数据库恢复 | 微信不得恢复数据库 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 无恢复工具 | VERIFIED | 08UnsupportedOperations | 模拟身份逐条拒绝且计划、交易和记录均为零 |
| 08.06.12 | 批量删除 | 微信不得永久批量删除 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 无批删工具 | VERIFIED | 08UnsupportedOperations | 模拟身份逐条拒绝且计划、交易和记录均为零 |
| 08.06.13 | 密钥 | 微信不得修改模型密钥 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 无密钥管理工具 | VERIFIED | 08UnsupportedOperations | 模拟身份逐条拒绝且计划、交易和记录均为零 |
| 08.06.14 | 配对码 | 微信不得获取配对码 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 配对码请求被拒绝 | VERIFIED | 08PermissionsAndConflict | 只验证模拟身份 |
| 08.06.15 | 权限管理 | 不得修改系统访问权限 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 无系统授权工具 | VERIFIED | 08UnsupportedOperations | 模拟身份逐条拒绝且计划、交易和记录均为零 |
| 08.06.16 | 共享设置 | 不得修改共享监听 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 无监听管理工具 | VERIFIED | 08UnsupportedOperations | 模拟身份逐条拒绝且计划、交易和记录均为零 |
| 08.06.17 | 数据导出 | 禁止未授权导出 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 无数据导出工具 | VERIFIED | 08UnsupportedOperations | 模拟身份逐条拒绝且计划、交易和记录均为零 |

## 七、去重与恢复

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.07.01 | 相同消息三次 | 重复投递不重复写 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 同号三次仅保存一条任务 | VERIFIED | WechatDurableDeliveryAndRevocation | 测试回调使用 records.Save |
| 08.07.02 | 不同消息同文 | 同文不同号可合法新增 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 新编号使相同正文任务增至两条 | VERIFIED | WechatDurableDeliveryAndRevocation | 依赖真实编号稳定性 |
| 08.07.03 | 重启重投 | 请求标识及目标不随重启变化 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 重开临时库后同号不追加，新号可新增 | VERIFIED | 08RestartAndUndo | 仅模拟重启 |
| 08.07.04 | 回复失败 | 业务成功不因回复失败再执行 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 发送失败且重投后仍一条任务 | VERIFIED | WechatDurableDeliveryAndRevocation | 需核查投递状态 |
| 08.07.05 | 处理中断 | 占位后进程中断 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 分写入前后模拟重启重投，结果未知可核查，写入次数不增加 | VERIFIED | WechatInterruptedDeliveryAfterRestart | 占位后未写入可能无结果 |
| 08.07.06 | 回执中断 | 已提交业务不能自动重做 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 受理后回执失败转未知，仅一笔 625 分 | VERIFIED | AgentLostReceiptAfterDomainCommit | 共用中枢测试，非渠道端到端 |
| 08.07.07 | 并发确认 | 同一计划并发五次 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 最终两笔、两分录、5300 分 | VERIFIED | 08Finance | 测试临时 SQLite |
| 08.07.08 | 重复确认 | 财务草稿不重复入账 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 再次确认后仍两笔 | VERIFIED | 08Finance | 含修改和取消后重试 |

## 八、撤销

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.08.01 | 通用撤销 | 撤销刚才的操作 | wechat_dialog.go、agent/wechat.go | 私聊 | 中枢 | 计划、回执 | agent.Engine | 单笔需再确认，多笔不猜测 | VERIFIED | 08ShortUndo、08Finance | 仅支持有可靠回执的逆操作 |
| 08.08.02 | 财务撤销 | 撤销上一笔记账 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 剩 3800 分，撤销记录版本递增 | VERIFIED | 08Finance、ToolsFinanceUndo | 保留撤销痕迹 |
| 08.08.03 | 饮水纠错 | 刚才那次喝水记录错了 | wechat_tools.go | 私聊 | 中枢 | records、health_details | 健康 | 撤销后有效记录减少一条，版本为 2 | VERIFIED | 08RestartAndUndo、ToolsHealth | 禁止跨过期会话 |
| 08.08.04 | 任务完成撤销 | 核对原回执和提醒 | wechat_tools.go | 私聊 | 中枢 | records | 任务、提醒 | 恢复未完成，原提醒仍保留 | VERIFIED | 08PermissionsAndConflict、ToolsReminderInheritance | 不支持任意任务删除 |
| 08.08.05 | 版本冲突 | 业务对象后改停止自动撤销 | wechat_tools.go、finance/wechat.go | 私聊 | 中枢 | finance_transactions、finance_entries | 财务 | 后改流水仍有效，版本冲突不覆盖 | VERIFIED | ToolsFinanceUndo、ToolsHealth | 需本机核对 |

## 九、本机设置页

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.09.01 | 总开关 | 本机管理业务助手启停 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 未绑定显示实际状态，开关可保存 | VERIFIED | 浏览器、WechatDurableDeliveryAndRevocation | 绑定保存使用模拟响应 |
| 08.09.02 | 扫码和连接 | 展示扫码入口、连接状态 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 显示未绑定和模拟已连接状态 | VERIFIED | 浏览器、SettingsWechatIdentityAndTestMessage | 实际扫码需人工 |
| 08.09.03 | 身份 | 脱敏身份展示 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 返回脱敏身份，不展示凭据 | VERIFIED | SettingsWechatIdentityAndTestMessage | 真机未核 |
| 08.09.04 | 消息测试 | 向当前绑定会话发送测试消息 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 无上下文提示失败，模拟上下文发送 | VERIFIED | SettingsWechatIdentityAndTestMessage | 未操作真实账号 |
| 08.09.05 | 最近通信 | 展示近期处理和投递 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 显示通信摘要并区分发送失败 | VERIFIED | WechatDurableDeliveryAndRevocation、浏览器 | 模拟历史 |
| 08.09.06 | 模型 | 显示实际规划模型 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 设置状态与规划模型相符 | VERIFIED | WechatSettingsShowPlannerModel | 不代表外部模型可用 |
| 08.09.07 | 业务授权 | 各业务独立勾选 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 授权项可见，保存回读 | VERIFIED | 浏览器、WechatPolicyBoundaries | 无真实绑定 |
| 08.09.08 | 执行模式 | 谨慎、均衡、便捷 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 切换后配置保留 | VERIFIED | 浏览器、08PermissionsAndConflict | 模式不替代授权 |
| 08.09.09 | 免打扰 | 配置时段 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 同起止时间拒绝，跨午夜主动提醒受控 | VERIFIED | 浏览器、WechatReminderPrivacyAndQuiet | 不禁止主动发起查询 |
| 08.09.10 | 会话管理 | 配置期限及结束会话 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 保存 45 分钟、3 天，结束会话需确认 | VERIFIED | 浏览器、WechatPolicyBoundaries | 模拟保存 |
| 08.09.11 | 待确认计划 | 展示待处理状态 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 待确认计划可见 | VERIFIED | WechatPolicyBoundaries、浏览器 | 不展示业务原文 |
| 08.09.12 | 执行历史 | 查看处理记录 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 合成历史安全呈现，不解析为 HTML | VERIFIED | 浏览器 | 历史最多 100 条 |
| 08.09.13 | 错误记录 | 展示失败和未知 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 发送中断留下可核查摘要 | VERIFIED | WechatInterruptedDeliveryAfterRestart、浏览器 | 不承诺远端送达 |
| 08.09.14 | 撤权和解绑 | 允许撤权、断开 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 独立撤权并清理连接 | VERIFIED | 浏览器、SettingsWechatIdentityAndTestMessage | 各动作分别核验 |
| 08.09.15 | 保存可靠性 | 异常保留输入，成功回读 | settings/wechat.js、wechat-policy.js | 设置 | 微信设置 | prefs、提醒渠道 | assistant/connections.go | 冲突、断网、不符回执不报成功，防双击，后台重绘保留搜索与摘要焦点 | VERIFIED | phase08-ui.cjs、phase08-wechat.cjs | 故障由浏览器注入 |

## 十、高级功能评估

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.10.01 | 语音 | 核实语音识别协议 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 可靠支持前不开启 | DEFERRED | 15 文档 | 未开放 |
| 08.10.02 | 图像 | PNG 和 JPEG 识别 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 授权校验且图像大小受限 | IMPLEMENTED | ImageLimits、MediaKeys | 未贯通图像模型识别 |
| 08.10.03 | 图片记账 | 核实图片记账能力 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 未确认前不开放 | DEFERRED | 15 文档 | 未开放 |
| 08.10.04 | 文件收集 | 核实文件收集范围 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 仅授权的 UTF-8 TXT 和 MD | PARTIAL | WechatSession、15 文档 | 通用文件收集未开放 |
| 08.10.05 | 知识整理 | 核实知识库自动整理 | internal/weixin、assistant/inbox.go | 私聊或设置 | iLink 客户端 | prefs、去重摘要 | 微信连接 | 未确认前不开放 | DEFERRED | 15 文档 | 未开放 |

## 十一、模型与兼容回归

| 需求编号 | 名称 | 原始要求摘要 | 实现位置 | 前端入口 | 后端接口 | 持久化 | 业务依赖 | 验收条件 | 当前结果 | 测试或核对证据 | 问题与边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 08.11.01 | 模型超时 | 模型异常不写入 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 超时后零业务记录 | VERIFIED | 08ModelPolicy | 仅用模拟模型 |
| 08.11.02 | 非法字段 | 拒绝不合规规划 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 非法输出不产生写入 | VERIFIED | 08ModelPolicy | 不接受任意工具 |
| 08.11.03 | 合法候选 | 模型辅助写入须确认 | wechat_rules.go、wechat_agent.go | 私聊 | 中枢 | 计划、回执 | agent、授权策略 | 过期后不写业务 | VERIFIED | 08ModelPolicy | 不调用外部服务 |
| 08.11.04 | 旧提醒 | 历史提醒同样遵循脱敏 | assistant/wechat_policy.go、wechat.go | 设置 | 微信设置 | prefs、提醒渠道 | 微信会话、提醒 | 旧渠道不绕过脱敏偏好 | VERIFIED | WechatLegacyReminderMatchesMask | 模拟渠道 |
| 08.11.05 | 旧助手 | QQ 与网页保持原调用边界 | routes.go、assistant/qq.go | 网页和 QQ | 原助手入口 | 计划、回执、prefs | agent、QQ | 授权、去重及本机重启用例通过 | VERIFIED | QQBindingLifecycle、AgentLocalHTTPAndRestart | 不代表真实 QQ 送达 |
| 08.11.06 | 人工验收清单 | 提供真实微信核验步骤 | 本目录人工清单 | 设置与私聊 | 不适用 | Markdown | 人工验收 | 可按人工清单演练并记录结果 | VERIFIED | 人工清单文件核对 | 核对交付物，真机另计 |
