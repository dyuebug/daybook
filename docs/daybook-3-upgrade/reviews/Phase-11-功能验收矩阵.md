# Phase 11 功能验收矩阵

2026-12-30 · 依照本轮用户原始八部分需求及专项审查范围拆分。共 73 项，VERIFIED 70，BLOCKED 3。PARTIAL、NOT_STARTED、IMPLEMENTED、FAILED、DEFERRED、NOT_APPLICABLE 各 0。末三项为环境边界。开发清单 11.01–11.04 单独计数。

每节首行给出共同入口、依赖与持久化。未另注的读写使用 `/api/links`，前端文件相对 `frontend/pages/links/`，后端相对 `backend/`。Go 证据使用测试名的区分部分。W、I、F 对应 review11-ui、review11-inbox、review11-entries，L、B、E 对应 links11、inbox11、entries11。验证范围以每行条件为限。详见[执行记录](Phase-11-测试执行报告.md)、[问题记录](Phase-11-问题与修复记录.md)、[数据复核](Phase-11-数据与接口复核.md)和[人工项](Phase-11-人工验收清单.md)。

## 统一引用与关系

各原件详情及关联原件 → links_refs.go、links_graph.go、links_native.go → link_edges 或既有领域关系。

| 编号 | 原始需求 | 实现与验收条件 | 证据及限制 | 结论 |
|---|---|---|---|---|
| R01 | 类型、工作区与数字或文本 ID | 两条同名任务保持独立，项目用文本 ID | ProjectLifecycle、L | VERIFIED |
| R02 | 版本与实例 | 错误工作区、过期对象版本拒绝写入 | ProjectLifecycle、EditConflictAndDeletedReplay | VERIFIED |
| R03 | 知识库复合身份 | 恢复后同 ID 不自动重绑，旧引用失效 | KnowledgeScope | VERIFIED |
| R04 | 日程原始实例 | 重复例外、原件删除或单次改重复不误配 | RemovedOccurrence、OccurrenceAndFocus | VERIFIED |
| R05 | 双向去重 | 正反添加只持久化一行 | ProjectLifecycle、E | VERIFIED |
| R06 | 任务与文档 | 反查原任务文档关系 | NativeDocuments、E | VERIFIED |
| R07 | 任务与备忘录 | 正反查同一原件，项目删除后保留 | ProjectLifecycle | VERIFIED |
| R08 | 日程与会议纪要 | 读取已有日历关联，保留原生关系 | NativeDocuments、OccurrenceAndFocus | VERIFIED |
| R09 | 打开前复核 | 删除、权限不足、失效任务不当作可用原件 | ArchivedGoalProgressSnapshot、FinancePermissions、E | VERIFIED |
| R10 | 专注复用 | 同一次专注经任务、日程命中只计 120 秒 | OccurrenceAndFocus | VERIFIED |

## 项目

`#projects` 及 ID 详情 → page.js、forms.js、relations.js → link_items、link_history、link_edges。

| 编号 | 原始需求 | 实现与验收条件 | 证据及限制 | 结论 |
|---|---|---|---|---|
| P01 | 项目创建和深链接 | 创建后定位，丢回执重试仍一项 | L | VERIFIED |
| P02 | 编辑项目 | 标题、描述、图标、颜色、状态、日期与负责人刷新后一致 | W | VERIFIED |
| P03 | 里程碑与进度 | 无任务按里程碑 1/2，有任务按完成数 | ProjectLifecycle、L | VERIFIED |
| P04 | 关联任务 | 任务分区打开统一详情，任务端反查 | L、E | VERIFIED |
| P05 | 关联日程 | 按日程实例匹配并核对投入 | OccurrenceAndFocus | VERIFIED |
| P06 | 关联文档 | 保留实例，原件可反查 | KnowledgeScope、E | VERIFIED |
| P07 | 关联备忘录 | 保存关系不复制正文 | ProjectLifecycle | VERIFIED |
| P08 | 关联财务流水 | 本机明确请求才可读取，隐私开启后拒绝 | FinancePermissions、E | VERIFIED |
| P09 | 关联预算 | 本机授权读取 3400 分，默认和共享隐藏，删除项目保留预算 | ProjectBudgetReview | VERIFIED |
| P10 | 七个详情分区 | 概览、任务、时间线、日历、资料、财务、活动记录可切换 | L、W | VERIFIED |
| P11 | 归档与恢复 | 默认隐藏，拒绝新增关系，恢复原状态和原关联 | L、ProjectLifecycle | VERIFIED |
| P12 | 删除保留原件 | 任务、备忘录、文档、流水、预算仍在 | L、ProjectLifecycle、KnowledgeScope、FinancePermissions、ProjectBudgetReview | VERIFIED |
| P13 | 工作项目模板 | 默认无勾选，勾选第二项后只生成该里程碑 | W | VERIFIED |
| P14 | 个人学习模板 | 默认无勾选，勾选第二项后只生成该里程碑 | W | VERIFIED |
| P15 | 家庭装修模板 | 默认无勾选，勾选第二项后只生成该里程碑 | W | VERIFIED |
| P16 | 旅行计划模板 | 默认无勾选，勾选第二项后只生成该里程碑 | W | VERIFIED |
| P17 | 软件开发模板 | 默认无勾选，勾选第二项后只生成该里程碑 | W | VERIFIED |

