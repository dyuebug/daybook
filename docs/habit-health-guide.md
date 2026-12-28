# 日序 · 习惯与健康使用及验收指南

适用于任务迁移 v9。阶段 6、7 在 `ed15975` 上继续开发，新增报告、导出及停服备份工具。第 2、3、8 节保留此前审查记录，本轮文件和验证结果见[开发进度](habit-health-progress.md)。升级前先阅读第 4、5 节。**用药提醒只在站内提示，先安排可靠的替代提醒。** 页面关闭、设备休眠、断网或跨日时无法保证提示，前一天的用药提醒不会补发。

## 1. 已完成功能与使用方式

从电脑侧栏或手机底栏进入「习惯与健康」。检查设置中的个人时区。习惯和测量日期按该时区确定，浏览器本地日期可能不同。

| 页面 | 操作及核对方法 |
| --- | --- |
| `#habit` 习惯 | 点右上角加号设置名称、分类、目标、单位、单次量、日期及频率。按卡片快捷打卡，点方格回看或补录。详情可修改单笔、撤销、调整排期、暂停、归档和管理关联。取消当天记录会撤销当天全部手动事件。 |
| `#health` 健康 | 切换指标、快速记录，也可同日测量多次。选择时间范围，查看日合计或逐次测量、最近值、变化和平均。历史列表可编辑、删除和撤销删除。隐藏卡片保留记录。饮水目标与旧设置共用，只在电脑本机修改。 |
| `#habit-stats` 统计 | 选择八种周期或自定义区间，查看总体、单项、分类、每日贡献、星期分布、健康与心情趋势。用周报、月报旁的箭头查看历史，点导出生成 CSV 或 JSON。 |
| `#streak` 连续 | 切换周、月、年和单项或全部。点月份放大。翻页只改变日历，当前、最长、累计统计截至个人时区的今天。 |
| `#awards` 和 `#habit-notices` | 查看首次、连续、累计和全勤勋章及待完成提醒。角标合计未读待完成项和未读勋章。标为已读不会代替打卡。 |

### 今日卡片、心情和计时

打开 `/#habit`。顶部显示个人时区的日期、已完成和剩余项、完成率及健康概览。点指标可记一笔或管理当天测量。每张卡片右上角可快速打卡，底部显示当前进度。热力图从左到右按周排列，描边标出所选日。点方格可查看或补录，点标题可改用更大的月历。历史日期可点“回到今天”。

- **记心情**。在今日首页点表情即新增一笔。五档从左到右为很差、低落、一般、不错、很好。点左侧心情文字可修改当日分数或备注。在 `/#health` 点“记心情”可调整日期、时间并填写备注，点心情行查看趋势、历史及目标设置。当天多笔均保留，概览显示最近一笔。隐藏后可从“更多指标与设置”找回。
- **计时**。在今天有计划、以秒、分钟或小时计量的时长习惯，或按时长累计的关联运动卡片上点“计时”。可以暂停、继续，点“结束”核对用时后再保存。点“放弃”后需再次确认。每个浏览器对同一服务保留一份活动计时，刷新后可继续。已开始的计时跨过午夜仍归开始日，过期计划需联网更新才能新开计时。
- **记录精度**。计时按完整秒换算，日目标四舍五入至三位小数，周目标取完整单位。换算结果为零时请继续计时。关联运动只存一份健康测量，修改或删除这笔测量即可更新习惯进度。

### 联动与统计口径

