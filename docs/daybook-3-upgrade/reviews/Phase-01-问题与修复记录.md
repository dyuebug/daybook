# Phase 01 问题与修复记录

2026-12-29（北京时间） · 首轮审查与修复后复审 · 分支 `daybook-3-upgrade` · HEAD `f283fc420198c34b92bd0b65dc6f1848a64c01d1` · 开始时无暂存、未暂存或新增文件。结论针对本轮未提交工作区，范围与运行证据见[审查索引](README.md)。

共24项，按根因分组。P0 两项、P1 四项、P2 十二项、P3 三项、IMPROVEMENT 三项。001–019 及 024 共20项已修复并复验，余4项 DEFERRED。各条均属 Phase 01 审查，分类和所属模块见题名与源码。短路径 assistant、finance、jobs、reminders 从 backend/internal 起算，同组文件沿用前缀。发现方式为所列回归、运行对照或文档扫描，复验命令和初始异常参见[测试执行报告](Phase-01-测试执行报告.md)。

## PH01-BUG-001　P0　QQ 解绑仍能处理指令

- **VERIFIED**　历史，01.06 已观察连接留存。
- **复现**　本机解绑或改绑后，用模拟接收器向旧私聊会话投递 /task。应拒绝，旧版两种情况各有任务1、回复1。
- **根因及影响**　consumeQQ 只比对运行上下文，渠道变更未使其失效，旧停用位和去重表还可能被新目标继承。
- **位置与处置**　assistant/qq.go、reminders/service.go、settings.go、backend/routes.go。渠道提交后 RefreshQQBinding，消费前核实当前应用、私聊、对象和凭据，隔离不同目标回执。测试绑定改为真实临时库配置。
- **验证**　TestQQRevokedSessionCannotRunCommands、TestQQBindingLifecycle、TestQQBindingScopesReceipts、TestQQNaturalLanguageActionDeduplicatesAfterReplyFailure，任务0回复0，正常重投仍1条。
- **剩余风险**　已进入业务处理的命令不承诺撤回，网关使用替身。

## PH01-BUG-002　P0　首页重绘丢提交锁

- **VERIFIED**　历史重绘窗口，本阶段接入通知后可触发。
- **复现**　高频用户在首次待办已提交、回执延迟时触发健康通知，重按 Enter。应仅一笔，旧版实读两条。
- **根因及影响**　重绘生成新表单，旧按钮禁用状态丢失。
- **位置与处置**　frontend/app/main.js、navigation.js。同实例同日复用表单与焦点，提交期间锁定快捷入口及详情。
- **验证**　page-lifecycle-smoke.cjs 在途重绘，回读由2变1。
- **剩余风险**　跨标签主动重发没有协议级去重。

## PH01-BUG-003　P1　切页后成功弹窗可重提

- **VERIFIED**　01 引入。
- **复现**　待办详情提交后延迟回执，切至饮水页再放行。应只关闭发起的弹窗，旧版已入库1条但原框仍可提交。
- **根因及影响**　update 先按页面返回，未释放原弹窗。
- **位置与处置**　frontend/app/main.js。按原 owner 关弹窗，再检查页面归属。
- **验证**　page-lifecycle-smoke.cjs pendingEditor，新页保留、原框关闭且仅1条。
- **剩余风险**　已提交写入不会因切页撤销。

## PH01-BUG-004　P1　畸形回执误清输入

- **VERIFIED**　历史，01 分类遗漏。
- **复现**　普通用户快速保存，模拟200空对象。应保留输入并提示核对，旧版显示成功并清空。
- **根因及影响**　只判断 HTTP 成功，缺少原件校验。
- **位置与处置**　frontend/app/main.js。普通 save 要求有效正整数ID、对应原件和类型，其余普通写要求 ok。
- **验证**　page-lifecycle-smoke.cjs 空对象保留草稿，返回未知，真实库0条。
- **剩余风险**　不能据断流推断事务结果。

## PH01-BUG-005　P1　切日失败写错日期

