import { drawer, skeleton } from '../shared/controls.js'
import { esc, icon } from '../shared/ui.js'
import { textArea } from '../shared/forms.js'
import { s } from '../shared/state.js'
import { writeRecord } from '../shared/habit-data.js'
import { announceHealth } from '../shared/health-sync.js'
import { requestId } from '../pages/tasks/drafts.js'
import { healthRequest } from '../pages/tasks/habit-measurements.js'
import { confirmDialog, feedback, toast } from './dialog.js'

let active
export const detailOpen = () => !!active

// 同一地址追加一项，只存定位信息。刷新和前进时重新读取，不把正文放进历史。
export function restoreDetail(render) {
  const entry = history.state?.daybookDetail
  if (!entry || active || s.page !== 'water' || entry.instance !== s.instance) return
  // 刷新后列表可能回到第一页，详情仍按原 id 向服务端核对指标和实例。
  if (!Number.isSafeInteger(entry.id) || entry.id < 1) return
  const trigger = document.querySelector(`[data-act="detail:${entry.id}"]`)
  openWater(entry.id, trigger, render)
}

// 直接改 Hash 也要经过与关闭按钮相同的草稿保护。
export function leaveDetail(event) {
  if (!active) return true
  if (event.newURL === active.url) return false
  if (active.blocked()) {
    active.restore()
    return false
  }
  active.dispose()
  return true
}

function fitScreen(panel, signal) {
  const viewport = window.visualViewport
  if (!viewport) return
  function resize() {
    panel.style.top = viewport.offsetTop + 'px'
    panel.style.height = viewport.height + 'px'
  }
  viewport.addEventListener('resize', resize, { signal })
  viewport.addEventListener('scroll', resize, { signal })
  resize()
}

