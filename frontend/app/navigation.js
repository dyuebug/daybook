import { api, metrics, records } from '../shared/api.js'
import { readScope } from '../shared/async.js'
import { add, date, monthStart } from '../shared/dates.js'
import { isHabitReport, meta, pageSize, s, selectDay } from '../shared/state.js'
import { $ } from '../shared/ui.js'
import { loadDay } from '../pages/home/cards.js'
import { home, mountHome } from '../pages/home/overview.js'
import { countEvents } from '../pages/countdown/api.js'
import { calendarCounts } from '../pages/countdown/dates.js'
import { list } from '../pages/records/list.js'
import { notebook } from '../pages/notebook/notebook.js'
import { stats } from '../pages/stats/statistics.js'
import { checkChannels } from '../pages/settings/notifications.js'
import { category, cancelLocation } from '../pages/settings/catalog.js'
import { closeBinding } from './dialog.js'
import { mountCenter } from '../pages/settings/center.js'
import { weekStart } from '../shared/preferences.js'
import { mountModels } from '../pages/settings/models.js'
import { appearance } from '../pages/settings/appearance.js'
import { skeleton, errorState } from '../shared/controls.js'
import { releaseSettings, renderSettings } from '../pages/settings/channels.js'
import { shell } from './shell.js'
import { enterPosition, showPosition } from './positions.js'
import { restoreDetail } from './detail.js'
import { validDay } from '../pages/calendar/range.js'
import { setFilters as setLedgerFilters } from '../pages/ledger/transactions.js'
import { ledger, setLedgerPage } from '../pages/ledger/ledger.js'

let closeAssistant, knowledge, models, notes, counts, tasks, center
let efficiency, efficiencyRoute, health, healthRoute, report
let workspace, calendarRoute, notifications, links
// 快速输入只在当前标签页内暂存。跨日、跨实例不能把旧标题提交给新记录。
const quickDrafts = new Map()
window.addEventListener('daybook:unpair', () => {
  links?.destroy()
  links = null
  notifications?.close()
  notifications = null
  if (pageReads.home) {
    pageReads.home.abort()
    // 配对失效后不保留旧业务卡片，待办输入仍留在原表单以便复制。
    for (const el of document.querySelectorAll('[data-home-card] .home-content, .home-head .summary')) {
      el.textContent = '连接已失效，请重新配对。'
    }
  }
  quickDrafts.clear()
  // 保持当前 DOM 可复制，但不再把失效会话的表单转交给下一次挂载。
  pageReads.quick = undefined
})

function keepQuickDraft(quick) {
  if (!quick) return
  if (quick.form.elements.title.value && quick.instance === s.instance) quickDrafts.set(quick.day, quick)
  else quickDrafts.delete(quick.day)
}

function settingsChanged() {
  const goal = $('#goal input')
  if (goal && goal.value !== goal.defaultValue) return true
  return models?.changed() || center?.changed()
}

// Hash 切换会保留原表单，整页退出则会清空当前标签中所有日期的未提交输入。
window.addEventListener('beforeunload', event => {
  const unsaved = quick => quick?.instance === s.instance && quick?.form.elements.title.value
  if (!links?.changed() && !notifications?.changed() && !(s.page === 'settings' && s.local && settingsChanged()) &&
      !unsaved(pageReads.quick) && !Array.from(quickDrafts.values()).some(unsaved)) return
  event.preventDefault()
  event.returnValue = true
})

export const activeCalendar = () => workspace
export const activeCounts = () => counts
export const activeNotebook = () => notes

// 页面身份独立于 hash。即使离开后回到同一路由，旧读取也不能接管新页面。
const createPage = () => ({ view: readScope(), info: readScope(), alerts: readScope(), countEditor: readScope() })
let pageReads = createPage()
export const currentPage = () => pageReads
export const render = () => pageReads.view.run(renderPage)

// 翻页以已显示的数据为基准。失败时保留当前页，重试仍请求失败的目标页。
export function turnPage(action) {
  const target = action === 'retry'
    ? pageReads.retryOffset ?? s.offset
    : Math.max(0, s.offset + (action === 'more' ? pageSize : -pageSize))
  return pageReads.view.run(ticket => renderPage(ticket, target))
}

