# 待办架构与数据契约

## 第二阶段已实现

`backend/internal/storage/sqlite.go` 的 `Open` 保留 WAL、单连接和 5 秒忙等待。每次新建底层连接均启用外键。`initRecordMetadata` 在原记录元数据事务内调用 `migrateTasks`。任务模块独立维护 `task_migrations(version, applied_at)`，不占全库 user_version。SQL 文件编号沿用记录迁移序号，`003_record_tasks.sql` 对应任务版本 1。新增版本顺序追加，已发布的脚本不回写。版本不连续或高于程序支持时拒绝打开。

共享 `records` 仍被 `records.recordSource` 用于与账本投影 UNION ALL，保留原列数、主键和所有历史值。`records` 和 `assistant` 调用 `tasks`，任务包不依赖这两个上层业务包。`storage` 加载嵌入 SQL。新代码不依赖前端部署方式。

### 表和字段

| 位置 | 语义与约束 |
|---|---|
| records | id、kind、title、body、updated 保持原有单位与权威语义。date、time、done、remind、tag 支持旧页面和旧协议。金额、距离、热量字段不复用于任务扩展。 |
| task_folders | id、name、sort_order。删除文件夹时清单解绑。 |
| task_lists | id、folder_id、name、color、icon、sort_order、archived_at、system_key。系统收集箱恒为 1，键 inbox，不能删除、归档或移入文件夹。 |
| task_sections | id、list_id、name、sort_order。任务按 (list_id, section_id) 复合外键防止跨清单关联。 |
| task_tags / task_tag_links | 标签名按 SQLite NOCASE 去重，记录颜色。关联表以 (record_id,tag_id) 为主键，另有标签方向索引。 |
| task_meta | 以 record_id 一对一关联原记录。list_id 默认 1，section_id、parent_id、series_id 可空。父任务引用 task_meta，业务层限制一级且防止循环。series_id 为将来重复系列留位，现阶段不写入。 |
| 排期与状态 | start_date、start_time、due_date、due_time、all_day、sort_order、estimate_minutes。priority 为 0 无、1 低、2 中、3 高。status 为 todo、doing、done。 |
| 事件与并发 | created_at、completed_at、archived_at、deleted_at 可空。version 从 1 开始。业务状态与归档、删除独立。回收站按 deleted_at 选择，恢复不清除已有归档或完成信息。 |
| prefs | tasks.timezone 默认 Local，支持 IANA 时区名和 UTC。个人时区目前由 Go 函数读写，没有新增设置页面或接口。 |

### 迁移与双向兼容

- 每次启动检查六张核心任务表、创建触发器、收集箱保护触发器和默认收集箱是否存在。版本已登记但结构缺失时停止打开，不自动覆盖或重建用户数据。该检查不能替代备份及实际库完整性校验。
- 历史 kind=task 按原 ID 进入收集箱，date/time 映射为截止日期和时钟，done 映射到状态。旧记录的创建及完成时间为空，即使已有 updated 也不推断。原 deliveries、checks 和 records 均保留。
- 普通、低优先级、中优先级、重要映射为 0 至 3，其他非空历史标签建立标签关联，原 tag 原样保留。旧新增由 task_created 触发器在同一事务补元数据，新服务再写其余任务字段。触发器仅负责新增，不支持外部直接 UPDATE records 作为业务操作。
- 主编辑入口为 `tasks.Create / Get / List / Update / SoftDelete / Restore`。旧记录列表与保存响应的待办增加 `taskVersion`，与备忘录的 `version` 分开。当前页面编辑、勾选及删除时回传该值，分别走 SaveLegacy、MarkVersion、SoftDelete。版本过期返回 HTTP 409，保留未提交的表单。未传版本的旧请求沿用 SaveLegacy、MarkLegacy 和 DeleteLegacy，无法识别过期提交。助手按 ID 完成走 MarkByID。
- 旧优先级下拉框不能表达自定义标签。未选择新优先级时省略旧自定义 tag，服务保留原值并回显。任务服务移除旧标签关联时同步更新原记录显示，防止下次编辑恢复已移除的关联。
- `Patch` 中未传指针表示保留，显式空文本、0、false 和空标签集合可以清空。Schedule 作为一个整体提交。换清单默认清空旧分组。标签替换在事务内执行，未知或重复 ID 导致整体回滚。标题去首尾空白，1 至 120 字符，备注最长 60000 字节。
- 旧记录时间优先取截止端点，否则取开始端点。无排期用空字符串，不制造当天日期。旧编辑器只支持一个端点及单提醒。助手、旧列表、全局搜索、统计、提醒及 ICS 过滤软删和归档，订阅在分页前排除无日期任务。已完成历史任务编辑时保持未知完成时间，只有新的状态转换才写入实际完成时间。
- `ErrInvalid` 表示无效参数，`ErrNotFound` 表示不可用，`ErrConflict` 表示过期版本或不匹配的状态转换。数据库错误沿用原 webapi 处理。第二阶段没有开放新的 HTTP 路由。软删除恢复目前仅限 Go 层，旧页面尚无回收站入口。

