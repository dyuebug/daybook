# Phase 04　功能验收矩阵

2026-12-29 · daybook-3-upgrade · 293b68d0ac5c1458c99c5808bf694e93025889c4 · 开始时未暂存 61、未跟踪 22、暂存 0。范围为设置中心及其依赖。

以会话中 Phase 04 原始开发要求和本轮附件为依据。检查单位为可独立复核的行为，迁移字段逐项见 [11 清单](../11-设置中心与配置迁移.md)。95 项在所列条件下 VERIFIED，4 项 BLOCKED 是额外的实机或真实平台确认。其余五类状态与 NOT_APPLICABLE 均为 0。执行细节见[测试报告](Phase-04-测试执行报告.md)，末列数字对应 [PH04-BUG](Phase-04-问题与修复记录.md)。权限策略和真实部署边界单独看[最终报告](Phase-04-最终审查报告.md)。

## 查证方法

入口 index 指 #settings，其余均为 #settings/ 后缀。API 省略 /api/，读 GET、保存 POST，原工作区入口只验导航和列出的联动。前端文件默认在 frontend/pages/settings 下，main、navigation、shell 在 frontend/app，preferences 在 frontend/shared。后端默认在 backend/internal 对应业务包，system 在 backend。设备键省略 daybook. 前缀。

|代号|独立证据|
|---|---|
|S、L、R、P|phase04-settings、review04-layout、review04-center、review04-write。R 最终运行含五个入口往返|
|C、D、W、H|phase04-channels 和 review04-channels、phase04-data、phase04-wechat、phase04-shared|
|M、T、N|assistant-models-smoke、legacy-theme-smoke、settings-center.test.mjs|
|B、U|review04-restore、habit-upgrade-smoke|
|G 摘要、诊断、备份|TestSettingsSummaries、TestSystem 与 TestSettingsStorage 系列、TestKnowledgeBackupAccess|
|G 微信身份、模型、渠道|TestSettingsWechat 和 TestSettingsQQ、TestSettingsModel、TestChannelSignatureAndPause 和 TestPause 及 TestSettingsGuardedWrites|
|其余名称|对应 tools 同名脚本或执行报告中的命令标识。模拟服务限测试用例，不证明外部投递|

## 逐项核验

