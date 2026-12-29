# Phase 04　问题与修复记录

2026-12-29 · daybook-3-upgrade · 293b68d0ac5c1458c99c5808bf694e93025889c4 · 开始时未暂存 61、未跟踪 22、暂存 0。范围为设置中心及其依赖。

## 范围及判定

每条均属 Phase 04 复核。编号 001–014、017 已复验，015 和 016 为保留决策，不是已证实越权。P0 为 0，P1 六项、P2 七项、P3 两项各自全部复验。另有两项 IMPROVEMENT 未实施，均不阻塞本阶段隔离验收。未测试真实平台单列在[人工清单](Phase-04-人工验收清单.md)。下文 reminders 和 assistant 的 Go 文件在 backend/internal 下，settings 的 JS 文件在 frontend/pages/settings 下。证据名对照[命令表](Phase-04-测试执行报告.md)。

## PH04-BUG-001　并发保存·目标和渠道

P1 · VERIFIED · 引入情况为原有，04 新增暂停也受影响。影响多人或多页编辑。

|项目|记录|
|---|---|
|发现与复现|review04-channels、TestSettingsGuardedWrites。旧页打开目标和飞书，另一页写 2600 并新增渠道，旧页交 2400 与原表单|
|预期|冲突且保留新值和输入|
|实际|两项 200，目标变成 2400，渠道遭覆盖|
|根因和数据影响|设置写入无原值或版本保护。目标值与提醒对象可能变更|
|源码与处理范围|reminders/settings.go:159 setWaterGoal、settings_guard.go:73 nextRevision、channels.go、qq_assistant.go、settings/channels.js|
|方案及实际处理|编辑起点随请求，事务内核对 expectedGoal 或 revision 并推进版本|
|回归证据|review04-channels、TestSettingsGuardedWrites。两项 409，目标 2600，表单仍在|
|剩余风险|目标改回原值不会判冲突。不阻塞下一阶段的隔离开发|

## PH04-BUG-002　实例·旧通知页面

P1 · VERIFIED · 引入情况为旧契约沿用。影响切换数据目录的本机用户。

|项目|记录|
|---|---|
|发现与复现|TestSettingsGuardedWrites/stale-instance。临时库向 settings、qq/assistant、qq/bind 传另一实例|
|预期|拒绝跨库操作|
|实际|原接口没有实例前提，新请求原先被当成未知字段|
|根因和数据影响|仅校验本机身份。同权限下可能作用到另一目录，未证实身份越权|
|源码与处理范围|reminders/settings_guard.go:40 checkInstance、settings.go、qq_binding.go、qq_assistant.go、probe.go、settings/qq-binding.js|
|方案及实际处理|绑定初始实例，先检查再修改或测试|
|回归证据|TestSettingsGuardedWrites/stale-instance。三路 409，目标仍 2000|
|剩余风险|省略字段的历史端见 015。不阻塞下一阶段的隔离开发|

## PH04-BUG-003　事务·空更新误报成功

P2 · VERIFIED · 引入情况为原有。影响配置不完整的临时库。

|项目|记录|
|---|---|
|发现与复现|TestSettingsGuardedWrites/missing、water-version-rollback。分别移除目标、订阅或配对行，另用临时触发器跳过健康版本更新|
|预期|回滚且无成功回执|
|实际|四路 200|
|根因和数据影响|只判断 SQL 错误。可能漏写或版本不一致|
|源码与处理范围|reminders/settings_guard.go:80 requireOne、rotate、settings.go setWaterGoal|
|方案及实际处理|关键单行写入核对行数，失败回滚|
|回归证据|TestSettingsGuardedWrites/missing、water-version-rollback。四路 400，回滚目标 2000|
|剩余风险|不自动修复损坏库。不阻塞下一阶段的隔离开发|

## PH04-BUG-004　模型·跨实例误写

P1 · VERIFIED · 引入情况为原有。影响同一来源更换数据的用户。

