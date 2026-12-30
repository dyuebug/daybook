# Phase 07 功能验收矩阵

2026-12-30 · 第 1 轮 · daybook-3-upgrade · HEAD 3c73801c324f648fdbc17677cfca111f0ce392e1。审前工作区有 31 项跟踪修改、23 个未跟踪文件，无暂存。范围为 Phase 07 统一 AI 智能中枢和受影响入口。

按原需求十节与专项体验拆分 98 项，VERIFIED 95，IMPLEMENTED 3，PARTIAL、NOT_STARTED、FAILED、BLOCKED、DEFERRED、NOT_APPLICABLE 均 0。真实环境待验项记为 IMPLEMENTED。A 组仅验收清单，未把旧渠道真实收发计作通过。编号前缀关联以下入口、实现、存储和依赖。证据中 Go 名称省略 Test，图片省略 .png，问题数字前加 PH07-BUG-。

- A　清单｜各业务原入口｜[14 号文档](../14-统一AI智能中枢.md) 07.01 对应行，列明后端源码、请求、权限、发送范围、确认、重放与超时｜各原业务库、凭据与 prefs
- B　编排｜#assistant → 智能工作区｜backend/routes.go、agent_http.go、internal/agent/{planner,engine,store,types}.go，GET/POST /api/agent｜web/local、tasks.instance、assistant_plans 与 assistant_actions
- C　工具｜同 B，工具能力与计划卡片｜backend/agent_tools*.go，B 的 Prepare、Execute 接现有领域服务｜任务、习惯、健康、日历、records 和财务各自数据库表及回执
- D　模型｜#settings/ai、工作区选模型｜frontend/pages/settings/models.js、backend/internal/assistant/model*.go、modelapi，GET/POST /api/assistant/models｜受保护凭据、配置版本、prefs 统计
- E　工作区｜#assistant 及 #assistant/agent｜frontend/pages/assistant/{assistant,workspace,views}.js、assistant.css，B 和 D 接口、/api/assistant｜会话按计划分组，未提交输入仅在页面内
- F　存储｜系统设置及离线工具｜backend/internal/storage/sqlite.go、internal/agentschema、cmd/daybook-backup/inspect.go、GET /api/system/storage｜SQLite、agent.schema、整目录备份
- G　体验｜助手及模型场景、诊断页｜E、D、F 加 models.css 和 frontend/pages/settings/data.js，原接口｜设备主题、浏览器视口与隔离测试数据

