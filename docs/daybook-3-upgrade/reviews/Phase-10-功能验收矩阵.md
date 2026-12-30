# Phase 10 · 功能验收矩阵

2026-12-30（UTC+8） · 第 1 轮审查与修复后独立复核 · daybook-3-upgrade @ f77306e6f0629a2e189d35b96a62193b7127812f 加未提交工作区。限待办、日历、专注与受影响入口。

**CONDITIONAL_PASS**。108 个检查点中 VERIFIED 104，DEFERRED 1，BLOCKED 3。NOT_STARTED、PARTIAL、IMPLEMENTED、FAILED、NOT_APPLICABLE 各 0。延期的 D08 没有现成页面，三项受阻为 S22、U04、U05。上述统计和主清单四项开发任务的粒度不同。

按原 Phase 10 开发要求及本轮专项验收拆分。T 路径指 /api/tasks，C 路径指 /api/calendar。日历投影行列读取入口，事件编辑走原日程写接口。源码中 tasks 和 calendar 的页面路径从 frontend/pages 起算，Go 任务文件在 backend/internal/tasks。问题号简写对应 PH10-BUG。证据代号见[测试执行报告](Phase-10-测试执行报告.md)。VERIFIED 限列出的条件。

## D　统一详情

| 编号 | 需求 | 原始要求 | 实现位置 | 入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 证据 | 问题或边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| D01 | 首页 | 每日重点打开原件 | tasks/detail.js、views.js | 首页重点 | T/{id} | records、task_meta | 任务实例和版本 | 标题与三段一致，后退回首页 | VERIFIED | U | — |
| D02 | 待办 | 从列表编辑原任务 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | 203 条中点开指定 ID | VERIFIED | U | — |
| D03 | 看板 | 从清单卡片开详情 | tasks/detail.js、views.js | 看板 | T/{id} | records、task_meta | 任务实例和版本 | 长标题一致 | VERIFIED | U | — |
| D04 | 四象限 | 切换布局保留原件 | tasks/detail.js、views.js | 四象限 | T/{id} | records、task_meta | 任务实例和版本 | 打开同一 ID | VERIFIED | U | — |
| D05 | 日历 | 时段回查与原件编辑 | tasks/detail.js、views.js | 日历 | T/{id} | records、task_meta | 任务实例和版本 | 段号正确且可编辑 | VERIFIED | C、B | — |
| D06 | 搜索 | 全局结果定位 | tasks/detail.js、views.js | 全局搜索 | T/{id} | records、task_meta | 任务实例和版本 | 中文关键字找到同一任务 | VERIFIED | U | — |
| D07 | 通知中心 | 从提醒回查 | tasks/detail.js、views.js | 通知原件 | T/{id} | records、task_meta | 任务实例和版本 | 定时提醒打开同一原件 | VERIFIED | U | — |
| D08 | 项目 | 在项目中打开统一详情 | openLinkedTask 待接入 | 未建模 | 无 | 无 | 11.01 | 待项目归属确定后接 openLinkedTask | DEFERRED | 17 号设计、11.01 | 尚无项目对象 |
| D09 | 标题 | 读取和修改任务名 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | 中文长标题换行，编辑后回读 | VERIFIED | U、L4 | — |
| D10 | 描述 | 保留正文 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | 长正文原件可读、草稿受保护 | VERIFIED | U、Lb | — |
| D11 | 清单 | 任务归属 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | 按指定清单筛选和移动 | VERIFIED | U、L4 | — |
| D12 | 标签 | 绑定与检索 | tasks/detail.js、views.js | 待办详情 | T/catalog、T/{id} | task_tags、task_tag_links | 任务实例和版本 | 标签筛选与任务关联 | VERIFIED | L4 | — |
| D13 | 优先级 | 可调整优先级 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | 批改回读并撤销 | VERIFIED | B | — |
| D14 | 状态 | 状态可更新 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | todo、doing、done 联动 | VERIFIED | L6b、A | — |
| D15 | 起止日期 | 开始和截止独立 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | 执行安排不覆盖原值 | VERIFIED | G 时间块、B | — |
| D16 | 截止时间 | 保留精确截止 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | 改段后仍为 18:00 | VERIFIED | B | — |
| D17 | 估时 | 保留估时 | tasks/detail.js、views.js | 待办详情 | T/{id} | records、task_meta | 任务实例和版本 | 初始与更新估时可回读 | VERIFIED | A | — |
| D18 | 执行时间 | 查看和调整执行 | tasks/detail.js、views.js | 待办详情 | T/{id}/time-block | task_segments | 任务实例和版本 | 3 段合计 180 分钟 | VERIFIED | U、E | 005 |
| D19 | 提醒 | 任务提醒 | tasks/detail.js、views.js | 待办详情 | T/{id}/alerts | task_alerts | 任务实例和版本 | 多提醒、延后、跳转 | VERIFIED | L5、U | — |
| D20 | 子任务 | 父子关系 | tasks/detail.js、relations.js、templates.go | 待办详情 | T/{id}/children、T/templates | records、task_meta | 任务实例和版本 | 复制结构并作为子任务套用 | VERIFIED | R、Lb | — |
| D21 | 专注记录 | 详情回看历史 | tasks/page.js、execution.js | 待办详情 | T/focus | focus_sessions、focus_segments | 任务实例和版本 | 小于一分钟显示秒数 | VERIFIED | E | — |
| D22 | 关联文档 | 关联和解除原件 | tasks/execution.js、execution.go | 待办详情 | T/{id}/documents | task_documents | 任务实例和版本 | 版本推进、正文不复制、实例受限 | VERIFIED | E、backend/calendar_segments_test.go | — |

