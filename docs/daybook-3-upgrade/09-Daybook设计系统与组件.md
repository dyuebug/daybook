# 09　Daybook 设计系统与基础组件

## Phase 11 关联工作区

四类列表共用常驻搜索、结果状态、两行摘要和分页。详情完整保留正文，移动端项目分区按四列两行显示。动态区类型和标题分开，保留可区分的末尾。主题、字号、间距和焦点沿用公共变量。编辑表单单独滚动字段，保存及错误留在字段外。列表和弹窗重绘时优先尊重用户已移动的焦点。见[视觉及操作证据](reviews/Phase-11-测试执行报告.md)。

## Phase 09 通知与规则

通知列表与规则共用行布局、状态标签、动作组和主题变量。长标题自然换行，标签顶对齐，危险操作不扩展成整行主按钮。规则反馈紧邻提交区，必要时滚入底栏上方。Esc 遵循草稿确认，操作后回到原行或发起控件。离线提示和空状态互斥。[双模式验证](reviews/Phase-09-测试执行报告.md)。

## Phase 08 微信授权

微信与 QQ 连接组件中，状态提示使用 --sub，明确成功使用 --success，错误使用 --danger 并保留文本。微信权限区显示选中数量、总开关效力和未保存状态。定位按钮只移动焦点，实际保存仍由提交按钮执行。冲突后聚焦反馈并保留输入。后台刷新在重绘前读取当前焦点，保留展开状态，不打断面板外的键盘输入。长模型名用原生 details 展开，连接摘要随容器切换四列和两列。[界面验证](reviews/Phase-08-测试执行报告.md)。