1. 在习惯详情选择「关联健康指标」，检查生效日。默认次日，周计划默认下周一。需要今天开始时，选择符合排期且没有手动记录冲突的日期。解除关联从指定日停止，不能覆盖已有打卡，旧测量保留。
2. 喝水按 mL 累计，单次 250 mL。运动按分钟累计，单位需与指标匹配。称重和量血压选「存在性」模式，有一条有效测量即贡献一次，同日再测不增加次数。距离和消耗是运动的附属字段，删除时会影响整笔运动。
3. 关联期间从任一页面写入同一笔健康测量，编辑、跨日移动和撤销均按原件重算关联进度，不能再追加独立手动事件。睡眠按起止瞬间的实际分钟数计算，记在醒来日，重叠区间会被拒绝。
4. 首页达标率为达标项数除以计划项数。统计完成度为各计划期封顶进度的平均数。例如一项完成、一项完成一半，达标率为 50%，完成度为 75%。没有计划时显示空值。限制和戒除需明确记录且不超上限，未记录不能当成零。
5. 周一开始计周。一般区间按首个有效计划日归属整周，今天看板显示本周进度。日格只显示当日贡献。周布尔目标每天至多一次，周数量目标按数量累加。非计划日、暂停和跳过不打断连续，未结束的周期不提前判失败，首尾过渡周单列。全部习惯按全勤日计算，完整周目标仅在周日参加全勤。
6. 目标按当日有效版本读取。当天已有记录时通常次日切换，涉及周目标时从之后的周一切换。若改时区造成较晚日期已有记录，保护期也会相应延长。历史只有日期的记录仍保留其日期，不用更新时间补造发生时刻。

### 接口与重试

浏览器统一使用同源 `/api/`，分离部署通过前端进程设置后端端口。常用读取包括 `GET /api/info`、`GET /api/tasks/habits?view=home&compact=1`、`GET /api/health?view=summary&metric=water`、`GET /api/tasks/habit-report` 和 `GET /api/tasks/awards`。写入习惯、健康与已读状态时，对相应资源发 POST。请求带 `X-Daybook: 1`，共享端还需配对授权。新写入带库标识 `instance` 和唯一 `requestId`，修改时提供对应版本。

遇到响应丢失，使用原内容和原请求号重试。已保存但读取失败时只重读。409 时重新读取并核对，避免覆盖其他设备的修改。详细请求示例和兼容入口见[接口说明](habit-health-api.md)。

### 周报、月报与本机导出

在「习惯与健康 → 统计」点周报或月报回到当前周期。周期以个人时区为准，一周从周一开始。报告由服务端按最新原件计算，历史补录会改变往期结果。当前周期截至今天，比较对象是完整上一周或上一月。差值以百分点表示，任一期无计划时不显示差值。达标率只计全部达标的计划期，完成度也计入部分进度。星期分布按每天各项贡献汇总，周目标只在周期统计中按整周结算。

健康趋势和心情共用报告起止日。饮水等累计指标显示记录日合计，测量类和心情曲线显示当日平均。心情最近值取最后一笔，均值取区间内全部原件。点图上日期查看数值。隐藏指标不会出现在趋势和导出选项中。

1. 等待各设备同步完成，选择时间段，自定义日期需先点查询。统计、趋势与预览需要连接个人服务。
2. 点「导出」，选择 CSV 或 JSON。默认只导出习惯统计，含习惯名和分类。按需勾选手动事件、选择一个健康指标（含心情）及附带备注。手动事件含旧日汇总和设总量校正，不能把各行直接相加。关联习惯的测量原件在健康明细中，只出现一次。
3. 点「预览报告」核对日期、笔数和备注范围，再点「确认下载」。修改选项或报告刷新需重新预览。文件保存在浏览器本机，未加密。CSV 对可能识别为公式的文本加单引号，JSON 保留原文。一次最多 367 天，明细合计最多 10,000 笔，超出时拆分区间或分项导出。导出文件仅供查阅和分析，整库恢复使用第 5 节的备份。

## 2. 审查发现与修复

按可能造成的数据错误或操作影响排序。以下均在本轮修复，未增加业务功能或改变统计公式。

