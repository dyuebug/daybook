# Phase 08 问题与修复记录

2026-12-30 首轮独立复审，fd9db19 上的未提交工作区。下列编号前缀统一为 PH08-BUG-，均已修复复验，状态 VERIFIED。未改表结构、真实账号、已发布迁移或原有测试断言。复现用本机隔离实例、模拟绑定和合成数据。真实平台与设备限制详见[测试执行报告](Phase-08-测试执行报告.md)。

## 业务和状态

001–007 由当前阶段引入或暴露于新增策略和编排。源码以 backend 为根，assistant 和 agent 路径在 internal 下。测试分别在 assistant/wechat_policy_test.go 和 wechat_review_test.go。各项用例都在修复后以独立临时库复跑，针对本轮失败输入核对实际结果。

| 编号及等级 | 受影响用户和复现步骤 | 异常、原因及数据影响 | 实际修复及复测依据 |
|---|---|---|---|
| 001 P1 隐私 | 旧账号已订阅提醒，恢复无策略会话，发送合成提醒 | 页面显示默认脱敏，发送端仍用零值，可能外发原文 | assistant/wechat.go 恢复时补齐同一份默认策略。WechatLegacyReminderMatchesMask 验证订阅保留、业务关闭、模拟收件人看不到标题 |
| 002 P2 模型 | 微信用户配置不同的默认和 agent 模型，查看设置 | 返回默认模型，与实际指令接收方不符，影响数据发送判断 | assistant/connections.go serveConnections 采用 agent 路由，微信页改称指令模型。WechatSettingsShowPlannerModel 核对模拟模型请求体，其他渠道仍显示默认值 |
| 003 P2 中断 | 执行前后中断并重开库，或处理中结束会话、撤权，再投同号 | 去重已占位但状态只在回复后记录，可能无法判断是否已写 | assistant/inbox.go consumeWechat 与 logWechat 在登记时记录待核对状态，运行期间由 wechat.go 呈现处理中，结束后更新。WechatInterruptedDeliveryAfterRestart、WechatRevokeWhileProcessing 证明未写保持 0，已写保持 1，不追加外发。仍需手动核对未知结果 |
| 004 P2 对话 | 完成饮水后只发“撤销” | 被网页控制字逻辑拦下，无法按短句撤销 | agent/engine.go 区分已解析微信步骤，08ShortUndo 验证确认前有效 1 条，确认后 0 条 |
| 005 P2 草稿 | 午饭35元后改成0或再加奶茶0 | 非法金额替换有效预览，原草稿无法继续确认 | wechat_dialog.go edit 在替换前调用领域金额校验。08InvalidFinanceEdit 验证原 35 元保留，修正后只入账 38 元一次 |
| 006 P2 回执 | 选执行后项，前项跳过，执行项冲突 | 按回执长度判断部分成功，误导用户以为有写入 | agent/engine.go 只统计成功回执。08SkippedNotSucceeded 验证 failed、跳过和失败分列、零业务记录 |
| 007 P2 长消息 | 多个长查询加末项账单，检查最后一项与合计 | 上游拼接超出发送限长，尾项、合计或确认方式可能丢失 | wechat_reply.go wxClip、wxReply 按步骤分配字符，保留首尾。08LongReceipts 验证第 5 项、确认说明或汇总仍在。未脱敏时预留欢迎语空间，长内容会显示省略号，原始回执不被改写 |

## 界面与操作

008–012、014 对应本阶段授权表单和搜索。015 涉及原连接轮询和新历史摘要。013 涉及旧帮助文案及新入口。以下通过 tools/phase08-ui.cjs 的 before 与 after 对照，另跑 phase08-wechat.cjs 和 phase04-wechat.cjs。均不改变原业务数据，测试用合成微信响应。文件路径以 frontend/pages 为根。

| 编号及等级 | 受影响用户和复现步骤 | 异常及根因 | 实际修复和复测证据 |
|---|---|---|---|
| 008 P2 表单 | 清空免打扰开始时间，再关闭免打扰 | 隐藏字段仍随请求提交空串，策略校验会拒绝保存 | settings/wechat-policy.js updatePolicy 恢复无效隐藏值。两种部署均读回 22:00，重新开启可恢复无改动状态 |
| 009 P2 搜索 | 常规设置搜索免打扰并按 Enter，再搜执行历史 | 只有整页目标，异步表单未就绪时只定位到面板顶部 | settings/catalog.js 和 wechat.js 拆分目标，渲染后仅在焦点仍在入口时继续。located.png 及焦点断言验证会话标题与待确认区，Tab 和 Enter 可展开错误记录 |
| 010 P2 键盘 | 输入 60 分钟，保存触发 409 | 容器仍为 inert 就尝试聚焦，实际焦点丢至 BODY | settings/wechat.js run 在恢复可交互后聚焦反馈。conflict.png 与焦点断言验证 OUTPUT、原输入保留，重试可保存 |
| 011 P2 反馈 | 深色环境下先冲突后成功 | 全局 output 默认危险色，两个结果均为 rgb(255,166,158) | settings/wechat.css 和 wechat.js 按状态使用设计变量，仅核对回执后标记成功。saved.png 和 computedStyle 实测成功为 rgb(135,220,176)，错误仍为原色 |
| 012 P3 布局 | 390 宽打开含超长模型名的授权页 | 长名称占满窄列，将主要操作推到屏外，三列加一行时不均衡 | settings/wechat.js、wechat.css 使用原生可展开名称，摘要按可用宽度四列或两列。long.png 可见授权，触屏展开可核对完整名称 |
| 013 P3 导航 | 手机进入助手消息渠道、使用帮助 | 授权链接与说明混排、暗色分隔线刺眼，帮助引用旧频道名且未说明 /note 差异 | assistant/views.js、assistant.css 区分微信与本机，分隔线复用 line，突出授权链接。connect-mobile.png、guide.png 和实际点击跳转通过 |
| 014 IMPROVEMENT 保存效率 | 改授权后回看顶部开关 | 页面较长，首屏缺少未保存提示，难判断总开关和模块关系 | settings/wechat-policy.js、wechat.js、wechat.css 显示已选数量和生效条件，增加“核对并保存”定位按钮。draft.png 和测试验证仅聚焦，不触发请求，保留最终确认 |
| 015 P2 键盘 | 聚焦刷新按钮，在后台请求期间移到搜索框或执行历史摘要，响应更新消息状态 | 在发起请求时记录旧按钮，替换节点后抢回焦点，打断键盘输入 | settings/wechat.js 在后台重绘前获取当前目标，按操作、摘要或链接恢复，焦点移出面板则不干预。phase08-ui.cjs 验证两种模式的两个目标均保留焦点 |

## 分级统计

| 等级 | 发现 | 修复 | 验证通过 | 剩余 | 阻塞 |
|---|---:|---:|---:|---:|---:|
| P0 | 0 | 0 | 0 | 0 | 0 |
| P1 | 1 | 1 | 1 | 0 | 0 |
| P2 | 11 | 11 | 11 | 0 | 0 |
| P3 | 2 | 2 | 2 | 0 | 0 |
| IMPROVEMENT | 1 | 1 | 1 | 0 | 0 |

未验证的真实平台行为及能力缺口单列在[矩阵](Phase-08-功能验收矩阵.md)，不混入已复现缺陷数。
