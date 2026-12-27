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
| task_meta | 以 record_id 一对一关联原记录。list_id 默认 1，section_id、parent_id、series_id 可空。父任务引用 task_meta，业务层限制一级且防止循环。第五阶段开始使用 series_id 标识重复系列。 |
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
- `ErrInvalid` 表示无效参数，`ErrNotFound` 表示不可用，`ErrConflict` 表示过期版本或不匹配的状态转换。数据库错误沿用原 webapi 处理。第二阶段仅在 Go 层提供恢复，第三阶段 A 已接入任务工作区。

### 时间与查询

事件时间统一使用 Unix 秒。排期保存个人时区下的 YYYY-MM-DD 和 HH:mm，不把全天日期换算到 UTC 日期。空字符串代表未指定。时间必须附着对应日期；起点不能晚于截止端点。允许起止精度不同，只有日期的起点从当日开始，截止覆盖完整自然日。夏令时跳过的时刻拒绝保存，回拨选较早瞬间。更改任务时区时保留墙上时间和日期，不重写事件时间戳。

新建、提交排期或开启提醒时校验具体时刻。切换时区后原排期若落入夏令时缺口，仍允许改标题、备注及完成。ICS 跳过该无效时刻，整次订阅按同一个任务时区导出。助手的任务命令、今日待办和提醒按个人时区判断。提醒调度保留发送失败退避，改时区后暂未到期的任务下轮重新判断，避免回切后错过发送。

`Days(now,loc,0,1)`、`Days(now,loc,1,1)`、`Days(now,loc,0,7)` 分别得到今天、明天及最近七个自然日。`CalendarRange` 使用左闭右开区间。日期字段支持 1900 至 9998 年，允许 9999-01-01 作为查询排他上界。`IsOverdue` 仅判断截止边界，调用方应排除已完成、已删除和已归档项。

`Filter` 支持清单、分组、父任务、标签、优先级、状态、标题和描述包含查询、截止日期范围及 active/archived/trash。默认取 50 条，最多 200 条，offset 非负。manual、created、updated、due、priority、title 使用排序白名单，以 ID 打破平局。截止范围不代替后续的跨日区间相交查询。

单次列表 SQL 通过有索引的标签关联聚合取得标签 ID，避免逐行发起独立查询。清单、分组、父任务、有效截止日期、状态、归档、软删除、完成时间和标签均有相应访问路径。标题及描述的任意包含匹配仍可能扫描候选记录。事务内所有查询复用 tx，结束游标后再使用唯一连接，禁止持锁等待网络。

## 第三阶段 A 已实现

### 存储与接口

`004_record_task_requests.sql` 将任务迁移版本增至 2。追加 `task_requests(request_id, fingerprint, result_id, result_version)` 和 `prefs['tasks.instance']`。原有任务和旧接口字段不变。实例标识跟随数据库备份保留，复制同一库不会产生新标识。启动检查新增表和实例标识。版本 1 程序会拒绝打开版本 2 库。

`backend/routes.go` 在现有 Guard 之后转入 `tasks.ServeHTTP`。沿用相对路径、同源代理、X-Daybook、配对 Bearer 和 JSON 错误格式。无效输入返回 400，不可用返回 404，旧版本、错误实例或请求号冲突返回 409。

| 请求 | 语义 |
|---|---|
| GET /api/tasks | scope 为 active 或 trash，默认 active。limit 默认 50、最大 200，offset 从 0 起。返回 items、more、lists、tags、instance、timezone、today、now 和 nowUnix。 |
| GET /api/tasks/{id} | 读取单条可用任务。传入 instance 时先校验数据库实例。返回扁平 camelCase 字段，含 version、tagIds、childCount、childDone、dueUnix、overdue、dueNow 和事件时间。 |
| POST /api/tasks | title 必填，默认收集箱、无日期、无优先级、待处理。返回任务。 |
| POST /api/tasks/{id} | version 加变更字段。可改 title、body、listId、status、priority、estimateMinutes、startDate、startTime、dueDate、dueTime、allDay 和 remind。按当前版本合并排期，全天清除时刻。 |
| POST /api/tasks/{id}/copy、delete、restore | 均要求 version。复制保留描述、排期、耗时、优先级、清单、分组和标签，重置完成状态，排除提醒、系列和父子关系。软删和恢复只改变生命周期及版本、更新时间。 |
| POST /api/tasks/lists | name 创建自定义清单。 |