| 级别 | 复现现象 | 修复与验证 |
| --- | --- | --- |
| 高 | 戒烟已确认 0，只改备注会提交 1，达标变失败 | 表单保留零，按确认操作提交。浏览器回读仍为 0，备注更新、撤销生效。 |
| 高 | 旧体重只有 21:00，随后补录当日 08:00，最近值和变化方向出错 | 历史、概览、趋势及首页统一排序。实测 66 kg 和 60 kg 的最近值为 66，变化为 +6。夏令时重复小时按已知瞬间排序。 |
| 高 | 详情和表单一起跨越 980px 断点，两个监听器同时回退，可能跳出页面 | 使用同一历史栈逐层回退。实测 320→1024→320 后路由和输入保留，返回依次关闭表单和详情。 |
| 中 | 限制、戒除习惯重复确认 0，撤销一次仍显示已记录 | 同日重复确认复用有效事件，可更新备注。Go 验证不同请求号多次确认和一次撤销。 |
| 中 | 距离或消耗抽屉包含没有填写该字段的运动，存在误删风险 | 历史查询与趋势统一过滤缺失字段。只填运动、只加距离、只加消耗三笔测试中各抽屉只显示相应记录。 |
| 中 | 周目标切到每日小数目标，在生效前快捷打卡使用新小数步长导致拒绝 | 后端按当日目标校验并返回 `day.step`，不兼容时回退为 1。卡片、表单和关联入口一致。 |
| 中 | 饮水上限或区间能保存，显示时仍按下限 | 后端拒绝冲突配置，回读目标和版本未变。 |
| 中 | 跨分钟打开测量表单仍用旧首页时刻 | 采用本次健康读取返回的个人时区 `clock`。 |
| 低 | 周时长写成“次”，达标周未打卡日期的月历标签也显示达标 | 按当日有效单位展示，月历和热力图共享每日状态标签。75 分钟的记录日显示本周贡献，空白日显示未记录。 |
| 低 | 整站脚本要求收起的侧栏按钮可见，README 仍写 v8 | 同时检查选中节点存在和页面内容可见，更新升级入口。 |

### 数据库和工程检查

- SQLite 使用 WAL、5 秒 busy timeout 和每个连接池最多一个打开连接。健康写入、受影响日期的习惯汇总与请求回执在同一事务内。单进程内仍可能排队，不要同时启动两个后端写同一目录。
- 批量读取习惯、目标、暂停、事件汇总和卡片。没有发现首页按每张卡单发 HTTP 或单发历史 SQL 的情况。卡片最后事件和 BMI 等含相关子查询。关联写入按指标复用日数据，仍需逐个更新受影响习惯，排期调整也会按关联区间重读。抽查查询计划命中 `habit_events_day`、`habit_health_metric`、`by_date` 和健康明细主键。
- 手动事件按 ID 重放，关联记录按健康原件和有效期计算。正数投影写入 `habit_entries`，旧版标记写入 `checks`，零与跳过单独读取。原始数据支持按日重算，未提供一键修复整库的命令。勋章在日期、规则或习惯版本变化后读取时重算，失效再获得沿用同一行。
- 对照基线未引入新框架或依赖。账本兼容删除增加记录类型保护，日历订阅、外发提醒和 AI 复盘过滤习惯及健康信息。未见生产页面依赖模拟数据或写死本机 API 地址。页面复用现有导航、主题和事件清理机制。习惯控制器仍集中处理表单、重试及导航，后续修改应保留这些交互回归。

## 3. 新增和修改文件清单

相对 `41918fa` 共 111 个文件，新增 59 个、修改 52 个。**粗体**标出本轮审查新增的指南及修改的 21 个文件。表格按目录列出文件名，包含测试、文档和本地资源，不包含临时数据库或构建产物。

