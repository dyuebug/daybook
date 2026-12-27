import { $ } from '../shared/ui.js'
import { pairing } from '../shared/forms.js'

export const modal = $('#modal')
let timeout, cleanup

export function toast(msg) {
  clearTimeout(timeout)
  const el = $('#toast')
  el.textContent = msg
  el.classList.add('visible')
  timeout = setTimeout(() => el.classList.remove('visible'), 2600)
}

// 替换弹窗、切换路由和离开页面时都要终止绑定请求并清空凭据。
function dispose() {
  cleanup?.()
  cleanup = null
}
modal.addEventListener('close', () => {
  if (!modal.open) dispose()
})
export function closeBinding() {
  if (!cleanup) return
  dispose()
  modal.close()
}
window.addEventListener('pagehide', closeBinding)

export function show(html, setup) {
  dispose()
  modal.innerHTML = html
  if (!modal.open) modal.showModal()
  modal.querySelector('[autofocus]')?.focus()
  cleanup = setup?.()
}

export function error(e) {
  if (e.message === 'PAIR') {
    if (modal.open && modal.querySelector('#writer')) {
      modal.querySelector('.writer-error').hidden = false
      modal.querySelector('#writer output').textContent = '配对已失效，请先复制正文再重新配对。'
      return
    }
    if (modal.open && modal.querySelector('#editor[data-task],#editor[data-habit]')) {
      e = new Error('配对已失效，请先复制编辑内容，再刷新页面重新配对。')
    } else {
      if (!modal.open && $('#quick input')?.value) return toast('配对已失效，请先复制待办内容，再刷新页面重新配对。')
      const retry = modal.querySelector('#pairing')
      show(pairing())
      if (!retry) return
      e = new Error('配对码无效，请重新输入')
    }
  }
  const target = modal.querySelector('form')
  if (!modal.open || !target) {
    toast(e.message)
    return
  }
  let out = target.querySelector('output')
  if (!out) {
    out = document.createElement('output')
    target.querySelector('.actions').before(out)
  }
  out.textContent = e.message
}
