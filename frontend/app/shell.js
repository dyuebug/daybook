import { general, rememberPage } from '../shared/preferences.js'
import { isHabitReport, kinds, label, meta, s } from '../shared/state.js'
import { $, btn, icon } from '../shared/ui.js'
import { habitAppearance, mountHabitTools } from '../shared/habit-appearance.js'
import { customize, entry, loadLayout, saveLayout, sections, shortName, slots, storageKey } from './nav-layout.js'
import { toast } from './dialog.js'

const layout = loadLayout()
const side = $('#side')
const bottom = $('#bottom')
const tablet = matchMedia('(pointer: coarse) and (min-width: 981px) and (max-width: 1280px)')
const syncTablet = () => document.body.classList.toggle('nav-overlay', s.page === 'knowledge' && tablet.matches)
tablet.addEventListener('change', syncTablet)
const barPages = ['task', 'habit', 'focus', 'insights']
let lastKey, lastLocal

function activeKey() {
  const route = location.hash.slice(1)
  return ['task/inbox', 'calendar/classic', 'ledger/accounts'].includes(route) && route.startsWith(s.page + '/')
    ? route
    : s.page
}

function link(key, active, compact = false) {
  const [name, glyph] = entry(key)
  return `<button type="button" data-act="go:${key}" title="${name}" aria-label="${name}"
    ${active === key ? 'aria-current="page" class="' + (compact ? 'active' : 'selected') + '"' : ''}>
    ${icon(glyph, compact ? 21 : 18)}<span>${compact ? shortName(key) : name}</span></button>`
}

function group([id, name, items], active) {
  const current = items.includes(active)
  const folded = layout.folded.includes(id)
  return `<div class="nav-group" data-current="${current}">
    <button type="button" class="nav-group-name" aria-expanded="${!folded}" aria-controls="nav-${id}" data-fold="${id}">
      ${name}${icon('chevron-down', 14)}</button>
    <div class="nav-items" id="nav-${id}">${items.map((key) => link(key, active)).join('')}</div>
  </div>`
}

function showSelection() {
  const selected = side.querySelector('.selected')
  if (selected?.getClientRects().length) selected.scrollIntoView({ block: 'nearest' })
}

function paintNav(force = false) {
  const key = activeKey()
  if (!force && lastKey === key && lastLocal === s.local) return
  const sideFocus = side.contains(document.activeElement)
  const bottomFocus = bottom.contains(document.activeElement)
  const groups = sections(layout, s.local)
  const current = groups.find(([, , items]) => items.includes(key))
  if (lastKey !== key && current) layout.folded = layout.folded.filter((id) => id !== current[0])
  lastKey = key
  lastLocal = s.local
  const rail = layout.icons ?? barPages.includes(s.page)
  document.body.classList.toggle('nav-rail', rail)
  const label = rail ? '展开侧栏' : '收起为图标'
  const scroll = side.querySelector('nav')?.scrollTop || 0
  side.innerHTML = `<div class="nav-head">
    <a class="brand" href="#home" aria-label="日序首页"><img src="/brand.svg" alt=""><strong>日序</strong><span>Daybook</span></a>
    <button type="button" data-rail title="${label}" aria-label="${label}" aria-expanded="${!rail}">${icon('panel-left', 18)}</button>
    ${btn('menu', icon('x'), 'nav-close', '关闭导航')}
    </div><nav aria-label="页面">
      ${btn('palette',icon('search',18)+'<span>搜索与命令</span>','nav-palette','搜索与命令')}${groups.map((g) => group(g, key)).join('')}</nav>
    <div class="nav-foot"><button type="button" data-custom title="自定义导航" aria-label="自定义导航">
    ${icon('list-ordered', 18)}<span>自定义导航</span></button>
    <small>${s.local ? '本地存储' : '已配对设备'}</small></div>`
  side.querySelector('nav').scrollTop = scroll
  showSelection()
  if (sideFocus) {
    const target = side.querySelector('.selected')
    const next = target?.getClientRects().length ? target : side.querySelector('[data-custom]')
    next.focus({ preventScroll: true })
  }
  // 知识库紧凑模式自行接管底栏，自定义时不替换其业务操作。
  if (force && bottom.querySelector('[data-kb]')) return
  paintBottom(key)
  if (bottomFocus) bottom.querySelector('[aria-current=page]')?.focus({ preventScroll: true })
}

