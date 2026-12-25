---
mode: plan
cwd: E:\Code\ProjectsCode\WorkSpace\Codex\ToDoLists
task: 开发可由 Agent 自动记账的记账本功能
complexity: complex
planning_method: builtin
created_at: 2026-12-24T23:20:00-05:00
---

# Plan: Agent 自动记账本

🎯 任务概述

在现有 Daybook 的本地 SQLite 与 Agent 工作台中加入收入/支出记账能力。保留原有记录 API 和页面行为，新增记账分类、月度汇总、自然语言自动入账与显式命令，并通过单元测试与前端静态检查验证。

📋 执行计划

1. 扩展记录模型与 SQLite 兼容校验，增加 `expense`、`income` 两类及汇总查询。
2. 扩展 Agent 指令、自然语言意图 JSON、金额和日期解析，以及保存后的确认回复。
3. 增加记账页面、筛选与编辑表单，复用现有记录列表和对话式交互。
4. 在首页或统计区域提供收入、支出、结余的快速摘要，并保证移动布局可用。
5. 补充 Go 单元测试和 Agent 行为测试，运行 `go test`、`go vet` 与前端 smoke。
6. 复查安全性、金额精度、兼容性和自动记账的误判边界，记录未覆盖能力。

⚠️ 风险与注意事项

- 当前数据库没有迁移框架，新增类型必须兼容已有数据库文件。
- 账本金额使用浮点字段以复用现有 schema，展示和汇总需限制到分，后续可迁移整数分。
- 金额、事项、收支方向必须明确。未指定日期按服务端当天记账，原文明确的日期优先。
- 本阶段不实现银行导入、账户转账、预算、多币种和自动周期交易。

📎 参考

- `backend/internal/records/record.go`
- `backend/internal/assistant/actions.go`
- `frontend/pages/records/editor.js`
- `frontend/shared/state.js`

## 验证记录

六项工作已完成。调研与取舍见 [架构说明](../docs/architecture.md#记账本的-github-调研与取舍)，操作示例见 [助手说明](../docs/assistant.md#记账与查账)。复用现有金额字段，逐笔换算整数分汇总。已配对设备可读写，外部 ICS 不包含收支事件。

通过完整 Go 测试、go vet、JavaScript 语法检查、节假日和农历测试。单程序和分离版均在独立测试库通过桌面与移动浏览器回归。模型使用本机模拟响应，微信、QQ 仅验证共用会话逻辑，没有连接真实账号。
