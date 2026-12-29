# Phase 01 功能验收矩阵

2026-12-29（北京时间） · 首轮审查与修复后复审 · 分支 `daybook-3-upgrade` · HEAD `f283fc420198c34b92bd0b65dc6f1848a64c01d1` · 开始时无暂存、未暂存或新增文件。结论针对本轮未提交工作区，范围与运行证据见[审查索引](README.md)。

依据用户 Phase 01 八组要求与 01.01–01.06，按可验证行为拆分。每行继承组内实现、前端入口、后端接口、持久化与依赖。测试名对应[测试执行报告](Phase-01-测试执行报告.md)，问题列为 PH01-BUG 尾号，详见[台账](Phase-01-问题与修复记录.md)。X04、X06 验收目标为实测旧行为和登记决策，不能外推为旧协议已升级。无新增诊断页面的需求。

## F 财务调度

实现位于 `backend/internal/finance/planning.go`，入口为本机诊断，接口为 /api/system/jobs。存储使用finance_schedule_runs、流水与分录，依赖 finance、jobs。

|编号|名称|原始要求|验收条件与观察结果|实际证据|结果|问题|
|---|---|---|---|---|---|---|
|F01|调度节奏|启动执行并保持20秒周期|Scheduler 保留启动调用与 ticker，模拟跨20秒运行|TestSchedulerRollbackRecoveryAndReplay|VERIFIED|007|
|F02|执行时间|记录最近执行时间|lastRun 等于注入时钟|TestSchedulerRollbackRecoveryAndReplay|VERIFIED|—|
|F03|成功时间|记录最近成功时间|失败不写，恢复时等于时钟|TestSchedulerRollbackRecoveryAndReplay|VERIFIED|—|
|F04|失败时间|记录最近失败时间|恢复后保留失败时刻|TestSchedulerRollbackRecoveryAndReplay|VERIFIED|—|
|F05|连续失败|计数与当前状态一致|注入两次事务失败，failed 计数1和2|TestSchedulerRollbackRecoveryAndReplay|VERIFIED|—|
|F06|错误脱敏|不记金额商户和原文|快照仅 INTERNAL，无触发器私有标记|TestSchedulerRollbackRecoveryAndReplay、TestSystemDiagnostics|VERIFIED|—|
|F07|恢复|恢复正常清除错误|下一次 ok，计数归零，类别清空|TestSchedulerRollbackRecoveryAndReplay|VERIFIED|—|
|F08|服务停止|取消后不启动下一轮|已取消及等待连接时均退出，stopped 为真|TestSchedulerCancelBlockedReadiness、TestSchedulerCancelWhileWaiting|VERIFIED|007|
|F09|就绪|不可用不得伪报成功|未初始化 idle，查询失败 failed|TestSchedulerReadinessFailure|VERIFIED|—|
|F10|过账原子性|失败不留半笔数据|强制登记失败，两表均0，恢复后各1|TestSchedulerRollbackRecoveryAndReplay|VERIFIED|—|
|F11|同日去重|同一计划同日不重复|两路并发及重开再跑，流水、分录、到期各1且金额和关联一致|TestSchedulerConcurrentReplayAfterReopen|VERIFIED|—|

## J 独立后台作业

实现位于 `backend/internal/jobs/jobs.go`，入口为本机诊断，接口为 /api/system/jobs。存储使用进程内存，依赖 backend/server.go。