|编号|原始需求点|实际实现与验收条件|[验证证据](Phase-07-测试执行报告.md)|结果|[问题](Phase-07-问题与修复记录.md)|
|---|---|---|---|---|---|
|A01|审计模型服务|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「模型服务」及对应源码静查|VERIFIED|—|
|A02|审计模型列表|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「模型列表」及对应源码静查|VERIFIED|—|
|A03|审计模型配置|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「模型配置」及对应源码静查|VERIFIED|—|
|A04|审计微信助手|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「微信助手」及对应源码静查|VERIFIED|—|
|A05|审计QQ 助手|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「QQ 助手」及对应源码静查|VERIFIED|—|
|A06|审计智能日历|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「智能日历」及对应源码静查|VERIFIED|—|
|A07|审计任务 AI|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「任务 AI」及对应源码静查|VERIFIED|—|
|A08|审计财务解析|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「财务解析」及对应源码静查|VERIFIED|—|
|A09|审计财务确认|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「财务确认」及对应源码静查|VERIFIED|—|
|A10|审计财务顾问|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「财务顾问」及对应源码静查|VERIFIED|—|
|A11|审计知识库问答|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「知识库问答」及对应源码静查|VERIFIED|—|
|A12|审计文档摘要|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「文档摘要」及对应源码静查|VERIFIED|—|
|A13|审计标签提取|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「标签提取」及对应源码静查|VERIFIED|—|
|A14|审计旧会话记录|核对调用、输入、身份、范围、预览确认、重放及超时|14 号清单「旧会话记录」及对应源码静查|VERIFIED|—|
|B01|Go 注入编排|Engine 依赖 Domain、Model，原程序可构建|双模式构建、AgentToolsEngineConfirmation|VERIFIED|—|
|B02|结构化输出|仅 steps、tool、args 可解析|StrictModelIntent|VERIFIED|—|
|B03|非法字段及工具|拒绝多余字段、未知动作和错误参数|StrictModelIntent、AgentToolsRejectInvalidParameters|VERIFIED|—|
|B04|权限边界|配对、错误主体、实例或会话不能代替本机授权|AgentLocalHTTPAndRestart、AgentToolsAccessAndRollback|VERIFIED|—|
|B05|操作边界|逐项核对注册表，无 SQL、命令、任意文件或授权工具|planner.go registry 静查、StrictModelIntent|VERIFIED|—|
|B06|正文隔离|业务文本不触发额外动作|AgentPlanningBoundaries、AgentToolsHealthHabitNote|VERIFIED|—|
|B07|本机优先|已识别命令不调用模型|agent07-smoke、AgentReviewLocalFollowUp|VERIFIED|001|
|B08|缺参及多轮|同会话可连续补齐，不误投，超长拒绝|AgentReviewLocalFollowUp|VERIFIED|001|
|B09|模糊语义|空步骤要求补充，未自动写入|AgentReviewEmptyIntent|VERIFIED|004|
|B10|复合意图|多目标按序，同一版本目标拆开|AgentReviewConflictingSteps|VERIFIED|003|
|B11|金额依据|拒绝片段，保留合法小数|AgentReviewNumericEvidence|VERIFIED|002|
|B12|类型约束|复核日期、单位、对象及操作|AgentToolsRejectInvalidParameters|VERIFIED|—|
|B13|工具声明|11 项带参数、身份、风险、权限、预览确认、幂等、撤销和上限|planner.go:29 静查、tools.png|VERIFIED|—|
|B14|计划绑定|渠道、主体、会话、实例、版本、期限及参数由服务端绑定|AgentLocalHTTPAndRestart、AgentConfirmRaceVersionAndExpiry|VERIFIED|—|
|B15|状态与回执|接收处理、待补充确认、执行、终态分离，逐步回执|engine.go 静查、AgentRollbackAndPartial、agent07-smoke|VERIFIED|—|
|B16|确认前变化|版本或业务前提变化拒绝执行|AgentConfirmRaceVersionAndExpiry|VERIFIED|—|
|B17|过期计划|超时不可再确认|AgentConfirmRaceVersionAndExpiry|VERIFIED|—|
|B18|并发确认|并发请求只有一次取得执行权|AgentConfirmRaceVersionAndExpiry|VERIFIED|—|
|B19|重复请求|同号重放不多写，异参冲突|AgentLocalHTTPAndRestart、review07-storage|VERIFIED|—|
|B20|局部回滚|单域失败不残留，复合失败保留先前已提交步骤并停止|AgentRollbackAndPartial|VERIFIED|—|
|B21|未知结果|提交后丢回执不得盲目重投|AgentLostReceiptAfterDomainCommit|VERIFIED|—|
|B22|隐私复核|历史展示与确认均再查账本条件|AgentPrivacyOnHistoryAndBeforeConfirm|VERIFIED|—|
|B23|敏感发送许可|未授权财务不发模型|AgentFinancialConsentAndNumericEvidence、agent07-smoke|VERIFIED|—|
|C01|task.list|真实查询未完成任务|AgentToolsTaskLifecycle、plan-390|VERIFIED|—|
|C02|task.create|确认才创建一条|AgentToolsTaskLifecycle、review07-ui|VERIFIED|—|
|C03|task.update|改指定任务并复查版本|AgentReviewConflictingSteps|VERIFIED|003|
|C04|task.complete|指定任务完成|AgentReviewConflictingSteps|VERIFIED|—|
|C05|task.undo|恢复未完成状态|AgentToolsTaskLifecycle|VERIFIED|—|
|C06|calendar.query|按日期范围走日历投影|AgentToolsCalendar|VERIFIED|—|
|C07|health.drink|校验量和日期后记录|AgentToolsHealthHabitNote|VERIFIED|—|
|C08|habit.check|核对对象并打卡|AgentToolsHealthHabitNote、AgentReviewConflictingSteps|VERIFIED|003|
|C09|note.create|复用原备忘录存储|AgentToolsHealthHabitNote|VERIFIED|—|
|C10|finance.preview|只生成待确认步骤|AgentToolsFinance、AgentReviewNumericEvidence|VERIFIED|002|
|C11|finance.confirm|只接受服务端已绑定步骤，重放一笔|AgentToolsFinance、AgentReviewLocalFollowUp|VERIFIED|—|
|D01|多模型管理|新增、编辑、读取与上限布局|review07-models、ModelProfileLegacyAndAtomicChange|VERIFIED|012|
|D02|默认模型|历史默认值和配置版本可读|ModelProfileLegacyAndAtomicChange、models07-smoke|VERIFIED|—|
|D03|场景模型|agent、chat、image 路由及显式选择|AgentModelRouteScenesRemoteConsent、review07-models|VERIFIED|—|
|D04|备用范围|仅同一发送范围允许切换|AgentModelRouteFallbackAndIsolation|VERIFIED|—|
|D05|本地配置|旧本机配置可用|ModelProfileLegacyLocal|VERIFIED|—|
|D06|兼容协议|按项目既有协议处理模拟响应|ModelProfileGeneration、AgentModelInterruptRecoveryAndProbe|VERIFIED|—|
|D07|超时中止|上游延迟有界，取消停止|AgentModelInterruptRecoveryAndProbe|VERIFIED|—|
|D08|模型异常降级|异常无落账，本地命令仍可执行|AgentPlanningBoundaries、agent07-smoke、主烟测|VERIFIED|—|
|D09|测试连接|固定输入并可处理错误|phase04-wechat、models07-smoke|VERIFIED|—|
|D10|能力探测|返回实际探测结果|AgentModelInterruptRecoveryAndProbe|VERIFIED|—|
|D11|调用统计|并发统计与重读|AgentModelUsageParallelAndRedaction|VERIFIED|—|
|D12|用量统计|仅统计有上报的用量|models07-smoke、AgentModelUsageParallelAndRedaction|VERIFIED|—|
|D13|发送范围说明|展示目标，远端需确认|AgentModelRouteScenesRemoteConsent、models-list|VERIFIED|012|
|D14|密钥保护|配置与异常响应不回显完整密钥|ModelProfileDraftAndPrivacy、AgentModelUsageParallelAndRedaction|VERIFIED|—|
|D15|调用时配置变化|停用过时响应|AgentModelChangeDuringCall|VERIFIED|—|
|D16|真实服务表现|真实模型语义、用量与费用核实|仅模拟协议，未调用真实服务|IMPLEMENTED|P07-04|
|E01|历史与当前会话|可选择、区分同日会话|history-phone、agent07-smoke|VERIFIED|010|
|E02|新建会话|切换上下文并保护草稿|agent07-smoke、review07-ui|VERIFIED|005|
|E03|输入与发送|组合事件不误发，快捷键单次发送，空白有提示|review07-ui|VERIFIED|011|
|E04|停止等待|中止等待并允许核对|review07-ui、agent07-smoke|VERIFIED|—|
|E05|模型选择|绑定配置版本并展示范围|agent07-smoke、actions|VERIFIED|010|
|E06|工具能力|可展开、Esc 收起|review07-ui、tools|VERIFIED|—|
|E07|计划卡片|请求、待确认、已执行可区分|plan-390、done|VERIFIED|—|
|E08|编辑计划|可修改，失效时保留草稿禁止提交|agent07-smoke、stale|VERIFIED|009|
|E09|确认计划|实际写入并保留键盘焦点|review07-ui、done|VERIFIED|008|
|E10|取消计划|取消后不能执行|agent07-smoke、review07-ui|VERIFIED|—|
|E11|执行结果|分辨步骤与失败反馈|agent07-smoke、AgentRollbackAndPartial|VERIFIED|—|
|E12|结果回查|丢包或异常嵌套结构用原号核对|agent07-smoke、review07-ui|VERIFIED|009|
|E13|首次离线|原处重读，不发写请求|offline、review07-ui|VERIFIED|011|
|E14|旧入口草稿|拒绝离开保留聊天、导入正文和只改日期的任务输入|review07-ui|VERIFIED|005|
|E15|重复挂载|12 次进出，读请求不随次数累加|review07-compat|VERIFIED|—|
|F01|旧库升级|结构 v1 正确注册，可重复打开|AgentUpgradeLegacyAndSchemaGuard、review07-storage|VERIFIED|—|
|F02|兼容拒绝|未知版本及残缺结构不放行|DaybookBackupCLI、AgentUpgradeLegacyAndSchemaGuard|VERIFIED|016|
|F03|备份摘要|计划及操作计入摘要|DaybookBackupCLI|VERIFIED|016|
|F04|恢复写入|恢复后可回查、确认并重启核对|review07-storage|VERIFIED|—|
|F05|数据保留|明确正文、幂等及审计用途与期限|14 号文档、store.go 静查、1002 计划回读|VERIFIED|—|
|F06|版本展示|接口和诊断页面均显示 v1|review07-compat、schema|VERIFIED|—|
|F07|回退|旧工具和旧备份独立恢复|review07-storage|VERIFIED|—|
|F08|离线外壳|升级失败保留队列，恢复后同号同步|habit-upgrade-smoke|VERIFIED|—|
|G01|桌面与窄屏|内容宽度受控，输入区可达|plan-1024 至 plan-1920|VERIFIED|006|
|G02|移动横竖屏|旋转后可见当前回合，表单不越界|plan-390、plan-740、plan-844|VERIFIED|006、007|
|G03|深浅色和大字|深色控件与色板一致，字体放大可用|review07-compat、large-font|VERIFIED|006|
|G04|长回复与代码表格|保留原文本、可滚动，不解析 HTML|reply、review07-compat|VERIFIED|—|
|G05|加载、空、错误|状态明确，恢复入口可用|loading、empty、offline|VERIFIED|011|
|G06|大历史和长计划|最近 100 条可用，长计划末尾可达|history、long-end、review07-storage|VERIFIED|—|
|G07|模型保存结果|反馈滚入可见区|models-saved|VERIFIED|013|
|G08|模型操作焦点|取消、刷新、冲突和断网均有落点|review07-models|VERIFIED|014|
|G09|移动按钮尺寸|场景分配与刷新至少 44px|review07-models|VERIFIED|015|
|G10|真机输入与手势|软键盘、候选框、安全区和读屏复核|桌面触控与组合事件模拟，缺真机|IMPLEMENTED|P07-04|
|G11|浏览器菜单缩放|原生缩放后布局和焦点可用|仅 CDP 页面缩放与断点模拟|IMPLEMENTED|P07-04|