// 首次进入时旧页面不能再被操作。刷新失败保留列表和草稿，重试只触发读取。
async function loadPanel(current, read, offset) {
  const root = $('#view')
  const name = s.page === 'settings' ? '设置' : '记录'
  const owner = pageReads
  if (!owner.rendered) {
    shell()
    root.innerHTML = skeleton('正在读取' + name + '…')
  }
  try {
    return await read()
  } catch (err) {
    if (!current() || err.message === 'PAIR') throw err
    owner.retryOffset = offset
    const message = err instanceof TypeError ? '网络连接中断' : name + '暂时无法读取'
    if (!owner.rendered) root.replaceChildren()
    root.querySelector(':scope > .ds-error')?.remove()
    root.insertAdjacentHTML('afterbegin', errorState(message + (owner.rendered ? '，下方保留上次内容' : '') + '。', 'retry-panel'))
    throw err
  }
}

// 工作区仍由各自的 refresh、leave 和 destroy 管理内部请求。
async function renderPage({ signal, current }, offset = s.offset) {
  const page = s.page
  let rows = [], view, section, config
  if (['projects','goals','tags','inbox'].includes(page)) {
    if (links) return links.refresh()
    const { mountLinks } = await import('../pages/links/page.js')
    if (!current()) return
    shell()
    s.rows = []
    links = mountLinks($('#view'), page, pageReads.route.split('/')[1] || '')
    return links.refresh()
  }
  if (isHabitReport(page)) {
    if (report) return report.refresh()
    const { mountReport } = await import('../pages/habit-report/page.js')
    if (!current()) return
    shell()
    s.rows = []
    report = mountReport($('#view'),page)
    return report.refresh()
  }
  if (page === 'health') {
    if (health) return health.refresh()
    const { mountHealth } = await import('../pages/health/page.js')
    if (!current()) return
    shell()
    s.rows = []
    health = mountHealth($('#view'),...healthRoute.split('/').slice(1))
    return health.refresh()
  }
  if (page === 'focus' || page === 'habit' || page === 'insights') {
    if (efficiency) return efficiency.refresh()
    const { mountEfficiency } = await import('../pages/tasks/efficiency.js')
    if (!current()) return
    shell()
    s.rows = []
    const [,itemId,day] = efficiencyRoute.split('/')
    efficiency = mountEfficiency($('#view'),page,page==='insights' ? itemId : Number(itemId) || 0,day)
    return efficiency.refresh()
  }
  if (page === 'task') {
    if (tasks) return tasks.refresh()
    const { mountTasks } = await import('../pages/tasks/page.js')
    if (!current()) return
    shell()
    s.rows = []
    const owner = pageReads
    tasks = mountTasks($('#view'), owner.route === 'task/inbox', inbox => {
      // 只同步地址、标题和选中项，保留当前工作区和输入。
      if (owner !== pageReads || location.hash !== '#' + owner.route) return
      owner.route = inbox ? 'task/inbox' : 'task'
      history.replaceState(history.state, '', '#' + owner.route)
      shell()
    })
    await tasks.refresh()
    if (current() && owner.route === 'task/preferences') await tasks.openPreferences()
    return
  }
  if (page === 'count') {
    if (counts) return counts.refresh()
    const { mountCounts } = await import('../pages/countdown/page.js')
    if (!current()) return
    shell()
    s.rows = []
    counts = mountCounts($('#view'))
    return
  }
  if (page === 'note') {
    if (notes) return notes.refresh()
    shell()
    s.rows = []
    notes = notebook($('#view'))
    return
  }
  if (page === 'knowledge') {
    if (knowledge) return
    const { openKnowledge } = await import('../pages/knowledge/knowledge.js')
    if (!current()) return
    shell()
    s.rows = []
    knowledge = openKnowledge($('#view'), $('#top'), location.hash.slice(1).split('/').slice(1))
    return
  }
  if (page === 'notifications') {
    if (!s.local || (notifications && notifications.instance !== s.instance)) {
      notifications?.close()
      notifications = null
      $('#view').innerHTML = '<p role="alert">实例或权限已变化，请重新加载并核对当前数据目录。</p>'
      return
    }
    if (notifications) return notifications.refresh()
    shell()
    s.rows = []
    $('#view').innerHTML = skeleton('正在打开通知中心…')
    const { mountNotifications } = await import('../pages/notifications/center.js')
    if (!current()) return
    const saved = pageReads.position
    const position = showPosition(s, saved)
    pageReads.position = undefined
    position.center = saved?.center || {}
    const mounted = notifications = mountNotifications($('#view'), s.instance, position.center)
    // 列表读取完成后再恢复滚动，用户已切换分区或滚动时不抢回位置。
    const initial = position.center.section
    if (saved?.y) {
      await mounted.ready
      if (current() && notifications === mounted && position.center.section === initial && !window.scrollY)
        window.scrollTo(0,saved.y)
    }
    return
  }
  if (page === 'assistant') {
    if (closeAssistant) return
    const { openAssistant } = await import('../pages/assistant/assistant.js')
    if (!current()) return
    shell()
    s.rows = []
    closeAssistant = openAssistant($('#view'), s.openChat || pageReads.route === 'assistant/agent' ? 'agent' : 'help')
    s.openChat = false
    return
  }
  if (page === 'calendar') {
    if (calendarRoute !== 'calendar/classic') {
      if (workspace) return workspace.refresh()
      const { mountCalendar } = await import('../pages/calendar/workspace.js')
      if (!current()) return
      shell()
      s.rows = []
      workspace = mountCalendar($('#view'), calendarRoute)
      return workspace.refresh()
    }
    const start = add(s.month, -((date(s.month).getUTCDay() + 7 - weekStart()) % 7))
    const end = add(start, 41)
    const [day, summary, { calendar }, events] = await Promise.all([
      records(s.day, '', 0, '', signal),
      metrics(start, end > '9998-12-31' ? '9998-12-31' : end, signal),
      import('../pages/calendar/calendar.js'),
      countEvents(signal),
    ])
    const projected = calendarCounts(events, start, s.day)
    rows = day.filter(r => r.kind !== 'count').concat(projected.rows)
    view = () => calendar(summary.filter(m => m.kind !== 'count').concat(projected.metrics), start)
  } else if (page === 'home') {
    const owner = pageReads
    const day = s.day, instance = s.instance
    if (owner.rendered && owner.quick?.instance !== instance) {
      owner.home?.abort()
      owner.quick = undefined
      quickDrafts.clear()
      owner.rendered = false
    }
    let failed = false
    try {
      rows = await loadDay(day,signal)
    } catch (err) {
      if (!current() || err.message === 'PAIR') throw err
      if (owner.rendered) {
        // 切日失败保持旧日期和原稿，给保存调用者保留“已写入但刷新失败”语义。
        selectDay(owner.quick.day)
        owner.home?.retry()
        throw err
      }
      failed = true
    }
    if (day !== s.day || instance !== s.instance) return
    if (owner.rendered && document.querySelector('#modal[open] :is(#hp-date,#hp-picker,#home-layout)')) {
      owner.home?.defer()
      return
    }
    owner.home?.abort()
    owner.homeFailed = failed
    view = () => home(failed)
  } else if (page === 'stats') {
    const summary = await metrics(add(s.today, 1 - s.span), s.today, signal)
    view = () => stats(summary)
  } else if (page === 'ledger') {
    try {
      view = await ledger(render)
    } catch (e) {
      if (!current()) return
      shell()
      $('#view').innerHTML = '<section class="empty">账本加载失败<button type="button" class="line" data-act="retry-book">重试</button></section>'
      throw e
    }
  } else if (page === 'settings') {
    // 换实例或权限时先清除旧表单和密钥。读取失败也不能再操作旧实例的设置。
    if (pageReads.rendered && (pageReads.goalInstance !== s.instance || pageReads.goalLocal !== s.local)) {
      releaseSettings()
      center?.close()
      center = null
      models?.close()
      models = null
      appearance.destroy()
      pageReads.rendered = false
    }
    if (center?.changed()) return
    section = category(pageReads.route, s.local)
    const path = section === 'notifications' ? 'settings?view=channels' : 'settings'
    config = s.local && ['index','notifications','devices'].includes(section)
      ? await loadPanel(current, async () => checkChannels(await api(path, null, undefined, signal))) : {}
    if (center?.changed()) return
    view = () => renderSettings(config, section)
  } else {
    const search = page === 'search'
    const data = await loadPanel(current, async () => {
      const data = await records(s.day, search ? 'all' : page, offset, search ? s.q : '', signal)
      // API 多取一条来判断是否存在下一页。
      rows = data.slice(0, pageSize)
      if (search && rows.some(r => r.kind === 'count')) {
        const events = await countEvents(signal)
        const byID = new Map(events.filter(e => !e.archived).map(e => [e.id, e]))
        rows = rows.map(r => r.kind === 'count' ? byID.get(r.id) : r).filter(Boolean)
      }
      return data
    }, offset)
    if (!current()) return
    s.offset = offset
    pageReads.retryOffset = undefined
    view = () => list(data.length > pageSize)
  }
  if (!current()) return
  s.rows = rows
  shell()
  // 同页同日刷新沿用原表单，连同提交锁、光标和等待回执时键入的下一条待办。
  if (page === 'home' && pageReads.quick?.day !== s.day) keepQuickDraft(pageReads.quick)
  const quick = pageReads.quick?.day === s.day ? pageReads.quick : page === 'home' ? quickDrafts.get(s.day) : undefined
  const focused = quick?.form.contains(document.activeElement) && document.activeElement
  const modelFocused = models?.panel.contains(document.activeElement) && document.activeElement
  const goal = page === 'settings' && s.local && pageReads.goalInstance === s.instance && $('#goal')
  const goalFocused = goal && goal.contains(document.activeElement) && document.activeElement
  center?.close()
  center = null
  $('#view').innerHTML = view()
  pageReads.rendered = true
  if (page === 'home') {
    quickDrafts.delete(s.day)
    if (quick && quick.day === s.day && quick.instance === s.instance) {
      pageReads.quick = quick
      $('#quick').replaceWith(quick.form)
      if (focused && !document.querySelector('dialog[open]')) focused.focus({ preventScroll: true })
    } else {
      pageReads.quick = { day: s.day, instance: s.instance, form: $('#quick') }
    }
    pageReads.home = mountHome($('#view'), render, pageReads.homeFailed, pageReads.position?.homeEntry)
  }
  if (page === 'settings') {
    // 同页后台刷新与保存回执都可能晚于用户下一次输入。沿用原表单和提交锁。
    if (goal && (goal.hasAttribute('aria-busy') || goalFocused || goal.elements.goal.value !== goal.elements.goal.defaultValue)) {
      const input = goal.elements.goal
      input.defaultValue = String(s.goal)
      $('#goal').replaceWith(goal)
      if (goalFocused && !document.querySelector('dialog[open]')) goalFocused.focus({ preventScroll: true })
    }
    pageReads.goalInstance = s.instance
    pageReads.goalLocal = s.local
    appearance.destroy()
    if ($('#appearance')) appearance.mount($('#appearance'))
  }
  if (page === 'settings' && s.local && $('#assistant-models')) {
    // 其他设置保存后会重绘页面，保留正在编辑的模型及尚未结束的测试。
    const slot = $('#assistant-models')
    if (models?.editing()) {
      slot.replaceWith(models.panel)
      if (modelFocused && !document.querySelector('dialog[open]')) modelFocused.focus({ preventScroll: true })
    } else {
      models?.close()
      models = mountModels(slot)
    }
  }
  showPosition(s, pageReads.position)
  pageReads.position = undefined
  if (page === 'settings') center = mountCenter($('.sc'), section, config, render)
  if (page === 'water') restoreDetail(render)
}