## 目标

`#goals` 及详情 → forms.js、page.js → links_model.go、links_graph.go、links_native.go → link_items、link_history。

| 编号 | 原始需求 | 实现与验收条件 | 证据及限制 | 结论 |
|---|---|---|---|---|
| G01 | 年度与季度 | 整年和整季边界，11 月切换至第四季度，拒绝错误季末 | L、W、GoalProgressAndReview | VERIFIED |
| G02 | 月度与自定义 | 闰年二月和跨年自定义日期精确回读 | ArchivedGoalProgressSnapshot、W | VERIFIED |
| G03 | 数量与手动进度 | 手动值可替代自动来源 | GoalProgressAndReview | VERIFIED |
| G04 | 金额目标 | 12.34/100.23 元回读整数分，默认隐藏 | L、FinancePermissions | VERIFIED |
| G05 | 里程碑目标 | 已完成 1/1，增删后焦点可继续编辑 | L、W | VERIFIED |
| G06 | 自动项目数 | 项目状态变更反映到进度 | GoalProgressAndReview | VERIFIED |
| G07 | 自动任务数 | 完成后归档留快照，失效任务不再计入 | ArchivedGoalProgressSnapshot | VERIFIED |
| G08 | 习惯与健康 | 每日只计一次，撤销后重算 | GoalHealthProjection、HabitProgress | VERIFIED |
| G09 | 储蓄目标 | 期初纳入净额，排除未来流水 | FinancePermissions、Finance | VERIFIED |
| G10 | 复盘历史 | 重复提交不重复写，快照与实时值分开 | GoalProgressAndReview、L | VERIFIED |

## 全局标签

`#tags` 及详情 → forms.js、relations.js → links_graph.go、links_model.go → 独立对象与关系表。

| 编号 | 原始需求 | 实现与验收条件 | 证据及限制 | 结论 |
|---|---|---|---|---|
| T01 | 新建、重命名与颜色 | 回读名称及色值，重名拒绝 | L、W、MergeTags | VERIFIED |
| T02 | 合并 | 明确确认，去重迁移，保留目标 | MergeTags、L | VERIFIED |
| T03 | 关联与查看 | 从标签查看关联项目和备忘录，按原件范围过滤 | L、MergeTags、Finance | VERIFIED |
| T04 | 领域数据分离 | 独立迁移，原任务、知识库标签和财务分类仍由领域维护 | 存储结构测试、全量 Go，未逐一录屏 | VERIFIED |

## 收集箱

`#inbox` 及详情 → forms.js、convert.js → 原业务创建接口或 link_edges，移动成功后用 links 归档。

| 编号 | 原始需求 | 实现与验收条件 | 证据及限制 | 结论 |
|---|---|---|---|---|
| I01 | 临时想法 | 通过网页创建，按名称查得唯一条目并核对分类和正文 | W | VERIFIED |
| I02 | 快速记录 | 通过网页创建，按名称查得唯一条目并核对分类和正文 | W | VERIFIED |
| I03 | 未分类资料 | 通过网页创建，按名称查得唯一条目并核对分类和正文 | W | VERIFIED |
| I04 | 待整理笔记 | 通过网页创建，按名称查得唯一条目并核对分类和正文 | W | VERIFIED |
| I05 | 微信收集 | 模拟身份，明确确认，重复消息落一条，普通网页无此选项 | Wechat11CollectConfirmationAndReplay、W | VERIFIED |
| I06 | 复制为任务 | /api/tasks 回读，组合输入、双击和丢响应只写一次 | B、I | VERIFIED |
| I07 | 复制为日程 | /api/calendar/events/create 回读，长标题保留 | B、I | VERIFIED |
| I08 | 移动为备忘录 | /api/save 创建后归档失败，仅重试归档 | B、InboxReplayAndRollback | VERIFIED |
| I09 | 知识文档 | /api/knowledge/documents/create 在所选库回读，无库显示空态 | B、I | VERIFIED |
| I10 | 引用项目 | 项目检索与分页，选择后只建关系，不归档源 | B、I | VERIFIED |
| I11 | 异常与离页 | 409、未知结果保留输入，原件变化拒绝重放，离页可取消 | B、I、E | VERIFIED |