工作区写请求携带 instance 和 requestId。业务变更与请求摘要、结果编号及结果版本在同一事务提交。重发相同内容只回读原目标，任务已再次改变时返回冲突。凭证不记录正文，暂未自动清理。无请求号的调用不具备重试去重保证。

### 工作区和草稿

- `frontend/app/navigation.js` 按需挂载 `frontend/pages/tasks/page.js`。离开时先检查输入和写入队列，再解除监听、定时器及未完成查询。其他页面继续使用原记录编辑器。
- `store.js` 用 Map 按 ID 保存任务。当前范围每页读 200 条直到读完，在内存筛选、排序和计数。切换回收站重新请求。取消旧查询并检查读取期间的本地变更。列表分段渲染，每组初始最多 100 条，变更只替换相关行。大库的首次加载成本仍与当前范围数据量相关。
- `views.js` 使用截止日，缺失时用开始日归入日期视图，逾期只看截止端点。仅日期按个人自然日判断，有具体时间时按服务端时间戳判断，截止所在分钟显示到期。
- `drafts.js` 按任务 ID 建立 500ms 防抖队列。请求期间继续输入的字段留给下一次写入。网络失败按 1 秒、2 秒退避，支持恢复联网和手动重试。409 停止自动写入，明确确认后才载入新版本。远端已删除时可确认清理本地草稿。
- `detail.js` 保留编辑控件和组合输入，`quick.js` 处理快速创建及上下文默认值。两类草稿按实例分区暂存于当前标签页 sessionStorage，未确认的请求沿用原请求号。禁用本地存储、关闭标签页或系统终止进程时不保证恢复。
- `layers.js` 配合 `tasks.css`，980px 及以下启用清单抽屉，740px 及以下使用单栏、底部新增与全屏详情。VisualViewport、动态高度和安全区限制弹层；同 URL 历史项处理返回，优先关闭更多菜单。复用原底栏和深色变量。

### 第三阶段 A 复查补充

- 仅 POST 执行写入。HEAD 保持只读。显式指定全天且同时提交非空时刻时返回 400。切换为全天时只提交全天标志或同时清空时刻。
- 同一查询范围的并发刷新共享请求。读取期间的本地输入合并进草稿，已确认的写入才使查询过期。详情控件正在编辑时保留当前任务的版本，避免给旧文本配上较新的远端版本。目录变化只更新下拉选项。
- 确认载入最新后暂停该任务自动保存和联网重放，并校验实例。读取失败仍保留草稿。远端软删后刷新，若当前标签页仍有草稿，回收站标注对应任务，恢复后需处理版本冲突。
- 离开检查等待详情写入后再核对快速输入。预计耗时只接受非负安全整数，明确清空表示 0，无效值提示后失焦还原。手机重载时清理待办弹层的临时历史项。

## 第三阶段 B 实现与兼容边界

### SQLite 与 HTTP

`005_record_task_batches.sql` 属于独立的 `task_migrations` 版本 3，仅新增三张表和相关索引。原任务、版本号、实例标识与 V2 单项请求凭证保留。新旧迁移同样在事务内执行。升级前备份和整目录恢复流程见 [验收](TODO_TEST.md)。

