import { $, esc } from '../shared/ui.js'
import { pairing } from '../shared/forms.js'

export const modal = $('#modal')
let timeout, cleanup, trigger

export function toast(msg, kind = 'info') {
  clearTimeout(timeout)
  const el = $('#toast')
  el.dataset.kind = kind
  el.setAttribute('role', ['error', 'conflict', 'unknown'].includes(kind) ? 'alert' : 'status')
  el.textContent = msg
  el.classList.add('visible')
  timeout = setTimeout(() => el.classList.remove('visible'), kind === 'info' || kind === 'success' ? 2600 : 4800)
}

// 原生弹窗会尝试归还焦点。异步操作中触发按钮可能暂时禁用，需在禁用前记录。
export function rememberTrigger(button) {
  if (!modal.open && button) trigger = button
}

function restoreFocus() {
  const previous = trigger
  trigger = null
  if (!previous || document.activeElement !== document.body || $('dialog[open]')) return
  const replacement = previous.dataset.act && document.querySelector(`[data-act="${CSS.escape(previous.dataset.act)}"]`)
  const target = previous.isConnected ? previous : replacement || $('#view .rowbody, #top button:not(.mobile)')
  target?.focus({ preventScroll: true })
}

// 替换弹窗、切换路由和离开页面时都要终止绑定请求并清空凭据。
function dispose() {
  cleanup?.()
  cleanup = null
}
modal.addEventListener('close', () => {
  if (modal.open) return
  dispose()
  restoreFocus()
})
export function closeBinding() {
  if (!cleanup) return
  dispose()
  modal.close()
}
window.addEventListener('pagehide', closeBinding)

export function show(html, setup) {
  dispose()
  if (!modal.open && document.activeElement !== document.body) trigger = document.activeElement
  modal.innerHTML = html
  const title =
    modal.querySelector('.section-title h2')?.textContent || modal.querySelector('form')?.getAttribute('aria-label')
  modal.setAttribute('aria-label', title || '日序')
  modal.scrollTop = 0
  if (!modal.open) modal.showModal()
  const first =
    modal.querySelector('[autofocus]') ||
    modal.querySelector('.chooser button, input:not([type="hidden"],:disabled), select:enabled, textarea:enabled') ||
    modal.querySelector('button:enabled')
  first?.focus({ preventScroll: true })
  cleanup = setup?.()
}

// 独立模态层保留下层 DOM 和未提交数据。只有明确确认才返回 true。
export function confirmDialog({ title, message, confirmText = '确认' }) {
  if ($('.db-confirm[open]')) return Promise.resolve(false)
  const layer = document.createElement('dialog')
  layer.className = 'db-confirm'
  layer.setAttribute('aria-labelledby', 'db-confirm-title')
  layer.setAttribute('aria-describedby', 'db-confirm-message')
  layer.innerHTML = `<h2 id="db-confirm-title">${esc(title)}</h2><p id="db-confirm-message">${esc(message)}</p>
    <div class="actions"><button type="button" class="line" autofocus>取消</button>
    <button type="button" class="primary">${esc(confirmText)}</button></div>`
  const owner = new AbortController()
  const close = () => layer.close()
  window.addEventListener('pagehide', close, { signal: owner.signal })
  window.addEventListener('hashchange', close, { signal: owner.signal })
  layer.querySelector('.line').onclick = close
  layer.querySelector('.primary').onclick = () => layer.close('confirmed')
  document.body.append(layer)
  return new Promise((resolve) => {
    layer.addEventListener(
      'close',
      () => {
        owner.abort()
        layer.remove()
        resolve(layer.returnValue === 'confirmed')
      },
      { once: true },
    )
    layer.showModal()
  })
}

export function feedback(e) {
  if (e.code === 'WRITE_UNKNOWN') return { kind: 'unknown', message: e.message }
  if (e.status === 409) return { kind: 'conflict', message: e.message || '数据已变更，请核对后重试' }
  if (e instanceof TypeError && /fetch|network/i.test(e.message))
    return { kind: 'error', message: '网络连接异常，请检查连接后重新加载' }
  if (e.status === 503) return { kind: 'warning', message: e.message || '服务暂不可用，请稍后重试' }
  return { kind: 'error', message: e.message || '请求未完成，请核对输入和连接状态' }
}

export function error(e) {
  if (e.message === 'PAIR') {
    if (modal.open && modal.querySelector('#writer')) {
      modal.querySelector('.writer-error').hidden = false
      modal.querySelector('#writer output').textContent = '配对已失效，请先复制正文再重新配对。'
      return
    }
    if (modal.open && modal.querySelector('#editor:not([data-trade])')) {
      e = new Error('配对已失效，请先复制编辑内容，再刷新页面重新配对。')
    } else {
      if (!modal.open && $('#quick input')?.value)
        return toast('配对已失效，请先复制待办内容，再刷新页面重新配对。', 'error')
      const retry = modal.querySelector('#pairing')
      show(pairing())
      if (!retry) return
      e = new Error('配对码无效，请重新输入')
    }
  }
  const { kind, message } = feedback(e)
  const target = modal.querySelector('form')
  if (!modal.open || !target) {
    toast(message, kind)
    return
  }
  let out = target.querySelector('output')
  if (!out) {
    out = document.createElement('output')
    target.insertBefore(out, target.querySelector(':scope > .actions'))
  }
  out.dataset.kind = kind
  out.setAttribute('role', 'alert')
  out.textContent = message
  out.scrollIntoView({ block: 'nearest' })
}
