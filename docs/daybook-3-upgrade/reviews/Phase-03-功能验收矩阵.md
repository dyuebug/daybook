# Phase 03　功能验收矩阵

2026-12-29 · daybook-3-upgrade · `dffee07fe7213e48e94a97ff90b1e0753fdce3df` 上的未提交工作区 · 全局导航与页面布局重构 · [审查目录](README.md)

按原需求及附件导航专项拆成 61 项。VERIFIED 58，IMPLEMENTED 3。PARTIAL、NOT_STARTED、FAILED、BLOCKED、DEFERRED、NOT_APPLICABLE 各 0。M06、M07、M09 的设备体验有实现，缺实机确认。通过只覆盖所列条件，非全平台认证。

前端相对 frontend 或 frontend/pages，records 相对 backend/internal。缺陷列为 PH03-BUG- 后缀，详见[问题与修复记录](Phase-03-问题与修复记录.md)。按[执行报告](Phase-03-测试执行报告.md)中的日志名查证，人工编号见[清单](Phase-03-人工验收清单.md)。

| 证据 | 对应脚本或日志 |
|---|---|
| N、L、V | navigation-pages-smoke、navigation-layout-smoke、review03-layout |
| D、E、F、H | detail-smoke、review03-detail、review03-drafts、phase03-review 的 edge3 和 reverse |
| R、S、K | routing-smoke、smoke、calendar-workspace-smoke / knowledge-smoke / knowledge-mobile-smoke |
| G、T | go-audit 与 target 的实际用例、restore 独立恢复 |