- **VERIFIED**　历史，01 异步治理遗漏。
- **复现**　首页点次日，拦截列表使其失败或挂起，再快捷新增。应按屏幕日期，旧版12月29日界面发出12月30日写入。
- **根因及影响**　selectDay 提前修改全局值，旧表单仍活动。
- **位置与处置**　frontend/app/main.js、navigation.js。staleHome 校验日期、表单和实例，当前失败恢复可见日期，过期失败不得回滚。
- **验证**　page-lifecycle-smoke.cjs 在途待办和饮水均拦截，失败后 POST 与回读日期正确。
- **剩余风险**　不覆盖午夜跨时区真机切换。

## PH01-BUG-006　P1　微信处理与诊断相悖

- **VERIFIED**　01 引入。
- **复现**　模拟恢复读库异常、重复游标、断开重启、助手会话落库失败后回复成功，再让游标失败和恢复。应独立反映失败恢复，旧版误报 idle、stopped、失败不消或业务失败被成功掩盖。
- **根因及影响**　缺少恢复失败分支，消息与发送、游标共用一次结果。
- **位置与处置**　assistant/wechat.go、inbox.go、jobs/jobs.go。单独追踪消息失败与游标重试，合并处理及发送错误，重新监听回到 idle。
- **验证**　TestWechatRestoreReadFailure、TestWechatCursorRetry、TestWechatReceiverRestartIdle、TestWechatSessionWriteFailure，组合失败仍 failed，下条成功恢复且重投后任务1条。
- **剩余风险**　不改变先登记再执行的中断窗口。

## PH01-BUG-007　P2　财务就绪等待不响应停止

- **VERIFIED**　历史，01 停服等待放大。
- **复现**　占用唯一连接，启动调度再取消。期望退出，原查询仍等待连接。
- **根因及影响**　就绪读取未带上下文，到期循环无停止检查。
- **位置与处置**　finance/migration.go、planning.go。checkReady 传上下文，runDue 每到期日前检查取消。
- **验证**　TestSchedulerCancelBlockedReadiness、TestSchedulerConcurrentReplayAfterReopen，成功退出且各表1条。
- **剩余风险**　已开始的事务仍正常收尾。

## PH01-BUG-008　P2　取消后继续派发普通提醒

- **VERIFIED**　历史，01 停止路径遗漏。
- **复现**　两笔待投递，模拟首笔发送时取消。应不再发第二笔，原先仍发送。
- **根因及影响**　批量循环未感知服务取消。
- **位置与处置**　reminders/scheduler.go。传递 ctx，下一笔前检查，当前发送保留原时限。
- **验证**　TestRunStopsBeforeNextDelivery，sent 1、queued 1，普通与日历均停止。
- **剩余风险**　在途发送仍可能完成。

## PH01-BUG-009　P2　微信停止先于接收退出

- **VERIFIED**　历史。
- **复现**　模拟长轮询延迟收尾，再调用 StopWechat。应等接收器退出，旧版提前返回。
- **根因及影响**　仅取消而未等待接收循环。
- **位置与处置**　assistant/wechat.go。停止期间封住新启动，在会话锁外等待接收器。
- **验证**　TestWechatStopJoinsReceiver，释放前不返回。
- **剩余风险**　强杀进程无正常收尾保证。

## PH01-BUG-010　P2　诊断方法错误格式不一致

- **VERIFIED**　01 引入。
- **复现**　本机经直连及站点发 PUT、PATCH、DELETE、OPTIONS。预期405 INVALID，实际为纯文本。
- **根因及影响**　方法路由先于业务校验返回。
- **位置与处置**　internal/httpserver/server.go、internal/site/site.go、backend/routes.go。WithDiagnostics 仅将诊断前缀转到原权限和方法检查。
- **验证**　TestSystemMethodsAndBusyPool，8个组合统一 JSON、Allow GET、禁止缓存，池占用可读。
- **剩余风险**　旧接口仍按各自契约。

## PH01-BUG-011　P2　取消解析后污染知识库身份

- **VERIFIED**　01 读取治理遗漏。
- **复现**　模拟响应头已返回，解析 JSON 时取消，随后返回旧用户。期望 AbortError，旧实现仍绑定旧身份。
- **根因及影响**　仅在读取响应体前判断信号。
- **位置与处置**　frontend/shared/api.js。解析后进入身份处理前再检查取消。
- **验证**　page-lifecycle.test.mjs 延迟解析与迟到401均通过。
- **剩余风险**　专用写入继续用原协议。

## PH01-BUG-012　P2　异常版本响应误报成功