## S　执行段与兼容

| 编号 | 需求 | 原始要求 | 实现位置 | 入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 证据 | 问题或边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| S01 | 旧段迁移 | 单块升级多段 | backend/internal/storage/migrations/013_record_segments.sql、tasks_test.go | 隔离库重开 | 任务库启动迁移 | task_time_blocks、task_segments | v10 既有任务及旧单段 | v10 → v11 重开两次仅一条 | VERIFIED | M | — |
| S02 | 历史标识 | 保留原 ID | backend/internal/storage/migrations/013_record_segments.sql、tasks_test.go | 隔离库重开 | 任务库启动迁移 | records | v10 既有任务及旧单段 | 任务 91 不变 | VERIFIED | M | — |
| S03 | 原日期 | 保留起止日期 | backend/internal/storage/migrations/013_record_segments.sql、tasks_test.go | 隔离库重开 | 任务库启动迁移 | records、task_meta | v10 既有任务及旧单段 | 原任务日期字段保持 | VERIFIED | M、G 时间块 | — |
| S04 | 原截止 | 保留截止 | backend/internal/storage/migrations/013_record_segments.sql、tasks_test.go | 隔离库重开 | 任务库启动迁移 | records、task_meta | v10 既有任务及旧单段 | 升级仍为 10:00 | VERIFIED | M | — |
| S05 | 原估时 | 保留估时 | backend/internal/storage/migrations/013_record_segments.sql、tasks_test.go | 隔离库重开 | 任务库启动迁移 | task_meta | v10 既有任务及旧单段 | 升级仍为 75 分钟 | VERIFIED | M | — |
| S06 | 原专注 | 保留历史 | backend/internal/storage/migrations/013_record_segments.sql、tasks_test.go | 隔离库重开 | 任务库启动迁移 | focus_sessions | v10 既有任务及旧单段 | 60 秒可读 | VERIFIED | M | — |
| S07 | 版本语义 | 保留任务版本 | backend/internal/storage/migrations/013_record_segments.sql、tasks_test.go | 隔离库重开 | 任务库启动迁移 | task_meta、records | v10 既有任务及旧单段 | 迁移后仍为 8 | VERIFIED | M | — |
| S08 | 多段 | 每任务多段 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 原件 3 段，列表单任务 | VERIFIED | U、A | — |
| S09 | 独立编号 | 稳定 ID | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 首段删除后下一段编号不变 | VERIFIED | A | — |
| S10 | 跨日 | 跨午夜分段 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 00:00–01:30 延续展示 | VERIFIED | C、E | — |
| S11 | 单段修改 | 旧端单段 set | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 无编号单段可更新 | VERIFIED | G 时间块 | — |
| S12 | 分段执行 | 分开安排 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 两天以上分段独立显示 | VERIFIED | U | — |
| S13 | 独立拖动 | 只移动选中段 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 第二段延后 3600 秒 | VERIFIED | B | — |
| S14 | 独立调整 | 拖动末端 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 第二段加 1800 秒 | VERIFIED | B | — |
| S15 | 单删 | 保留其他段 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 删除第二段后首段完整 | VERIFIED | B | — |
| S16 | 计划总时长 | 合计原时长 | tasks/execution.js、backend/calendar_analysis.go | 计划执行 / 日历 | T/{id}、C/analysis | task_segments | 任务实例、版本与专注汇总 | 重叠仍计原时长 150 分钟 | VERIFIED | K | — |
| S17 | 实际专注 | 与计划分别显示 | tasks/page.js、backend/calendar_analysis.go | 计划执行 / 日历 | T/focus、C/analysis | focus_sessions、focus_segments | 任务实例、版本与专注汇总 | 10 分钟专注独立统计 | VERIFIED | K | — |
| S18 | 剩余估时 | 估时扣真实专注 | tasks/page.js、execution.js | 计划执行 / 日历 | T/{id}、T/focus | task_meta、focus_sessions | 任务实例、版本与专注汇总 | 汇总出错移除旧值 | VERIFIED | E、F | — |
| S19 | 并发 | 多段修改不互相覆盖 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 同版本竞写拒冲突 | VERIFIED | G TestSegmentConcurrentReplayAndPromotion | — |
| S20 | 重放 | 重复请求保持幂等 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 并发 5 次仅新增一段 | VERIFIED | A | — |
| S21 | 旧接口 | 多段缺目标拒绝 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 未传段号 clear 得 409 | VERIFIED | A | — |
| S22 | 旧程序 | 真实旧二进制兼容边界 | tasks/time-block.js、time_blocks.go | 计划执行 / 日历 | T/{id}/time-block | task_segments、task_time_blocks | 整任务版本与 blockId | 在隔离副本交叉验证新旧程序 | BLOCKED | 仅验接口 | 未有配套历史程序实测 |
| S23 | 结构检查 | 启动校验首段镜像 | storage/sqlite.go、cmd/daybook-backup/inspect.go | 启动或离线校验 | 启动 | v11 五表 | 任务库版本 | 结构异常拒绝、登记故障回滚 | VERIFIED | M、internal/taskschema/segments.go | — |
| S24 | 备份校验 | 新版工具核验 | storage/sqlite.go、cmd/daybook-backup/inspect.go | 启动或离线校验 | 停服 CLI | 完整目录 | 任务库版本 | create、verify 成功 | VERIFIED | P | — |
| S25 | 恢复 | 恢复后读写 | storage/sqlite.go、cmd/daybook-backup/inspect.go | 启动或离线校验 | 停服 CLI、T/{id} | 完整目录 | 任务库版本 | 同号重试、改段再重启保留 | VERIFIED | P | — |