|编号|名称|原始要求|验收条件与观察结果|实际证据|结果|问题|
|---|---|---|---|---|---|---|
|J01|进程隔离|轻量注册与快照|每本机 App 单独六项，竞态读取无报告|TestConcurrentSnapshot、TestSystemDiagnostics|VERIFIED|—|
|J02|普通提醒|沿用独立投递策略|reminders/scheduler.go 取消后已派发1，排队1|TestRunStopsBeforeNextDelivery、TestDispatch|VERIFIED|008|
|J03|日历提醒|独立调度并退出|reminders/calendar.go 与普通队列分别终止，校验日历投递|TestRunStopsBeforeNextDelivery、Go 日历投递组|VERIFIED|—|
|J04|财务注册|注册失败可见|注入失败后 jobs 与 status 一致|TestSystemDiagnostics|VERIFIED|—|
|J05|知识自动备份|仅真实尝试更新|knowledge/backup_service.go 关闭不覆盖，策略错误及恢复可区分|TestBackupStatusOnlyOnAttempt|VERIFIED|—|
|J06|微信连接|恢复失败及重连状态可信|assistant/wechat.go 无配置、读取失败、重新监听区分|TestWechatRestoreReadFailure、TestWechatReceiverRestartIdle|VERIFIED|006|
|J07|微信消息|进度、业务与发送失败可观察|assistant/inbox.go 单独游标恢复不误消业务失败，重投只1条|TestWechatCursorRetry、TestWechatSessionWriteFailure|VERIFIED|006|
|J08|微信停止|等待接收退出|模拟阻塞接收，释放前停止不返回|TestWechatStopJoinsReceiver|VERIFIED|009|

## D 诊断与错误

实现位于 `backend/system.go`，入口为本机HTTP，接口为 /api/system/。存储使用内存快照，依赖 webapi.Guard、internal/apierror。

|编号|名称|原始要求|验收条件与观察结果|实际证据|结果|问题|
|---|---|---|---|---|---|---|
|D01|状态|主池与失败数只读|status 在唯一连接占用时仍可读 inUse=1|TestSystemMethodsAndBusyPool|VERIFIED|—|
|D02|作业|返回六项且禁止缓存|jobs 返回6项和 no-store|TestSystemDiagnostics|VERIFIED|—|
|D03|版本|真实构建元数据|version 对照四程序和清单|test-release.ps1|VERIFIED|—|
|D04|本机限定|保留身份校验|Host、Origin、缺请求头均拒绝，未配对401、已配对403|TestSystemDiagnostics、HTTPS 双模式|VERIFIED|010|
|D05|只读方法|新接口统一拒绝写入|POST、PUT、DELETE、PATCH、OPTIONS 均405，非预期方法有 JSON|TestSystemDiagnostics、TestSystemMethodsAndBusyPool|VERIFIED|010|
|D06|分类|九种公共错误码|INVALID、NOT_FOUND、FORBIDDEN、INSTANCE_CONFLICT、VERSION_CONFLICT、REQUEST_CONFLICT、TIMEOUT、INTERNAL、UNAVAILABLE 保持各自字符串和两字段结构|TestClassify、TestPublicErrorCodes|VERIFIED|—|
|D07|旧响应|旧业务 JSON 不整体改变|info 拒绝不增 code，旧409及专用实例码可用|TestSystemDiagnostics、TestKnowledgeScopeConflict、双标签审查|VERIFIED|—|
|D08|代理异常|不可用须明确|断开或坏版本响应返回502 UNAVAILABLE|TestUnavailableProxy、TestMalformedVersionResponse|VERIFIED|012|

## B 构建与部署

实现位于 `scripts/build.ps1`，入口为启动器与命令行，接口为 /api/system/version。存储使用manifest.json、manifest.sha256，依赖 internal/buildinfo、Go链接。

|编号|名称|原始要求|验收条件与观察结果|实际证据|结果|问题|
|---|---|---|---|---|---|---|
|B01|应用版本|真实版本|四目标 -version 与清单均3.0.0-dev|test-release.ps1|VERIFIED|—|
|B02|构建标识|批次一致|四目标共用同一非空 buildId|test-release.ps1|VERIFIED|—|
|B03|源码版本|提交与脏状态可追溯|HEAD 匹配，dirty=true，冲突可识别|TestCompareWorktreeState、清单|VERIFIED|014|
|B04|构建时间|记录真实生成时间|UTC 时间一致，改动后探测拒绝|test-release.ps1|VERIFIED|014|
|B05|资源版本|校验实际前端|静态副本改动出现 mismatch，-dev 反映启动快照|TestFrontendResourceChanges、test-release.ps1|VERIFIED|015|
|B06|发布清单|发布整套可校验|格式2校验清单和启动器，格式1仍可读|verify-release.ps1、test-release.ps1|VERIFIED|014|
|B07|可执行哈希|逐目标 SHA-256|副本损坏被拒绝|test-release.ps1|VERIFIED|—|
|B08|失败反馈|多目标失败可追溯|第二目标失败、改名冲突保留旧目录|test-build-failures.ps1|VERIFIED|—|
|B09|禁止覆盖|默认不安装不停服|独占旧文件仍构建到新目录|test-build-failures.ps1|VERIFIED|—|
|B10|分离识别|发现错配与角色不符|正常 matched，纯 API 不能当首页，错配探测退出2|test-release.ps1|VERIFIED|012、013|
|B11|两种部署|保留单程序和分离服务|各自完成操作、持久化和重启回读|smoke.cjs、phase01-review.cjs|VERIFIED|—|

