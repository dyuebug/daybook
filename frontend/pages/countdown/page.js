import { cn } from '../../shared/dates.js'
import { btn, empty, esc, icon } from '../../shared/ui.js'
import { s, selectDay } from '../../shared/state.js'
import { error, toast, modal } from '../../app/dialog.js'
import { change, loadCounts, pictures } from './api.js'
import { card, control, feature, options, types } from './cards.js'
import { localDay, selectEvents } from './dates.js'
import { calculate, manage, milestoneSettings, openDetail, openForm } from './dialogs.js'
import { todayReminders } from './milestones.js'
import { workCalendarSettings } from './work-calendar.js'
export { todayReminders }

const statuses = {
  all: '全部事件',
  today: '今天',
  future: '即将到来',
  past: '已经过去',
  pinned: '已置顶',
  archived: '已归档',
}
const sorts = {
  smart: '智能排序',
  nearest: '距离最近',
  date: '发生日期',
  created: '最近创建',
  name: '名称排序',
  manual: '手动排序',
}
const prefKey = 'daybook.countdown.'
function read(key, fallback) {
  try {
    return localStorage.getItem(prefKey + key) || fallback
  } catch {
    return fallback
  }
}
function remember(key, value) {
  try {
    localStorage.setItem(prefKey + key, value)
  } catch {
    /* 隐私模式仅在页面内生效。 */
  }
}
const defaults = { q: '', categoryId: '', eventType: '', status: 'all' }

// 从概览、日历和搜索打开时也从扩展接口读取，防止通用记录覆盖高级设置。
export async function editCount(id, render, current = () => true) {
  const page = s.page
  const previous = modal.firstElementChild
  const data = await loadCounts()
  if (!current() || page !== s.page || previous !== modal.firstElementChild) return
  const event = data.events.find((e) => e.id === id)
  if (id && !event) throw new Error('找不到该倒数日，请刷新后重试')
  const ctx = {
    categories: data.categories,
    workCalendar: data.workCalendar,
    milestonesEnabled: data.milestonesEnabled,
    day: page === 'calendar' ? s.day : localDay(),
    async saved(message, date, keepOpen, detailId) {
      if (s.page !== page) return
      toast(message)
      if (page === 'calendar' && date && !id) selectDay(date)
      try {
        await render()
        if (detailId && s.page === page && !modal.open) await editCount(detailId, render)
      } catch (e) {
        if (e.message === 'PAIR') return error(e)
        toast(message + '，列表刷新失败，请重新加载页面')
      }
    },
  }
  if (event) openDetail(ctx, event)
  else openForm(ctx)
}

function header() {
  return `${btn('menu', icon('menu'), 'mobile', '打开导航')}
    <div class="cd-heading"><h1>倒数日</h1><time></time></div>
    <button type="button" class="plain" data-cd="search" aria-label="搜索和筛选倒数日" title="搜索和筛选" aria-expanded="false" aria-controls="cd-filters">${icon('search', 21)}</button>
    <div class="cd-tools">
      <button type="button" class="plain" data-cd="tools" aria-label="更多选项" title="更多选项" aria-expanded="false" aria-controls="cd-menu">${icon('ellipsis', 23)}</button>
      <div id="cd-menu" hidden>
        ${control('manage', '分类管理', 'tag')}
        ${control('calc', '日期计算', 'calendar-clock')}
        ${control('work-calendar', '工作日设置', 'calendar-days')}
        ${control('milestone-settings', '特殊里程碑', 'flag')}
        ${control('theme', '切换明暗', 'moon')}
        ${btn('alerts', icon('bell', 18) + '提醒中心', 'plain')}
        ${btn('search', icon('search', 18) + '全局搜索', 'plain')}
      </div>
    </div>
    ${btn('new:count', icon('plus', 21) + '<span>新建</span>', 'primary', '新建倒数日')}`
}

