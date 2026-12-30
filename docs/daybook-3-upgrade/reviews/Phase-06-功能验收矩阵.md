# Phase 06　功能验收矩阵

2026-12-30 · 第一轮独立审查及修复后第二轮复核 · `daybook-3-upgrade` / `991b68b238e6bbec775a30ac1cd8bafd2ce7c6ed` + 未提交的 Phase 06 工作区。原有 24 项内容修改、21 个未跟踪文件，暂存为空。结论 **CONDITIONAL_PASS**。

依据会话原始 Phase 06 六节要求、UI 专项和 [13 设计](../13-全局搜索与快捷操作.md)。共 72 个核对点，VERIFIED 68，IMPLEMENTED 3，NOT_APPLICABLE 1。PARTIAL、NOT_STARTED、FAILED、BLOCKED、DEFERRED 均 0。VERIFIED 限对应证据的条件，未覆盖全部设备和数据组合。数字问题指 [PH06-BUG 同尾号](Phase-06-问题与修复记录.md)。

每行通过下表关联实现、前端入口、接口、持久化和依赖。前端相对 frontend/pages/palette，服务相对 /api/。

|域|入口与实现|接口、数据及依赖|
|---|---|---|
|S|页头、侧栏、首页 → panel.js、model.js、results.js、adapters.js、locate.js|POST discover → backend/discover.go、discover_sources.go、discover_calendar.go 和 internal/finance/discover.go。原业务 SQLite 只读，应用实例、日历可见性及知识库身份参与，结果仅内存|
|D|搜索 → 设置项 → model.js 与 settings/catalog.js|本地目录过滤并聚焦 #settings 子路由，无新增设置写入|
|M|frontend/app/main.js、shell.js → panel.js 和 model.js|依赖原导航、偏好及主题，最近文档读 knowledge/home，收藏与最近命令按实例存本机 ID，查询词仅当前标签页内存，旧记录沿用 #search|
|C|命令、新增或快捷语法 → capture.js 与 capture-fields.js 的 operation|复用各行领域写入接口与原 SQLite 表，财务选项来自 finance/choices。饮水可用原离线队列。语法解析本地完成，表单未确认不落库|

测试证据对应[测试报告](Phase-06-测试执行报告.md)的独立命令。G 后端专项，N Node，P 面板，C 新增，L 定位，Q 新增复审，R 定位复审，U 视觉，W 跨页，B 综合及导航，T 重启和恢复。

## 统一搜索与原件

|编号|需求|入口与实现|验收条件和实际核对点|测试证据|问题或边界|结果|
|---|---|---|---|---|---|---|
|R06-001|待办|S|标题正文标签命中，归档或删除不返回，按 ID 打开任务详情|G P L|009|VERIFIED|
|R06-002|日程|S|按日历可见性检索，区分重复实例与跨日的定位日|G L W|010|VERIFIED|
|R06-003|备忘录|S|在原记录搜索标题、正文和标签，按 ID 读取新正文|G L W|009|VERIFIED|
|R06-004|知识库文档|S|按可见编辑范围读取，打开正确的书和文档|G L|009|VERIFIED|
|R06-005|知识库笔记|S|在当前用户的未删除笔记中命中并打开对应卡片|G L|009|VERIFIED|
|R06-006|倒数日|S|排除归档，原件显示目标日和备注|G L|009|VERIFIED|
|R06-007|已授权财务|S|本机主动单选、完成迁移且隐私允许才返回，详情复核|G P L|无|VERIFIED|
|R06-008|设置项|D|按设备过滤并跳到饮水目标等实际控件|N P|无|VERIFIED|
|R06-009|业务适配器|S|按来源注册，日期、权限、删除、摘要各自处理|G P|无|VERIFIED|
|R06-010|统一结果|S|核对 source/sourceId/instance/title/summary/date/route/capabilities 及附加实例|G L|无|VERIFIED|
|R06-011|中文|S|中文输入和命中正文|P W|无|VERIFIED|
|R06-012|长关键词|S|200 字完整高亮，方向键展开可读，超长有界|G W|009|VERIFIED|
|R06-013|特殊字符|S|按字面匹配，特殊符号安全显示|G N P|无|VERIFIED|
|R06-014|同名对象|S|相同标题按不同 ID 定位|L R|无|VERIFIED|
|R06-015|防抖|S|连续输入只发送稳定词|P|无|VERIFIED|
|R06-016|取消与迟到|S|切词、关闭或更换范围后旧请求不覆盖新结果|P L|无|VERIFIED|
|R06-017|分组|S|各组保留标题、状态和可用结果|P U|无|VERIFIED|
|R06-018|来源过滤|S|单选生效，默认来源不含财务|N P|无|VERIFIED|
|R06-019|日期过滤|S|含首尾，设置排除，日程最大 366 天|G P W|010|VERIFIED|
|R06-020|键盘选择|S|上下键选择、回车查看、Esc 退回|P U W|014|VERIFIED|
|R06-021|分页|S|19 条按 8、8、3 翻页，原件返回保留页码|P R|无|VERIFIED|
|R06-022|最近搜索|S|已确认普通词保存在本页内存，敏感专选排除|P N|无|VERIFIED|
|R06-023|清空历史|S|点击清除后无历史项|P|无|VERIFIED|
|R06-024|空状态|S|无结果有说明，移动端搜索框稳定|U|011|VERIFIED|
|R06-025|加载与局部失败|S|等待、单源失败、多源失败可区分并定位单组重试|P U|013、015|VERIFIED|
|R06-026|切换模式|S|本次面板内保留检索词和筛选，重复点击不重置|U|012|VERIFIED|
|R06-027|原件失效|S|删除、实例变化、无权限立即提示并去掉失效结果|G L|无|VERIFIED|
|R06-028|原件恢复|S|网络失败、无效响应及超时保留重试，配对失效关闭|R U|005–008|VERIFIED|
|R06-029|既有检索入口|M|原记录搜索能读到新增行，任务、日历、知识库、账本检索仍使用原入口|W B|各域旧筛选未逐项手测|VERIFIED|
|R06-030|未来项目与目标|S|保留适配器登记方式，未启用模块不生成按钮|设计 13|仅外延业务|NOT_APPLICABLE|