- **VERIFIED**　01 引入。
- **复现**　分离代理上游返回 null、空对象、尾随内容、超限内容。预期不可用，原来4种均包装成200。
- **根因及影响**　只解码首个值，未校验必要字段。
- **位置与处置**　cmd/frontend/main.go。describeVersions 限16KiB并验证完整 JSON 与版本、批次。
- **验证**　TestMalformedVersionResponse，四例均502 UNAVAILABLE 禁止缓存。
- **剩余风险**　旧后端无接口仍需人工辨认。

## PH01-BUG-013　P2　启动探测误认纯后端

- **VERIFIED**　历史，01 新增错配漏检。
- **复现**　随机端口把 API 当页面服务，或资源已 mismatch。应拒绝，原无清单探测退出0。
- **根因及影响**　只读 info.local。
- **位置与处置**　scripts/probe-service.ps1。页面角色检查 HTML，核对版本和 mismatch。
- **验证**　test-release.ps1 纯 API 与错配返回2，正确页面0。
- **剩余风险**　无清单旧接口404保留兼容。

## PH01-BUG-014　P2　元数据与工作区标志漏检

- **VERIFIED**　01 引入。
- **复现**　修改清单时间，比较两份 dirty 不同的元数据。应拒绝，旧验证器和探测均可退出0。
- **根因及影响**　未覆盖清单自身及完整运行字段。
- **位置与处置**　scripts/build.ps1、probe-service.ps1、verify-release.ps1、internal/buildinfo/info.go。格式2增加清单伴随摘要和启动脚本摘要，探测比对六字段，比较已知 dirty。
- **验证**　test-release.ps1、TestCompareWorktreeState，篡改拒绝、旧格式可读。
- **剩余风险**　一致性校验无法证明发布者身份。

## PH01-BUG-015　P2　开发资源版本失真

- **VERIFIED**　01 已知局限。
- **复现**　修改独立前端副本后以 -dev 启动。应反映磁盘内容，原报告编译值。
- **根因及影响**　单程序无磁盘快照注入。
- **位置与处置**　main.go、backend/server.go、routes.go、system.go、cmd/frontend/main.go、internal/buildinfo/resources.go。两入口复用 ResourceVersion，单程序仅运行时覆盖资源字段。
- **验证**　test-release.ps1 磁盘摘要相等且与原构建不同，-version 不变。
- **剩余风险**　启动后修改需重启再读。

## PH01-BUG-016　P2　迟到倒数日弹窗跨页

- **VERIFIED**　历史，01 遗漏。
- **复现**　新建倒数日，延迟模块加载后切饮水页。期望无弹窗，实际出现在新页。
- **根因及影响**　动态导入未绑定页面。
- **位置与处置**　frontend/app/main.js、navigation.js。countEditor 读取作用域与原弹窗、页面归属检查。
- **验证**　page-lifecycle-smoke.cjs 延迟放行后无旧弹窗。
- **剩余风险**　未改变保存协议。

## PH01-BUG-017　P2　QQ 清除后会话残留凭据

- **VERIFIED**　历史，二审发现。
- **复现**　停用或保存过会话，解绑后执行清除本机助手。应只保留必要状态，新旧两种会话都曾保留密钥副本。
- **根因及影响**　saveQQ 曾序列化含密钥的完整配置，清除仅删主键。
- **位置与处置**　assistant/qq.go、reminders/qq_assistant.go。新保存排除密钥，clearQQAssistant 在事务内移除旧副本字段并保留停用、去重及未知字段。
- **验证**　TestQQSessionSecretRetention 双断言失败后通过，强制更新异常时500且主键保留。
- **剩余风险**　不改历史备份或物理介质，不读取真实凭据。

## PH01-BUG-018　P3　复盘测试跨分钟漂移

- **VERIFIED**　历史测试夹具。
- **复现**　综合测试在提醒任务截止分钟结束前后采样。应只有专项新增一笔，实得3而期望2。
- **根因及影响**　前项留下18时26分截止的待办，复盘18时26分58秒开始，跨过 taskDeadline 的60秒界线。
- **位置与处置**　tools/tasks-5-smoke.cjs。所有投递断言完成后使用任务版本完成夹具，并回读 done。
- **验证**　smoke.cjs 两部署原复盘断言不变，最终均过。
- **剩余风险**　仅改隔离测试，不改变用户统计。

