import { s, meta } from '../../shared/state.js'
import { btn, icon, esc } from '../../shared/ui.js'
import { general, displayDate, displayTime } from '../../shared/preferences.js'
import { appearancePanel } from './appearance.js'
import { notifications } from './notifications.js'
import { field } from '../../shared/forms.js'

const link = (id, route, title, detail) => `<a id="${id}" class="sc-link" href="#${route}">
  <span>${title}<small>${detail}</small></span>${icon('chevron-right',17)}</a>`
const section = (name, body) => `<section><h2>${name}</h2>${body}</section>`
const row = (id, label, text, control) => `<div class="sc-row"><label for="${id}">${label}<small>${text}</small></label>${control}</div>`
const select = (id, label, text, choices) => row(id, label, text, `<select id="${id}" data-general="${id}">${
  Object.entries(choices).map(([value, title]) => `<option value="${value}" ${general[id] === value ? 'selected' : ''}>${esc(title)}</option>`).join('')
}</select>`)
const status = (key, label, route) => `<a class="sc-status" href="#settings/${route}"><span>${label}</span>
  <strong data-status="${key}">读取中…</strong>${icon('chevron-right',16)}</a>`
const queue = () => `<div id="queue">${status('queue','习惯与健康同步队列','privacy')}</div>`

export function settingsContent(key, config, tests) {
  const local = s.local
  const goal = local ? `<section class="goal-panel"><h2>每日饮水目标</h2><form id="goal">${field('goal', '目标（mL）', s.goal, 'number', 'min="1" max="50000" required')}<button class="primary">保存目标</button></form></section>` : ''
  const model = local ? '<section id="assistant-models" aria-label="Agent 助手模型服务"></section>' : ''
  const devices = local ? `<section id="pair-device"><h2>手机配对</h2><p>在可信手机上打开共享 HTTPS 地址，粘贴配对码。配对后可读写记录、下载和恢复知识库备份。请先同步离线记录，重置会让所有旧配对失效。</p>
    <div class="chips">${btn('copy:pair', icon('smartphone',16) + '复制配对码','soft')}${btn('reset:pair','重置配对码','line')}</div></section>
    <section id="feed"><h2>全局 ICS 日历订阅</h2><p>在日历客户端选择从网址订阅。不含习惯和健康记录，笔记只显示类别。跨设备时替换为可访问的 HTTPS 服务地址。链接包含访问凭据，请勿公开。</p>
    <div class="chips">${btn('copy:feed',icon('copy',16)+'复制订阅链接','soft')}${btn('reset:feed','重置链接','line')}</div></section>` :
    `<section id="pair-device"><h2>已连接电脑端</h2><p>通知、订阅和目标请在电脑上管理。断开仅移除此浏览器的授权，请先确认已同步。</p>${btn('unpair','断开配对','line')}</section>`
  switch (key) {
    case 'index':
      // 原 #settings 的快速表单继续共存，旧书签及多表单编辑可继续使用。
      return appearancePanel() + goal + model + (local ? notifications(config,tests) : '') + devices
    case 'overview':
      return section('运行状态', (local ?
        status('models','AI 模型','ai') + status('binding','微信身份','wechat') + status('online','微信接收','wechat') +
        status('channels','外部提醒','notifications') + status('policy','知识库自动备份','data') +
        status('backup','最近备份','data') + status('jobs','后台作业','system') + status('version','运行版本','system') :
        '<p>已配对设备。连接管理、服务状态和整项目快照仅限电脑本机。知识库备份见「数据与备份」。</p>') + queue() +
        '<button type="button" class="line" data-sc="refresh">刷新状态</button>') +
        section('常用设置',link('quick-theme','settings/appearance','外观与布局','调整显示、侧栏和手机底栏') +
          link('quick-pref','settings/preferences','业务偏好','清单、日历、专注与健康') +
          link('quick-device','settings/devices','设备与共享','查看访问与配对方式'))
    case 'general':
      return generalPanel()
    case 'appearance':
      return appearancePanel() + section('导航与布局',`<p>侧栏和手机底栏使用同一份本地布局。恢复默认导航后需点击保存布局。</p>
        <div class="chips"><button type="button" id="nav" class="primary" data-sc="nav">自定义导航</button>
        <button type="button" class="line" data-sc="appearance">恢复默认外观</button></div>`)
    case 'ai':
      return model + section('其他模型授权',link('kb-ai','knowledge/ai','知识库 AI','单独管理服务、默认模型和密钥') +
        link('agent-settings','assistant/agent','助手角色与欢迎语','日程、学习与首次自动回复') +
        link('task-ai','task/preferences','待办 AI 与排程','模型调用授权、工作日和禁排时段') +
        link('finance-ai','ledger/settings','记账解析和分类','在记账设置中单独授权'))
    case 'wechat':
      return '<section id="settings-wechat"></section>'
    case 'notifications':
      return local ? section('通知中心',link('notification-center','notifications','查看通知与自动化','管理未读、延后提醒、周期规则与个人偏好')) +
        notifications(config, tests) + '<section id="settings-qq-chat"></section>' +
        section('微信',link('notify-wechat','settings/wechat','微信助手','绑定、消息接收与微信提醒')) :
        `<section id="settings-alerts"><h2>站内提醒</h2><div><button id="browser-notify" class="line" type="button">浏览器通知</button> <small role="status"></small></div><p>从提醒中心查看当日提醒，外部渠道仅在电脑端管理。</p>
        ${btn('alerts','今日提醒','line')}${link('habit-alerts','habit-notices','习惯提醒','查看当前设备的习惯与用药提醒')}</section>`
    case 'preferences':
      return section('工作与时间',row('task-list','待办默认清单','用于待办页快速添加，指定清单、收集箱和草稿优先。','<select id="task-list" disabled><option>读取中…</option></select>') +
        '<small role="status" data-list-status></small>' +
        link('pref-task','task','待办工作区','排序、看板、四象限、排程与滑动操作') +
        link('pref-plan','task/preferences','待办排程规则','工作时间、每日上限、任务间隔与锁定') +
        link('pref-calendar',local ? 'calendar/settings' : 'calendar','日历偏好',local ? '默认日历、工作周、工作时间与日程时长' : '视图与图层，日历管理限本机') +
        link('pref-focus','focus/settings','番茄专注','专注时长、休息间隔与结束提醒')) +
        goal + section('生活与内容',
          link('pref-habit','habit','习惯偏好','习惯计划、主题与陪伴显示') +
          link('pref-health','health','健康指标','指标、目标与同步管理') +
          link('pref-count','count','倒数日','显示、排序与里程碑') +
          link('pref-finance','ledger/settings','记账设置','账户、账期、时区、金额精度与隐私') +
          link('pref-knowledge','knowledge','知识库偏好','阅读、编辑与文档管理') +
          link('kb-offline','knowledge/offline','离线阅读','管理本设备缓存'))
    case 'devices':
      return `<section id="sharing"><h2>${local ? '本机管理端' : '已配对的共享端'}</h2>
        <p data-sharing>${local ? '正在读取共享监听状态…' : '当前会话已经过配对验证。使用电脑提供的 HTTPS 入口。'}</p>
        <p>仅向可信设备提供服务地址。配对设备也可更改知识库备份策略、恢复知识库和删除备份。证书须受手机信任并匹配访问地址。共享监听、证书和数据目录由启动参数控制，修改后需重启服务。</p>
        <small>不在此处展示配对码、令牌或私钥。配对码用于授权，连接状态不会推算在线设备数量。</small></section>` + devices
    case 'privacy':
      return section('敏感内容',link('privacy-ledger','ledger/settings','财务隐私与金额显示',local ? '进入记账设置，编辑隐藏金额、预算提醒与模型授权' : '使用账本的眼睛按钮，仅对当前标签页生效') +
        `<p id="privacy-ai">模型请求可能向配置的服务发送输入和所选上下文。记账解析需单独开启，财务助手另需逐次授权。知识库 AI 单独配置。</p>
        <p>微信助手只处理已绑定身份，外部群聊提醒可能显示待办和倒数日标题。不要向他人提供配对码或订阅链接。</p>` +
        (local ? link('privacy-model','settings/ai','模型与密钥','密钥不会在表单中回显') + link('privacy-wechat','settings/wechat','微信授权','检查身份或解除绑定') : '')) +
        section('本设备缓存', `<div id="privacy-cache"><p>仅清除本浏览器当前实例的任务复盘历史。保留未同步请求、草稿、计时、离线应用资源与配对信息。</p>
        <button type="button" class="line" data-sc="history">清除本地复盘历史</button></div>
        ${link('offline','knowledge/offline','知识库离线缓存','按文档管理离线副本')}
        ${link('sync','health','习惯与健康同步','<span data-status="queue">读取中…</span>')}`)
    default:
      return `<div id="settings-${key}"></div>`
  }
}

