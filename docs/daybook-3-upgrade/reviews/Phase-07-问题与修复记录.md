# Phase 07 问题与修复记录

2026-12-30 · 第 1 轮 · daybook-3-upgrade · HEAD 3c73801c324f648fdbc17677cfca111f0ce392e1。审前工作区有 31 项跟踪修改、23 个未跟踪文件，无暂存。范围为 Phase 07 统一 AI 智能中枢和受影响入口。

复现使用改前隔离批次，本机模拟身份，步骤中的输入均为合成数据。按首次发现编号排列。每条的“原因”同时记录期望、实际及数据影响。证据名称见[测试执行报告](Phase-07-测试执行报告.md)。本轮未发现待处理 P0、P1 或核心 P2。

## PH07-BUG-001　P1　连续补充脱离本地规则

- Phase 07 · 本机编排与 /api/agent · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　选择模型，同一会话分三次发送「支出」「25」「午餐」，再试「查看任务；支出」后补「35 午饭」。
- 预期、表现与原因　应沿用本机上下文，原实现只接受一次完整补充，丢掉前文并可能将补充发往选定模型。
- 已修改　backend/internal/agent/planner.go:258 localFollowUp、store.go:153。按末条可识别命令合并并重新校验，明确新指令优先，超长拒绝。
- VERIFIED · backend/agent_review_test.go · TestAgentReviewLocalFollowUp，零模型请求，重放仍一笔。敏感输入须核对发送范围，旧请求无法撤回。

## PH07-BUG-002　P2　金额片段被当成完整证据

- Phase 07 · 本机编排与 /api/agent · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　模拟模型把负数、日期、指数或带分隔符的输入拆为正数候选。
- 预期、表现与原因　预览应拒绝，原数字提取可匹配局部数字，存在误确认风险，未自动过账。
- 已修改　backend/internal/agent/planner.go:322 cents 及数字匹配。校验完整数字边界与十进制金额。
- VERIFIED · backend/agent_review_test.go · TestAgentReviewNumericEvidence，5 组要求补充，2 组进入待确认，均未入账。数字吻合不代表收支语义正确。

## PH07-BUG-003　P2　同一对象复合操作必然冲突

- Phase 07 · 本机编排与 /api/agent · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　同一任务先修改再完成，或对同一习惯连续打卡。
- 预期、表现与原因　应预先提示拆分，原两步绑定同一旧版本，首步写入后次步失败。
- 已修改　backend/internal/agent/engine.go:131 预览与执行检查。预览和确认均拦截重复目标，保留不同目标复合执行。
- VERIFIED · backend/agent_review_test.go · TestAgentReviewConflictingSteps，重复目标不执行。不同领域仍可能部分提交。

## PH07-BUG-004　P2　空意图误报模型错误

- Phase 07 · 本机编排与 /api/agent · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　让模拟模型返回带空白的空 steps 数组。
- 预期、表现与原因　应提示补充，原按字面判断导致合法空数组走错误分支，无写入。
- 已修改　backend/internal/agent/planner.go:144 decodeIntent、interpret。按解码结果判断空步骤，继续拒绝非法字段。
- VERIFIED · backend/agent_review_test.go · TestAgentReviewEmptyIntent，进入待补充。无可用步骤仍需用户补充。

## PH07-BUG-005　P1　旧助手切换丢草稿

- Phase 07 · 助手工作区与旧页签 · 历史路径，本阶段复用。影响使用该入口的本机用户。
- 复现与发现方式　在原 Agent 助手输入未发消息，再点击智能工作区。另在任务页只改日期，或在导入页只填正文，然后切换。
- 预期、表现与原因　应可取消切换，原脏状态未包含旧表单，重绘后本地输入丢失。
- 已修改　frontend/pages/assistant/assistant.js:86 changed、离页处理。聊天、文档导入、任务表单纳入保护，处理页签和详情入口。
- VERIFIED · tools/review07-ui.cjs · 聊天、导入正文与仅改任务日期均拒绝切换后保留输入。日期遗漏在 date-red.log 复现，改用 defaultValue 判定后两种部署均通过。未持久化的草稿不保证进程退出后可找回。

## PH07-BUG-006　P2　横屏和大字体挤出输入区

- Phase 07 · 助手工作区与旧页签 · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　打开计划，切换到 740×360，再看 360 宽大字体。
- 预期、表现与原因　应始终能输入，原固定高度与最小高度叠加，横屏文档多 82px，表单越界 76px，大字溢出 6px，无数据写入。
- 已修改　frontend/pages/assistant/assistant.css 工作区 Grid、移动端媒体查询。按实际剩余高度布局，合并重复标题并保留刷新入口，仅对话区滚动。
- VERIFIED · tools/review07-ui.cjs · plan-740、large-font，文档超高 0，横屏表单底距 4px。长计划需滚动查看全部操作。

## PH07-BUG-007　P2　旋转后看不到当前计划

- Phase 07 · 助手工作区与旧页签 · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　发送任务后在横竖屏间来回切换。
- 预期、表现与原因　应保留当前回合，原仅在渲染时定位，尺寸改变后视口停在旧消息，无写入。
- 已修改　frontend/pages/assistant/workspace.js:154 alignTurn。观察容器尺寸并重定位，手动回看时停止跟随，销毁解除观察。
- VERIFIED · tools/review07-ui.cjs · 横竖屏切换断言，plan-390、plan-740。未测真机软键盘动画。