## R　依赖与模板

| 编号 | 需求 | 原始要求 | 实现位置 | 入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 证据 | 问题或边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| R01 | 前置 | 添加前置 | tasks/relations.js、relations.go | 任务依赖 | T/{id}/relations | task_dependencies | 两端版本 | waiting=1 | VERIFIED | R | — |
| R02 | 后置 | 读取反向关联 | tasks/relations.js、relations.go | 任务依赖 | T/{id}/relations | task_dependencies | 两端版本 | 反向方向正确 | VERIFIED | G 依赖 | — |
| R03 | 未完成提示 | 前置未完成可识别 | tasks/relations.js、relations.go | 任务依赖 | T/{id}/relations | task_dependencies | 两端版本 | 详情显示前置数量 | VERIFIED | U | — |
| R04 | 阻塞 | 派生阻塞状态 | tasks/relations.js、relations.go | 任务依赖 | T/{id}/relations | task_dependencies | 两端版本 | 阻塞标识高亮 | VERIFIED | R、U | — |
| R05 | 解除 | 移除或前置完成 | tasks/relations.js、relations.go | 任务依赖 | T/{id}/relations | task_dependencies | 两端版本 | 回读 waiting=0 | VERIFIED | R、G 依赖 | — |
| R06 | 环路 | 拒绝循环 | tasks/relations.js、relations.go | 任务依赖 | T/{id}/relations | task_dependencies | 两端版本 | 并发反向建边不成环 | VERIFIED | G 依赖 | — |

## T　模板

