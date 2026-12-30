# Phase 09 功能验收矩阵

2026-12-30 · 基线 a9e9f29 之上的工作区。逐行以原始要求和专项验收点为准，含真实平台和设备两个人工门槛。隔离验证不表示全平台验收。问题号省略 PH09-BUG-。见[测试执行报告](Phase-09-测试执行报告.md)。

入口均在本机 #notifications 下。接口列为 /api/ 后缀，读用 GET，修改及测试用 POST。前端文件相对 frontend/pages/notifications 或 frontend/app，后端文件相对 backend 或 backend/internal。证据中 Go 名称省略 Test 前缀，浏览器脚本位于 tools/，省略 .cjs。设备离线行用 habit-sync-panel.js 和 IndexedDB，不调用服务器写入。条件、范围、动作及去重由模板和调度策略约束，不能任意编程。

| 编号 | 原始要求 | 验收条件 | 入口 | 实现 | 接口 | 存储 | 依赖 | 结论 | 证据 | 问题或限制 |
|---|---|---|---|---|---|---|---|---|---|---|
| 09-001 | 全部通知 | 无筛选显示各来源，延后另列 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | phase09-notifications、review09-ui | — |
| 09-002 | 未读通知 | 标未读后可筛选，重载仍在 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | phase09-notifications | — |
| 09-003 | 待处理 | 失败和未知归入待处理，按 pending 筛选 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | NotificationsProjectionReadOnly、review09-ui | 浏览器注入两种读取状态 |
| 09-004 | 任务提醒 | 任务标题及提醒时刻可读 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | phase09-notifications | — |
| 09-005 | 日历提醒 | 保留原键和改期后实际日期 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | NotificationsAllDayException | 043 |
| 09-006 | 习惯提醒 | 读写原站内状态并拦截过期版本 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | NotificationsHabitReadConflict | 044 |
| 09-007 | 财务通知 | 隐私时不展示金额，未就绪不迁移 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | NotificationsFinanceAndNote | — |
| 09-008 | 系统异常 | 作业失败显示类别，恢复清除 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | NotificationsProjectionReadOnly | — |
| 09-009 | 备份异常 | 备份错误单独归类，不泄漏详情 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | NotificationsProjectionReadOnly | — |
| 09-010 | 离线同步异常 | 本机断网可查队列，恢复清除 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | review09-ui offline、sync | 007，设备状态不写服务端 |
| 09-011 | 微信助手执行结果 | 仅本实例当前绑定，业务和回复分开 | 通知 | inbox.js · notifications_sources.go | notifications | 业务投影 + notification_marks | 原件状态及实例 | VERIFIED | NotificationsWechatSnapshot | — |
| 09-012 | 已读 | 按版本保存后可读 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | NotificationsAccessAndStation | — |
| 09-013 | 未读 | 标记后刷新仍为未读 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | phase09-notifications | — |
| 09-014 | 全部已读 | 跨筛选生效，排除延后 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | NotificationsLargeInbox、NotificationsProjectionReadOnly | — |
| 09-015 | 模块筛选 | 仅选任务，返回保留 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | review09-ui | 003、005 |
| 09-016 | 消息合并 | 同秒同原件合并，不同实例分开 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | notifications09.test.mjs | — |
| 09-017 | 查看详情 | 键盘打开，展示状态与动作 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | review09-ui detail | — |
| 09-018 | 跳转原件 | 任务标题一致，日历路由保留原键 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | review09-ui taskOriginal、NotificationsAllDayException | 042、043，非所有原件均做浏览器验证 |
| 09-019 | 快速完成 | 版本写入后任务状态为 done | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | phase09-notifications | — |
| 09-020 | 延后提醒 | 15 分钟后再提示，外部状态不变 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | phase09-notifications、NotificationsProjectionReadOnly | — |
| 09-021 | 删除记录 | 隐藏通知，原任务及外部队列保留 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | phase09-notifications、NotificationsUnavailableOriginals | — |
| 09-022 | 状态筛选 | 选择待发送，列表和回退一致 | 通知 | inbox.js · notifications.go | notifications | notification_marks / 原件 | 原业务服务 | VERIFIED | review09-ui | — |
| 09-023 | 待发送 | queued 映射为 pending | 通知 | notifications_sources.go · inbox.js | notifications | deliveries / calendar_deliveries / task_alerts / habit_notices | 源表状态 | VERIFIED | NotificationsProjectionReadOnly | — |
| 09-024 | 发送中 | 仅有实际记录才显示 sending | 通知 | notifications_sources.go · inbox.js | notifications | deliveries / calendar_deliveries / task_alerts / habit_notices | 源表状态 | VERIFIED | NotificationsProjectionReadOnly | — |
| 09-025 | 已发送 | 外部只表示已受理 | 通知 | notifications_sources.go · inbox.js | notifications | deliveries / calendar_deliveries / task_alerts / habit_notices | 源表状态 | VERIFIED | NotificationsProjectionReadOnly | — |
| 09-026 | 明确失败 | 重试后新的失败不会被旧已读覆盖 | 通知 | notifications_sources.go · inbox.js | notifications | deliveries / calendar_deliveries / task_alerts / habit_notices | 源表状态 | VERIFIED | NotificationsRetryFailure | 041 |
| 09-027 | 已过期 | expired 不冒充成功 | 通知 | notifications_sources.go · inbox.js | notifications | deliveries / calendar_deliveries / task_alerts / habit_notices | 源表状态 | VERIFIED | NotificationsProjectionReadOnly | — |
| 09-028 | 已取消 | cancelled 与删除、已读分开 | 通知 | notifications_sources.go · inbox.js | notifications | deliveries / calendar_deliveries / task_alerts / habit_notices | 源表状态 | VERIFIED | NotificationsProjectionReadOnly | — |
| 09-029 | 结果未知 | unknown 不推断未发送，不补投 | 通知 | notifications_sources.go · inbox.js | notifications | deliveries / calendar_deliveries / task_alerts / habit_notices | 源表状态 | VERIFIED | AutomationDelivery、NotificationsProjectionReadOnly | — |
| 09-030 | 保留发送队列 | 已读、延后不改尝试数与租约 | 通知 | notifications_sources.go · inbox.js | notifications | deliveries / calendar_deliveries / task_alerts / habit_notices | 源表状态 | VERIFIED | NotificationsProjectionReadOnly、NotificationsLargeInbox | — |
| 09-031 | 启用 | 开启站内规则并回读启用位 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | phase09-notifications | — |
| 09-032 | 停用 | 关闭后不再调度 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | phase09-notifications、AutomationCancelInFlight | — |
| 09-033 | 新建 | 同请求丢响应重试仅一条 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | phase09-notifications | — |
| 09-034 | 编辑 | 更新触发时间并重载 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | phase09-notifications | — |
| 09-035 | 删除 | 不再列出，保留周期及墓碑 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | phase09-notifications、AutomationAPI | — |
| 09-036 | 测试执行 | 本机取数，不保存、不外发 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | phase09-notifications、AutomationAPI | — |
| 09-037 | 查看历史 | 分规则打开并显示待重试时刻 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | AutomationDelivery、review09-ui retry | 024 |
| 09-038 | 最近错误 | 最近执行成功后不再把历史错误标为当前异常 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | review09-ui staleError | 004 |
| 09-039 | 触发时间 | 实际下一分钟触发 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | automation09-restart | — |
| 09-040 | 触发条件 | 模板控制是否生成消息 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | AutomationTemplates | — |
| 09-041 | 业务范围 | 按模板限定模块及授权 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | AutomationWechatAuthorization | — |
| 09-042 | 执行动作 | 按模板生成摘要或提醒 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | AutomationTemplates | — |
| 09-043 | 通知渠道 | 站内实发，微信模拟 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | automation09-restart、AutomationDelivery | — |
| 09-044 | 免打扰策略 | 跨夜和取数越界均不误发 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | AutomationDispatchWindow、AutomationClock | 022 |
| 09-045 | 有效期 | 截止后不触发 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | AutomationClock | — |
| 09-046 | 去重策略 | 同规则同周期仅一次 | 自动化规则 | rules.js · automation.go | automation | automation_rules / automation_runs | 模板与版本 | VERIFIED | AutomationDelivery | — |
| 09-047 | 每日晨间简报 | 待办与日程按当天聚合 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates、automation09-restart | — |
| 09-048 | 每日晚间总结 | 当日完成量和专注分钟 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationSummaryCalendarBoundaries | 021 |
| 09-049 | 每周效率报告 | 上周任务和专注区间 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationSummaryCalendarBoundaries | — |
| 09-050 | 每月财务摘要 | 上月统计笔数，遵守隐私 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates、AutomationLocalPrivacyAndRestart | — |
| 09-051 | 今日未完成任务 | 排除已完成项 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates | — |
| 09-052 | 饮水未达标 | 取饮水目标 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates | — |
| 09-053 | 习惯未完成 | 按应打卡任务计算 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates | — |
| 09-054 | 次日重要会议 | 按现行重要会议标题规则计数 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates | — |
| 09-055 | 订阅到期 | 有效订阅命中提前日期 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates | — |
| 09-056 | 重要倒数日 | 置顶未归档项命中 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates | — |
| 09-057 | 备份失败 | 未恢复的知识库自动备份失败 | 自动化规则 | automation_templates.go · rules.js | automation | 领域查询 / automation_runs | 自动化模板 | VERIFIED | AutomationTemplates | — |
| 09-058 | 授权主动提醒 | 校验身份、会话、模块、撤权 | 自动化规则 | rules.js · assistant/automation.go | automation | 规则绑定摘要 / 执行回执 | 模拟绑定与会话 | VERIFIED | AutomationWechatAuthorization、AutomationAPI | — |
| 09-059 | 授权周期汇总 | 同周期一次，脱敏发送 | 自动化规则 | rules.js · assistant/automation.go | automation | 规则绑定摘要 / 执行回执 | 模拟绑定与会话 | VERIFIED | AutomationDelivery、AutomationWechatAuthorization | — |
| 09-060 | 财务单独授权 | 无模块或额外授权不能外发 | 自动化规则 | rules.js · assistant/automation.go | automation | 规则绑定摘要 / 执行回执 | 模拟绑定与会话 | VERIFIED | AutomationReviewSensitiveTemplates、review09-ui | 未实发，仅校验未授权拒绝 |
| 09-061 | 健康单独授权 | 饮水须单独勾选 | 自动化规则 | rules.js · assistant/automation.go | automation | 规则绑定摘要 / 执行回执 | 模拟绑定与会话 | VERIFIED | phase09-notifications、AutomationWechatAuthorization | — |
| 09-062 | 真实微信接收 | 授权账号核对送达和时限 | 自动化规则 | rules.js · assistant/automation.go | automation | 规则绑定摘要 / 执行回执 | 模拟绑定与会话 | BLOCKED | 无真实平台测试 | P09-01，需明确授权 |
| 09-063 | 默认饮水容量 | 快速饮水预填，明确值优先 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke、preferences09.test.mjs | — |
| 09-064 | 常用账户 | 预填有效账户，分类不猜测 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | — |
| 09-065 | 默认清单 | 按浏览器实例选中、禁用 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | — |
| 09-066 | 会议默认时长 | 调整开始时间联动，人工输入优先 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | 031 |
| 09-067 | 常用习惯别名 | 真实名称优先，同 ID 重放只写一次 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | Preferences09WechatHabitReplay | — |
| 09-068 | 工作时间 | 起点预填，超出结束时间清空 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | — |
| 09-069 | 常用项目简称 | 显式 /t 前缀展开 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | 033 |
| 09-070 | 查看 | 重新读取显示真实值 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | — |
| 09-071 | 修改 | 更名删除旧键，提示对象 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke、Preferences09Rename | 032 |
| 09-072 | 删除 | 删除单项回读不存在 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | — |
| 09-073 | 禁用 | 查询作用域不再下发 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | — |
| 09-074 | 清空 | 清空两处，回读为空 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | preferences09-smoke | 存储拒绝另验 |
| 09-075 | 明确确认 | 无 confirm 拒绝保存 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | Preferences09Lifecycle | — |
| 09-076 | 不默认永久保存聊天 | 偏好只存结构化字段，未新增聊天采集 | 个人偏好 | preferences.js · preferences.go | preferences | prefs / 清单在浏览器 | 快捷面板与微信习惯 | VERIFIED | Preferences09Lifecycle、preferences.go | — |
| 09-077 | 个人时区 | 分别按规则本地日期判定 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationClock | — |
| 09-078 | 夏令时 | 回拨一次，跳时过期，启用前不补记 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationClock、AutomationMissingClockBeforeActivation | 023 |
| 09-079 | 重复触发 | 五路并发只发送一次 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationDelivery | — |
| 09-080 | 程序重启 | 历史、已读、尝试数不变 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | automation09-restart | — |
| 09-081 | 服务停止 | 后台作业停止可查 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationDiagnosticsAndStop | — |
| 09-082 | 失败重试 | 明确未发，1、2 分钟重试，总共至多三次 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationRetryOnRestart | — |
| 09-083 | 超时 | 发送有界，结果不明禁止补投 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationReviewTimeout、AutomationCancelInFlight | 模拟发送真实超时，取数时限仅静态核对 |
| 09-084 | 过期处理 | 跨日终止旧周期 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationRetryBoundaries、AutomationDispatchWindow | — |
| 09-085 | 取消 | 停用撤销发送上下文 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationCancelInFlight | — |
| 09-086 | 周期唯一 | 联合唯一键和重启回读 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | AutomationDelivery、automation09-restart | — |
| 09-087 | 不依赖常驻模型 | 站内无模型配置也可按时执行 | 自动化规则 | automation_scheduler.go | automation | automation_runs | 可控时间与模拟发送器 | VERIFIED | automation09-restart | — |
| 09-088 | 桌面与窄屏 | 无横向溢出，按钮可用 | 通知中心 | center.js · center.css · navigation.js | 三接口 | 标签页位置及原服务 | Edge 双模式 | VERIFIED | review09-ui | — |
| 09-089 | 手机横竖屏 | 底栏不遮挡规则反馈和操作 | 通知中心 | center.js · center.css · navigation.js | 三接口 | 标签页位置及原服务 | Edge 双模式 | VERIFIED | review09-ui | 001、006 |
| 09-090 | 明暗主题 | 空态、列表、弹窗和表单可读 | 通知中心 | center.js · center.css · navigation.js | 三接口 | 标签页位置及原服务 | Edge 双模式 | VERIFIED | review09-ui | — |
| 09-091 | 错误与恢复 | 断网后刷新恢复，失败留输入 | 通知中心 | center.js · center.css · navigation.js | 三接口 | 标签页位置及原服务 | Edge 双模式 | VERIFIED | review09-ui、preferences09-smoke | — |
| 09-092 | 大列表与长标题 | 61 条分批展示，标题换行 | 通知中心 | center.js · center.css · navigation.js | 三接口 | 标签页位置及原服务 | Edge 双模式 | VERIFIED | review09-ui | — |
| 09-093 | 键盘与返回 | Enter 展开，Esc 取消，焦点与筛选恢复 | 通知中心 | center.js · center.css · navigation.js | 三接口 | 标签页位置及原服务 | Edge 双模式 | VERIFIED | review09-ui | 002、003 |
| 09-094 | 异步生命周期 | 慢响应切页与四轮挂载无重复请求 | 通知中心 | center.js · center.css · navigation.js | 三接口 | 标签页位置及原服务 | Edge 双模式 | VERIFIED | review09-ui | — |
| 09-095 | 实体移动设备 | 系统键盘及真实触控 | 通知中心 | center.js · center.css · navigation.js | 三接口 | 标签页位置及原服务 | Edge 双模式 | BLOCKED | 模拟视口 | P09-04，缺少真机 |