function generalPanel() {
  const starts = { home: '今日', recent: '最近访问的工作区' }
  for (const key of ['calendar','task','inbox','projects','goals','tags','focus','habit','health','count','note','knowledge','ledger','stats'])
    starts[key] = meta[key][0]
  starts['task/inbox'] = '待办收集箱'
  return section('启动与操作',
    select('start','默认启动页面','只在无指定地址时使用。最近访问只记这里列出的工作区，不记录文档和搜索内容。',starts) +
    select('create','默认新增操作','通用页头和手机底栏的新增入口。保留业务专用操作。',{choose:'选择类型', task:'待办', note:'备忘录',water:'喝水',weight:'体重'}) +
    select('shortcut','全局快捷键','Ctrl / ⌘ K 打开命令面板，Ctrl / ⌘ Shift A 快速新增。浏览器或编辑器占用时用 Alt Shift K 或 Alt Shift A。编辑器保留原有快捷键。',{on:'开启',off:'关闭'})) +
    section('日期与时间',
    select('date','日期显示格式','首页、公共日期和记录列表。输入和导出格式保持原样。',{original:'沿用原显示',cn:'中文年月日',iso:'YYYY-MM-DD',slash:'YYYY/MM/DD'}) +
    select('time','时间显示格式','应用于公共记录列表。',{24:'24 小时',12:'12 小时'}) +
    select('week','星期起始日','全局日历和经典月历网格，不改变重复规则、账期或任务排程。',{mon:'星期一',sun:'星期日'}) +
    '<p data-example></p><small role="status" data-general-status>保存在此浏览器</small> <button type="button" class="line" data-sc="general">恢复常规默认值</button>') +
    `<section id="zones"><h2>时区与日期归属</h2><p>服务器日期 ${esc(s.today)} · ${esc(s.clock)}。健康业务日 ${esc(s.habitToday)} · ${esc(s.habitTimezone)}。</p>
      <p data-zones>读取任务与日历时区…</p><small>Local 指服务端本地时区。任务个人日、日历显示日与健康记录的原始时刻分别计算。账本时区在记账设置中管理。</small></section>`
}
export const example = () => '显示预览　' + displayDate(s.today) + '　' + displayTime(s.clock)