| 目录 | 新增 | 修改 |
| --- | --- | --- |
| `.` | — | **`README.md`** |
| `backend` | `habit_health_test.go` | `routes.go`、`routes_test.go`、`server.go`、`tasks_compat_test.go` |
| `backend/internal/finance` | — | `compat.go` |
| `backend/internal/ical` | — | `feed.go` |
| `backend/internal/records` | `health.go`、**`health_http.go`**、`health_legacy.go`、**`health_summary.go`**、**`health_summary_test.go`**、**`health_test.go`**、`medicine_test.go` | `http.go`、`query.go`、`record.go`、`write.go` |
| `backend/internal/reminders` | — | `efficiency_test.go`、`qq_assistant_test.go`、`scheduler.go`、`scheduler_test.go`、`settings.go`、`settings_test.go` |
| `backend/internal/storage` | `habit_achievements_test.go`、`habit_health_test.go` | **`sqlite.go`**、`tasks_test.go` |
| `backend/internal/storage/migrations` | `010_record_habit_health.sql`、`011_record_habit_achievements.sql` | — |
| `backend/internal/tasks` | `habit_achievements.go`、`habit_achievements_http.go`、`habit_achievements_test.go`、**`habit_events.go`**、**`habit_events_test.go`**、`habit_health.go`、`habit_health_projection_test.go`、`habit_health_test.go`、**`habit_home.go`**、**`habit_home_test.go`**、`habit_report.go`、`habit_report_data.go`、`habit_report_test.go`、`habit_scoring_test.go`、`medicine.go` | `ai_review.go`、`ai_review_test.go`、`ai_source.go`、`alert_http.go`、`habit.go`、`habit_alerts.go`、`habit_http.go`、**`habit_stats.go`**、`habit_test.go`、`habit_write.go`、`http.go`、`insight_habits.go` |
| `docs` | `habit-health-api.md`、`habit-health-refactor-plan.md`、**`habit-health-guide.md`** | `notifications.md` |
| `frontend` | `habit-192.png`、`habit-512.png`、`habit.webmanifest` | `index.html` |
| `frontend/app` | — | `main.js`、`navigation.js`、`responsive.css`、`shell.js` |
| `frontend/pages/habit-report` | `awards.js`、`calendar.js`、`nav.js`、`page.js`、`report.css`、`summary.js` | — |
| `frontend/pages/health` | `forms.js`、`health.css`、`page.js`、`trend.js`、`view.js` | — |
| `frontend/pages/records` | — | `editor.js`、`list.js` |
| `frontend/pages/settings` | — | `settings.js` |
| `frontend/pages/stats` | — | `statistics.js` |
| `frontend/pages/tasks` | **`habit-heatmap.js`**、`habit-hills.svg`、`habit-home.css`、**`habit-home.js`**、`habit-links.css`、`habit-links.js`、`habit-measurements.css`、**`habit-measurements.js`**、`habits-form.css` | `efficiency.js`、**`habits-form.js`**、**`habits-view.js`**、`habits.css`、**`habits.js`**、**`layers.js`**、`notices.js`、`tasks.css` |
| `frontend/shared` | `habit-layers.js`、`health-sync.js` | `api.js`、`state.js` |
| `tools` | **`habit-home-smoke.cjs`**、**`habit-mobile-smoke.cjs`**、`habit-report-smoke.cjs`、`health-integration-smoke.cjs` | **`smoke.cjs`** |

## 4. 数据库升级步骤

1. 记录旧程序版本、实际启动参数和工作目录。未指定 `-data` 时使用启动目录下的 `data/daybook.db`。确认路径中已有预期的数据库，避免因目录选错而打开空库。停用所有写入该库的进程，按第 5 节备份。
2. 先在禁止外发的隔离环境中用备份的工作副本试升级。不要让副本连接真实通知渠道。核对旧习惯数、按日期的打卡数量和备注、各类测量及用药状态。确保有足够空间存放备份和 SQLite 临时文件。
3. 同步更新后端和完整的 `frontend/`，或更换已内嵌新版资源的单程序。启动一个后端，明确给出 `-data`。首次打开自动执行缺少的迁移。无需手动执行 SQL。遇到版本断档、高于程序支持的版本或缺失必要结构时，停止升级并保留日志和目录。
4. 以 `task_migrations` 为准，迁移文件编号与任务版本不同。检查通过后才切换正式服务。首次启动后还要重启一次，确认页面的旧记录与版本行稳定。

| 任务版本 | 自动操作 |
| --- | --- |
| v8 · `010_record_habit_health.sql` | 保留 `records` 和 ID，扩展习惯配置、历史目标和暂停信息。每条旧 `habit_entries` 回填一条 `legacy_daily`，不重复导入 v7 已处理的 `checks`。旧用药、饮水、体重和运动按原 ID 补齐 `health_details`。创建索引、触发器和关联约束，校验回填后写入版本。 |
| v9 · `011_record_habit_achievements.sql` | 创建勋章、唯一约束及待完成已读表。旧库首次开放服务前另起事务回算历史勋章，历史成就不重复通知。回算失败会保留 `legacy` 标记供下次启动重试。 |