| 对象 | 约定 |
|---|---|
| task_batches | 按 task_requests 的请求号保存结果 ID、版本和已永久删除的 ID。原请求重发时校验指纹，回读当前结果，版本不符返回 409。 |
| task_cascades | 记录同批删除的父子 ID 与双方删除后的版本。恢复父项时，只有关联关系、生命周期和版本均匹配的子项随之恢复。 |
| task_undo | 保存随机令牌、请求号、30 秒有效期及可撤销字段快照，不复制标题和正文。事务里核对整批版本与清单分组，恢复旧字段和兼容投影，递增版本。成功消费一次，失败回滚，下次生成撤销时清理过期快照。 |

`GET /api/tasks?scope=active|archived|trash` 分范围分页加载。创建可以传 parentId，后端检查活动父项及深度并继承清单。单项编辑状态、清单、优先级与软删的响应可包含 undoToken。单项 /delete 遇活动子项返回 409。旧 /api/delete 保持单项软删兼容性。编辑 API 单独设置 listId 仅移动当前项。

`POST /api/tasks/batch` 沿用现有 Guard，要求 instance、requestId、action 和去重后的 items 数组，每项为 id、version。最多 10,000 项，请求体上限 1 MiB。响应为 items、removed 和可选 undoToken。成功的同一请求号可幂等重试。错误的实例、过期版本和无效参数不会写入部分数据。

| action | 额外字段与行为 |
|---|---|
| complete / reopen | 同步 status、completed_at 和 records.done，完成历史不补造。 |
| date / priority / move | 分别传 dueDate、priority、listId。空日期清除截止时间，保留开始端。跨清单清除旧分组。工作区移动父任务时显式带上活动子项。 |
| reorder | items 顺序就是目标顺序，复用原有排序槽。顶层限定同清单、同分组，子项限定同父项。 |
| archive / unarchive | 只修改选中项的归档属性和版本时间，未选子项继续可用。恢复时检查原清单。 |
| delete / restore | 提交父项删除须含全部活动子项。恢复按 task_cascades 联动。单独恢复后再次删除的子项不再联动。 |
| purge / empty | 仅回收站，要求 confirm 为 true。清空核验全量版本与总数。外键清理标签关联，保留标签定义。保留的子项解除关联并递增版本。 |
| undo | 仅传 action、instance、requestId 和 undoToken。成功返回还原后的真实任务。 |

启动检查包含进度查询显式使用的 `task_by_parent` 索引。若缺失，停止打开并提示结构异常，不自动改动或重建用户数据。永久删除在投递记录级联清理前，按记录、日期、时间、渠道四项精确清理 `delivery.error.*` 偏好键。

### 工作区

`actions.js` 记录所选 ID 和版本。刷新发现所选项变更或消失时清空选择并提示，退出多选重置操作及参数。缩小搜索范围移除不再匹配的选择。全选覆盖所有分页及折叠项。批量请求期间 `store.js` 锁定目标、先提交其未保存草稿，再一次合并结果。409 后重新读取当前范围。撤销提示显示 6.5 秒，有本地未保存输入时拒绝提交撤销。

工作区详情移动清单统一走批量 move，包括本地未见子项时。移动和软删均在事务内核验完整活动子项集合，避免另一窗口新增子项后漏移或漏删。移动时暂时禁用受影响的详情控件，待结果合并后解锁。通用首页等旧入口仍执行单项操作。

`children.js` 用 sessionStorage 按数据实例和父项隔离新标题和请求号。同一标签页重载后可按 Enter 重试原始请求，收到成功响应、主动放弃或确认永久删除并成功后清理对应草稿。禁用浏览器存储时仅保留内存和离开提示。已有子任务编辑复用按任务 ID 的保存队列。父项进度由活动任务聚合。子任务也会出现在匹配的常规清单，可以单独处理。归档与回收站详情为只读。

`gestures.js` 仅手柄接管拖动，正文保留原生滚动。触屏按住 420ms 后手柄进入排序、正文进入多选。移动前验证同容器同组，显示插入线并支持边缘滚动。列表排序仅提交经过的可见排序槽，服务端成功后才重排 DOM。子任务详情始终按手动顺序排列。