// 原生模态层负责背景隔离和 Tab 限制。load 可取消，已发送的 save 由业务等待回执。
export function openDetail({ title, trigger, entry, load, fields, save, refresh }) {
  if (active || document.querySelector('dialog[open]')) return
  const url = location.href
  const owner = new AbortController()
  const { signal } = owner
  const template = document.createElement('template')
  template.innerHTML = drawer('db-detail', title, '<div class="detail-content"></div>')
  const panel = template.content.firstElementChild
  const close = panel.querySelector('[data-drawer-close]')
  const content = panel.querySelector('.detail-content')
  close.insertAdjacentHTML(
    'beforebegin',
    `<button type="button" class="line detail-width" aria-label="加宽面板" aria-pressed="false">${icon('columns-2', 16)}<span>加宽</span></button>`,
  )
  const width = panel.querySelector('.detail-width')
  width.onclick = () => {
    const wide = panel.classList.toggle('detail-wide')
    width.setAttribute('aria-pressed', String(wide))
    width.querySelector('span').textContent = wide ? '还原' : '加宽'
  }

  let item,
    form,
    expired = false,
    writing = false,
    asking = false,
    composing = false
  const dirty = () =>
    form &&
    [...form.elements].some((el) => {
      if (el.matches('input[type=checkbox],input[type=radio]')) return el.checked !== el.defaultChecked
      if (el.matches('select')) return [...el.options].some((option) => option.selected !== option.defaultSelected)
      return el.matches('input,textarea') && el.value !== el.defaultValue
    })
  const blocked = () => writing || asking || (dirty() && !confirm('仍有未保存的内容，确定放弃并离开？'))
  const state = { ...history.state, daybookDetail: entry }
  const previous = history.state?.daybookDetail
  if (previous?.instance !== entry.instance || previous?.id !== entry.id) history.pushState(state, '', url)

  // 用户既可以直接改 Hash，也能从浏览器历史菜单跨多页返回。拒绝离页需回到原详情项。
  const detailIndex = window.navigation?.currentEntry?.index
  const historySize = history.length
  function restore() {
    const index = window.navigation?.currentEntry?.index
    if (detailIndex >= 0 && index >= 0 && detailIndex !== index) return history.go(detailIndex - index)
    if (history.length > historySize) return history.back()
    history.replaceState(state, '', url)
  }

  function dispose() {
    if (signal.aborted) return
    owner.abort()
    active = undefined
    panel.close()
    panel.remove()
    const target = trigger?.isConnected ? trigger : document.querySelector('#view .rowbody, #view button')
    target?.focus({ preventScroll: true })
  }

  async function dismiss() {
    if (writing || asking || signal.aborted) return
    if (dirty()) {
      asking = true
      const discard = await confirmDialog({
        title: '放弃未保存的修改？',
        message: '关闭详情后，本次填写的内容将丢失。',
        confirmText: '放弃修改',
      })
      asking = false
      if (signal.aborted || !discard) return
    }
    dispose()
    history.back()
  }

  function pop() {
    if (location.href !== url || history.state?.daybookDetail) return
    if (!writing && !asking && !dirty()) return dispose()
    history.pushState(state, '', url)
    dismiss()
  }

  function explain(error) {
    if (error.message === 'PAIR') return '配对已失效，请先复制编辑内容，再重新配对。'
    if (error.status === 409) return '记录或实例已更新，请复制修改内容后重新打开详情。'
    if (error.status === 404) return '这条记录已不存在，请关闭详情并刷新列表。'
    if (error.name === 'AbortError') return '读取超时，请检查连接并重试。'
    return feedback(error).message
  }

  const reader = new AbortController()
  signal.addEventListener('abort', () => reader.abort(), { once: true })
  const lockedMessage = '配对已失效，请先复制编辑内容，再重新配对。'
  function lock() {
    expired = true
    reader.abort()
    if (!writing && !dirty()) {
      form = null
      item = null
      content.innerHTML = '<div class="ds-error" role="alert">配对已失效，请重新配对后再查看详情。</div>'
      return
    }
    form.querySelector('.primary').disabled = true
    const output = form.querySelector('output')
    output.setAttribute('role', 'alert')
    output.textContent = lockedMessage
  }
  window.addEventListener('daybook:unpair', lock, { signal })

  async function read() {
    content.innerHTML = skeleton('正在读取详情…')
    try {
      item = await load(reader.signal)
      if (reader.signal.aborted) return
      // fields 只接收已转义的业务模板。
      content.innerHTML = `<form>${fields(item)}
        <output role="status"></output>
        <div class="actions"><button type="button" class="line">取消</button>
          <button type="submit" class="primary" disabled>保存修改</button></div></form>`
      form = content.querySelector('form')
      form.querySelector('.line').onclick = dismiss
      form.oninput = () => {
        form.querySelector('.primary').disabled = expired || writing || !dirty()
      }
      form.onsubmit = submit
    } catch (error) {
      if (reader.signal.aborted) return
      content.innerHTML = `<div class="ds-error"><span role="alert">${esc(explain(error))}</span><button type="button" class="line">重试</button></div>`
      content.querySelector('button').onclick = () => {
        close.focus()
        read()
      }
    }
  }

  async function submit(event) {
    event.preventDefault()
    event.stopPropagation()
    if (expired || writing || asking || composing || !dirty()) return
    const output = form.querySelector('output')
    writing = true
    form.inert = true
    panel.setAttribute('aria-busy', 'true')
    output.textContent = '正在保存…'
    let result
    try {
      result = await save(item, form)
    } catch (error) {
      output.setAttribute('role', 'alert')
      output.textContent = expired ? lockedMessage : explain(error)
      form.inert = false
      panel.removeAttribute('aria-busy')
      writing = false
      return
    }
    if (signal.aborted) return
    dispose()
    history.back()
    if (result.pendingSync)
      return toast(
        result.needsPair ? '已暂存，请重新配对后同步' : '已暂存到本机，请在健康管理中核对同步状态',
        'pending',
      )
    try {
      await refresh()
      toast('修改已保存', 'success')
      if (location.href === url && trigger?.dataset.act && !document.querySelector('dialog[open]')) {
        document.querySelector(`[data-act="${CSS.escape(trigger.dataset.act)}"]`)?.focus({ preventScroll: true })
      }
    } catch {
      toast('修改已保存，列表刷新失败，请重新读取', 'warning')
    }
  }

  active = { url, blocked, dispose, restore }
  window.addEventListener('popstate', pop, { signal })
  window.addEventListener(
    'beforeunload',
    (event) => {
      if (writing || dirty()) {
        event.preventDefault()
        event.returnValue = true
      }
    },
    { signal },
  )
  panel.addEventListener('compositionstart', () => {
    composing = true
  })
  panel.addEventListener('compositionend', () => {
    composing = false
  })
  panel.addEventListener('cancel', (event) => {
    event.preventDefault()
    if (!composing) dismiss()
  })
  close.onclick = dismiss
  document.body.append(panel)
  panel.showModal()
  close.focus({ preventScroll: true })
  fitScreen(panel, signal)
  read()
}

export function openRecordDetail(record, trigger, render) {
  if (s.page !== 'water' || record?.kind !== 'water') return
  openWater(record.id, trigger, render)
}

function openWater(id, trigger, render) {
  const { instance } = s
  openDetail({
    title: '饮水详情',
    trigger,
    entry: { id, instance },
    async load(signal) {
      const page = await healthRequest('health?' + new URLSearchParams({ instance, id }), undefined, signal)
      const item = page.items?.[0]
      if (instance !== s.instance || page.instance !== instance || item?.id !== id || item.metric !== 'water' || !(item.version > 0))
        throw Error('饮水记录已变化，请刷新列表。')
      return item
    },
    fields(item) {
      return `<div class="detail-amount">${icon('glass-water', 24)}<strong>${esc(item.amount)}</strong>mL</div>
        <p>${esc(item.date)} · ${esc(item.time || '时间未记录')}</p>
        ${textArea('body', '备注', item.body, 'rows="6" maxlength="18000"')}`
    },
    async save({ version }, form) {
      if (instance !== s.instance) throw Object.assign(Error(), { status: 409 })
      // 只提交备注。由服务端在同一事务中保留历史附加字段和原始时刻。
      const body = {
        action: 'update',
        metric: 'water',
        id,
        instance,
        version,
        bodyOnly: true,
        requestId: requestId(),
        body: form.elements.body.value,
      }
      const result = await writeRecord('health', body, '修改饮水备注')
      if (!result.pendingSync) announceHealth(instance)
      return result
    },
    refresh: render,
  })
}