迁移校验和对应的任务版本写入有事务保护。程序启动还包括其他独立初始化，启动报错后应先核对实际版本。不要改 `PRAGMA user_version` 或手工补版本行。

用 SQLite 工具以只读方式打开停服后的升级副本，核对前两项分别返回 `ok` 和零行，版本连续至 9。最后两项应无重复。另将旧库的 `habit_entries` 条数与新库 `legacy_daily` 条数对照，并抽查旧记录 ID、日期、时分和数值。

```sql
PRAGMA integrity_check;
PRAGMA foreign_key_check;
SELECT version FROM task_migrations ORDER BY version;
SELECT count(*) FROM habit_events WHERE action = 'legacy_daily';
SELECT record_id, date, count(*) FROM habit_events
  WHERE action = 'legacy_daily' GROUP BY record_id, date HAVING count(*) > 1;
SELECT record_id, code, count(*) FROM habit_achievements
  GROUP BY record_id, code HAVING count(*) > 1;
```

## 5. 停服备份和恢复

**备份整个数据目录。** 包括数据库、存在的 `daybook.db-wal` 和 `daybook.db-shm`、附件及配置。另存匹配的程序、前端和启动参数。目录中含个人记录和授权信息，限制访问，避免上传。Windows 上的渠道凭据依赖当前账户的 DPAPI，换账户或电脑后可能需要重新配置。

### 推荐使用项目内置工具

**先核对每台设备的待同步队列及计时草稿，再关闭页面、停止所有写库进程。** 工具不会代为停服。整目录快照保留实例号和配对信息，浏览器队列、计时草稿不在其中。切换回旧快照前，应隔离旧客户端并单独保全未同步记录，避免旧队列误写到恢复库。

在项目根目录使用 PowerShell。将路径替换为实际位置，父目录须存在，备份和恢复目标必须是源目录以外的全新路径。每条命令成功后再执行下一条。

```powershell
go run ./cmd/daybook-backup create -data 'D:\Daybook\data' -backup 'E:\Backups\daybook-v9-01'
go run ./cmd/daybook-backup verify -backup 'E:\Backups\daybook-v9-01'
go run ./cmd/daybook-backup restore -backup 'E:\Backups\daybook-v9-01' -data 'D:\Daybook\restore-check-01'
```

工具支持任务版本 v7 至 v9。备份目录含 `manifest.json` 与 `data/`，都是明文。仅使用可信本地来源，限制访问并另行加密保存。SHA-256 用于核对文件内容，不能证明来源。工具拒绝覆盖、源目录内嵌目标及数据树中的链接和特殊文件。SQLite 校验只打开临时工作副本，检查完整性、外键、迁移序列、配对配置及业务摘要。请为整目录和校验副本预留空间。

恢复后先在禁止外发的隔离环境使用匹配版本程序和新的 `-data` 目录，检查第 4 节的 SQL、原始记录、周月报、勋章已读状态和附件。对演练副本试写并重启验证。正式切换时另取干净恢复目录，不将演练写入带入生产。若任一步失败，保留原库和原快照，核对路径、权限和磁盘空间后改用新的空闲路径重试。

### 旧版未带清单的目录副本

以下为手动复制方式，适用于旧式整目录快照。不能把旧目录直接交给要求清单的 `verify` 或 `restore`。先停服，目标父目录应存在，保留一份不启动、不修改的原始快照。

