import { btn, esc, icon } from './ui.js'

export const radio = (name, value, label, symbol = '', size = 16) =>
  `<label><input type="radio" name="${esc(name)}" value="${esc(value)}"><span>${symbol ? icon(symbol, size) : ''}${esc(label)}</span></label>`

export const switchField = (name, label, checked = false) =>
  `<label class="ds-switch"><input type="checkbox" role="switch" name="${esc(name)}"${checked ? ' checked' : ''}><span>${esc(label)}</span></label>`

export function progress(label, value, max = 100, { inline = false } = {}) {
  const limit = Number.isFinite(max) && max > 0 ? max : 100
  const amount = Number.isFinite(value) ? ` value="${Math.min(limit, Math.max(0, value))}"` : ''
  if (inline) return `<progress aria-label="${esc(label)}" max="${limit}"${amount}></progress>`
  return `<label class="ds-progress">${esc(label)}<progress max="${limit}"${amount}></progress></label>`
}

export function skeleton(label = '正在加载…', rows = 3) {
  const count = Number.isInteger(rows) ? Math.max(1, Math.min(6, rows)) : 3
  return `<div class="ds-skeleton" role="status">${esc(label)}${'<i aria-hidden="true"></i>'.repeat(count)}</div>`
}

export function errorState(message, retryAction = '', retryLabel = '重试') {
  const retry = retryAction ? btn(retryAction, esc(retryLabel), 'line') : ''
  return `<div class="ds-error"><span role="alert">${esc(message)}</span>${retry}</div>`
}

let hintId = 0
export function tooltip(label, text) {
  const id = 'ds-hint-' + ++hintId
  return `<span class="ds-tooltip"><button type="button" aria-label="${esc(label)}" aria-describedby="${id}">${icon('circle-help', 17)}</button>
    <span id="${id}" role="tooltip">${esc(text)}</span></span>`
}

// contentHTML 与 item.html 仅接受可信模板。每组 id 由调用者提供，须在页面内唯一。
export const dropdown = (label, contentHTML) =>
  `<details class="ds-dropdown"><summary>${esc(label)}${icon('chevron-down', 16)}</summary><div>${contentHTML}</div></details>`

export const drawer = (id, title, contentHTML) =>
  `<dialog id="${esc(id)}" class="ds-drawer" aria-label="${esc(title)}">
    <div class="section-title"><h2>${esc(title)}</h2><button type="button" class="plain" data-drawer-close aria-label="关闭">${icon('x')}</button></div>
    ${contentHTML}</dialog>`

export function tabs(id, label, items, selected = 0) {
  if (!items.length) return ''
  const active = Number.isInteger(selected) && items[selected] && !items[selected].disabled
    ? selected
    : items.findIndex((item) => !item.disabled)
  const group = esc(id)
  const buttons = items.map(
    (item, i) =>
      `<button type="button" role="tab" id="${group}-tab-${i}" aria-controls="${group}-pane-${i}" aria-selected="${i === active}" tabindex="${i === active ? 0 : -1}"${item.disabled ? ' disabled' : ''}>${esc(item.label)}</button>`,
  )
  const panels = items.map(
    (item, i) =>
      `<div role="tabpanel" id="${group}-pane-${i}" aria-labelledby="${group}-tab-${i}" tabindex="0"${i === active ? '' : ' hidden'}>${item.html}</div>`,
  )
  return `<div class="ds-tabs"><div role="tablist" aria-label="${esc(label)}">${buttons.join('')}</div>${panels.join('')}</div>`
}

function activate(tab, key) {
  const list = tab.parentElement
  const buttons = Array.from(list.children)
  const panels = list.parentElement.querySelectorAll(':scope > [role=tabpanel]')
  const enabled = buttons.filter((button) => !button.matches(':disabled, [aria-disabled=true]'))
  const index = enabled.indexOf(tab)
  if (index < 0) return
  const count = enabled.length
  const selected =
    {
      Home: 0,
      End: count - 1,
      ArrowRight: (index + 1) % count,
      ArrowLeft: (index + count - 1) % count,
    }[key] ?? index
  buttons.forEach((button, i) => {
    const active = button === enabled[selected]
    button.tabIndex = active ? 0 : -1
    button.setAttribute('aria-selected', String(active))
    panels[i].hidden = !active
  })
  enabled[selected].focus()
}