## 跨模块入口

首页、日历、通知使用 links/entries.js，搜索与命令使用 palette，微信使用 wechat_tools.go、wechat_agent.go。沿用工作区、原领域权限和确认记录。

| 编号 | 原始需求 | 实现与验收条件 | 证据及限制 | 结论 |
|---|---|---|---|---|
| X01 | 首页 | 四类入口、卡片顺序持久化和快速记录草稿 | E、F | VERIFIED |
| X02 | 全局搜索 | 按四类定位同名对象 | E、F | VERIFIED |
| X03 | 命令面板与快速新增 | 命令可见、创建项目后保留原输入 | E、F、entries11.test.mjs | VERIFIED |
| X04 | 日历 | 选中日动态、分页、跨午夜和重叠布局 | E、F | VERIFIED |
| X05 | 通知 | 独立项目动态、加载及重试、22 项分页 | E、F | VERIFIED |
| X06 | 微信注册及授权 | 四类计数排除归档及金额，收集需确认，撤销生效 | Wechat11、phase08-wechat | VERIFIED |
| X07 | 设置入口 | 数据与备份显示、搜索跳微信、外观密度和字号生效 | W、phase08-wechat | VERIFIED |

## 数据库与兼容

internal/linkschema、backend/internal/storage、cmd/daybook-backup。SQLite 独立版本及 link_receipts。

| 编号 | 原始需求 | 实现与验收条件 | 证据及限制 | 结论 |
|---|---|---|---|---|
| D01 | 空库、旧库、重开 | 创建四表、回滚中断、旧快照可升级 | storage、DaybookBackupCLI | VERIFIED |
| D02 | 结构拒绝 | 版本缺失、未知、缺表、索引或列不符拒绝 | LinksRejectIncompatible | VERIFIED |
| D03 | 幂等与并发 | 五个并发请求只落一条对象、历史和回执 | ConcurrentCreate、L | VERIFIED |
| D04 | 跨端版本冲突 | 两端同请求号独立，旧稿拒绝，删除后重放不重建 | EditConflictAndDeletedReplay | VERIFIED |
| D05 | 千条分页与夏令时 | 1001 条混合数据，23 小时日 998 个不同 ID，非法参数拒绝 | CatalogDayAndPagination | VERIFIED |
| D06 | 备份恢复 | 完整目录恢复后写入、重开验证 | DaybookBackupCLI | VERIFIED |

## 界面与评估边界

共享工作区及弹窗 → links.css、overview.css、navigation.js。列表上下文仅存内存。

| 编号 | 原始需求 | 实现与验收条件 | 证据及限制 | 结论 |
|---|---|---|---|---|
| U01 | 视口和主题 | 八档视口、明暗、大字紧凑，无被测容器横向溢出 | W、F、I | VERIFIED |
| U02 | 长标题和空状态 | 长中文、说明、同前缀和空结果能区分 | W、F、I | VERIFIED |
| U03 | 键盘和返回 | 筛选第二页进入详情，前进后退、分区和分页聚焦 | W、F | VERIFIED |
| U04 | 输入保护与重试 | 慢请求不覆盖输入，未知转 409 解锁，Esc 可保留 | W、I | VERIFIED |
| U05 | 触控布局 | 手机横竖模拟，关闭、项目选择、底栏与滚动 | W、I、F | VERIFIED |
| U06 | 真机、软键盘与系统缩放 | 缺少真机和原生缩放证据 | 人工 M1 | BLOCKED |
| U07 | 真实微信收发 | 未授权真实账号，仅本地模拟 | 人工 M2 | BLOCKED |
| U08 | 历史程序直接打开新库 | 无匹配历史二进制交叉验证，不作降级承诺 | 人工 M3 | BLOCKED |