## PH07-BUG-008　P2　确认后焦点丢失

- Phase 07 · 助手工作区与旧页签 · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　键盘确认计划后继续 Tab。
- 预期、表现与原因　应留在本次结果，原按钮重绘移除后焦点回 BODY，写入已成功。
- 已修改　frontend/pages/assistant/workspace.js:247 accept。定位对应结果，输入发送后回编辑框。
- VERIFIED · tools/review07-ui.cjs · 确认后键盘焦点断言、done。读屏器朗读顺序待实机。

## PH07-BUG-009　P2　过期编辑仍能更新

- Phase 07 · 助手工作区与旧页签 · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　编辑时另一个窗口取消，刷新或提交收到 409，再模拟损坏回执。
- 预期、表现与原因　应保留原稿并停止提交，原失效状态未绑定版本，易将修改误作新消息，异常回执可能丢回查上下文。
- 已修改　frontend/pages/assistant/workspace.js:88 validPlan、perform、refresh、stale。保留编辑标识与文字，禁用失效更新，校验嵌套步骤，保留原请求号。
- VERIFIED · tools/review07-ui.cjs · stale、409、steps 含 null 后原号回查成功。结果未知须核对原件。

## PH07-BUG-010　P3　会话末尾标识被截断

- Phase 07 · 助手工作区与旧页签 · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　手机上建立多个同日会话，打开历史和模型选择。
- 预期、表现与原因　应能区分会话，原时间在前挤掉编号，易选错，无自动写入。
- 已修改　frontend/pages/assistant/workspace.js render。编号前置，完整日期用 title，模型显示标识与发送范围。
- VERIFIED · tools/review07-ui.cjs · history-phone、actions，390 宽可见短标识。窄屏时间尾部可省略。

## PH07-BUG-011　P3　首次离线和空提交无直接反馈

- Phase 07 · 助手工作区与旧页签 · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　首次读取断网，恢复后重试，再发送空格。
- 预期、表现与原因　应能原处重试并说明空内容，原仅有底部说明或静默返回，无写入。
- 已修改　frontend/pages/assistant/workspace.js controls、send。提供重新读取会话和空输入提示。
- VERIFIED · tools/review07-ui.cjs · offline、空格提示断言，无新增写请求。离线不排队执行计划。

## PH07-BUG-012　P2　长模型名无法区分

- Phase 07 · 设置中心与 /api/assistant/models · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　配置同前缀的两个长名称，手机选择主备。
- 预期、表现与原因　应能核对目标，原下拉优先显示名称，省略关键后缀，有选错发送目标风险。
- 已修改　frontend/pages/settings/models.js:27 选择器及场景说明。优先显示服务类型及技术标识，完整名称与地址换行。
- VERIFIED · tools/review07-models.cjs · models-390x844、长名称分配与回读。原生下拉样式随设备变化。

## PH07-BUG-013　P2　保存结果在视口外

- Phase 07 · 设置中心与 /api/assistant/models · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　390×844 下滚动到场景表单保存。
- 预期、表现与原因　应看到已保存，原重绘后提示顶部为 −57.625px，配置实际已写入。
- 已修改　frontend/pages/settings/models.js:272、365 保存反馈。提交后定位对应反馈区。
- VERIFIED · tools/review07-models.cjs · models-saved，提示顶部 253.375px。视口位置随字号变化。

## PH07-BUG-014　P2　模型列表丢失操作位置

- Phase 07 · 设置中心与 /api/assistant/models · 新场景与原模型列表共同触发，历史归属未单独复现。影响使用该入口的本机用户。
- 复现与发现方式　32 项时取消末行编辑，刷新，再模拟冲突和断网。
- 预期、表现与原因　应可继续操作，重绘后焦点回 BODY，难以重试，无额外写入。
- 已修改　frontend/pages/settings/models.js:322、400、468、482 焦点处理。成功回编辑或刷新按钮，失败回重读按钮。
- VERIFIED · tools/review07-models.cjs · models-conflict、models-offline，焦点 edit、refresh、reload。滚动位置按目标调整。

## PH07-BUG-015　P3　手机场景操作热区偏小

- Phase 07 · 设置中心与 /api/assistant/models · 本阶段新增路径。影响使用该入口的本机用户。
- 复现与发现方式　触控模式查看分配场景和刷新统计。
- 预期、表现与原因　应达到移动控件高度，原紧凑尺寸 34px，易误触，无直接写入。
- 已修改　frontend/pages/settings/models.css:89、137 工具栏。移动端按钮提升至 44px。
- VERIFIED · tools/review07-models.cjs · models-390x844、models-844x390，尺寸断言。真机点按舒适度待验。

## PH07-BUG-016　P3　备份摘要断言可能误通过

- Phase 07 · 备份工具测试 · 历史路径，本阶段复用。影响维护者。
- 复现与发现方式　依次写回执、执行块、计划，再检查归档摘要。
- 预期、表现与原因　每步应独立改变摘要，执行块原沿用回执前基准，无法证明自身被计入，仅影响测试置信度。
- 已修改　backend/internal/storage/backup_cli_test.go:185、273 TestDaybookBackupCLI。逐步更新比较基准，加计划摘要和未知版本、缺表、缺索引拒绝，增加跨版本恢复脚本。
- VERIFIED · tools/review07-storage.cjs · TestDaybookBackupCLI、review07-storage.cjs 通过。无生产库演练。