2026-12-29 · Phase 02 · 起点 `4d6c134` · [交互目标](04-UI设计与交互规划.md) · [测试与复现](06-测试与验收策略.md#phase-02) · [任务](22-开发进度与任务清单.md)

## Phase 07　对话与计划

助手采用现有的 --paper、--ink、--sub、--warning、--danger 和 --green。用户输入靠右，执行回执以步骤、状态文字与边线表达。写入计划保留版本、失效时间与明确确认动作。长回复按纯文本保留换行，长串折行。代码和表格不作为 HTML 执行，也不提供富文本表格排版。

工作区按可用高度排布工具栏、对话滚动区、输入区。横屏可滚动核对计划末尾。旋转保留当前回合，用户回看历史时不抢滚动。键盘确认后焦点返回结果，模型设置保存后反馈进入视口。移动场景按钮至少 44px，工作区紧凑操作最低 40px。主题截图等待色板与过渡稳定。见[专项实测](reviews/Phase-07-测试执行报告.md)。

## 在哪里使用

从设置 → 外观与显示进入。本机与已配对浏览器都可即时预览。每个来源、每个浏览器单独保存，切换协议、端口、浏览器或设备时不会自动同步。无需点击“保存目标”。同源其他标签页接收存储变更。切换主题只改根属性、选择状态和局部颜色，保持当前输入、选区及模型草稿。修改密度或字号会重新排版。

初始选项为跟随系统、松绿、舒适、标准字号。可选浅色或深色、湖蓝／鸢尾／蔷薇、紧凑、较小或较大。系统或用户任一要求减动时生效。偏好对象保存在 `daybook.appearance.v1`，字段为 mode、accent、density、font、reduce。每项按白名单解析，损坏内容回到缺省，写入失败时显示“无法保存，仅本次有效”。不上传、不写 SQLite、不随整库备份迁移。

[启动脚本](../../frontend/app/appearance.js) 在 head 内先于 CSS 同步设置 data-theme、data-accent、data-density、data-font、data-motion 及主题色。业务可监听 `daybook:appearance`，以 `window.daybookAppearance.value` 读首值，以 `set({ mode: 'system' })` 局部更新。不要将存储内容拼进样式。首屏测试在 body 建立前记录根属性，不能据此推断所有真机首帧都无闪烁。

## 变量与视觉层次

沿用原有纸面和松绿，正文与数字优先，面板靠边线、留白分组。首页保留已有山景，在暗色下压低背景亮度。继续用仓库内 Lucide 精灵和可访问按钮名称，图标自身 aria-hidden。组件优先引用[变量表](../../frontend/app/tokens.css)，公共布局见[设计规则](../../frontend/app/design.css)，业务局部选择器留在各自 CSS。

| 语义 | CSS 变量 | 默认值或用法 |
|---|---|---|
| 页面、内容、悬停、选择 | `--canvas --paper --hover --light` | 浅色 #f5f7f3 / #fffffd，暗色 #141c1b / #1d2826。悬停混入正文，选中混入强调色 |
| 正文、次要、弱化 | `--ink --sub --muted` | 浅色 #1c352e / #465e56 / #596d65，暗色 #e3eee9 / #bfd0c9 / #a2b9af |
| 强调与按钮文字 | `--green --on-accent --accent-hover --accent-day --accent-night` | green 沿用原变量名，随强调色切换。pine、blue、iris、rose 各有 day/night 版本 |
| 反馈、图表 | `--success --warning --danger --info --violet` | 颜色配合文字、图标或形状。业务账本保留自选收支色，暗色金额提亮 |
| 分割、输入框、焦点 | `--line --edge --focus` | 键盘焦点有轮廓，增强对比度时提高边线强度，强制色使用系统 Highlight、CanvasText |
| 空间、栅格 | `--space-1` 至 `--space-6`、`--gap --side --content-max --panel-inset` | 4 至 24px，步长 4px。栏宽基值 228px，内容宽度基值 1280px，间距 20/12px |
| 字族、字号、行高 | `--font-ui --display --font-base --font-small --font-control --font-heading --font-title --leading` | 中文回退，等宽数字。根字号 14/15/17px，正文行高 1.55。已有专用 px 字号按模块迁移 |
| 控件和行 | `--control-height --row-height --row-space` | 桌面舒适 40/62/12px，紧凑 34/46/7px。粗指针或 ≤980px 时前两项 44/56px |
| 圆角、投影、遮罩 | `--radius --panel-radius --shadow --overlay-shadow --veil` | 控件 8px，面板 13px，暗色面板无投影。原生模态层负责顶层遮挡 |
| 动画、层级 | `--duration --ease --z-shade --z-nav --z-menu --z-toast` | 常规 150ms，减动时停过渡、缩短动画、取消平滑滚动。层级基值依次为 3、4、8、10 |

设置在 1240px 以上两列，窄屏分行，极窄屏强调色两列。记录主值与时间在 740px 以下堆叠。偏好控件保留原生键盘行为，选中靠文字、边框及勾选共同区分。已有业务表格、时间轴和画布可局部滚动。

## 组件目录

模块均位于 frontend。以下按用户可见行为划分，未引入运行时依赖。共享入口为 [ui](../../frontend/shared/ui.js)、[forms](../../frontend/shared/forms.js)、[controls](../../frontend/shared/controls.js)、[dialog](../../frontend/app/dialog.js)。按需加载 [controls.css](../../frontend/shared/controls.css) 和 [dialog.css](../../frontend/app/dialog.css) 中的规则，入口已统一引用。

| 组件 | 入口 | 接入和行为 |
|---|---|---|
| Button | ui.btn | 新建、列表、编辑动作，默认 type=button，图标按钮传可访问名称，提交按钮显式 submit |
| Input | forms.field | 目标、标题、金额等，复用原生输入约束与错误边框 |
| Textarea | forms.textArea | 普通记录备注，保留换行和长度限制 |
| Checkbox | forms.check | 提醒、用药，保留已有互斥规则 |
| Radio | controls.radio | 设置主题、强调色、密度，同组同名，方向键切换 |
| Switch | controls.switchField | 减少动画，复选框带 switch 角色，空格切换 |
| Select | forms.choose / 原生 select | 任务优先级，字号另用固定值和中文标签 |
| DatePicker | field 的 date 类型 | 记录日期，保留日期上下限与允许无日期待办的逻辑 |
| TimePicker | field 的 time 类型 | 提醒时间，选择器由浏览器提供 |
| Dialog | forms.dialog + dialog.show | 普通编辑、配对、查找。进入首个字段，关闭运行清理并尝试回焦 |
| Drawer | controls.drawer | 原生 dialog，Esc、关闭、还焦。Phase 03 由 [openDetail](../../frontend/app/detail.js) 接入饮水详情，业务自行管理历史与未保存拦截 |
| Dropdown | controls.dropdown | 独立验证，details/summary，外点、Esc、边界对齐 |
| Tooltip | controls.tooltip | 设置说明，悬停、焦点、aria-describedby、Esc |
| Tabs | controls.tabs | 独立验证，方向键、Home、End、焦点和关联面板联动 |
| Badge | ui.badge | 记录类型图标，旁边有真实文本 |
| Toast | dialog.toast | 保存、网络、待同步等，状态和警报语义分开 |
| Progress | controls.progress | 首页饮水目标，原生 progress，按钮内用 inline，限幅且不改变原始数值 |
| Pagination | ui.pager | 原记录上一页、下一页及当前页语义，保留多取一条的判断 |
| EmptyState | ui.empty | 体重等记录无数据、搜索无匹配，可携带新增动作 |
| Skeleton | controls.skeleton | 本机设置、列表首次读取，配合 status 文字 |
| ErrorState | controls.errorState | 首次失败显示重试，同页读取失败保留旧内容 |
| ConfirmDialog | dialog.confirmDialog | 从新建返回类型选择时确认放弃修改，断开配对确认，默认聚焦取消 |
| FormField | forms.formField | 标签包裹原生控件，点击标签可聚焦，标题作为文本处理 |

### 模板与交互边界

- 标题、名称、属性、选项和错误内容经过转义或 textContent 写入。btn 的 body、empty 的 action、表单 attrs/control/content/remove、抽屉和菜单内容、标签页 item.html 仅接收受信模板，动态片段先 esc。旧账本弹窗标题保留已经编码的实体。倒数日日期名称在局部模板单独建 span。
- 新组件的容器调用 `mountControls(root, signal)`，销毁时中断 signal 或调用其返回的清理函数。每组面板 id 在文档中唯一。原生控件支持 disabled 和 :focus-visible，错误不靠颜色单独表达。嵌套确认取消后保留下层表单，Esc 优先关闭顶层。
- 提交使用原表单的 aria-busy 和锁，超过 180ms 更新按钮文案。普通记录提交后可按 Esc 离开，已发请求继续等待回执。旧回执只关闭自己打开的表单，不能关闭下一条草稿。输入法组合期间抑制快捷提交。财务、日历、知识库、备忘录继续使用原保存和离页策略。

## 反馈和生命周期

| 情形 | UI 和处置 |
|---|---|
| 保存中、已确认 | 按钮显示保存中或连接中。同一表单禁止重复发送。确认后才提示成功 |
| 写入成功、刷新失败 | 保留成功语义并提示刷新失败，列表显示上次数据和仅读重试 |
| 输入错误、请求被拒 | 表单内 output 就地保留失败原因和输入，配对失效走原配对保护 |
| 结果未知 | WRITE_UNKNOWN 使用原异常说明，先核对。关闭页面不表示写入取消，不能自动重新发送 |
| 待同步 | 饮水进入原离线队列后标记本机暂存，需配对时单独提示，健康管理可核对 |
| 版本或数据冲突 | 409 显示冲突，保留草稿，不强制覆盖 |
| 暂不可用、断网 | 503 与网络中断分别反馈，已有内容与失败状态共存，可重试读取 |

[工作区适配器](../../frontend/shared/workspace.js) 的约定如下。[外观设置](../../frontend/pages/settings/appearance.js) 已接入挂载和销毁，其他钩子由具备相应业务的工作区提供。

1. mount(root) 为这一轮挂载建立独立 signal，重复挂载同一根幂等。换根前 destroy。
2. refresh 和 navigate 共用读取作用域。传递 signal，异步返回后调用 current() 检查归属再更新 DOM。
3. canLeave 询问业务或使用默认在途保存判断。调用方负责拦截导航、等待和确认。
4. flush 显式等待业务保存，同时调用共享同一 Promise。保存期间若仍能输入，调用方要按自己的脏标记处理下一轮。
5. destroy 作废读取、解除监听并通知业务，不自动保存。不得将销毁当成写入成功。

## 迁移边界与回退

已接入设置基础区、公共表单与弹窗、记录列表和空态、首页饮水条。公共导航、首页、统计、账本、助手、模型、备忘录和任务部分沿用现有布局并适配明暗。倒数日和知识库未保存局部主题时继承全局，明确选择后仍优先局部明暗，现有二态按钮不能直接重置为跟随。知识库密度独立。习惯与健康保留 12 色及局部主题，可切回跟随日序强调色。

待分批接入的有专业编辑器、日历画布、任务详情、财务高级表单和各模块内部菜单。Drawer、Dropdown、Tabs 已独立测试，既有工作区没有被批量替换。局部硬编码颜色、私有图表和第三方渲染仍需随模块逐页验收。现有失败反馈并非所有接口都有同一结构。

外壳 v14 开始缓存启动脚本，Phase 02 修复版本为 v15，[Phase 03 导航](10-全局导航与工作区外壳.md)初版为 v16，独立复审为 v17，样式与模块依原清单发现。发布或回退需使用经过验证的整套程序、前端、worker 和资源清单。保留相应 v13 或 v14 旧资源以便失败回退，不清理浏览器数据，不删除待同步包。旧程序忽略新偏好键。无数据库迁移、API 或离线队列结构变更。

## 独立复审后的交互约定

- 设置同页同实例刷新保留正在编辑、已修改或提交中的目标表单。回执更新服务端基准，用户后续输入仍可主动提交。浏览器禁用存储时本机可无凭据尝试进入，外观更新提示仅本次有效。
- 普通记录的保存和删除共用表单锁，删除取打开时的快照。配对失效和实例变化时优先保留输入供复制。多行备注保留首行空白。翻页失败保留当前偏移，重试读取上次失败目标。
- 禁用标签页不参与键盘导航。提示支持焦点在外时 Esc 收起悬停说明和原位 Enter 再开。工作区 flush 在业务回调前登记当次保存，按挂载隔离。
- 侧栏收起后退出焦点顺序。触控目标、日历和边线的实测证据见[Phase 02 独立验收](reviews/Phase-02-独立审查与验收.md)。

## Phase 04 设置布局

复用外观面板、控件、语义颜色和作用域确认。以设置内容可用宽度为准，宽屏保持独立分类导航，窄屏和放大场景切换为列表和详情。显示系统减少动画与浏览器存储失败。见[设置中心](11-设置中心与配置迁移.md)。