function toolbar(f, view, searching) {
  return `<div id="cd-filters" class="cd-filters" ${searching ? '' : 'hidden'}>
      <label class="cd-query">${icon('search', 17)}<input name="q" type="search" placeholder="搜索名称或备注" aria-label="搜索名称或备注" value="${esc(f.q)}"></label>
      <select name="status" aria-label="筛选状态">${options(statuses, f.status)}</select>
      <select name="eventType" aria-label="筛选类型">${options({ '': '全部类型', ...types }, f.eventType)}</select>
    </div>
    <div class="cd-featured"></div><div class="cd-alerts" aria-live="polite"></div>
    <div class="cd-tabs" role="group" aria-label="分类"></div>
    <div class="cd-summary">
      <h2></h2>
      <label class="cd-sort"><select name="sort" aria-label="排序">${options(sorts, f.sort)}</select>${icon('chevron-down', 15)}</label>
      ${control('view', view === 'cards' ? '紧凑列表' : '卡片视图', view === 'cards' ? 'list' : 'layout-dashboard', 'plain', true)}
    </div>
    <div class="cd-results"></div>`
}

function tabs(categories, selected) {
  const tab = (id, text) =>
    `<button type="button" data-cd="filter:${id}" aria-pressed="${String(selected) === String(id)}">${esc(text)}</button>`
  return tab('', '全部') + categories.map((c) => tab(c.id, c.name)).join('') + tab(0, '未分类')
}