## 命令面板

|编号|需求|入口与实现|验收条件和实际核对点|测试证据|问题或边界|结果|
|---|---|---|---|---|---|---|
|R06-031|桌面入口|M|Ctrl+K 及 Alt+Shift+K 可打开|P W|无|VERIFIED|
|R06-032|macOS 组合键|M|⌘K 与 ⌘⇧A 使用 metaKey 的实际系统分发|main.js 537–540|无 macOS 实机|IMPLEMENTED|
|R06-033|触控入口|M|手机侧栏、页头可点击进入|P U|无|VERIFIED|
|R06-034|跳转已启用页面|M|命令按导航与可用性生成，顶层页面可达|N B W|全页走导航，命令抽测|VERIFIED|
|R06-035|打开设置|M|搜索设置命令、打开、前进后退|P W|无|VERIFIED|
|R06-036|创建待办|C|从命令进入待办表单|C Q|无|VERIFIED|
|R06-037|创建日程|C|从新增动作打开可选日历的表单|C U|无|VERIFIED|
|R06-038|创建备忘录|C|打开后能输入并保存|C W|无|VERIFIED|
|R06-039|开始专注|C|确认分钟数后启动一次|C|无|VERIFIED|
|R06-040|进入财务记账|C|进入收支编辑并要求显式选项|C U|无|VERIFIED|
|R06-041|最近文档|M|最近列表可返回实际文档|L|无|VERIFIED|
|R06-042|进入全局搜索|M|执行命令后可以继续检索|P|无|VERIFIED|
|R06-043|切换主题|M|打开主题命令即时切换|P|无|VERIFIED|
|R06-044|筛选命令|M|输入设置可找到对应动作|W|无|VERIFIED|
|R06-045|最近使用|M|执行过的命令再次打开可见|P|无|VERIFIED|
|R06-046|收藏|M|固定后和最近去重，显示双重状态|P N|无|VERIFIED|
|R06-047|关闭与还焦|M|Esc 逐层返回，恢复原滚动、焦点或选区|P C R W|无|VERIFIED|
|R06-048|输入法保护|M|组合事件进行中不得触发提交或全局命令|C P|合成事件|VERIFIED|
|R06-049|真实输入法与编辑器组合|M|真实候选确认、编辑器保留键和浏览器抢键|main.js、P|缺少实机组合验证|IMPLEMENTED|

## 快速新增与语法

|编号|需求|入口与实现|验收条件和实际核对点|测试证据|问题或边界|结果|
|---|---|---|---|---|---|---|
|R06-050|快捷入口|M|Ctrl+Shift+A 代码路径与替代 Alt+Shift+A / 触控可用|C U|浏览器保留键用替代|VERIFIED|
|R06-051|待办写入|C|tasks 保存并确认有效编号，丢响应同号重试|C Q|003|VERIFIED|
|R06-052|日程写入|C|calendar/events/create 全天或定时，开闭区间正确|C Q U|004|VERIFIED|
|R06-053|备忘录写入|C|save 使用 kind=note，刷新及重启可读|C W T|无|VERIFIED|
|R06-054|饮水|C|health 的 drink 动作，离线队列仅接纳合法日期和量|C Q|002|VERIFIED|
|R06-055|健康|C|health 复用指标和测量写入，横屏提交可见|C U|004|VERIFIED|
|R06-056|习惯|C|tasks/habits 新建每日习惯并回读|C|无|VERIFIED|
|R06-057|支出|C|finance/save 明确账户、分类后写入支出|C U|004|VERIFIED|
|R06-058|收入|C|finance/save 写入收入并回读|C U|004|VERIFIED|
|R06-059|倒数日|C|countdowns/save 保存，结果未知禁止重放|C|旧接口无请求号|VERIFIED|
|R06-060|知识库速记|C|knowledge/notes/save 按已确认范围保存|C|无|VERIFIED|
|R06-061|原工作区保护|M|保留未保存表单、滚动、输入、选区，新增后返回|P C W|001|VERIFIED|
|R06-062|草稿取消保护|C|预填后离开要确认，返回可恢复原命令|Q|001|VERIFIED|
|R06-063|防重复与未知结果|C|双击一次写入，异常回执不报成功|C Q|003|VERIFIED|
|R06-064|冲突、断网或配对失效|C|409 保留输入，401 锁定并可复制，恢复后核实结果|C Q|无|VERIFIED|
|R06-065|/t|C|确定性待办标题预填|N C|无|VERIFIED|
|R06-066|/n|C|确定性备忘录正文预填|N W|无|VERIFIED|
|R06-067|/w|C|确定性毫升数预填|N Q|无|VERIFIED|
|R06-068|/e|C|金额和说明预填，类别和账户不猜测|N C|无|VERIFIED|
|R06-069|/f|C|预填专注时长，经确认执行|N C|无|VERIFIED|
|R06-070|参数缺失|C|仅进入表单，校验前不写入，不调用模型|N C|无|VERIFIED|
|R06-071|响应式与深浅色|M|横竖屏十一种表单、长文本与小屏状态可操作|U Q|004、011、014|VERIFIED|
|R06-072|真机视口|M|实际软键盘、安全区和横竖切换仍可见|U 仅模拟|待设备复验|IMPLEMENTED|