| 编号 | 需求 | 原始要求 | 实现位置 | 入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 证据 | 问题或边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| T01 | 任务模板 | 保存并套用 | tasks/relations.js、templates.go | 任务与清单模板 | T/templates | task_templates | 源任务版本或清单、基准日 | 丢响应重试只一份 | VERIFIED | R、U | — |
| T02 | 子任务模板 | 作为子任务套用 | tasks/relations.js、templates.go | 任务与清单模板 | T/templates | task_templates | 源任务版本或清单、基准日 | 原父任务有两个子项 | VERIFIED | R | — |
| T03 | 清单模板 | 保存清单与分区 | tasks/relations.js、templates.go | 任务与清单模板 | T/templates | task_templates | 源任务版本或清单、基准日 | 套用清单内四项 | VERIFIED | R、G 模板 | — |
| T04 | 优先级 | 保留默认值 | tasks/relations.js、templates.go | 任务与清单模板 | T/templates | task_templates | 源任务版本或清单、基准日 | 套用沿用源值 | VERIFIED | G 模板 | — |
| T05 | 相对日期 | 按基准日平移 | tasks/relations.js、templates.go | 任务与清单模板 | T/templates | task_templates | 源任务版本或清单、基准日 | 日期迁移且 DST 缺口回滚 | VERIFIED | G 模板 | — |
| T06 | 默认估时 | 复制估时 | tasks/relations.js、templates.go | 任务与清单模板 | T/templates | task_templates | 源任务版本或清单、基准日 | 保留快照值 | VERIFIED | G 模板 | — |
| T07 | 直接复制 | 复制已有结构 | tasks/relations.js、templates.go | 任务与清单模板 | T/templates（copyTree） | records、task_meta | 源任务版本或清单、基准日 | 总数由 5 到 7 | VERIFIED | R | — |
| T08 | 同名辨认 | 选取及删除确认可核实 | tasks/relations.js、templates.go | 任务与清单模板 | T/templates | task_templates | 源任务版本或清单、基准日 | 编号一致，取消后仍为 11 份 | VERIFIED | U | 003、013 |

## E　效率

| 编号 | 需求 | 原始要求 | 实现位置 | 入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 证据 | 问题或边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| E01 | 每日重点 | 首页挑选 | home/priorities.js | 首页今日重点 | T/{id} | localStorage 按实例及日期保存 ID | 业务日和实例 | 刷新保留、完成移出 | VERIFIED | H | — |
| E02 | 自定义视图 | 保存搜索条件 | tasks 目录与筛选 | 待办筛选 | T/catalog | 任务目录配置 | 任务版本 | 保存与重新选择筛选条件 | VERIFIED | L4 | — |
| E03 | 批量编辑 | 多选改优先级 | calendar/task-detail.js | 日历多选 | T/batch | 任务、撤销记录 | 任务版本 | 两个任务分别回读 | VERIFIED | B | — |
| E04 | 批量改期 | 多选改截止 | calendar/task-detail.js | 日历多选 | T/batch | 任务、批次 | 任务版本 | 日期改变、执行段不动 | VERIFIED | B | — |
| E05 | 状态历史 | 记录状态变化 | tasks/execution.js、execution.go | 任务动态 | T/{id}/activity | task_activity | 任务版本 | 55 次切换连续 | VERIFIED | A | — |
| E06 | 活动时间轴 | 按版本翻页 | tasks/execution.js、execution.go | 任务动态 | T/{id}/activity | task_activity | 任务版本 | 50+9 条无重复 | VERIFIED | A | — |
| E07 | 估时对比 | 初始估时与实际投入 | tasks/execution.js、execution.go | 任务动态 | T/{id}/activity、T/focus | task_activity、focus_sessions | 任务版本 | 80 分钟与有效秒数分列 | VERIFIED | E | — |

## C　全局日历