const tabSelector = '.ds-tabs > [role=tablist] > [role=tab]'
export function mountControls(root = document, signal) {
  const owner = new AbortController()
  const doc = root.ownerDocument || root
  const options = { signal: owner.signal }
  if (signal?.aborted) return () => {}

  function closeMenus(except = null) {
    for (const menu of root.querySelectorAll('.ds-dropdown[open]')) {
      if (!menu.contains(except)) menu.open = false
    }
  }

  function click(event) {
    const target = event.target
    closeMenus(target)
    if (!root.contains(target) || !target.closest) return
    if (target.closest('.ds-tooltip > button')) showHint(event)
    const tab = target.closest(tabSelector)
    if (tab) activate(tab)
    // 先还焦，再打开原生弹层，让浏览器记录可见的返回位置。
    const menu = target.closest('.ds-dropdown[open]')
    if (menu && target.closest('button, a')) {
      menu.open = false
      menu.querySelector('summary').focus()
    }
    const trigger = target.closest('[data-drawer]')
    if (trigger) {
      const panel = doc.getElementById(trigger.dataset.drawer)
      if (panel?.matches('dialog.ds-drawer') && root.contains(panel) && !panel.open) panel.showModal()
    }
    target.closest('[data-drawer-close]')?.closest('dialog.ds-drawer')?.close()
  }

  function keydown(event) {
    if (event.defaultPrevented || !event.target.closest) return
    // 焦点可以留在工作区之外，此时 Esc 仍需收起悬停提示，不能截获其他弹窗按键。
    if (!root.contains(event.target)) {
      if (event.key !== 'Escape' || event.isComposing || event.target.closest('dialog[open]')) return
      const hint = root.querySelector('.ds-tooltip:hover:not([data-dismissed])')
      if (hint) hint.dataset.dismissed = ''
      return
    }
    if (event.isComposing) {
      if (event.key === 'Escape' && event.target.closest('dialog.ds-drawer')) event.preventDefault()
      return
    }
    const tab = event.target.closest(tabSelector)
    if (tab && ['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) {
      event.preventDefault()
      activate(tab, event.key)
    }
    if (event.key !== 'Escape') return
    const menu = event.target.closest('.ds-dropdown[open]')
    const hint = root.querySelector('.ds-tooltip:not([data-dismissed]):is(:hover,:focus-within)')
    if (!menu && !hint) return
    event.preventDefault()
    event.stopPropagation()
    if (hint) hint.dataset.dismissed = ''
    else {
      menu.open = false
      menu.querySelector('summary').focus()
    }
  }

  function align(popup) {
    popup.style.removeProperty('left')
    popup.style.removeProperty('top')
    popup.style.removeProperty('bottom')
    const box = popup.getBoundingClientRect()
    const room = doc.documentElement.clientWidth - box.right - 8
    if (room < 0) popup.style.left = room + 'px'
    else if (box.left < 8) popup.style.left = 8 - box.left + 'px'
    if (box.bottom > doc.documentElement.clientHeight && popup.parentElement.getBoundingClientRect().top > box.height) {
      popup.style.top = 'auto'
      popup.style.bottom = '100%'
    }
  }

  function showHint(event) {
    const hint = event.target.closest('.ds-tooltip')
    if (!hint || hint.contains(event.relatedTarget)) return
    hint.removeAttribute('data-dismissed')
    align(hint.querySelector('[role=tooltip]'))
  }

  function destroy() {
    if (owner.signal.aborted) return
    owner.abort()
    closeMenus()
    for (const hint of root.querySelectorAll('.ds-tooltip')) hint.dataset.dismissed = ''
    for (const dialog of root.querySelectorAll('dialog.ds-drawer[open]')) dialog.close()
    signal?.removeEventListener('abort', destroy)
  }

  doc.addEventListener('click', click, options)
  doc.addEventListener('focusin', (event) => closeMenus(event.target), options)
  doc.addEventListener('keydown', keydown, { ...options, capture: true })
  root.addEventListener('focusin', showHint, options)
  root.addEventListener('pointerover', showHint, options)
  root.addEventListener(
    'toggle',
    (event) => {
      if (event.target.matches('.ds-dropdown[open]')) align(event.target.querySelector(':scope > div'))
    },
    { ...options, capture: true },
  )
  doc.defaultView.addEventListener(
    'resize',
    () => {
      for (const popup of root.querySelectorAll(
        '.ds-dropdown[open] > div,.ds-tooltip:is(:hover,:focus-within) > [role=tooltip]',
      ))
        align(popup)
    },
    options,
  )
  signal?.addEventListener('abort', destroy, { once: true })
  return destroy
}