export async function navigate(page, connectionDraft = false) {
  if (notifications) {
    if (page === pageReads.route && s.local) return notifications.refresh()
    if (s.local && !notifications.leave()) {
      history.replaceState(history.state, '', '#' + pageReads.route)
      document.body.classList.remove('open')
      return
    }
    notifications.close()
    notifications = null
  }
  if (s.page === 'settings' && s.local && pageReads.goalInstance === s.instance) {
    if (page === pageReads.route) return render()
    if ((connectionDraft || settingsChanged()) && !confirm('设置或连接中还有未保存的修改，确定放弃并离开？')) {
      cancelLocation()
      history.replaceState(history.state, '', '#' + pageReads.route)
      return
    }
  }
  if (links) {
    if (page === pageReads.route) return links.refresh()
    if (!links.leave()) {
      history.replaceState(history.state, '', '#' + pageReads.route)
      return
    }
    links.destroy(page)
    links = null
  }
  closeBinding()
  if (closeAssistant && !closeAssistant.leave()) {
    history.replaceState(history.state, '', '#' + pageReads.route)
    return
  }
  const route = page
  const calendar = page === 'calendar' || page.startsWith('calendar/')
  if (workspace) {
    document.body.classList.remove('open')
    if (!workspace.leave()) {
      history.replaceState(null, '', workspace.hash())
      return
    }
    if (calendar && page !== 'calendar/classic' && workspace.valid()) return workspace.navigate(page)
    workspace.destroy()
    workspace = null
  }
  if (report) {
    if (page === s.page) return report.refresh()
    report.destroy()
    report = null
  }
  if (health) {
    if (page === healthRoute) return health.refresh()
    if (!health.leave()) {
      history.replaceState(null,'','#'+healthRoute)
      document.body.classList.remove('open')
      return
    }
    health.destroy()
    health = null
  }
  if (efficiency) {
    if (page === efficiencyRoute) return efficiency.refresh()
    if (!efficiency.leave()) {
      history.replaceState(null, '', '#'+efficiencyRoute)
      document.body.classList.remove('open')
      return
    }
    efficiency.destroy()
    efficiency = null
  }
  if (tasks || notes) {
    // 保存期间多次切换只询问一次离页，并由最后一次导航消费结果。
    const owner = pageReads
    if (!owner.leaving && route === owner.route) return (tasks || notes).refresh()
    const intent = {}
    owner.intent = intent
    owner.leaving ??= (tasks || notes).leave()
    let leave
    try {
      leave = await owner.leaving
    } finally {
      if (owner.intent === intent) owner.leaving = null
    }
    if (owner !== pageReads || owner.intent !== intent) return
    if (!leave) {
      history.replaceState(null, '', '#' + owner.route)
      document.body.classList.remove('open')
      return
    }
    if (tasks) {
      tasks.destroy()
      tasks = null
    } else {
      notes = null
      $('#view').replaceChildren()
    }
  }
  if (knowledge && !knowledge.canLeave()) {
    history.replaceState(null, '', knowledge.hash)
    return Promise.resolve()
  }
  knowledge?.close()
  knowledge = null
  counts?.close()
  counts = null
  if (calendar) {
    calendarRoute = page
    page = 'calendar'
  }
  if (/^health(?:\/[A-Za-z][A-Za-z0-9_]{0,47}(?:\/\d{4}-\d{2}-\d{2})?)?$/.test(page)) {
    healthRoute = page
    page = 'health'
  }
  if (/^(projects|goals|tags|inbox)\/[a-zA-Z0-9_-]+$/.test(page)) page = page.split('/')[0]
  if (page.startsWith('settings/')) page = 'settings'
  if (page.startsWith('knowledge/')) page = 'knowledge'
  if (page === 'assistant/agent') page = 'assistant'
  if (page === 'task/preferences') page = 'task'
  if (page === 'task/inbox') page = 'task'
  const [kind,from,to,...extra] = page.split('/')
  const review = kind==='insights' && validDay(from) && validDay(to) && from<=to && !extra.length
  if (page === 'focus/settings' || review || /^(?:insights|habit(?:\/[1-9]\d*(?:\/\d{4}-\d{2}-\d{2})?)?|focus(?:\/[1-9]\d*)?)$/.test(page)) {
    efficiencyRoute = page
    page = page.split('/')[0]
  }
  center?.close()
  center = null
  appearance.destroy()
  models?.close()
  models = null
  releaseSettings()
  closeAssistant?.()
  closeAssistant = null
  document.body.classList.remove('open')
  const ledgerDay = page.startsWith('ledger/transactions/') && page.split('/')[2]
  const withinBook = s.page === 'ledger' && page.startsWith('ledger')
  if (page === 'ledger' || page.startsWith('ledger/')) {
    setLedgerPage(page.split('/')[1])
    page = 'ledger'
    $('#view').innerHTML = '<section class="empty" role="status">正在读取账本…</section>'
  }
  for (const scope of [pageReads.view, pageReads.info, pageReads.alerts, pageReads.countEditor]) scope.cancel()
  pageReads.home?.abort()
  keepQuickDraft(pageReads.quick)
  pageReads = createPage()
  pageReads.route = route
  s.page = Object.hasOwn(meta, page) && (!['assistant','notifications'].includes(page) || s.local) ? page : 'home'
  pageReads.position = enterPosition(s)
  s.offset = pageReads.position?.offset ?? 0
  if (validDay(ledgerDay)) {
    setLedgerFilters({from:ledgerDay,to:ledgerDay})
    selectDay(ledgerDay)
  } else if (s.page === 'home' && validDay(pageReads.position?.homeEntry?.day)) {
    selectDay(pageReads.position.homeEntry.day)
  } else if (!withinBook) selectDay(s.today)
  window.scrollTo(0, 0)
  return render()
}

export const go = (k) => {
  if (location.hash === '#' + k) return navigate(k)
  location.hash = k
}