|项目|记录|
|---|---|
|发现与复现|TestSettingsModelInstance、phase04-wechat。A、B 临时库版本相同，将 A 首次模型表单发给 B|
|预期|B 不变|
|实际|B 返回 200，版本和模型数均变成 1|
|根因和数据影响|仅核对模型 revision。错误目录新增并启用模型|
|源码与处理范围|assistant/model_http.go:101 serveModels、settings/models.js:200|
|方案及实际处理|读响应携带实例并禁缓存，写入前匹配挂载实例|
|回归证据|TestSettingsModelInstance、phase04-wechat。409，B 版本 0 模型 0|
|剩余风险|旧端见 015。不阻塞下一阶段的隔离开发|

## PH04-BUG-005　模型·异常保存回执

P1 · VERIFIED · 引入情况为原逻辑，04 校验仍不足。影响本机模型编辑者。

|项目|记录|
|---|---|
|发现与复现|phase04-wechat 异常列表、assistant-models-smoke。保存新增模型，模拟版本前进但列表为空|
|预期|结果未知并保留输入|
|实际|误报成功，表单清空|
|根因和数据影响|仅核对外层结构和版本。草稿丢失，服务端状态须另查|
|源码与处理范围|settings/models.js:177 matchesSettings|
|方案及实际处理|逐动作核对默认项、数量、字段和密钥状态|
|回归证据|phase04-wechat 异常列表、assistant-models-smoke。未知提示和输入保留，合法编辑、默认与清除通过|
|剩余风险|非幂等操作先重读。不阻塞下一阶段的隔离开发|

## PH04-BUG-006　助手·欢迎语并发覆盖

P1 · VERIFIED · 引入情况为原有。影响多标签编辑用户。

|项目|记录|
|---|---|
|发现与复现|phase04-wechat 双标签。两页打开 agent，各填不同欢迎语，先后保存|
|预期|第二页提示冲突|
|实际|第二次 200 覆盖第一次|
|根因和数据影响|保存未带编辑基准。第一份欢迎语被覆盖|
|源码与处理范围|assistant/session.go:66、assistant/http.go、frontend/pages/assistant/assistant.js:120 configure|
|方案及实际处理|会话锁内比较实例、原角色和原欢迎语，异常回执保留输入|
|回归证据|phase04-wechat 双标签。第二页 409，第一份持久值和第二份草稿均保留|
|剩余风险|同值回写可接受。不阻塞下一阶段的隔离开发|

## PH04-BUG-007　草稿·连接弹窗

P1 · VERIFIED · 引入情况为原有，04 离开保护遗漏。影响编辑渠道和 QQ 的用户。

|项目|记录|
|---|---|
|发现与复现|review04-center、phase04-settings。填写邮件主机后按 Esc、取消、关闭，或填 QQ 自定义后切模式|
|预期|询问，拒绝时保留输入|
|实际|四条路径均直接丢弃|
|根因和数据影响|只在页面退出与 Hash 检查。未保存输入丢失|
|源码与处理范围|frontend/app/main.js:531 unsavedConnection、navigation.js:321 navigate|
|方案及实际处理|统一关闭守卫，识别待确认票据，路由合并双草稿确认|
|回归证据|review04-center、phase04-settings。四路拒绝均保留，接受关闭，双草稿只问一次|
|剩余风险|关闭后凭据不持久化。不阻塞下一阶段的隔离开发|

## PH04-BUG-008　QQ·内置群聊误导

P2 · VERIFIED · 引入情况为历史 UI 与旧模拟测试。影响使用内置助手的用户。

|项目|记录|
|---|---|
|发现与复现|review04-center、smoke、qq_assistant_test.go。设置助手后打开绑定，查看群目标并对照后端拒绝测试|
|预期|内置私聊，自定义保留两目标|
|实际|内置仍允许选群，服务端 400，模拟误过|
|根因和数据影响|通用模板和模拟未区分协议。无法完成绑定，无需改协议|
|源码与处理范围|settings/settings.js qqConnection、qq-binding.js、tools/smoke.cjs testQQAssistant|
|方案及实际处理|只提供允许目标，更新文案，改用切模式验证票据作废，保留自定义群绑定与私聊写入|
|回归证据|review04-center、smoke、qq_assistant_test.go。内置仅 c2c，自定义 group 和 c2c 通过|
|剩余风险|真实 QQ 待验。不阻塞下一阶段的隔离开发|