```powershell
function Copy-DaybookSnapshot([string]$Source, [string]$Destination) {
    $ErrorActionPreference = 'Stop'
    $root = (Get-Item -LiteralPath $Source).FullName.TrimEnd('\')
    $target = [IO.Path]::GetFullPath($Destination).TrimEnd('\')
    if (!(Test-Path -LiteralPath (Join-Path $root 'daybook.db') -PathType Leaf)) { throw '源目录没有 daybook.db' }
    if ((Test-Path -LiteralPath $target) -or $target.StartsWith($root + '\', [StringComparison]::OrdinalIgnoreCase)) {
        throw '请使用源目录之外、尚不存在的目标目录'
    }
    Copy-Item -LiteralPath $root -Destination $target -Recurse -Force
    Get-ChildItem -LiteralPath $root -Recurse -File -Force | ForEach-Object {
        $copy = Join-Path $target $_.FullName.Substring($root.Length + 1)
        if ((Get-FileHash -LiteralPath $_.FullName).Hash -ne (Get-FileHash -LiteralPath $copy).Hash) {
            throw "校验失败 $copy"
        }
    }
}
Copy-DaybookSnapshot 'D:\Daybook\data' 'E:\Backups\daybook-before-v9'
```

**回退会缺少快照之后的写入。** 停服后另行封存故障目录和升级期间新增的数据。将升级前快照复制到全新目录，在隔离环境用配套旧程序打开恢复副本。以下示例在定义了上面函数的 PowerShell 中运行。

```powershell
Copy-DaybookSnapshot 'E:\Backups\daybook-before-v9' 'D:\Daybook\restored-v7'
& 'D:\Daybook-old\daybook.exe' -data 'D:\Daybook\restored-v7'
```

核对记录、配置、附件和未同步增量再决定切换。禁止用旧程序强开 v9、删除表、改低版本号、覆盖唯一副本或单独拼接不同快照中的 WAL 文件。

## 6. 分别启动前后端

使用 Go 1.24 或兼容版本，在仓库根目录打开两个 PowerShell 终端。以下开发示例使用独立目录。若目录已存在，会打开并按需升级其中的库，请先核对路径。

后端终端运行

```powershell
go run -buildvcs=false ./cmd/backend -port 9001 -data .\artifacts\habit-dev
```

前端终端运行

```powershell
go run -buildvcs=false ./cmd/frontend -port 9000 -api-port 9001
```

电脑访问 `http://127.0.0.1:9000/#habit` 或 `http://127.0.0.1:9000/#health`。浏览器访问同源 `/api/`，前端转发至后台。更换 9001 时同步调整 `-api-port`。直接访问后端根路径返回 404 属正常现象。分离版要完整发布前端目录。单程序需重新编译才能带入静态资源变更。

## 7. 手机局域网访问

建议在可信局域网用单程序提供 HTTPS 页面和配对 API。先停止同库的分离版服务，准备手机信任的证书和配套私钥。示例使用独立开发目录，请替换为电脑实际的局域网 IP、证书和数据路径。构建时选择未占用的输出位置。

```powershell
go build -buildvcs=false -o .\daybook.exe .
.\daybook.exe -data .\artifacts\habit-dev -share "192.168.1.20:8443" -cert ".\server.crt" -key ".\server.key"
```

1. 仅允许可信网络访问共享端口。电脑打开启动日志里的本机地址，在设置中复制配对码。
2. 手机连到同一网络，访问 `https://证书对应的主机名:8443/#habit`。主机名应解析到电脑 IP。直接使用 IP 时证书也必须包含该 IP。遇到证书错误先解决信任和名称问题。
3. 输入配对码。配对后可读写个人记录，请妥善保管手机。换机时断开配对，遗失设备时在电脑端重置配对码。浏览器支持时可从菜单添加到主屏幕，独立启动仍需服务在线。
4. 分离部署的共享后端只提供配对 API 和日历。自建 HTTPS 前端需在站点根目录发布页面，把 `/api/` 和 `/calendar/` 转发到共享 HTTPS 监听地址，保留 Host 和 Origin。不要暴露本机管理端口，包括默认的 8765、8766 和上面的开发端口。

## 8. 测试结果和证据

本轮测试只使用内存库、测试临时目录和 `artifacts/habit-review-1798437392057` 下的隔离程序及副本。没有打开或清理 `data/` 下的真实数据库。各日志保存在审查临时目录，专项脚本另有截图目录。