## PH01-BUG-019　P3　构建命令含控制字符

- **VERIFIED**　01 引入。
- **复现**　从06或07复制命令。脚本路径应可直接辨认，实际含 U+0008。
- **根因及影响**　生成文档时转义错误。
- **位置与处置**　docs/daybook-3-upgrade/06、07。改为 scripts/build.cmd 并检查控制字符。
- **验证**　UTF-8与控制字符检查、构建实跑通过。
- **剩余风险**　历史交接批次保持原记录。

## PH01-BUG-020　P2　老倒数日保存无幂等身份

- **DEFERRED**　历史 R08，01.05 要求复核。
- **复现**　旧客户端主动发送两次独立创建或两端提交同一ID。希望识别重试和旧版本，实际无号两次各新建、旧页后写覆盖，附 requestId 返回400。
- **根因及影响**　旧协议缺少请求回执和可靠版本，不能以标题日期猜测同一次操作。
- **位置与处置**　backend/internal/records/countdown.go、frontend/pages/countdown/api.js。本轮保留旧协议和先核对提示，无自动重发。12.02 设计兼容协商、持久回执及并发版本后补测。
- **验证**　TestCountdownReplayAndStaleWriteBaseline 复现，未宣称修复。
- **剩余风险**　非本阶段新增写入，手工重复创建与并发编辑仍有风险，发布前复审。

## PH01-BUG-021　IMPROVEMENT　配对端逻辑备份授权粒度

- **DEFERRED**　历史 R04。
- **复现**　已配对设备执行策略、下载、预览、恢复或删除。现有确认规则有效，整项目快照仅本机，授权粒度可再评审。
- **根因及影响**　现有产品按逻辑备份和项目快照区分。
- **位置与处置**　backend/internal/knowledge/backup_http.go。保留合同，04.04 决定是否拆分授权。
- **验证**　TestKnowledgeBackupAccess、双部署 HTTPS 已核对现状。
- **剩余风险**　仅向可信设备配对，未认定现行规则越权。

## PH01-BUG-022　IMPROVEMENT　首页深色覆盖不完整

- **DEFERRED**　历史样式范围。
- **复现**　系统深色下在首页、任务弹窗与健康间切换。任务弹窗和健康为暗色，首页底板仍浅色。
- **根因及影响**　现有主题作用域按工作区选择。
- **位置与处置**　frontend/app/responsive.css。02.01 评审全局色板，本轮不做设计系统改造。
- **验证**　phase01-review.cjs 同一模式截图对照。
- **剩余风险**　视觉落差，不影响保存或阅读。

## PH01-BUG-023　IMPROVEMENT　大任务集读取成本

- **DEFERRED**　历史 R06、R09。
- **复现**　一万条任务打开任务页，或并发导入查询。只展示100行仍读50页，混合负载出现连接排队。
- **根因及影响**　前端全量分页读取与单连接共享，未证明某条 SQL 是唯一瓶颈。
- **位置与处置**　frontend/pages/tasks/store.js、backend/sqlite_baseline_test.go。10.01 对照分页、筛选与完整性，不调整池大小。
- **验证**　tasks-load-perf.cjs 与三轮基准数值见测试报告。
- **剩余风险**　样本不能代表用户设备或生产负载。

## PH01-BUG-024　P3　窄屏资产金额尾数断行

- **VERIFIED**　历史样式，复审通过截图发现。涉及窄屏查看长金额的用户。
- **复现**　临时账本现金支出 12345678.90，刷新概览，360 像素宽度查看资产概况。预期三项数值分别完整，原先负债和净资产出现孤立尾数，页面总宽度仍正常。
- **根因及影响**　.fa-assets 固定三等分，允许数字中间换行。影响阅读，金额本身与回读正确。
- **位置与处置**　frontend/pages/ledger/analytics.css 根据金额内容分配空间，空间不足时整项换行，不裁剪数字。
- **验证**　tools/phase01-review.cjs 的 checkLedger 先在旧批次失败，修复后单程序及分离模式在 360、390、430 三档均通过 DOM 文本行数、元素宽度和整页宽度检查。
- **剩余风险**　真实系统大字体与特殊字体待实机核对。