## PH04-BUG-009　搜索·清单焦点

P2 · VERIFIED · 引入情况为是。影响键盘用户。

|项目|记录|
|---|---|
|发现与复现|review04-center 清单跨页定位。延迟 tasks 250ms，搜索默认清单按回车|
|预期|焦点落在清单|
|实际|启用后焦点仍为空|
|根因和数据影响|对禁用 select 过早 focus。无写入|
|源码与处理范围|settings/catalog.js locate、center.js preferences|
|方案及实际处理|先聚焦行，仍在原行才交接焦点|
|回归证据|review04-center 清单跨页定位。启用后焦点为 task-list|
|剩余风险|真实读屏待测。不阻塞下一阶段的隔离开发|

## PH04-BUG-010　搜索·共享词条

P2 · VERIFIED · 引入情况为是。影响配对用户。

|项目|记录|
|---|---|
|发现与复现|review04-center 共享搜索、phase04-shared。共享角色输入外部渠道|
|预期|无匹配|
|实际|返回没有此功能的分类|
|根因和数据影响|渲染与搜索使用不同分类说明。无权限扩大|
|源码与处理范围|settings/catalog.js visible、findSettings|
|方案及实际处理|菜单及索引共用共享说明|
|回归证据|review04-center 共享搜索、phase04-shared。受限词零结果，管理 API 拒绝|
|剩余风险|现有逻辑备份权见 016。不阻塞下一阶段的隔离开发|

## PH04-BUG-011　异常状态·时区和渠道

P2 · VERIFIED · 引入情况为是。影响网络或代理返回异常数据的用户。

|项目|记录|
|---|---|
|发现与复现|review04-center 的缺字段、摘要与重试。任务数据缺 timezone，渠道摘要及详情给数组|
|预期|单项不可用或提供重试|
|实际|时区 undefined，摘要误报未配置|
|根因和数据影响|未检查响应字段类型。可能误判配置，无已证实写入|
|源码与处理范围|settings/center.js preferences、overview、notifications.js checkChannels、frontend/app/navigation.js loadPanel|
|方案及实际处理|检查时区及渠道字典，详情复用读取失败重试|
|回归证据|review04-center 的缺字段、摘要与重试。三条通过，恢复后显示真实渠道|
|剩余风险|不宣称穷尽所有损坏载荷。不阻塞下一阶段的隔离开发|

## PH04-BUG-012　备份·损坏归档漏报

P2 · VERIFIED · 引入情况为是。影响本机备份管理者。

|项目|记录|
|---|---|
|发现与复现|phase04-data 损坏及混合、历史无归档。在独立归档目录置合法命名的空 ZIP，再混入有效归档|
|预期|区分异常、历史、现存|
|实际|只损坏显示暂无归档，混合忽略坏项|
|根因和数据影响|过滤 invalid 并以历史时间代替现存。可能误判恢复准备度，未改文件|
|源码与处理范围|settings/data.js:52 archiveState、backupOverview、center.js:34|
|方案及实际处理|概览详情共享校验并显示异常计数|
|回归证据|phase04-data 损坏及混合、历史无归档。两种部署均识别异常及恢复|
|剩余风险|仍须预览或核验。不阻塞下一阶段的隔离开发|

## PH04-BUG-013　时序·助手标签无响应

P2 · VERIFIED · 引入情况为原有，二轮发现。影响慢加载或刷新后立即操作。

