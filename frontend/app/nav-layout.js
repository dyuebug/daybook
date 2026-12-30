import { meta } from '../shared/state.js'
import { esc, icon } from '../shared/ui.js'

// 导航只引用已注册页面和可直接访问的子路由。固定后从原组移走。
export const groups = [
  ['work', '工作与计划', ['home', 'task/inbox', 'calendar', 'task', 'inbox', 'projects', 'goals', 'focus', 'calendar/classic']],
  ['life', '生活与健康', ['habit', 'health', 'count', 'water', 'med', 'weight', 'sport', 'habit-notices']],
  ['library', '内容与知识', ['note', 'knowledge', 'tags', 'search']],
  ['finance', '个人财务', ['ledger', 'ledger/accounts', 'income', 'expense']],
  ['reports', '数据与复盘', ['stats', 'insights', 'habit-stats', 'streak', 'awards']],
  ['system', '系统', ['assistant', 'notifications', 'settings']],
]
const extra = {
  'task/inbox': ['待办收集箱', 'folder'],
  'calendar/classic': ['经典月历', 'calendar'],
  'ledger/accounts': ['账户与资产', 'landmark'],
  health: ['健康概览', 'heart-pulse'],
  insights: ['效率复盘', 'activity'],
  'habit-stats': ['习惯统计', 'calendar-check-2'],
  count: ['倒数日', 'calendar-clock'],
  home: ['今日', 'house'],
  task: ['待办', 'circle-check-big'],
}
export const entry = (key) => extra[key] || meta[key]
const mobileLabels = {
  calendar: '日历',
  projects: '项目',
  goals: '目标',
  inbox: '收集箱',
  'task/inbox': '待办箱',
  stats: '统计',
  insights: '复盘',
  habit: '习惯',
  health: '健康',
  focus: '专注',
  ledger: '账本',
  assistant: '助手',
  notifications: '通知',
  search: '搜索',
  'ledger/accounts': '资产',
  'calendar/classic': '月历',
  'habit-stats': '打卡统计',
  'habit-notices': '习惯提醒',
}
export const shortName = (key) => mobileLabels[key] || entry(key)[0]
export const allowed = (key, local) => !!local || !['assistant', 'notifications'].includes(key)
export const storageKey = 'daybook.navigation.v1'
const keys = groups.flatMap(([, , items]) => items)
const defaults = ['home', 'task/inbox', 'calendar', 'task']
const mobile = ['home', 'task', 'calendar']
const list = (input, choices) => [...new Set(Array.isArray(input) ? input.filter((key) => choices.includes(key)) : [])]

export function normalize(value) {
  let hidden = list(value?.hidden, keys)
  // 损坏偏好或权限收紧后，底栏仍需三个可达入口。
  if (keys.filter((k) => allowed(k, false) && !hidden.includes(k)).length < 3)
    hidden = hidden.filter((k) => !mobile.includes(k))
  const pins = list(value?.pins ?? defaults, keys).filter((k) => !hidden.includes(k))
  const ids = groups.map((g) => g[0])
  return {
    icons: typeof value?.icons === 'boolean' ? value.icons : null,
    pins,
    hidden,
    order: [...new Set([...list(value?.order, keys), ...keys])],
    folded: list(value?.folded, ['pins', ...ids]),
    mobile: [...new Set([...list(value?.mobile, keys), ...mobile])].slice(0, 3),
  }
}
export function loadLayout() {
  try {
    return normalize(JSON.parse(localStorage.getItem(storageKey)))
  } catch {
    return normalize()
  }
}
export function saveLayout(layout) {
  try {
    localStorage.setItem(storageKey, JSON.stringify(layout))
    return true
  } catch {
    return false
  }
}
export function sections(layout, local, editing = false) {
  const visible = (key) => allowed(key, local) && (editing || !layout.hidden.includes(key))
  return [
    ['pins', '常用', layout.pins.filter(visible)],
    ...groups.map(([id, title, items]) => [
      id,
      title,
      layout.order.filter((k) => items.includes(k) && !layout.pins.includes(k) && visible(k)),
    ]),
  ].filter(([, , items]) => items.length)
}
export function slots(layout, local) {
  return [...new Set([...layout.mobile, ...mobile, ...layout.pins, ...layout.order])]
    .filter((k) => allowed(k, local) && !layout.hidden.includes(k))
    .slice(0, 3)
}

function item(key, layout, index, count) {
  const [name, glyph] = entry(key)
  const pinned = layout.pins.includes(key),
    hidden = layout.hidden.includes(key)
  const control = (action, symbol, label, disabled = false) =>
    `<button type="button" data-change="${action}" title="${label}" aria-label="${label}，${name}"${disabled ? ' disabled' : ''}>${icon(symbol, 17)}</button>`
  return `<div class="nav-row" data-key="${key}" data-hidden="${hidden}">
    <span>${icon(glyph, 17)}${name}</span>
    ${control('pin', pinned ? 'pin-off' : 'pin', pinned ? '取消固定' : '固定到常用')}
    ${control('hide', hidden ? 'eye-off' : 'eye', hidden ? '显示' : '隐藏')}
    ${control('up', 'chevron-up', '上移', !index)}
    ${control('down', 'chevron-down', '下移', index === count - 1)}
  </div>`
}