| 编号 | 需求 | 原始要求 | 实现位置 | 入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 证据 | 问题或边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| C01 | 多来源 | 图层独立展示 | calendar/views.js、task-detail.js、backend/calendar_range.go | 全局日历 | C/range | 原件投影 | 显示时区和来源 | 任务、文档、专注可查 | VERIFIED | W tasks、knowledge、focus | — |
| C02 | 跨日 | 按日裁剪 | calendar/views.js、task-detail.js、backend/calendar_range.go | 全局日历 | C/range | 原件投影 | 显示时区和来源 | 延续与时刻同行 | VERIFIED | C | 009 |
| C03 | 重叠 | 并列事件 | calendar/views.js、task-detail.js、backend/calendar_range.go | 全局日历 | C/range | 原件投影 | 显示时区和来源 | 五卡矩形不相交 | VERIFIED | C | — |
| C04 | 拖动 | 移动日程 | calendar/editor.js、workspace.js | 全局日历 | C/events/update、C/range | 日程原件和投影 | 显示时区和来源 | 原件回读 | VERIFIED | W interactions | — |
| C05 | 缩放 | 调整时长 | calendar/editor.js、workspace.js | 全局日历 | C/events/update、C/range、T/{id}/time-block | 日程原件和投影、task_segments | 显示时区和来源 | 变更原件与分段 | VERIFIED | W interactions、B | — |
| C06 | 时间块排程 | 队列安排 | calendar/task-detail.js、backend/calendar_tasks.go | 全局日历 | T/{id}/time-block、C/range | task_segments | 显示时区和来源 | 新段回读、跨时区定位 | VERIFIED | W tasks、B | — |
| C07 | 多选 | 多项操作 | calendar/views.js、task-detail.js、backend/calendar_range.go | 全局日历 | T/batch | 任务、批次 | 显示时区和来源 | 按任务去重批改 | VERIFIED | B、C | 限当日可编辑未完成任务 |
| C08 | 快速创建 | 创建日程 | calendar/editor.js、workspace.js | 全局日历 | C/events/create、C/range | 日程原件和投影 | 显示时区和来源 | 回查日历事件 | VERIFIED | W base、interactions | — |
| C09 | 原件回查 | 选择具体时段 | calendar/task-detail.js | 全局日历 | C/range、T/{id} | task_segments、records | 显示时区和来源 | 503 后保留原段 | VERIFIED | C | 006、007 |
| C10 | 关联记录 | 知识文档与专注 | calendar/views.js、task-detail.js、backend/calendar_range.go | 全局日历 | C/range | 原件投影 | 显示时区和来源 | 按来源跳转 | VERIFIED | W knowledge、focus | — |
| C11 | 移动操作 | 触摸编辑与返回 | calendar/views.js、task-detail.js、backend/calendar_range.go | 全局日历 | C/range | 原件投影 | 显示时区和来源 | 长按及触摸编辑 | VERIFIED | W mobile、interactions、L6a | — |
| C12 | 重复例外 | 保留例外 | calendar/editor.js、workspace.js | 全局日历 | C/events/update、C/range | 日程原件和投影 | 显示时区和来源 | 单次变更不污染系列 | VERIFIED | W interactions、G 日历 | — |
| C13 | 原始实例键 | 移动实例保留键 | calendar/editor.js、workspace.js | 全局日历 | C/events/update、C/range | 日程原件和投影 | 显示时区和来源 | 按原实例回查 | VERIFIED | G 日历 | — |
| C14 | following | 拆分系列 | calendar/editor.js、workspace.js | 全局日历 | C/events/update、C/range | 日程原件和投影 | 显示时区和来源 | 三种范围测试 | VERIFIED | W interactions | — |
| C15 | 提醒协调 | 保留提醒 | calendar/reminders.js、backend/calendar_reminder.go | 全局日历 | C/reminders、C/range | 日历提醒与投递 | 显示时区和来源 | 变更后提醒检查 | VERIFIED | W reminders | — |
| C16 | ICS | 导入导出 | calendar/exchange.js、backend/calendar_ics.go | 全局日历 | C/ics/preview、C/ics/confirm、C/ics/export | 日历及事件 | 显示时区和来源 | 交换测试 | VERIFIED | W exchange | — |
| C17 | 智能确认 | 冲突后重核 | calendar/assistant.js、backend/calendar_ai_schedule.go | 全局日历 | C/ai/preview、C/ai/confirm | 计划与任务原件 | 显示时区和来源 | 新占用确认返回 409 | VERIFIED | K、W ai | — |
| C18 | 图层失败 | 不可用有说明 | calendar/views.js、task-detail.js、backend/calendar_range.go | 全局日历 | C/range | 原件投影 | 显示时区和来源 | 部分失败仍可用 | VERIFIED | G 日历、C | — |
| C19 | 忙闲 | 区间并集 | calendar/planning.js、backend/calendar_analysis.go | 全局日历 | C/analysis | 执行段及专注投影 | 显示时区和来源 | 150 分钟计划占 120 分钟，冲突 30 | VERIFIED | K | — |
| C20 | 空闲查询 | 空闲时间可用 | backend/calendar_analysis.go、backend/calendar_ai_query.go | 全局日历 | C/analysis、C/ai/preview | 忙闲投影 | 显示时区和来源 | 420 分钟空闲 | VERIFIED | K | — |
| C21 | 相邻时段 | 边界不冲突 | backend/calendar_analysis.go | 全局日历 | C/analysis | 区间投影 | 显示时区和来源 | 左闭右开 | VERIFIED | K、G 时间块 | — |
| C22 | 智能排程 | 候选去重 | backend/calendar_ai_schedule.go、backend/calendar_tasks.go | 全局日历 | C/ai/preview、C/ai/confirm | 计划与任务原件 | 显示时区和来源 | 已安排不再候选、重点去重 | VERIFIED | K、G 日历 | — |
| C23 | 夏令时 | 按本地时间处理 | calendar/views.js、task-detail.js、backend/calendar_range.go | 全局日历 | C/range | 原件投影 | 显示时区和来源 | DST 日历与专注边界 | VERIFIED | G 日历、G 专注 | — |
| C24 | 经典日历 | 旧入口可操作 | tasks/calendar-grid.js | 待办日历 | T/calendar | 任务投影 | 显示时区和来源 | 四视图、第二段再延长 900 秒 | VERIFIED | L6a、B | — |

