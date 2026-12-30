import { esc, icon } from '../../shared/ui.js'

// 唯一的分类、权限和定位表。只索引静态说明，不读取任何输入值或用户数据。
const categories = [
  ['overview', '设置概览', 'layout-dashboard', '当前状态与常用入口'],
  ['general', '常规', 'settings', '启动、日期与快捷键'],
  ['appearance', '外观与布局', 'panels-top-left', '主题、字号与导航'],
  ['ai', 'AI 与模型', 'sparkle', '服务、密钥与连接测试', true],
  ['wechat', '微信助手', 'send', '扫码、绑定与消息', true],
  ['notifications', '通知与提醒', 'bell', '站内通知与外部渠道'],
  ['preferences', '业务偏好', 'list-checks', '待办、日历与生活'],
  ['devices', '设备与共享', 'smartphone', '访问、配对与设备'],
  ['data', '数据与备份', 'download', '空间、导出与恢复'],
  ['privacy', '隐私与安全', 'shield-check', '敏感展示与本地缓存'],
  ['system', '系统与诊断', 'activity', '版本、后台作业与错误', true],
]
const targets = {
  overview: [['queue', '离线同步队列']],
  general: [['start', '默认启动与最近访问页面'], ['date', '日期显示格式'], ['time', '时间显示格式'], ['week', '星期起始日'],
    ['zones', '时区与业务日期'], ['shortcut', '全局搜索和快速新增快捷键 Ctrl K'], ['create', '默认新增操作']],
  appearance: [['appearance', '外观与显示 · 深色浅色主题、跟随系统、强调色、字体大小、布局密度、减少动画'], ['nav', '侧栏与手机底栏 自定义导航']],
  ai: [['assistant-models', '默认模型、服务地址、密钥、模型列表、连接测试与最近错误'], ['kb-ai', '知识库 AI 授权'],
    ['agent-settings','助手角色 Agent 微信欢迎语'], ['task-ai','待办 AI 模型授权'], ['finance-ai','记账解析和分类']],
  wechat: [
    ['settings-wechat', '微信绑定、扫码重连、身份、指令模型、消息测试与提醒'],
    ['wechat-access', '业务授权、待办、饮水、习惯、财务、模型处理和导入附件'],
    ['wechat-mode', '执行模式、谨慎、均衡、便捷和脱敏回复'],
    ['wechat-session', '免打扰、会话有效期和消息记录保留'],
    ['wechat-pending', '待确认计划、执行历史和错误记录'],
  ],
  notifications: [['settings-alerts', '站内提醒'], ['browser-notify','浏览器系统通知权限'], ['channel-wecom', '企业微信', true], ['channel-dingtalk', '钉钉', true],
    ['channel-feishu', '飞书', true], ['channel-email', '邮箱 SMTP', true], ['channel-qq', 'QQ 机器人 · 自定义与助手绑定', true],
    ['settings-qq-chat', 'QQ 对话连接', true]],
  preferences: [['task-list', '待办默认清单'], ['pref-plan','待办排程规则、任务间隔和禁排时段'], ['pref-task','待办排序与滑动操作'], ['pref-calendar', '日历偏好与工作时间'], ['pref-focus', '专注时长与休息'],
    ['pref-habit', '习惯偏好'], ['goal', '每日饮水目标 喝水', true], ['pref-health', '健康指标'], ['pref-finance', '财务记账偏好'],
    ['pref-knowledge', '知识库偏好'], ['pref-count', '倒数日']],
  devices: [['pair-device', '手机配对与设备管理'], ['sharing', 'HTTPS 共享地址与证书'], ['feed', 'ICS 日历订阅', true]],
  data: [['settings-data', '知识库备份、恢复与导出'], ['settings-data','数据库、文件附件占用、财务恢复与数据检查',true]],
  privacy: [['privacy-ledger', '隐藏金额与财务隐私'], ['privacy-ai', 'AI 数据发送与微信授权'], ['privacy-cache', '本地缓存与复盘历史'], ['offline','知识库离线缓存']],
  system: [['settings-system', '运行版本、Git 构建、健康状态、后台作业与脱敏诊断']],
}
const sharedDetails = { notifications:'站内通知', data:'知识库备份与恢复' }
const visible = (local) => categories.filter(c => !c[4] || local)
  .map(([key, title, glyph, detail]) => [key, title, glyph, local ? detail : sharedDetails[key] || detail])