function paintBottom(key) {
  const keys = slots(layout, s.local)
  const quick =
    s.page === 'ledger'
      ? btn('quick-money', icon('plus', 21) + '记一笔', 'nav-add', '记一笔')
      : btn('new:choose', icon('plus', 21) + '新增', 'nav-add', '快速新增')
  const more = !keys.includes(key)
  bottom.innerHTML = [
    link(keys[0], key, true),
    link(keys[1], key, true),
    quick,
    link(keys[2], key, true),
    btn('menu', icon('menu', 21) + '更多', more ? 'active' : '', '更多功能'),
  ].join('')
  if (more) bottom.lastElementChild.setAttribute('aria-current', 'page')
}

// 知识库退出紧凑布局时，使用当前配置恢复快捷栏。
bottom.addEventListener('daybook:restore-bottom', () => paintBottom(lastKey))
window.addEventListener('storage', (event) => {
  if (event.key !== storageKey && event.key !== null) return
  Object.assign(layout, loadLayout())
  if (lastKey) paintNav(true)
})

function persist() {
  if (!saveLayout(layout)) toast('无法保存导航布局，仅本次有效', 'warning')
}
side.addEventListener('click', (event) => {
  const button = event.target.closest('button')
  if (!button) return
  if (button.hasAttribute('data-rail')) {
    layout.icons = !document.body.classList.contains('nav-rail')
    paintNav(true)
    side.querySelector('[data-rail]').focus({ preventScroll: true })
    persist()
  } else if (button.dataset.fold) {
    const id = button.dataset.fold
    const closing = !layout.folded.includes(id)
    layout.folded = closing ? [...layout.folded, id] : layout.folded.filter((k) => k !== id)
    button.setAttribute('aria-expanded', String(!closing))
    persist()
  } else if (button.hasAttribute('data-custom')) {
    editNavigation(button)
  }
})

function primaryActions() {
  if (isHabitReport(s.page) || s.page === 'health')
    return btn('go:habit', icon(s.page === 'health' ? 'target' : 'arrow-left', 17) + '习惯', 'soft')
  if (s.page === 'ledger')
    return (
      btn('new:income', icon('plus', 16) + '记收入', 'line') +
      btn('new:expense', icon('minus', 16) + '记支出', 'line') +
      btn('quick-money', icon('plus', 17) + '记一笔', 'primary', '记一笔 (N)')
    )
  const kind = kinds.includes(s.page) ? s.page : 'choose'
  return btn('new:' + kind, icon('plus') + '新建', 'primary', '新建' + (label(kind) || '记录'))
}

export function shell() {
  habitAppearance(s.page === 'habit' || s.page === 'health' || isHabitReport(s.page))
  syncTablet()
  paintNav()
  const key = activeKey()
  rememberPage(key, s.instance)
  const title = key === s.page ? meta[s.page][0] : entry(key)[0]
  $('#top').innerHTML = `${btn('menu', icon('menu'), 'mobile', '打开导航')}<h1>${title}</h1>
 ${btn('search', icon('search', 17) + '<span>搜索与命令</span>' + (general.shortcut === 'on' ? '<kbd>Ctrl K</kbd>' : ''), 'search', '全局搜索、命令与快速新增')}
 ${btn(s.local ? 'go:notifications' : 'alerts', icon('bell', 21), 'plain bell', s.local ? '通知中心' : '今日提醒')}
 ${primaryActions()}`
  if (document.body.classList.contains('habit-shell')) {
    if (s.page !== 'habit') mountHabitTools($('#top'), $('#top .soft'))
  }
  document.title = title + ' · 日序'
}

export function editNavigation(trigger) {
  customize(layout, s.local, (draft) => {
    Object.assign(layout, draft)
    paintNav(true)
    trigger.focus({ preventScroll: true })
    if (saveLayout(layout)) toast('导航布局已保存', 'success')
    else toast('无法保存导航布局，仅本次有效', 'warning')
  })
}