### 时间与查询

事件时间统一使用 Unix 秒。排期保存个人时区下的 YYYY-MM-DD 和 HH:mm，不把全天日期换算到 UTC 日期。空字符串代表未指定。时间必须附着对应日期；起点不能晚于截止端点。允许起止精度不同，只有日期的起点从当日开始，截止覆盖完整自然日。夏令时跳过的时刻拒绝保存，回拨选较早瞬间。更改任务时区时保留墙上时间和日期，不重写事件时间戳。

新建、提交排期或开启提醒时校验具体时刻。切换时区后原排期若落入夏令时缺口，仍允许改标题、备注及完成。ICS 跳过该无效时刻，整次订阅按同一个任务时区导出。助手的任务命令、今日待办和提醒按个人时区判断。提醒调度保留发送失败退避，改时区后暂未到期的任务下轮重新判断，避免回切后错过发送。

`Days(now,loc,0,1)`、`Days(now,loc,1,1)`、`Days(now,loc,0,7)` 分别得到今天、明天及最近七个自然日。`CalendarRange` 使用左闭右开区间。日期字段支持 1900 至 9998 年，允许 9999-01-01 作为查询排他上界。`IsOverdue` 仅判断截止边界，调用方应排除已完成、已删除和已归档项。

`Filter` 支持清单、分组、父任务、标签、优先级、状态、标题和描述包含查询、截止日期范围及 active/archived/trash。默认取 50 条，最多 200 条，offset 非负。manual、created、updated、due、priority、title 使用排序白名单，以 ID 打破平局。截止范围不代替后续的跨日区间相交查询。

单次列表 SQL 通过有索引的标签关联聚合取得标签 ID，避免逐行发起独立查询。清单、分组、父任务、有效截止日期、状态、归档、软删除、完成时间和标签均有相应访问路径。标题及描述的任意包含匹配仍可能扫描候选记录。事务内所有查询复用 tx，结束游标后再使用唯一连接，禁止持锁等待网络。

## 后续阶段设计，尚未交付

| 领域 | 预定方案 |
|---|---|
| 接口 | 在 backend/routes.go 的现有 Guard 后分发 /api/tasks、/api/focus、/api/habits。相对路径、同源代理、X-Daybook、配对 Bearer 和本机权限不变。新增写操作的 requestId 防重放，冲突返回 409。 |
| 分类和筛选 | 保存的任务筛选方案使用 task_filters，偏好沿用 prefs；删除清单先选转移或回收。 |
| 重复与历史 | task_series 记录锚点、规则和终止条件，实例沿用 records 与 task_meta，补系列外键和系列内实例唯一键。task_events 记录完成、撤销等变化。只在完成事务内生成下一条，日历预览按需计算。 |
| 提醒 | task_reminders 保存规则，task_reminder_jobs 表达触发实例，复用现有渠道及投递历史。切换时避免旧新双重入队。按触发时刻查询提醒中心。原调度每 20 秒检查、启动补近 10 分钟、超过 30 分钟过期。浏览器关闭后不承诺网页准时通知，Web Push 和原生集成须另行确认。 |
| 专注 | focus_sessions 记录开始、继续、累计、结束、关联任务和版本，限制单一活动会话。有效专注时长由会话汇总，休息不计入。 |
| 习惯 | 复用 kind=habit 身份，habit_meta 记录目标和星期，habit_entries 保存逐次打卡。旧 checks 迁移为有效记录，保留兼容投影。 |
| 前端 | frontend/pages/tasks/ 按需挂载，任务实体按 ID 去重，各查询仅保存有序 ID。编辑草稿按实例、任务、会话隔离，串行提交。更新后局部刷新并使关联查询失效。保留全局导航和现有主题。 |
| 复盘与 AI | 旧 metrics 沿用计划日，新统计按真实完成日期。归档保留历史贡献，删除、未来预览和未知完成日不计入分日趋势。模型使用 assistant 的配置和 modelapi。先本地解析，AI 输出结构化预览，经权限、时间冲突及版本校验再由任务服务执行。模型不生成统计值。 |