## 第四阶段 分类与查询

### 分类写入和并发

维持任务迁移版本 3。沿用 task_folders、task_lists、task_sections、task_tags、task_tag_links、task_meta 和 records。系统收集箱固定为 ID 1。分类写入复用任务请求回执和 SQLite 事务，目录版本存于 prefs 的 tasks.catalogRevision。旧版 POST /api/tasks/lists 以及旧记录入口新增标签时也推进目录版本。

| 接口 | 契约 |
|---|---|
| GET /api/tasks/catalog | 返回 instance、catalogRevision、folders、lists、sections、tags、filters，不读取任务页。 |
| POST /api/tasks/catalog | 必填 instance、requestId、revision、kind、action。分类类型为 folder、list、section、tag、filter。动作按类型支持 create、update、delete、archive、restore、reorder。返回 id 和 revision。重放相同请求返回原回执，冲突返回 409。 |
| 分类字段 | 按需传 id、name、color、icon、listId、folderId。folderId 为 0 表示移出文件夹。排序 ids 必须包含同级全部可排序项。清单删除 mode 取 inbox、move 或 trash，move 必须给出有效的 targetId。 |
| 保存筛选器 | 传 name 和 criteria 字符串映射。每个筛选器以 JSON 写入 prefs，键为 `tasks.filter.<id>`，ID 取创建后的目录版本。只存条件。引用已删除分类时保留条件并匹配空集，重新选择后可更新。 |
| 任务创建和部分更新 | 支持 sectionId 和 tagIds。0 取消分组，空数组清除标签，省略字段保留旧值。同一清单才可关联分组。编辑继续使用任务版本和草稿队列。 |

删除文件夹让清单回到根层。删除分组清空任务分组。删除标签解除关联并兼容旧 tag 字段。删除清单时统一处理父子、归档和已删除数据，清空原分组。选择回收站时已删除任务保留原删除时间，后续恢复可落入收集箱。受影响任务推进版本，并同步有效的级联恢复凭证。清单归档只收起分类，不改变任务生命周期，已有任务可在全部任务中编辑，不能新增或移入该清单。

### 查询、分组和同步

- GET /api/tasks 支持 q、listId、tagId、priority、status、overdue、dated、children、includeDone、startFrom、startTo、dueFrom、dueTo。布尔值为 0 或 1，条件取交集，日期两端均包含。children 表示是否有未归档且未删除的子任务。scope 分 active、archived、trash。limit 默认 50，最大 200，offset 从 0 开始。
- sort 可取 manual、priority、due、created、updated、title，direction 可取 asc 或 desc。同值按 ID 稳定排序。无截止日期排末，同日无时刻排在具体时刻后。界面标题采用中文数字友好排序，独立 API 使用 SQLite NOCASE。已完成视图按完成时间倒序，缺少完成时间的历史记录放末尾。
- 首屏携带目录、个人时区、今天、服务端时钟、下一自然日边界、归档及回收站总数。续页 offset 大于 0 时可用 compact=1 只取 instance、items、more。工作区每页 200 条读取当前范围，按 ID 合并到同一 Map。切换活动视图、搜索和筛选不请求任务。仅改目录时单独回读目录，删除清单、删除分组、删除或重命名标签及目录版本跳变时重载相关任务。
- query.js 基于同一批任务计算列表和数量。普通智能清单、清单和标签计未完成项，父子按各自 ID 和日期计算。搜索和自定义筛选计全部匹配项。全局搜索在活动范围内进行，默认排除已完成。归档及回收站的页内搜索限制在对应范围。搜索防抖 180ms，命中内容逐段转义再高亮。
- 今天含跨日相交任务并单列逾期，明天按自然日相交。最近 7 天包含今天和后 6 天，每项只进入首个相交日。仅有一个日期按单日计算。全天截止次日才逾期，具体时刻在到期分钟结束后逾期。已完成分组使用服务端按个人时区生成的 completedDate。
- 普通 SQL 按关联表聚合标签和子项，搜索使用 instr 与名称子查询。显式 overdue 查询在 Go 按个人时区流式判断后分页。当前构建支持 FTS5，现阶段未建立全文索引。包含匹配可能扫描任务，首次加载、内存和保存筛选器的计数成本仍随任务和筛选器数量增长。