// 所有编辑只更新当前对话框的副本。保存布局不刷新业务工作区。
export function customize(layout, local, apply) {
  const dialog = document.createElement('dialog')
  dialog.id = 'nav-editor'
  dialog.setAttribute('aria-labelledby', 'nav-title')
  dialog.innerHTML = `<div class="nav-caption"><h2 id="nav-title">自定义导航</h2>
    <button type="button" class="plain" data-change="cancel" aria-label="关闭">${icon('x')}</button></div>
    <div class="nav-scroll"></div>
    <div class="nav-actions"><button class="plain" data-change="reset">恢复默认</button>
    <button class="line" data-change="cancel">取消</button><button class="primary" data-change="save">保存布局</button></div>`
  const initial = JSON.stringify(layout)
  let draft = normalize(layout)
  const content = dialog.querySelector('.nav-scroll')
  function draw() {
    const available = draft.order.filter((k) => allowed(k, local) && !draft.hidden.includes(k))
    const picked = slots(draft, local)
    const options = picked
      .map(
        (value, i) =>
          `<label>位置 ${[1, 2, 4][i]}<select data-slot="${i}">${available
            .map((k) => `<option value="${k}"${k === value ? ' selected' : ''}>${esc(entry(k)[0])}</option>`)
            .join('')}</select></label>`,
      )
      .join('')
    content.innerHTML =
      `<h3>手机底栏</h3><div class="nav-slots">${options}</div>
      <p>中间为快速新增，最右为更多。选择已有入口可交换位置。</p>
      <h3>全部入口</h3><p>固定到常用、隐藏或组内排序。至少保留三个入口。隐藏不影响访问权限。</p>
      <output role="status"></output>` +
      sections(draft, local, true)
        .map(([, title, items]) => `<h4>${title}</h4>` + items.map((k, i) => item(k, draft, i, items.length)).join(''))
        .join('')
  }
  dialog.onchange = (event) => {
    const index = Number(event.target.dataset.slot)
    const values = slots(draft, local)
    const previous = values.indexOf(event.target.value)
    if (previous !== -1) values[previous] = values[index]
    values[index] = event.target.value
    draft.mobile = values
    draw()
    content.querySelector(`[data-slot="${index}"]`).focus()
  }
  dialog.onclick = (event) => {
    const button = event.target.closest('[data-change]')
    if (!button) return
    const action = button.dataset.change
    if (action === 'cancel') return dialog.close()
    if (action === 'save') {
      if (JSON.stringify(layout) !== initial && !confirm('其他标签页已修改导航。确定用当前选择覆盖？')) return
      dialog.close()
      return apply(draft)
    }
    if (action === 'reset') {
      if (location.hash === '#settings/appearance' && !confirm('仅将本浏览器的侧栏和手机底栏恢复为默认选择？保存布局后生效。')) return
      draft = normalize()
      draw()
      content.scrollTop = 0
      content.querySelector('output').textContent = '已恢复默认选择，保存后生效。'
      return
    }
    const key = button.closest('[data-key]').dataset.key
    const pinned = draft.pins.includes(key)
    if (action === 'hide') {
      if (draft.hidden.includes(key)) draft.hidden = draft.hidden.filter((k) => k !== key)
      else {
        const next = { ...draft, hidden: [...draft.hidden, key] }
        if (slots(next, false).length < 3) {
          content.querySelector('output').textContent = '手机底栏至少需要三个可见入口。'
          return
        }
        draft = normalize(next)
      }
    } else if (action === 'pin') {
      draft.hidden = draft.hidden.filter((k) => k !== key)
      draft.pins = pinned ? draft.pins.filter((k) => k !== key) : [...draft.pins, key]
      draft.folded = draft.folded.filter((id) => id !== 'pins')
    } else {
      const items = sections(draft, local, true).find(([, , items]) => items.includes(key))[2]
      const order = pinned ? draft.pins : draft.order
      const other = items[items.indexOf(key) + (action === 'up' ? -1 : 1)]
      if (!other) return
      const i = order.indexOf(key),
        j = order.indexOf(other)
      order[i] = other
      order[j] = key
    }
    draw()
    const row = content.querySelector(`[data-key="${key}"]`)
    const next = row.querySelector(`[data-change="${action}"]:enabled`) || row.querySelector('[data-change=pin]')
    next.focus()
    next.scrollIntoView({ block: 'nearest' })
  }
  const owner = new AbortController()
  window.addEventListener('popstate', () => dialog.close(), { signal: owner.signal })
  window.addEventListener('hashchange', () => dialog.close(), { signal: owner.signal })
  dialog.onclose = () => {
    owner.abort()
    dialog.remove()
  }
  draw()
  document.body.append(dialog)
  dialog.showModal()
}