export function category(route, local) {
  if (route === 'settings') return 'index'
  const [, key, ...extra] = route.split('/')
  return !extra.length && visible(local).some(([id]) => id === key) ? key : 'overview'
}
export function findSettings(text, local) {
  const tokens = text.toLowerCase().trim().split(/\s+/)
  return visible(local).flatMap(([key, title, glyph, detail]) => {
    const items = targets[key].filter(([, , restricted]) => !restricted || local)
    const match = value => tokens.every(word => value.toLowerCase().includes(word))
    const hits = items.filter(([, label]) => match(title + ' ' + label))
    if (!hits.length && match(title + ' ' + detail)) hits.push(['', title])
    return hits.filter(([id], index) => hits.findIndex(item => item[0] === id) === index)
      .map(([id, label]) => ({ id, label, title, key, glyph }))
  })
}
export function frame(key, content, local) {
  const entries = visible(local)
  const title = entries.find(([id]) => key === id)?.[1] || '常用设置'
  const links = entries.map(([id, name, glyph, detail]) =>
    `<a href="#settings/${id}" ${id === key ? 'aria-current="page"' : ''}>${icon(glyph,18)}
    <span>${name}<small>${detail}</small></span>${icon('chevron-right',15)}</a>`).join('')
  return `<div class="sc" data-section="${key}">
    <aside class="sc-menu">
      <label class="sc-search">${icon('search',17)}<input type="search" aria-label="搜索设置" placeholder="搜索设置" autocomplete="off"></label>
      <nav aria-label="设置分类">${links}</nav>
      <div class="sc-results" aria-label="设置搜索结果" hidden></div>
    </aside>
    <div class="sc-content">
      <div class="sc-heading"><a href="#settings" aria-label="返回设置分类">${icon('arrow-left',18)}</a>
      <h2 tabindex="-1">${title}</h2><small>${local ? '本机' : '已配对设备'}</small></div>
      ${content}
    </div></div>`
}

export function mountSearch(root, local, signal) {
  const input = root.querySelector('.sc-search input')
  const results = root.querySelector('.sc-results')
  const nav = root.querySelector('.sc-menu nav')
  function search() {
    const text = input.value.trim()
    nav.hidden = !!text
    results.hidden = !text
    const hits = text ? findSettings(text, local) : []
    results.innerHTML = hits.map(({ id, key, title, label, glyph }) =>
      `<a href="#settings/${key}" data-locate="${id}">${icon(glyph,16)}<span>${esc(label)}<small>${esc(title)}</small></span></a>`
    ).join('') || '<p role="status">没有找到匹配设置</p>'
  }
  input.addEventListener('input', search, { signal })
  input.addEventListener('keydown', e => {
    if (e.isComposing || results.hidden) return
    if (e.key === 'Enter' || e.key === 'ArrowDown') {
      e.preventDefault()
      const first = results.querySelector('a')
      if (e.key === 'Enter') first?.click()
      else first?.focus()
    }
  }, { signal })
  results.addEventListener('click', e => {
    const link = e.target.closest('a')
    if (!link) return
    // 同分类定位不重新挂载，保留正在编辑的原表单。
    if (link.hash === location.hash) {
      e.preventDefault()
      input.value = ''
      search()
      locate(root, link.dataset.locate)
    } else {
      pending = { hash: link.hash, id: link.dataset.locate }
    }
  }, { signal })
  if (pending?.hash === location.hash) locate(root, pending.id)
  pending = undefined
}

// 同页直接聚焦原表单，跨页交由现有挂载和离开保护处理。
export function openSetting(key, id) {
  const hash = '#settings/' + key
  const root = document.querySelector('.sc')
  if (location.hash === hash && root) return locate(root, id)
  pending = { hash, id }
  location.hash = hash
}

let pending
export function cancelLocation() { pending = undefined }
function locate(root, id) {
  const item = id && root.querySelector('#' + id)
  // 跨分类搜索时微信策略尚在异步加载，先聚焦入口，待渲染后再定位。
  const panel = root.querySelector('#settings-wechat')
  if (!item && panel && id?.startsWith('wechat-')) {
    if (panel.hasAttribute('aria-busy')) panel.dataset.locate = id
    return locate(root, panel.id)
  }
  const target = (item?.disabled ? item.closest('.sc-row') : item) || root.querySelector('.sc-heading h2')
  if (!target.matches('input,select,button,a')) target.tabIndex = -1
  target.focus({ preventScroll: true })
  target.scrollIntoView({ block: 'center' })
}

export function finishWechatLocation(panel) {
  const id = panel.dataset.locate
  delete panel.dataset.locate
  if (id && document.activeElement === panel && panel.querySelector('#' + id)) locate(panel, id)
}