## A 异步与写入

实现位于 `frontend/app/main.js`，入口为首页与工作区，接口为 /api/list、save、info。存储使用records、task_meta，依赖 shared/async.js、navigation.js、shared/api.js。

|编号|名称|原始要求|验收条件与观察结果|实际证据|结果|问题|
|---|---|---|---|---|---|---|
|A01|取消|离页请求可取消|已撤销信号及迟到401不解绑|page-lifecycle.test.mjs、浏览器专项|VERIFIED|—|
|A02|版本|互斥读取有代次|旧成功和失败均不能提交|page-lifecycle.test.mjs|VERIFIED|—|
|A03|页面归属|离页后不更新新工作区|A→B→A 不串页，延迟弹窗不打开|page-lifecycle-smoke.cjs|VERIFIED|003、016|
|A04|身份隔离|过期响应不可修改实例|JSON 解析中取消后知识库身份不变|page-lifecycle.test.mjs|VERIFIED|011|
|A05|重复读取|同键在途合并|重复聚焦只读一次 info|page-lifecycle-smoke.cjs|VERIFIED|—|
|A06|重复写入|在途保存不重复提交|保存延迟、通知重绘、再次回车只有1条|page-lifecycle-smoke.cjs|VERIFIED|002|
|A07|写后刷新|保存成功与取数失败区分|断列表仍回读1条，提示刷新失败|page-lifecycle-smoke.cjs|VERIFIED|—|
|A08|结果未知|断流或无效回执提示核对|丢回执落库1条，空对象不清输入|page-lifecycle-smoke.cjs|VERIFIED|004|
|A09|明确失败|拒绝保留内容|模拟409落库0条，双标签真实409不覆盖|page-lifecycle-smoke.cjs、phase01-review.cjs|VERIFIED|—|
|A10|跨日|切日失败不写错日期|在途拦截，失败后提交日期匹配可见日期|page-lifecycle-smoke.cjs|VERIFIED|005|
|A11|兼容编辑器|保留任务、日历、笔记和离线逻辑|丢响应、草稿、回退、撤销与原入口可用|smoke.cjs、calendar-workspace-smoke.cjs、knowledge-smoke.cjs|VERIFIED|—|

## E 业务变更

实现位于 `frontend/shared/changes.js`，入口为首页、健康、习惯报告，接口为 /api/health、list。存储使用事件内存，业务原表，依赖 habit-data.js、health-sync.js。

|编号|名称|原始要求|验收条件与观察结果|实际证据|结果|问题|
|---|---|---|---|---|---|---|
|E01|事件名|按业务事件订阅|指定事件触发，旧事件兼容|page-lifecycle.test.mjs|VERIFIED|—|
|E02|实例|按实例过滤|其他实例读取数为0，切换后排队回调失效|page-lifecycle.test.mjs、page-lifecycle-smoke.cjs|VERIFIED|—|
|E03|资源|按ID过滤|不同资源不触发目标订阅|page-lifecycle.test.mjs|VERIFIED|—|
|E04|日期|按日期过滤|不同日期不触发目标订阅|page-lifecycle.test.mjs|VERIFIED|—|
|E05|合并|合并重复刷新|同轮2次通知只重读1次|page-lifecycle-smoke.cjs|VERIFIED|002|
|E06|销毁|退出解除订阅|退订和信号取消后均无排队回调|page-lifecycle.test.mjs|VERIFIED|—|
|E07|跨模块|接入真实刷新|饮水、健康与关联习惯计数一致，恢复保留原件|health-integration-smoke.cjs、habit-upgrade-smoke.cjs|VERIFIED|—|

## S 数据库测量