export function mountCounts(root) {
  const controller = new AbortController()
  const { signal } = controller
  const top = document.querySelector('#top')
  top.innerHTML = header()
  const search = top.querySelector('[data-cd="search"]')
  const tools = top.querySelector('[data-cd="tools"]')
  const menu = top.querySelector('#cd-menu')
  let events = [],
    reminders = [],
    dueIds = new Set(),
    rows = [],
    view = read('view', 'cards'),
    today = localDay()
  let images,
    timer,
    loading,
    moving = false,
    loaded = false
  const filters = { ...defaults, sort: read('sort', 'smart') }
  const ctx = {
    categories: [],
    async saved(message, date, keepOpen = false, detailId) {
      if (signal.aborted) return
      toast(message)
      if (!(await refresh(true)) || modal.open) return
      if (keepOpen) {
        manage(ctx)
        modal.querySelector('output').textContent = message
      } else if (detailId) {
        const current = events.find((e) => e.id === detailId)
        if (current) openDetail(ctx, current)
      }
    },
  }
  const find = (selector) => root.querySelector(selector)
  function availability(ready) {
    loaded = ready
    search.disabled = !ready
    top.querySelector('[data-act="new:count"]').disabled = !ready
    for (const cmd of ['manage', 'calc', 'work-calendar', 'milestone-settings']) {
      const unsupported =
        (cmd === 'work-calendar' && !ctx.workCalendar) ||
        (cmd === 'milestone-settings' && ctx.milestonesEnabled === undefined)
      menu.querySelector('[data-cd="' + cmd + '"]').disabled = !ready || unsupported
    }
  }
  const system = matchMedia('(prefers-color-scheme: dark)')
  let localTheme = read('theme')
  function theme() {
    const globalTheme = document.documentElement.dataset.theme || (system.matches ? 'dark' : 'light')
    const dark = (['light', 'dark'].includes(localTheme) ? localTheme : globalTheme) === 'dark'
    document.body.classList.toggle('cd-dark', dark)
    const toggle = menu.querySelector('[data-cd="theme"]')
    const text = dark ? '切换浅色' : '切换深色'
    toggle.innerHTML = icon(dark ? 'sun' : 'moon', 18) + text
    toggle.title = text
    toggle.setAttribute('aria-label', text)
  }

  function showMenu(open) {
    menu.hidden = !open
    tools.setAttribute('aria-expanded', String(open))
  }

  function showSearch(open) {
    search.setAttribute('aria-expanded', String(open))
    const panel = find('.cd-filters')
    if (!panel) return
    panel.hidden = !open
    if (open) panel.querySelector('input').focus()
  }

  function updateReminders() {
    reminders = todayReminders(events, today, !!ctx.milestonesEnabled)
    dueIds = new Set(reminders.map((e) => e.id))
  }

  function build() {
    root.innerHTML = toolbar(filters, view, search.getAttribute('aria-expanded') === 'true')
    find('.cd-tabs').innerHTML = tabs(ctx.categories, filters.categoryId)
    theme()
    updateReminders()
    draw()
    clock()
  }

  function draw() {
    const time = top.querySelector('time')
    time.dateTime = today
    time.textContent = cn(today)
      .replace(/^\d+年/, '')
      .replace(/\s+/, ' · ')
    const selected = Object.keys(defaults).some((k) => filters[k] !== defaults[k])
    rows = selectEvents(events, filters, today, ctx.workCalendar)
    const featured =
      rows.find((e) => e.pinned) ||
      rows.reduce((best, e) => {
        if (e.delta === null || e.delta < 0 || (best && best.delta <= e.delta)) return best
        return e
      }, null) ||
      rows[0]
    find('.cd-featured').innerHTML =
      featured && filters.status !== 'archived' ? feature(featured, ctx.categories) : ''
    find('.cd-summary h2').textContent = filters.status === 'all' ? '我的日子' : statuses[filters.status]
    find('.cd-alerts').hidden = selected
    find('.cd-summary [data-cd="clear"]')?.remove()
    if (selected && rows.length)
      find('.cd-summary h2').insertAdjacentHTML('afterend', control('clear', '清除筛选', '', 'cd-tool'))
    search.classList.toggle('cd-active', Boolean(filters.q || filters.eventType || filters.status !== 'all'))
    const list = rows
      .map((e) => card(e, ctx.categories, filters.sort === 'manual', dueIds.has(e.id)))
      .join('')
    find('.cd-results').innerHTML = rows.length
      ? `<div class="cd-grid ${view === 'list' ? 'cd-list' : ''}">${list}</div>`
      : selected
        ? empty('count', '没有找到相关事件', control('clear', '清除筛选', '', 'line'))
        : empty(
            'count',
            '记录一个值得期待的日子',
            btn('new:count', icon('plus') + '新建倒数日', 'primary') +
              (events.length ? control('archives', '查看已归档事件', '', 'line') : ''),
          )
    if (images) images.scan()
    else images = pictures(root)
  }

  // 页面只为下一个提醒时间或本地午夜设置一次唤醒。到时更新同一个提示区，不重复弹窗。
  function clock() {
    clearTimeout(timer)
    if (!loaded || signal.aborted || document.hidden) return
    const now = new Date()
    if (today !== localDay(now)) {
      today = localDay(now)
      updateReminders()
      draw()
      const detail = modal.open && modal.querySelector('.cd-facts')
      if (detail) {
        const event = events.find((e) => e.id === +detail.parentElement.dataset.event)
        if (event) openDetail(ctx, event)
      }
    }
    let wake = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1)
    const html = reminders
      .map((e) => {
        const [hour, minute] = e.time.split(':').map(Number)
        const at = new Date(now.getFullYear(), now.getMonth(), now.getDate(), hour, minute)
        if (at > now && at < wake) wake = at
        return `<button type="button" data-cd="detail:${e.id}">${icon('bell', 16)}${at <= now ? '提醒时间已到' : '今日提醒'} · ${e.time}　${esc(e.title)}</button>`
      })
      .join('')
    if (find('.cd-alerts').innerHTML !== html) find('.cd-alerts').innerHTML = html
    timer = setTimeout(clock, Math.max(100, wake - now + 30))
  }

  async function load(afterWrite) {
    if (signal.aborted) return false
    if (!loaded) root.innerHTML = '<div class="empty" role="status">正在读取倒数日…</div>'
    const scroll = find('.cd-tabs')?.scrollLeft || 0
    try {
      const data = await loadCounts(signal)
      if (signal.aborted) return false
      const same =
        loaded &&
        !afterWrite &&
        ctx.milestonesEnabled === data.milestonesEnabled &&
        JSON.stringify([events, ctx.categories, ctx.workCalendar]) ===
          JSON.stringify([data.events, data.categories, data.workCalendar])
      if (same) {
        clock()
        return true
      }
      images?.dispose()
      images = null
      events = data.events
      ctx.categories = data.categories
      ctx.workCalendar = data.workCalendar
      ctx.milestonesEnabled = data.milestonesEnabled
      if (+filters.categoryId && !ctx.categories.some((c) => c.id === +filters.categoryId))
        filters.categoryId = ''
      availability(true)
      build()
      find('.cd-tabs').scrollLeft = scroll
      return true
    } catch (e) {
      if (signal.aborted) return false
      availability(false)
      clearTimeout(timer)
      images?.dispose()
      images = null
      root.innerHTML = empty(
        'count',
        e.status === 404 ? e.message : '加载失败，请检查连接',
        control('retry', '重试', 'refresh-cw', 'line'),
      )
      error(e)
      return false
    }
  }
  async function refresh(afterWrite = false) {
    if (afterWrite && loading) await loading
    if (!loading)
      loading = load(afterWrite).finally(() => {
        loading = null
      })
    return loading
  }

  async function move(id, direction) {
    if (moving) return
    const index = rows.findIndex((e) => e.id === id)
    const other = rows[index + direction]
    if (!other || rows[index].pinned !== other.pinned) return toast('已到当前置顶分组边界')
    const ids = [...events].sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id).map((e) => e.id)
    const a = ids.indexOf(id),
      b = ids.indexOf(other.id)
    ;[ids[a], ids[b]] = [ids[b], ids[a]]
    moving = true
    try {
      await change('reorder', { ids })
      await refresh(true)
    } finally {
      moving = false
    }
  }

  async function action(value) {
    const [cmd, arg] = value.split(':')
    const id = +arg
    switch (cmd) {
      case 'search':
        return showSearch(search.getAttribute('aria-expanded') !== 'true')
      case 'tools':
        return showMenu(menu.hidden)
      case 'retry':
        return refresh()
      case 'filter':
        filters.categoryId = arg
        for (const tab of find('.cd-tabs').children)
          tab.setAttribute('aria-pressed', String(tab.dataset.cd === value))
        return draw()
      case 'clear':
        Object.assign(filters, defaults)
        showSearch(false)
        return build()
      case 'archives':
        filters.status = 'archived'
        return build()
      case 'view':
        view = view === 'list' ? 'cards' : 'list'
        remember('view', view)
        return build()
      case 'theme':
        localTheme = document.body.classList.contains('cd-dark') ? 'light' : 'dark'
        remember('theme', localTheme)
        return theme()
      case 'manage':
        return manage(ctx)
      case 'calc':
        return calculate(ctx)
      case 'work-calendar':
        if (!ctx.workCalendar) return toast('请先更新并重启日序后端')
        return workCalendarSettings(ctx)
      case 'milestone-settings':
        if (ctx.milestonesEnabled === undefined) return toast('请先更新并重启日序后端')
        return milestoneSettings(ctx)
      case 'up':
      case 'down':
        return move(id, cmd === 'up' ? -1 : 1)
      case 'detail':
      case 'more':
        return openDetail(
          ctx,
          events.find((e) => e.id === id),
          cmd === 'more',
        )
    }
  }
  function click(ev) {
    const target = ev.target.closest('[data-cd]')
    if (target && target !== tools && !menu.hidden) {
      showMenu(false)
      tools.focus()
    }
    if (target) action(target.dataset.cd).catch(error)
  }
  root.addEventListener('click', click, { signal })
  top.addEventListener('click', click, { signal })
  document.addEventListener(
    'click',
    (ev) => {
      if (!menu.hidden && !tools.contains(ev.target)) showMenu(false)
    },
    { signal },
  )
  document.addEventListener(
    'focusin',
    (ev) => {
      if (!menu.hidden && !ev.target.closest('.cd-tools')) showMenu(false)
    },
    { signal },
  )
  document.addEventListener(
    'keydown',
    (ev) => {
      if (ev.key !== 'Escape' || ev.isComposing || modal.open) return
      if (!menu.hidden) {
        showMenu(false)
        tools.focus()
      } else if (search.getAttribute('aria-expanded') === 'true') {
        showSearch(false)
        search.focus()
      }
    },
    { signal },
  )
  root.addEventListener(
    'input',
    (ev) => {
      const { name, value } = ev.target
      if (!Object.hasOwn(filters, name)) return
      filters[name] = value
      if (name === 'sort') remember('sort', value)
      draw()
    },
    { signal },
  )
  root.classList.add('countdown')
  document.body.classList.add('cd-page')
  window.addEventListener('daybook:appearance', theme, { signal })
  if (!document.documentElement.dataset.theme) system.addEventListener('change', theme, { signal })
  window.addEventListener('storage', e => {
    if (e.key !== prefKey + 'theme' && e.key !== null) return
    localTheme = read('theme')
    theme()
  }, { signal })
  window.addEventListener('focus', clock, { signal })
  window.addEventListener('pageshow', clock, { signal })
  document.addEventListener('visibilitychange', clock, { signal })
  availability(false)
  theme()
  refresh()
  return {
    refresh,
    async create() {
      if (loaded || (await refresh())) openForm(ctx)
    },
    close() {
      controller.abort()
      images?.dispose()
      clearTimeout(timer)
      root.classList.remove('countdown')
      document.body.classList.remove('cd-page', 'cd-dark')
    },
  }
}