- `go test ./...`、`go test -count=1 ./...` 和 `go vet ./...` 通过。另有 `-race` 检查覆盖 tasks、records、reminders、backend 和 storage，通过。
- `node --test tools/*.test.mjs` 27 个文件、135 项全部通过。整站浏览器 smoke 的单程序、分离部署都退出 0，涵盖原页面及任务 CRUD、通知 mock、账本、搜索、统计。
- 最终内嵌版的 `tools/habit-home-smoke.cjs`、`tools/habit-mobile-smoke.cjs`、`tools/habit-report-smoke.cjs` 和 `tools/health-integration-smoke.cjs` 均通过。覆盖打卡重试、零目标、布尔去重、数量、补录、修改撤销、跨年、连续断开、勋章重新获得、跨午夜睡眠、跨标签页联动及冲突恢复。两种部署运行的整站脚本是 `tools/smoke.cjs`。
- 本机 Edge 通过 Playwright 模拟触摸。六个页面各测浅色和深色，尺寸为 320×568、360×800、375×812、390×844、412×915、430×932、768×1024、1440×900，共 96 组。检查了横向溢出、移动端滚动到底、切换视口和主题时不额外请求。还验证了表单缩短视口、逐层返回、清理菜单、manifest 和空 Cache Storage。截图目录为 `artifacts/mobile-after-f7oqon`，抽查了 `habit-320-light.png`、`health-390-dark.png` 和 `streak-360-light.png`。
- 用基线程序创建 v7 临时库，备份并还原到新目录，再用最终构建连续启动三次。旧 ID 和数值保持，旧 21:00 的 66 kg 与后补 08:00 的 60 kg 按时间倒序展示，最近值 66，变化 +6。每次版本连续为 1–9，完整性为 ok，外键检查零行。事件、健康明细、勋章计数稳定为 1、2、2。旧版能重开升级前备份。第 5 节复制函数另在临时副本验证了哈希校验及目标目录保护。
- 四个专项库的完整性和外键检查通过，未检出同日重复有效零确认或重复勋章。健康概览、习惯首页、勋章和统计接口在两种部署中都返回 200 和 `Cache-Control: no-store`。抽查索引结果见第 2 节。

审查临时目录中，`go-count-final.log`、`go-race-final.log`、`node-final.log` 记录代码测试，`upgrade-final.log`、`probe-final.log` 记录升级和接口核对，`smoke-final.log`、`split-final.log` 及四个 `*-smoke-final.log` 记录浏览器结果。临时证据不随源码分发。通知渠道使用模拟服务，未测试真实投递，也未逐项运行其他模块的独立专项脚本。

## 9. 尚未解决的限制

- 未使用真实个人历史库，未验证 Android 真机、WebView、实际局域网 HTTPS、手机输入法或屏幕阅读器。需要在目标设备复验系统返回、安全区、键盘和安装体验。
- PWA 支持公开静态资源离线启动。详细健康历史、趋势、目标和关联设置仍需连接个人服务。下节说明离线记录范围。
- 旧兼容 `/api/save`、`/api/check` 没有新式 `requestId` 回执保证。新页面使用带实例和请求号的接口。修复可阻止新的重复零确认，未自动清理旧版已保存的重复事件。若撤销后仍有标记，请先检查当天所有原始记录。
- 有些旧测量缺少时区，有些手工事件只有日期，原始瞬间无法还原。同日同指标有已知偏移时，旧时分借此排序，不回写推测值。历史目标有版本，单次步长只保留现行值，遇到不兼容的历史目标会回退为 1。
- 前端固定使用站点根路径下的 `/api/`。后端端口可配，任意 URL 前缀未提供配置项。SQLite 每个池最多打开一个连接，长查询可能让其他操作排队。未用超大个人历史库测量极端耗时。

### 离线打卡和待同步记录

先在可信设备上联网打开 `/#habit` 或 `/#health`，等首页和静态资源加载完成。断网刷新要求支持 Service Worker 的安全上下文，例如可信 HTTPS 或电脑回环地址。手机使用普通局域网 HTTP 时请保留已打开的页面，无法保证断网刷新。