|编号|名称|原始要求|实现位置|入口|接口|持久化|依赖|验收条件与操作|结果|证据|问题|
|---|---|---|---|---|---|---|---|---|---|---|---|
|04-R001|清单|保留已有配置与权限|11 文档、catalog|index|原模块|原配置|对照表|按九列核对 48 组配置、旧根页和编辑器|VERIFIED|11:9–58、S、M、C、D|015|
|04-R002|路由|旧 #settings 与 11 个子地址|catalog、navigation|index|settings|Hash|分类权限|直接进入、刷新、前进、后退|VERIFIED|S、L|—|
|04-R003|桌面布局|导航、分类和内容并列|center.css|general|无|无|导航壳|1366 和 1920 可见且不重叠|VERIFIED|L general-1366、S|—|
|04-R004|移动布局|分类列表进入独立详情|center.css|index|无|无|容器宽度|390 触摸前进返回，320 到 768 无溢出|VERIFIED|L、S|—|
|04-R005|当前分类|高亮并解释设置作用|catalog frame|index|无|Hash|导航壳|11 类当前项与标题一致|VERIFIED|S|—|
|04-R006|搜索|按静态词搜索、无结果、过滤权限|catalog findSettings|index|无|内存|本机角色|多词回车、方向键、中文组合事件、受限词不出现|VERIFIED|L、R、N|010|
|04-R007|定位|选中结果定位控件|catalog locate、center|index|tasks|内存|异步清单|延迟 250ms 启用后聚焦，饮水目标可直接编辑|VERIFIED|R、S|009|
|04-R008|配置反馈|部分失败可重试|center、navigation|overview|多来源|只读|网络|503 和错形不伪装为空，其他项可读|VERIFIED|S、R、D|011|
|04-R009|跨页保护|拒绝丢弃时原值仍在|main、navigation|index|无|DOM|弹窗|拒绝跳转、关闭、切模式和页面重载|VERIFIED|R、S、review03-drafts|007|
|04-R010|模型概览|显示配置及启用状态|center overview|overview|assistant/models|prefs|默认模型|核对本机初始状态，默认模型独立读回|VERIFIED|S、M|004|
|04-R011|微信绑定|绑定与在线分别显示|center overview|overview|assistant?view=connections|prefs|微信会话|未绑定、已绑定未在线分别验证|VERIFIED|W、G 微信身份|—|
|04-R012|微信连接|不能以启用冒充在线|center overview|overview|assistant?view=connections|运行态|轮询|等候轮询、成功和异常分开|VERIFIED|W、G 微信身份|—|
|04-R013|渠道概览|统计启用、受理和失败|center overview|overview|settings?view=summary|channels|暂停策略|无配置、异常摘要、脱敏字段|VERIFIED|R、S、G 摘要|011|
|04-R014|备份策略|显示启停与间隔|center overview|overview|knowledge/backups|知识库|自动归档|旧策略、设置保存和重新读取|VERIFIED|D、B|—|
|04-R015|备份结果|最近结果有依据|data archiveState|overview|knowledge/backups|归档|备份策略|纯损坏、混合、历史无文件分别可见|VERIFIED|D|012|
|04-R016|同步队列|当前设备同步状态|center、habit-sync-panel|overview|无|IndexedDB|习惯实例|概览加载及离线重放、原包保留|VERIFIED|S、habit-offline-smoke、U|—|
|04-R017|作业异常|显示连续失败与不可用|center overview|overview|system/status|内存|后台注册|异常响应、局部 503、恢复|VERIFIED|S、G 诊断|—|
|04-R018|版本概览|版本与进程一致|center overview|overview|system/version|发布清单|本机|页面与 API 比对|VERIFIED|S、D|—|
|04-R019|常用入口|外观、偏好和设备快捷入口|content|overview|无|Hash|分类导航|核对链接、分类可达|VERIFIED|S、L、content.js|—|
|04-R020|默认启动|无 Hash 从指定页启动|preferences、main|general|info|general.v1|合法工作区|新标签打开待办，显式地址优先|VERIFIED|S、N|—|
|04-R021|最近访问|最近工作区隔离|preferences startup|general|info|last.实例|访问记录|收集箱恢复、拒绝文档深链、其他实例回首页|VERIFIED|S、N|—|
|04-R022|日期显示|日期格式即时预览|preferences、dates|general|无|general.v1|公共日期|中文显示，刷新保持，原业务日期不改|VERIFIED|S、smoke|—|
|04-R023|时间显示|切换十二小时|preferences、record-row|general|无|general.v1|记录时间|中午、午夜与预览|VERIFIED|N、S|—|
|04-R024|星期首日|日首周和一首周|calendar/range、calendar|general|无|general.v1|全局日历|经典和新版周末、跨月首格、任务独立周|VERIFIED|S、N、calendar-workspace-smoke|—|
|04-R025|时区|任务、健康、日历和服务器说明|center preferences|general|tasks、calendar/preferences、info|只读|各业务日|真实时区与部分失败可分辨|VERIFIED|R、S|011|
|04-R026|快捷键|允许关闭 Ctrl K|main keydown|general|无|general.v1|全局搜索|关闭后不弹窗，默认行为回归|VERIFIED|S、smoke|—|
|04-R027|默认新增|选择默认操作|main action|general|无|general.v1|公共新增|改喝水后进入金额输入框，业务按钮另行工作|VERIFIED|S、smoke|—|
|04-R028|浅色|切换浅色|appearance|appearance|无|appearance.v1|主题|明亮模式和对比度|VERIFIED|T、L|—|
|04-R029|深色|切换深色|appearance|appearance|无|appearance.v1|主题|重载后仍深色|VERIFIED|S、L|—|
|04-R030|跟随系统|恢复系统主题|appearance|appearance|无|appearance.v1|浏览器|恢复后系统选项选中|VERIFIED|S、T|—|
|04-R031|强调色|复用全局颜色|appearance|appearance|无|appearance.v1|主题|跨标签和模块覆盖检查|VERIFIED|T|—|
|04-R032|字号|支持大字|appearance|appearance|无|appearance.v1|布局|大字与 2 倍 CSS 缩放检查|VERIFIED|S、L|—|
|04-R033|布局密度|紧凑与舒适|appearance|appearance|无|appearance.v1|布局|两套密度实测|VERIFIED|L、design-smoke|—|
|04-R034|减少动画|尊重动效偏好|appearance|appearance|无|appearance.v1|动效|设置后切换布局和交互|VERIFIED|T、design-smoke|—|
|04-R035|侧栏|布局编辑和持久化|shell、nav-layout|appearance|无|navigation.v1|导航|打开、排序、隐藏、固定、重载|VERIFIED|S、phase03-review|—|
|04-R036|底栏|自定义手机槽位|shell、nav-layout|appearance|无|navigation.v1|触控|窄屏布局编辑和切换|VERIFIED|navigation-layout-smoke、L|—|
|04-R037|重置|恢复默认按作用域|center、shell|appearance|无|各设备键|独立确认|取消常规恢复后保留，分别恢复常规、外观，导航确认|VERIFIED|S|—|
|04-R038|服务配置|服务启停与服务器地址|models、model_http|ai|assistant/models|prefs|本机|保存测试服务、启停和回读|VERIFIED|M、G 模型|004|
|04-R039|模型列表|拉取与选择|models|ai|assistant/models|prefs|本机模拟服务|选择 chat-large 并读回参数|VERIFIED|M|—|
|04-R040|默认模型|默认模型管理|models|ai|assistant/models|prefs|模型集合|切换、刷新、删除后停用|VERIFIED|M|005|
|04-R041|密钥|留空保留且不回显|models、credentials|ai|assistant/models|服务端|配置密钥|空值保存、换地址约束、授权保护|VERIFIED|M、G 模型|005|
|04-R042|连接测试|失败与取消可区分|models|ai|assistant/models|内存|模拟服务|成功、502、取消、普通业务仍可用|VERIFIED|M、smoke|—|
|04-R043|模型能力|展示支持能力和授权|models、content|ai|assistant/models|prefs|模型协议|核对列表、测试及知识库授权入口|VERIFIED|M、S|—|
|04-R044|最近错误|最近错误不回显正文|models、model_http|ai|assistant/models|运行态|脱敏|409 展示及脱敏测试|VERIFIED|W、G 模型|005|
|04-R045|角色与欢迎语|保留助手设置|assistant、session|ai|assistant|prefs|会话|两标签冲突、慢加载切标签|VERIFIED|W、R|006、013|
|04-R046|连接状态|连接状态及失败反馈|wechat、connections|wechat|assistant?view=wechat|会话|微信身份|在线、断线和结果未知|VERIFIED|W、G 微信身份|—|
|04-R047|扫码|扫码及确认|wechat、connections|wechat|assistant|会话|模拟应答|模拟二维码、确认码与页面取消|VERIFIED|W|—|
|04-R048|重连|保留原重连策略|wechat、wechat.go|wechat|assistant|会话|协议|重复登录、离开中止、恢复|VERIFIED|W、G 微信身份|—|
|04-R049|绑定|绑定身份隔离|wechat、connections|wechat|assistant|prefs|身份修订|身份修订不符拒绝|VERIFIED|W、G 微信身份|—|
|04-R050|解绑|解除绑定|wechat|wechat|assistant|prefs、channels|提醒|取消及确认后提醒关闭|VERIFIED|W|—|
|04-R051|消息测试|发送固定测试消息|wechat、connections|wechat|assistant|运行态|授权|重复点击一次、错误恢复|VERIFIED|W、G 微信身份|—|
|04-R052|最近消息|接收与处理状态|wechat、inbox|wechat|assistant|运行态|会话|查看最近处理和回复状态|VERIFIED|W|—|
|04-R053|模型与说明|当前模型与功能边界|wechat|wechat|assistant|只读|能力说明|模拟模型名按文本展示|VERIFIED|W|—|
|04-R054|站内通知|提醒中心可用|notifications、notices|notifications|tasks/alerts|业务表|提醒|已读、延后、取消、打开原件|VERIFIED|smoke|—|
|04-R055|浏览器通知|授权后启停可重载|notices bindPermission|notifications|无|taskNotices.实例|浏览器权限|授权、重载、关闭、拒绝|VERIFIED|S、smoke|—|
|04-R056|五类外部渠道|保留企微、钉钉、飞书、邮件、QQ|channels、settings.go|notifications|settings|channels|本机|五渠道模拟测试，签名留空和移除|VERIFIED|C、smoke、G 渠道|001|
|04-R057|内置 QQ|设置、清除凭据与绑定|settings、qq_binding|notifications|qq/assistant、qq/bind|prefs、票据|私聊|私聊票据、过期、拒绝群|VERIFIED|R、smoke、G 渠道|002、008|
|04-R058|自定义 QQ|群、私聊、手填和扫码引导|qq-binding、channels|notifications|qq/bind、settings|channels|自定义|两种目标绑定模拟、提交、断开|VERIFIED|smoke|008|
|04-R059|QQ 对话|提醒和对话状态分离|wechat mountQQ|notifications|assistant|prefs|网关|未连接状态和模拟网关就绪|VERIFIED|W、G 微信身份|—|
|04-R060|微信提醒|启停权与身份一致|wechat|wechat|assistant|channels|授权|409 和模拟恢复|VERIFIED|W、G 微信身份|—|
|04-R061|渠道测试|测试非重复且可识别未知|channels、probe|notifications|settings|内存|平台响应|受理、失败、畸形回执、刷新|VERIFIED|C、smoke|001|
|04-R062|暂停恢复|保留凭据暂停及恢复|channels、scheduler|notifications|settings|prefs|调度|配置回读、失败、日历队列与在途|VERIFIED|C、G 渠道|001|
|04-R063|投递结果|显示状态、尝试与范围|notifications|notifications|settings|deliveries|普通提醒|模拟失败码、最近受理，检查真实队列|VERIFIED|smoke、G 渠道|—|
|04-R064|任务默认清单|真实新建采用默认清单|center、tasks/quick|preferences|tasks、tasks/lists|defaultList.实例|任务工作区|清单 2 一条，收集箱覆盖，归档回退|VERIFIED|P、S、N|009|
|04-R065|日历偏好|进入原管理表单|calendar/workspace|preferences|calendar/preferences|业务表|日历|定位工作时间，日历工作区回归|VERIFIED|S、calendar-workspace-smoke|—|
|04-R066|专注时长|进入原专注设置|tasks/focus|preferences|tasks/focus|focus_settings|专注|打开设置、休息与重载|VERIFIED|S、smoke|—|
|04-R067|习惯偏好|进入习惯工作区|content|preferences|tasks/habits|设备及原件|习惯|真实点击返回和外观恢复|VERIFIED|R、habit-appearance-smoke|—|
|04-R068|饮水目标|目标可编辑和回读|channels、settings.go|preferences|settings、info|prefs.goal|健康指标|原值、上下界、并发、写后丢响应|VERIFIED|S、P、B、C|001、003|
|04-R069|健康指标|进入指标原工作区|content|preferences|health|健康表|健康|点击返回和健康联动|VERIFIED|R、health-integration-smoke|—|
|04-R070|财务偏好|打开记账设置|content|preferences|finance/settings|财务表|账本|进入表单、保存隐私和读回|VERIFIED|R、D|—|
|04-R071|知识库偏好|原书架和离线管理入口|content|preferences|knowledge|原模块|知识库|点击返回、离线阅读与草稿|VERIFIED|R、S、knowledge-smoke|—|
|04-R072|身份|本机和配对端分开|content|devices|info|会话|配对|未配对 401、已配对 200、本机管理 403|VERIFIED|H|—|
|04-R073|共享模式|展示监听与地址|center、system|devices|system/status|启动参数|HTTPS|未开启、回环自签 HTTPS、启动说明|VERIFIED|S、H、G 诊断|—|
|04-R074|证书指南|说明证书、受信地址和重启|content|devices|无|CLI|手机|检查提示，临时证书运行|VERIFIED|S、H|—|
|04-R075|配对管理|复制、重置、旧码失效|channels|devices|settings|prefs|本机|取消不变、更新后旧设备 401|VERIFIED|S、H|002、003|
|04-R076|订阅管理|复制与独立轮换|channels|devices|settings、ICS|prefs|令牌|旧链接 404、取消不变|VERIFIED|S|002、003|
|04-R077|数据库|容量和数据库概览|data、system_storage|data|system/storage|只读|SQLite|与存储汇总测试比对|VERIFIED|D、G 诊断|—|
|04-R078|文件与附件|不重复累计|data、system_storage|data|system/storage|登记值|凭证、知识库|核对附件与逻辑值、异常状态|VERIFIED|D、G 诊断|—|
|04-R079|知识库备份|创建、计划与恢复范围|data|data|knowledge/backups|文件与策略|权限|策略重载、创建、预览、恢复及删除|VERIFIED|D、B、G 备份|012、016|
|04-R080|财务备份|备份和恢复入口|data|data|finance/backup|ZIP|本机|下载 ZIP，账本恢复回归|VERIFIED|D、smoke|—|
|04-R081|整目录备份|创建、核验、新目录恢复|data、daybook-backup|data|离线 CLI|独立目录|停服|恢复后重复写、重启、源库隔离|VERIFIED|B|—|
|04-R082|成功时间|有记录才显示成功|data|data|knowledge/backups|策略与归档|时间|历史无文件和混合异常，离线工具无历史须说明|VERIFIED|D|012|
|04-R083|数据导出|可达导出|data|data|财务及知识库|用户下载|原业务|财务下载、知识库入口与导出专项|VERIFIED|D、scale|—|
|04-R084|数据检查|完整性检查|data|data|knowledge/backups|只读|本机|执行检查，配对不见项目操作|VERIFIED|D、H、G 备份|016|
|04-R085|财务隐私|金额显示按设置|content、ledger|privacy|finance/settings|财务表|账本|仅改变 privacy，刷新遮罩、恢复显示|VERIFIED|D|—|
|04-R086|AI 数据说明|说明发送范围|content|privacy|无|只读|授权|查看文案、授权和财务未授权不发模型|VERIFIED|S、smoke|—|
|04-R087|微信授权说明|仅绑定身份，提示群聊可见|content|privacy|无|只读|绑定|核对页面和模拟身份拒绝|VERIFIED|L、G 微信身份|—|
|04-R088|缓存管理|定向清除|center|privacy|无|review.实例|授权确认|其他实例保留，离线草稿仍在|VERIFIED|S、U|—|
|04-R089|安全开关|保留模型与隐私授权|content|privacy|finance/settings|财务表|本机|账本授权切换、恢复原值|VERIFIED|D、smoke|—|
|04-R090|版本构建|应用、Git、构建标识|data、system|system|system/version|发布清单|本机|标准同批、错配和哈希|VERIFIED|D、release|—|
|04-R091|结构版本|显示各库实际版本|data、system_storage|system|system/storage|迁移链|本机|四条链与存储摘要|VERIFIED|D、G 诊断|—|
|04-R092|作业状态|作业和最近错误|data、system|system|system/jobs|运行态|注册器|失败脱敏、重新读取|VERIFIED|D、G 诊断|—|
|04-R093|健康状态|只读健康与脱敏诊断|data、system|system|system/status|运行态|权限|服务异常和无权限分别核验|VERIFIED|D、H、G 诊断|—|
|04-R094|即时保存|失败回滚|center、preferences|general|无|设备|浏览器存储|引发配额异常，旧选择保持|VERIFIED|S、N|—|
|04-R095|多字段保存|明确保存，禁止重复|settings、channels|notifications|settings|渠道|表单|连接弹窗、签名原值、保存异常|VERIFIED|C、R|007|
|04-R096|外部连通|扫码到真实私聊|wechat|wechat|assistant|会话|真实微信|仅模拟测试，真实账号待验|BLOCKED|W|人工 1|
|04-R097|真实投递|QQ 与通知收件|channels|notifications|settings|平台|真实渠道|已验本地协议和模拟回执，真实接收待验|BLOCKED|C|人工 2|
|04-R098|真实模型|真实账号连接与计费确认|models|ai|assistant/models|服务端|真实提供方|只测本地模拟服务|BLOCKED|M|人工 3|
|04-R099|真机体验|软键盘、读屏、证书和通知权限|center.css|index|info|本地|真机|浏览器模拟已验，真机待验|BLOCKED|L、H|人工 4|