|项目|记录|
|---|---|
|发现与复现|review04-center 首屏、smoke。拦住首个 assistant GET，点击 Agent，再放行|
|预期|保持选中的页签|
|实际|单程序 smoke 超时，受控复现仍显示帮助|
|根因和数据影响|pending 直接忽略导航。无写入|
|源码与处理范围|frontend/pages/assistant/assistant.js root.onclick|
|方案及实际处理|首次读取期间更新目标标签，复用在途响应，写入锁保留|
|回归证据|review04-center 首屏、smoke。聊天框出现，仅一次读取|
|剩余风险|其他写入期间仍锁定。不阻塞下一阶段的隔离开发|

## PH04-BUG-014　回归测试·实例模拟不完整

P3 · VERIFIED · 引入情况为本轮加强契约后暴露。影响测试维护者。

|项目|记录|
|---|---|
|发现与复现|review03-drafts。执行 review03-drafts，模拟 info 切实例，模型读取仍回旧实例|
|预期|同时检验拒绝旧响应及接受同实例|
|实际|两个模式各两条用例等不到空表单|
|根因和数据影响|旧夹具只替换 info。无业务变更|
|源码与处理范围|tools/review03-drafts.cjs switchModelInstance|
|方案及实际处理|保留原空表单与读取失败断言，另加错配拒绝和恢复用例|
|回归证据|review03-drafts。每模式 8 场景通过|
|剩余风险|旧版服务搭配新前端不可按同批使用。不阻塞下一阶段的隔离开发|

## PH04-BUG-015　旧客户端保护边界

IMPROVEMENT · DEFERRED · 引入情况为历史兼容约束。影响长期打开旧标签或混装用户。

|项目|记录|
|---|---|
|发现与复现|TestSettingsGuardedWrites 旧写推进版本。旧请求省略实例或原值|
|预期|保留兼容并明确边界|
|实际|旧请求仍可写，新 UI 不能搭配严格解析旧后端|
|根因和数据影响|历史接口无版本参数。旧端无新并发保护|
|源码与处理范围|reminders/settings_guard.go、assistant/model_http.go|
|方案及实际处理|部署同批并刷新全部标签，拟后续评估强制最低版本|
|回归证据|TestSettingsGuardedWrites 旧写推进版本。保留兼容，不强制升级|
|剩余风险|回退前核查暂停渠道。不阻塞下一阶段的隔离开发|

## PH04-BUG-016　共享知识库恢复范围 R04

IMPROVEMENT · DEFERRED · 引入情况为历史待裁决。影响拥有配对设备的用户。

|项目|记录|
|---|---|
|发现与复现|TestKnowledgeBackupAccess、phase04-shared。已配对进入知识库备份|
|预期|维持现行权限并告知风险|
|实际|可逻辑恢复与删除，全项目快照仅本机|
|根因和数据影响|已有授权按功能划分。受信设备可替换知识库|
|源码与处理范围|knowledge/backup_http.go、backend/backup_access_test.go|
|方案及实际处理|维持现行策略和界面提示，后续由产品裁决是否缩权|
|回归证据|TestKnowledgeBackupAccess、phase04-shared。本轮验证权限合同，未变更授权|
|剩余风险|仅配对可信设备。不阻塞下一阶段的隔离开发|

## PH04-BUG-017　测试时序·旧主题重载

P3 · VERIFIED · 引入情况为原有，二轮发现。影响测试维护者。

|项目|记录|
|---|---|
|发现与复现|legacy-theme-smoke-stable1 至 3。在 768 打开菜单，切到桌面立即 reload|
|预期|菜单退出后完成重载和对比度检查|
|实际|最终批和两次独跑在第 156 行等待 load 超时|
|根因和数据影响|脚本没有等待临时历史项退出，探针观察到重载发起后才收到 popstate，未证实浏览器内部原因。无业务写入|
|源码与处理范围|tools/legacy-theme-smoke.cjs:155|
|方案及实际处理|增加菜单打开、返回完成及背景解锁检查，再重载，不改 6 秒上限|
|回归证据|legacy-theme-smoke-stable1 至 3。连续三次通过，保留原对比度断言|
|剩余风险|其他内核时序待验。不阻塞下一阶段的隔离开发|