### 第四阶段复查补充

- 目录回读按清单 ID 保留快速添加和批量移动的目标。已失效的选择显示为不可用并阻止提交，用户可显式重选。已归档或删除的任务详情随目录刷新清单与分组名称。
- 目录写入后如需更新多个范围，任一回读失败即停止，区分写入失败与写入已成功但刷新失败。原表单重试沿用请求号。合并编辑的优先级撤销只回退优先级，保留同次保存的分组与标签。撤销跨清单移动时恢复原分组。
- 筛选关键词按回车仅临时应用，显式保存才改写筛选器。短视口允许整个筛选面板滚动。已完成列表每次合计渲染 100 条新增记录，所有日期组共享额度，计数和全选仍按完整结果。
- 页面按 Unicode 小写匹配关键词，并处理 İ 小写展开造成的高亮偏移。独立 GET 使用 SQLite 内置 lower，非 ASCII 大小写匹配可能不同，例如用 é 搜索 HÉLLO。名称排序时页面按数字大小比较，独立 GET 按 NOCASE 比较，任务 2 和任务 10 的相对顺序可能不同。

## 第五阶段 重复实例与通知

### 存储和写入

任务版本 4 使用 006_record_repeat.sql。task_series 保存当前实例 ID、模板、规则、原始锚点日、计数起点和停止标记。task_occurrences 按任务 ID 引用 task_meta，并保存计划日、当时的规则和跳过标记，系列 ID 与序号组合唯一。实例仍使用 records 和 task_meta。任务版本 5 使用 007_record_alerts.sql，task_alerts 每行保存一个提醒的定义、触发秒、状态、版本、已读和关闭状态。两份迁移沿用原初始化事务，旧任务无需回填，不复制原渠道投递记录。

任务 GET 增加 repeating 和 alertCount。新增接口沿用现有同源和配对保护。POST 带 instance、requestId 和任务 version，旧指纹保持兼容。业务变更和去重回执共用事务。

| 路径 | GET | POST |
|---|---|---|
| /api/tasks/{id}/repeat | 数据实例、当前规则、序号、是否当前、后继 ID 与版本 | set、stop、skip、delete、deleteFuture。删除后续时提交最近读取的 nextId 和 nextVersion |
| /api/tasks/{id}/alerts | 启用的定义，含暂停和已关闭项 | add、cancel、read、dismiss、snooze。操作已有项需 alertId 和 revision |
| /api/tasks/alerts | 活动任务未关闭提醒。unread=1 仅取未读已送达项 | 按提醒 ID 和版本处理已读、关闭、延后等操作 |

### 重复语义

- 设置规则前需要截止日或开始日，优先使用截止日。unit 取 day、weekday、week、month、year，interval 为 1 至 999，工作日固定周一至周五，不处理法定节假日调休。weekdays 为周一 1 至周日 7。monthDay 可选 1 至 31。until 包含结束当天，count 包含本次，二者互斥。重新保存规则从本次重新计数。
- plan 每次从原计划日推进一次，连续逾期不批量补建。completion 使用个人时区中的实际完成日，保留计划时钟。跳过没有完成时刻，仍按计划日推进。月末取目标月最后可用日期，后续回到原锚点。跨日区间整体平移。夏令时缺失时刻移至当天后续首个有效分钟，下一次仍按模板。
- 普通编辑默认为仅本次。repeatScope=future 将本次修改的字段同步到模板，移动清单沿用批量事务。完成、旧版勾选、批量完成及撤销共用状态转换。新实例复制有效分类、模板属性、渠道开关和相对提醒定义，不复制固定时间、临时延后、通知阅读状态或子任务树。
- 修改后续排期时，先按计划日平移模板，再合并这次请求明确提交的日期或时刻。仅本次的改期不影响原模板的跨度和月末锚点。当前实例与模板分别校验，任一失败均回滚。
- 停止重复保留本次。重复面板的跳过和删除本次分别归档或软删并消费一个序号，普通回收站删除只暂停该项。历史实例可显式删除未完成后继并停止系列。撤销完成只自动回收紧邻、未修改且无子项和提醒交互的后继，回收项脱离系列。后继有用户操作或已完成时返回 409，保护原记录。