## F　专注

| 编号 | 需求 | 原始要求 | 实现位置 | 入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 证据 | 问题或边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| F01 | 当前任务 | 显示关联任务 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 切换后活动任务正确 | VERIFIED | V、F | — |
| F02 | 当前日程 | 绑定日程 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 按日程实例关联 | VERIFIED | W focus | — |
| F03 | 阶段 | 计时与休息 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 正计时、番茄与休息 | VERIFIED | Lfocus、G 专注 | — |
| F04 | 暂停 | 停止累计 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 暂停后可继续 | VERIFIED | V、G 专注 | — |
| F05 | 恢复 | 续计 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 恢复后计时 | VERIFIED | Lfocus | — |
| F06 | 快速切换 | 换任务保留原记录 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 原任务一条，新任务活动 | VERIFIED | V、F | — |
| F07 | 历史 | 历史与备注 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 修改后接口回读 | VERIFIED | V | — |
| F08 | 中断 | 有效片段间隙 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 暂停后显示中断 | VERIFIED | F | — |
| F09 | 每日分布 | 按自然日分配 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 跨午夜 35 秒中本日 15 秒 | VERIFIED | G 专注 | — |
| F10 | 估时对照 | 估时与实际 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 累计和剩余秒数 | VERIFIED | F | — |
| F11 | 唯一计时 | 多页防重复 | tasks/focus.js、focus_http.go、focus_distribution.go | 番茄专注 | T/focus | 专注会话和有效片段 | 个人时区与计时版本 | 双页、并发同号只推进一次 | VERIFIED | Lfocus、G 专注 | — |

## U　专项交互

| 编号 | 需求 | 原始要求 | 实现位置 | 入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 证据 | 问题或边界 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| U01 | 主题和布局 | 明暗、宽窄、横竖屏 | tasks、calendar | 详情、模板、日历、专注 | 沿用所在业务 | 无新增持久化 | 浏览器 | 受测容器无意外横溢 | VERIFIED | U、V、C | — |
| U02 | 状态 | 空库、慢读、失败与重试 | tasks、calendar | 详情、模板、日历、专注 | 沿用所在业务 | 无新增持久化 | 浏览器 | 保留输入、恢复数据 | VERIFIED | U、V | — |
| U03 | 键盘 | Tab、Enter 与 Esc | tasks、calendar | 详情、模板、日历、专注 | 沿用所在业务 | 无新增持久化 | 浏览器 | 对话框与工作区焦点归位 | VERIFIED | U、V、C | — |
| U04 | 真机 | 软键盘与安全区 | tasks、calendar | 详情、模板、日历、专注 | 沿用所在业务 | 无新增持久化 | 浏览器 | 实体手机横竖屏操作 | BLOCKED | 仅模拟 | 无实体设备 |
| U05 | 系统缩放 | 实际浏览器缩放 | tasks、calendar | 详情、模板、日历、专注 | 沿用所在业务 | 无新增持久化 | 浏览器 | 125%、150%、200% 复核 | BLOCKED | 仅不同 CSS 视口 | 等效视口不能替代系统缩放 |