断网后可在已加载页面新增或修改记录。显示“待同步”说明原包已经保存在本机。统计只显示服务已确认的数值。离线重开时可查看待同步操作，并按卡片标出的日期继续快捷打卡。需要完整测量值的项目请在已加载的表单中填写。跨日请先核对日期。

恢复网络后保持页面打开，或稍后联网重新打开同一站点。可点“立即同步”。若显示版本冲突，请先核对服务端原件和本地操作。确认后逐笔选择“放弃本地操作”，需要保留的变更再按当前版本重新录入。放弃不会修改服务端。配对失效后重新连接原服务才能继续。

离线重开时，已加载过心情入口的设备可继续点表情。已保存的快捷卡片支持计时，正在计时的草稿也能继续。结束并确认保存后，计时和心情都进入同一待同步队列。若提示“请核对保存结果”，请先核对待同步列表和原件，再用原计时重试。

本机浏览器可能保存卡片名称、确认量、计时草稿及未同步的测量和备注。浏览器关闭期间没有持续同步保证。清除站点数据、卸载、隐私模式结束或浏览器回收存储可能丢失草稿或未同步记录。服务端备份不包含浏览器队列和草稿，切换站点或恢复备份前先处理计时并核对队列已空。

## 10. 手动验收清单

建议使用已备份且与生产隔离的授权副本。每项操作后重新读取历史列表，确认保存到权威原件，不以提示文案单独判定成功。

- [ ] 首页核对问候、完成率、剩余项、健康概览、独立卡片和当日进度。分别打一次、撤销一次，在不刷新页面情况下检查卡片、热力图与总计同步。
- [ ] 对饮水加 250 mL，确认测量原件、今日累计和关联习惯只加一次。同请求重放不产生重复。编辑数量和日期、撤销并恢复，查看历史值。
- [ ] 为运动关联分钟指标，新增带距离或消耗的运动。逐项检查抽屉只列有对应字段的记录。编辑、删去、恢复一次运动后核对健康趋势和习惯进度。
- [ ] 对称重和血压检查同日多笔测量只按存在性贡献一次。更新、删除、撤销一笔并做历史补录，确认每个有效期内对应关联重算。解除关联后新测量不再推进该习惯，原测量仍保留。

**统计和历史**

- [ ] 试正向数量、布尔重复打卡、限制目标和戒除目标的零确认。确认零、只改备注、重复原请求和撤销分别按预期工作。对每日、每周 N 次和每周时长检查单位、目标进度以及非计划日。
- [ ] 检查跨月、跨年补录、漏一天后的连续断开、跳过日、暂停日、习惯开始和结束边界。睡眠从夜间跨过午夜到早晨，确认记入醒来日且时长正确。切换个人时区后核对日期。
- [ ] 修改目标并检查生效边界及旧目标保留情况。验证连续、累计及全勤勋章的获得日、断开后的失效/重新达成和 ID 稳定。重复刷新不应新增重复勋章。分别标记提醒已读并重开页面确认。

**异常、设备和兼容性**

- [ ] 断网或制造版本冲突，确认错误可见、未发送覆盖请求，联网后先读取再继续。不要对真实记录反复尝试旧兼容接口。
- [ ] 在安卓浏览器检查软键盘中的表单、抽屉关闭和系统返回，验证 320px 起宽度没有横向溢出，末项不被底栏盖住。检查浅深主题对比度。
- [ ] 使用可信 HTTPS 和隔离副本测试配对、重置配对、主屏入口和手机同步。检查静态缓存中没有 API 响应和授权请求。
- [ ] 关联饮水后在线加 250 mL，断网再加 250 mL，刷新后仍见一笔待同步。联网后核对两条原件合计 500 mL。重放第二笔原包仍为 500 mL。
- [ ] 回归检查待办、账本、日历、订阅、设置、提醒、笔记和其他原有页面。确认全库备份可读取，保留原快照与恢复测试证据。
