# Phase 11 数据与接口复核

本次核对分支 `daybook-3-upgrade`、基线 `7989d4e` 及当前工作区。范围为项目、目标、标签、收集箱和原件引用的数据契约、迁移与恢复。仅在临时 SQLite、合成记录和模拟身份下执行。下文路径相对仓库根目录。

## 复核结论

本轮专项通过 22 个主测试，其中后端 19 个、存储 3 个。另有 6 个不兼容结构子测试。新增三项回归均在现有实现上通过。本次数据复核没有修改生产代码，页面操作和部署验证见本阶段综合记录。

| 检查项 | 观察和断言 | 源码或测试位置 |
|---|---|---|
| 读写入口 | `/api/links` 禁止缓存。按类型、ID、引用、候选、关键词或日期分页读取。写入检查实例、操作与请求标识，事务提交前写入历史和回执。 | `backend/routes.go:75`、`backend/links_http.go:20,80,107,161`、`backend/links_model.go:279` |
| 原件身份 | 引用包含类型、实例、文本化 ID，可携知识库实例、重复日程实例与版本。关系键忽略版本，打开时重新解析。临时知识库恢复后，同 ID 的旧引用失效，可解绑再绑。重复日程原始实例失效也有覆盖。 | `backend/links_refs.go:20,61,93,251`、`backend/links_model.go:85`、`backend/links_test.go:313,379` |
| 授权范围 | 区分本机、已配对和未配对访问。财务受范围和隐私状态约束，知识原件校验知识库实例。覆盖非法参数、未授权、禁止、原件失效和版本冲突等响应。 | `backend/links_refs.go:47,61`、`backend/links_test.go:75,272,313` |
| 原生关系与去重 | 复用任务文档、日历关联及专注来源。任务和日程均命中同一专注会话时，120 秒只算一次。合并标签后重复边去重。删除项目后保留原任务、文档、备忘录和流水。 | `backend/links_native.go:15,84`、`backend/links_refs_test.go:27,83`、`backend/links_test.go:75,235,272,313` |
| 进度 | 项目以有效任务为先，无有效任务时回退里程碑。目标按选定来源计算。健康接口录入 250 和 350 毫升，600 毫升习惯目标随达标、撤销和恢复变化，进度依次为 0、1、1、0、1。金额以分为单位，储蓄排除未来记录。 | `backend/links_graph.go:257`、`backend/links_native.go:133`、`backend/links_test.go:153,190,272`、`backend/links_refs_test.go:147,183` |
| 重试与回滚 | 五个并发同号创建只生成一份对象、历史及回执。收集箱转换时注入归档回执写入故障，源条目保留，重试后只存在一个任务。目标写入与归档是分步操作。 | `backend/links_test.go:403,448` |
| 微信 | 模拟授权、撤销、三种策略和重复预览、确认。重复消息仅落一份收集内容，正文不触发其他业务写入。数量查询排除归档、其他实例和金额目标。 | `backend/wechat_links_test.go:9,35,64` |

## 本轮追加的断言

| 测试 | 样本和判定 |
|---|---|
| `backend/links_review_test.go:32` | 1,000 条同名收集记录加 1 条干扰记录。含下划线、百分号的关键词按字面匹配，默认返回 50 条。纽约 2024 年 3 月 10 日为 23 小时，按当地日期筛选后，10 页共 998 个不同 ID，排除前一秒与次日零点。5 组非法查询均返回 400。 |
| `backend/links_review_test.go:71` | 本机与共享端使用相同请求号编辑同一版本。本机写入 v2 后旧稿返回 409，未产生回执。共享端核对后保存 v3。删除后重放初始创建请求返回原回执，查询返回 404，库中对象和历史各 0 行，独立回执 4 行。 |
| `backend/links_review_test.go:102` | 2024 闰年二月目标关联一项真实任务并完成。归档目标后，在临时库模拟原任务归档。实时进度 0/2，归档历史仍为 1/2。解绑后恢复目标，已归档任务保留且不再关联。 |
| `backend/links_review_test.go:10` | 追加预算关联。共享端写入返回 403，本机显式请求可见 3400 分。默认及共享隐藏，删除项目后关系清零且预算仍在。 |

## 结构与恢复

独立迁移 `internal/linkschema/001_links.sql:1` 注册 `links.schema=1`，新增 `link_items`、`link_edges`、`link_history`、`link_receipts`。历史随对象删除，关系显式清理，回执独立保留。初始化入口见 `backend/internal/storage/sqlite.go:248`，结构检查见 `internal/linkschema/schema.go:16,44`。

- `backend/internal/storage/links_test.go:12,63` 覆盖空库、旧库升级、中断回滚与重开。未知版本、版本缺失、缺表、缺索引、错误索引和列变化均拒绝启动。
- `cmd/daybook-backup/inspect.go:197` 检查结构和四表摘要。`backend/internal/storage/backup_cli_test.go:137,277,403` 校验非空数据恢复、恢复后写入和重开、摘要变化、旧版任务快照恢复再升级。仅适用于本轮临时目录测试。

## 执行记录

工作目录为仓库根目录，Go 1.24.0 windows/amd64。日志目录为 `artifacts/phase-review/phase-11/`。

```powershell
go test ./backend ./backend/internal/storage -run '^TestLink|^TestWechat11|^TestDaybookBackupCLI$' -count=1 -timeout=150s -v
go test ./backend -run '^TestLinks(CatalogDayAndPagination|EditConflictAndDeletedReplay|ArchivedGoalProgressSnapshot)$' -count=1 -timeout=90s -v
gofmt -l backend/links_review_test.go
```

| 执行顺序 | 结果 | 日志 |
|---|---|---|
| 首次专项 | 退出 0，19 个主测试通过 | `reaudit-data-1.log` |
| 仅新增三项 | 退出 0，3 项通过 | `reaudit-data-extra.log` |
| 重跑第一条专项命令 | 退出 0，22 个主测试通过，后端 1.259 秒，存储 5.391 秒，含 CLI 4.98 秒 | `reaudit-data-2.log` |
| 格式检查 | 退出 0，无文件待格式化 | 终端输出 |

最终补入预算回归后再次执行首条命令，`audit-data3.log` 23 个主测试通过，含备份 CLI 5.08 秒。历史三项单测命令保留原范围。

## 证据边界

千条样本只验证分页正确性。详情仍会逐个解析原件并回查专注，长历史和高关联数下的单连接等待尚未压测。回执保留带来的长期占用未测。分步转换要保留请求标识并核实每一步的结果。未接触真实微信、外部模型或生产数据，未验证旧程序直接打开新库，也不以接口测试推断真机、界面或跨服务的一次性提交。