### 提醒与环境

- 每个任务最多 32 条启用定义。相对提醒以截止时间为基准，全天取个人时区截止日 23:59。改期或改区通过触发器标记重算，查询时即时投影。无截止日暂停相对提醒。固定提醒按个人时区转换成 Unix 秒，改期或改区仍对应同一瞬间。取消移除定义，关闭只处理本次通知。界面延后 10 分钟，接口允许 1 至 10080 分钟。
- Go reminders.Service 启动即执行，随后每 20 秒检查。每轮最多重算 512 条、处理到期 512 条。pending → processing → sent 的领取与站内入箱共用一个本地事务，失败回滚，下轮重试。超过 24 小时记为 failed 并显示原因。已取消或生命周期暂停为 cancelled。恢复后仅未投递、未移除且具备时间条件的提醒恢复排队。
- 改期后按最新计算时间展示和排序。夏令时缺失时刻产生的失败提醒若已随任务暂停，SetTimezone 在改区事务内将其置为可恢复状态，任务恢复时重新计算。用户已关闭、延后或取消的提醒不参与此修正。
- 规则和提醒读取均核对任务数据实例。全局轮询先校验实例，再处理横幅、浏览器通知与去重。提醒中心读取失败时清除过期操作。点击提醒时重新读取任务并通过原草稿队列合并，避免直接打开旧缓存。
- 旧 records.remind 仍按原渠道配置投递，旧队列保留原 10 分钟补入和 30 分钟有效期。新增提醒不会自动调用该渠道。sent 仅代表站内消息已保存，跨标签页、操作系统和外部通知无法保证严格一次。
- 页面可见时每 20 秒检查未读，恢复可见、聚焦和联网时重新检查。提醒中心按需读取完整列表。按数据实例、提醒 ID、发送时间在浏览器尽力去重。系统通知需安全上下文、浏览器支持构造通知、用户授权并主动启用。拒绝后通过站点设置修改。普通 HTTP 局域网和不支持构造通知的移动浏览器仍可查看站内消息。
- 页面关闭或挂起时不能保证弹出通知。后台推送需要 HTTPS、Service Worker、用户订阅和服务端推送支持，或另行接入 Android 原生通知桥接与权限管理。Service Worker 自身无法保证定时唤醒。上述扩展均未启用。

## 后续阶段设计，尚未交付

| 领域 | 预定方案 |
|---|---|
| 接口 | 在现有 Guard 后扩展专注与习惯接口，复用配对和写入去重机制。 |
| 专注 | focus_sessions 记录开始、继续、累计、结束、关联任务和版本，限制单一活动会话。有效专注时长由会话汇总，休息不计入。 |
| 习惯 | 复用 kind=habit 身份，habit_meta 记录目标和星期，habit_entries 保存逐次打卡。旧 checks 迁移为有效记录，保留兼容投影。 |
| 前端 | 新增多种视图时共享任务实体，各查询仅保存有序 ID。更新后使关联查询失效。 |
| 复盘与 AI | 旧 metrics 沿用计划日，新统计按真实完成日期。归档保留历史贡献，删除、未来预览和未知完成日不计入分日趋势。模型使用 assistant 的配置和 modelapi。先本地解析，AI 输出结构化预览，经权限、时间冲突及版本校验再由任务服务执行。模型不生成统计值。 |