| 编号 | 名称 | 原始需求 | 实现位置 | 前端入口 | 接口 | 持久化 | 依赖 | 验收条件 | 结果 | 实测证据 | 问题 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| A01 | 常用 | 今日、收集箱、全局日历和待办 | app/nav-layout.js、app/shell.js | 侧栏 / 更多 | 各原工作区读取 | 页面注册表 | shared/state.js | 四入口各一次且标题与视图一致 | VERIFIED | N L | - |
| A02 | 工作与计划 | 保留番茄专注、经典月历 | app/nav-layout.js、app/shell.js | 侧栏 / 更多 | 各原工作区读取 | 页面注册表 | shared/state.js | 点击可达且无项目目标占位 | VERIFIED | N | - |
| A03 | 生活与健康 | 习惯、健康、倒数日等有效入口 | app/nav-layout.js、app/shell.js | 侧栏 / 更多 | 各原工作区读取 | 页面注册表 | shared/state.js | 八项依注册表呈现真实工作区 | VERIFIED | N | - |
| A04 | 内容与知识 | 备忘录、知识库和搜索 | app/nav-layout.js、app/shell.js | 侧栏 / 更多 | 各原工作区读取 | 页面注册表 | shared/state.js | 定位原工作区并能搜索 | VERIFIED | N R | - |
| A05 | 个人财务 | 保留账本、资产及收支 | app/nav-layout.js、app/shell.js | 侧栏 / 更多 | 各原工作区读取 | 页面注册表 | shared/state.js | 账户子路径与记账首页能区分 | VERIFIED | N S | - |
| A06 | 数据与复盘 | 统计、复盘及习惯报告 | app/nav-layout.js、app/shell.js | 侧栏 / 更多 | 各原工作区读取 | 页面注册表 | shared/state.js | 五入口可达，日期范围有效 | VERIFIED | N S | - |
| A07 | 系统工具 | 仅展示真实助手和设置 | app/nav-layout.js、app/shell.js | 侧栏 / 更多 | 各原工作区读取 | 页面注册表 | shared/state.js | 本机助手可回，通知走铃铛，无虚设页面 | VERIFIED | N L H | - |
| A08 | 完整覆盖 | 保留所有有效入口 | app/nav-layout.js、app/shell.js | 侧栏 / 更多 | 各原工作区读取 | 页面注册表 | shared/state.js | 25 键和 3 个子入口，默认无重复 | VERIFIED | N R | - |
| B01 | 展开 | 展开应用导航 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 密集工作区仍可展开并保留设置 | VERIFIED | L | - |
| B02 | 收起 | 收起为窄栏 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 刷新保持所选宽度 | VERIFIED | L | - |
| B03 | 图标 | 图标模式保留跳转 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 68px 栏保留可识别按钮 | VERIFIED | L N | - |
| B04 | 分组 | 分组展开与折叠 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 开合状态持久化且当前组可识别 | VERIFIED | L | - |
| B05 | 高亮 | 当前页选中 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 可见入口唯一 aria-current，子路径匹配 | VERIFIED | N | - |
| B06 | 固定 | 固定和取消固定 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 常用区出现且原组不重复 | VERIFIED | L H | - |
| B07 | 定制 | 自定义常用入口 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 保存后刷新保留，取消不写入 | VERIFIED | L | - |
| B08 | 排序 | 非拖动排序 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 按钮上移下移调整同组次序 | VERIFIED | L H | - |
| B09 | 隐藏 | 隐藏不使用的入口 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 从菜单移除但旧 Hash 仍能打开 | VERIFIED | L H | - |
| B10 | 保存 | 布局本地持久化 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 跨标签开合不覆盖已保存的隐藏及槽位，冲突可拒绝 | VERIFIED | L V | 013 |
| B11 | 恢复 | 恢复默认布局 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 保存重置后再读为默认 | VERIFIED | L | - |
| B12 | 键盘 | 允许键盘访问 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 按键切页后焦点仍在当前导航 | VERIFIED | V | 012 |
| B13 | 权限 | 隐藏不改变后端权限 | app/shell.js、app/nav-layout.js | 侧栏 / 自定义导航 | 无新增服务接口 | localStorage 布局键 | 原生按钮与对话框 | 共享端无助手编辑项，直接地址回退，后端仍独立鉴权 | VERIFIED | L G | - |
| C01 | 标题 | 统一页面标题 | app/shell.js、app/navigation.css | 页头与内容区 | 沿用工作区 API | 原业务存储 | 设计系统 | 标题栏、文档标题与实际页面一致 | VERIFIED | N | - |
| C02 | 操作区 | 搜索和新增 | app/shell.js、app/navigation.css | 页头与内容区 | 沿用工作区 API | 原业务存储 | 设计系统 | 搜索结果匹配，新增记录能回读 | VERIFIED | N S | - |
| C03 | 工具栏 | 保留筛选、排序、更多操作 | app/shell.js、app/navigation.css | 页头与内容区 | 沿用工作区 API | 原业务存储 | 设计系统 | 日历、知识库、任务、账本原工具条和业务路径可用 | VERIFIED | S K | - |
| C04 | 信息层级 | 减少重复标题 | app/shell.js、app/navigation.css | 页头与内容区 | 沿用工作区 API | 原业务存储 | 设计系统 | 普通列表展示计数或查询词，长标题和金额可读 | VERIFIED | N H | - |
| C05 | 异常反馈 | 反馈不阻断当前操作 | app/shell.js、app/navigation.css | 页头与内容区 | 沿用工作区 API | 原业务存储 | 设计系统 | 迟到提醒不能覆盖已打开详情 | VERIFIED | H | 011 |
| D01 | 打开关闭 | 通用抽屉接入真实详情 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 按原件 ID 打开，关闭只销毁当前面板 | VERIFIED | D | - |
| D02 | 宽度 | 控制面板宽度 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 标准和加宽可切换，宽度实测变化 | VERIFIED | D | - |
| D03 | 焦点 | 管理焦点和归还 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 焦点留在抽屉，关闭返回触发项 | VERIFIED | D | - |
| D04 | Esc | 按 Esc 返回 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 无修改即退，有修改可取消 | VERIFIED | D | - |
| D05 | 历史 | 浏览器返回 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 后退关闭，前进及刷新重新读取 | VERIFIED | D | - |
| D06 | 拦截 | 保护未保存内容 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 单步、跨步后退、直接改地址拒绝时保留正文及位置 | VERIFIED | D E | 003 |
| D07 | 背景 | 阻止背景操作 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 底层不能取焦，快捷键不另开弹窗 | VERIFIED | D H | - |
| D08 | 取消读取 | 离开取消请求 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 读取取消、503 后重试成功，解绑不显示迟到正文 | VERIFIED | D E | 002 |
| D09 | 移动全屏 | 手机可操作 | app/detail.js、app/detail.css | 喝水记录 → 查看饮水详情 | GET /api/health | 仅历史定位 | shared/controls.js | 小屏全屏、正文和操作按钮可达 | VERIFIED | D | - |
| D10 | 保存备注 | 实际数据闭环 | app/detail.js、records/health_http.go | 喝水记录 → 查看饮水详情 | GET/POST /api/health | records、health_details、task_requests | shared/controls.js | 旧记录只改正文，空值可清除，其余字段与关联保留 | VERIFIED | E G T | 001 |
| D11 | 冲突重试 | 避免重复写入 | app/detail.js、records/health_http.go | 喝水记录 → 查看饮水详情 | GET/POST /api/health | records、health_details、task_requests | shared/controls.js | 双提交单写、双标签 409 不覆盖、丢回执重放只增一版 | VERIFIED | D H G | - |
| D12 | 失效 | 保护业务实例 | app/detail.js、records/health_http.go | 喝水记录 → 查看饮水详情 | GET/POST /api/health | records、health_details、task_requests | shared/controls.js | 断开后保留输入供复制，禁止继续写 | VERIFIED | E | 002 |
| M01 | 底栏 | 今日、待办、新增、日历、更多 | app/main.js、app/shell.js、app/navigation.css | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 默认五个按钮可操作 | VERIFIED | L N | - |
| M02 | 常用槽位 | 允许自定义 | app/main.js、app/shell.js、app/navigation.css、knowledge/mobile.js | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 设置槽位并刷新，知识库 800→801 恢复最新选择 | VERIFIED | V L | 014 |
| M03 | 更多 | 分组导航 | app/main.js、app/shell.js、app/navigation.css | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 支持遮罩、Esc、返回和焦点恢复 | VERIFIED | L N | - |
| M04 | 快速新增 | 新增入口 | app/main.js、app/shell.js、app/navigation.css | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 普通新增、账本记一笔、知识库新建可达 | VERIFIED | L S K | - |
| M05 | 高亮 | 当前页提示 | app/main.js、app/shell.js、app/navigation.css | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 直接入口或更多显示活动状态 | VERIFIED | N L | - |
| M06 | 安全区 | 底栏适配系统保留区域 | app/main.js、app/shell.js、app/navigation.css | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 实际有底部指示条设备上无遮挡 | IMPLEMENTED | V 人工 1 | - |
| M07 | 单手操作 | 常用操作单手可达 | app/main.js、app/shell.js、app/navigation.css | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 不同握姿实机可完成新增和返回 | IMPLEMENTED | V 人工 1 | - |
| M08 | 触控尺寸 | 足够点击面积 | app/main.js、app/shell.js、app/navigation.css | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 小屏可见侧栏和底栏按钮宽高至少 44 CSS px | VERIFIED | V | - |
| M09 | 软键盘 | 键盘弹出时避免遮挡 | app/main.js、app/shell.js、app/navigation.css | 手机底栏 / 更多 | 沿用原操作 | 本地布局键 | 可视视口与工作区 | 真实中文输入法展开收起不遮光标、保存和底栏 | IMPLEMENTED | L K 人工 2 | - |
| R01 | 原地址 | 原 Hash 继续有效 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 遍历 25 键直达并刷新，非法地址有回退 | VERIFIED | R | - |
| R02 | 日历深链 | 新版日历定位 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 按指定视图和日期恢复 | VERIFIED | R K | - |
| R03 | 经典月历 | 保留入口 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 经典视图与新版可分别进入 | VERIFIED | R N | - |
| R04 | 文档定位 | 知识库文档深链 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 返回前进后原文档标题一致 | VERIFIED | R K | - |
| R05 | 历史切换 | 前进后退可用 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 菜单返回、原工作区、路由竞争最终地址一致 | VERIFIED | R L | - |
| R06 | 刷新 | 刷新恢复 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 原页面、收集箱布局和详情 ID 可恢复 | VERIFIED | R L D | - |
| R07 | 滚动 | 后退恢复列表上下文 | app/positions.js、app/navigation.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 同标签返回第 2 页，首 ID 52、滚动 850，重新导航从首屏开始 | VERIFIED | H | 010 |
| R08 | 快速草稿 | 跨页不覆盖输入 | app/main.js、app/navigation.js、settings/models.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 跨页在途回执刷新列表，同名重输不被清空 | VERIFIED | F R | 007 008 |
| R09 | 设置草稿 | 切页和整页重载保护 | app/main.js、app/navigation.js、settings/models.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 目标、模型和快速输入可拒绝离开，409 重新加载需确认 | VERIFIED | F R | 004 005 |
| R10 | 实例边界 | 不串用另一实例的草稿 | app/main.js、app/navigation.js、settings/models.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 实例变化即卸载旧表单，503 后重试仍隔离 | VERIFIED | F | 006 |
| R11 | 焦点连续 | 重绘保留输入上下文 | app/main.js、app/navigation.js、settings/models.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 同实例模型表单焦点与选区不变 | VERIFIED | F | 009 |
| R12 | 异步 | 旧请求不覆盖新页 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 30 次切换和迟到读取后页面与地址一致 | VERIFIED | R H | - |
| R13 | 事件 | 避免重复绑定或触发 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 40 切换 40 次列表请求，12 次开关编辑器无重复按钮 | VERIFIED | H | - |
| R14 | 布局验收 | 桌面、窄屏、移动端 | app/navigation.js、app/main.js | 地址栏 / 前进后退 | 各工作区 API | Hash、标签内存 | 工作区生命周期 | 指定九档和六对临界宽度可用，无壳层横向溢出 | VERIFIED | N V | - |