实现位于 `backend/sqlite_baseline_test.go`，入口为测试夹具，接口为 隔离处理器。存储使用临时SQLite，依赖 storage.Open。

|编号|名称|原始要求|验收条件与观察结果|实际证据|结果|问题|
|---|---|---|---|---|---|---|
|S01|主池|测量配置不增加连接|WAL、外键、5000ms、maxOpen=1|TestSQLiteBaseline|VERIFIED|—|
|S02|查询|测固定查询|三轮各25次，核对2000行|TestSQLiteBaseline query|VERIFIED|—|
|S03|等待|跟踪等待次数与时长|串行0，混合719次|TestSQLiteBaseline waitCount|VERIFIED|—|
|S04|事务|区分起始与持有|独立记录 begin 与 transaction|TestSQLiteBaseline|VERIFIED|—|
|S05|日历|测月范围|220项且 complete|TestSQLiteBaseline calendar|VERIFIED|—|
|S06|任务|测查询和首屏|首批200行，另测3种规模各3次|TestSQLiteBaseline tasks、tasks-load-perf.cjs|VERIFIED|023|
|S07|知识检索|测索引查询|1000篇取20条，另补万篇专项|TestSQLiteBaseline knowledge、TestKnowledgeQueryScale|VERIFIED|—|
|S08|财务|测查询与导入|报表200笔，导入后825笔流水和分录一致|TestSQLiteBaseline report、import|VERIFIED|—|
|S09|事务边界|不引入事务内网络等待|审阅新增事务和发送顺序，关闭渠道模拟后可退出|clearQQAssistant、TestRunStopsBeforeNextDelivery、TestWechatStopJoinsReceiver|VERIFIED|—|

## X 阶段补充与回归

实现位于 `backend/routes.go`，入口为既有入口，接口为 业务路由。存储使用临时库或缓存，依赖 任务01.02、01.05、01.06。

|编号|名称|原始要求|验收条件与观察结果|实际证据|结果|问题|
|---|---|---|---|---|---|---|
|X01|完整性时限|普通与慢查询差异|GET integrity 直连和代理越过45秒，两态和取消均通过|TestIntegrityDeadlines、HTTPS|VERIFIED|—|
|X02|离线兼容|旧缓存与队列不丢失|v11和v12升级v13，失败回退，跨日、401和双实例|habit-upgrade、habit-offline、habit-offline-day|VERIFIED|—|
|X03|冲突|同号重放与异载|重启后同号不增量，异载或旧版本冲突|TestHabitOfflineDrinkReplayAfterRestart、TestNativeCalendarEventReplay|VERIFIED|—|
|X04|倒数日|回读并登记老协议边界|实测无身份的两次创建及同ID覆盖|TestCountdownReplayAndStaleWriteBaseline|VERIFIED|020|
|X05|QQ|模拟解绑、停用、换绑与重建|私聊撤销后任务0、回复0，保留自定义通知|TestQQBindingLifecycle、TestQQRevokedSessionCannotRunCommands、TestQQSessionSecretRetention|VERIFIED|001、017|
|X06|配对备份|核对权限及恢复回滚|配对逻辑操作按既有规则，整库快照拒绝，恢复后旧身份失效|TestKnowledgeBackupAccess、TestBackupRestoreIsolation、HTTPS|VERIFIED|021|
|X07|历史库|验证既有升级与回退|旧库与恢复副本可读，未知版本拒绝，无本阶段DDL|TestDaybookBackupCLI、TestBackupOlderSchema、TestKnowledgeMigrationRejectsNewerVersion|VERIFIED|—|
|X08|文档与验证|同步架构任务及交接|D03–D05复核，补测试记录和当前契约|审查索引、Git差异与链接检查|VERIFIED|019|
|X09|真实页面|回归旧功能与移动布局|两部署操作后回读，视口无整页溢出，暗色按现有支持范围|phase01-review.cjs、smoke.cjs|VERIFIED|018、022、024|

共 74 项，VERIFIED 74 项。NOT_STARTED、PARTIAL、IMPLEMENTED、FAILED、BLOCKED、DEFERRED、NOT_APPLICABLE 均为 0。阶段结论另受[人工边界](Phase-01-人工验收清单.md)与历史风险限制。
