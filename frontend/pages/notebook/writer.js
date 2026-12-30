import { s, selectDay } from '../../shared/state.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { api } from '../../shared/api.js'
import { openRelated } from '../links/entries.js'

const formatter = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
})
export const timestamp = (seconds) => formatter.format(seconds * 1000)

// 部分安卓浏览器弹出键盘时仅缩小可视区域，布局视口和 dvh 保持原高。
function fitKeyboard() {
  const viewport = window.visualViewport
  const form = document.querySelector('#writer')
  if (!form || !viewport) return
  const keyboard = viewport.scale === 1 && innerHeight - viewport.height > 100
  form.classList.toggle('typing', keyboard)
  if (!keyboard) return
  form.style.setProperty('--visible-height', viewport.height + 'px')
  form.style.setProperty('--visible-top', viewport.offsetTop + 'px')
  const body = form.elements.body
  if (body === document.activeElement && body.selectionStart === body.value.length) body.scrollTop = body.scrollHeight
}
window.visualViewport?.addEventListener('resize', fitKeyboard)
window.visualViewport?.addEventListener('scroll', fitKeyboard)

export function writer(r, folders) {
  return `<form id="writer" aria-label="编辑备忘录">
    <div class="writer-bar">
      ${btn('close', icon('arrow-left'), 'writer-tool', '返回')}
      <small class="writer-status" role="status"></small>
      ${btn('save-note', '保存', 'writer-tool save-here', '原地保存（Ctrl / ⌘ + S）')}
      ${btn('focus-mode', icon('maximize-2', 17) + '<span>专注</span>', 'writer-tool', '专注模式')}
      <button class="primary" type="submit">保存并返回</button>
    </div>
    <div class="writer-meta">
      ${btn('pin-note', '', 'writer-tool', '置顶')}
      ${btn('note-links', icon('tag', 17), 'writer-tool', '项目与标签')}
      ${folders ? `<label>${icon('folder', 16)}
        <select name="folderId" aria-label="移动到文件夹"><option value="0">未分类</option>
        ${folders.map((f) => `<option value="${f.id}" ${f.id === r.folderId ? 'selected' : ''}>${esc(f.name)}</option>`).join('')}
        </select></label>` : ''}
      <small class="writer-time"></small>
    </div>
    <div class="manuscript">
      <input name="title" aria-label="备忘录标题" value="${esc(r.title)}" placeholder="无标题" ${r.id ? '' : 'autofocus'}>
      <textarea aria-label="正文" name="body" placeholder="从这里开始写…" ${r.id ? 'autofocus' : ''}>
${esc(r.body)}</textarea>
    </div>
    <div class="writer-error" hidden>
      <output role="alert" tabindex="-1"></output>
      ${btn('abandon', '放弃更改', 'writer-tool')}
    </div>
    <div class="writer-footer">
      <div class="paper-date">
        ${icon('calendar-days', 16)}
        <input type="date" name="date" aria-label="笔记日期" value="${esc(r.date || s.day)}" min="1900-01-01" max="9998-12-31" required>
        <input type="time" name="time" aria-label="笔记时间" value="${esc(r.time ?? s.clock)}">
      </div>
      <span class="word-count"></span>
      <div class="type-tools">
        ${btn('font:down', icon('minus', 15), 'writer-tool', '减小字号')}
        <span class="font-size"></span>
        ${btn('font:up', icon('plus', 15), 'writer-tool', '增大字号')}
      </div>
      ${btn('discard-note', icon('trash-2', 17), 'danger', '删除备忘录')}
    </div>
  </form>`
}

let size = 18

export function writingSession(form, original, finish, onSaved = () => {}) {
  let record = original
  let pinned = !!original.pinned
  let timer, running, retry, failed = false, composing = false, deleting = false
  const { title, body, date, time, folderId } = form.elements
  const status = form.querySelector('.writer-status')
  const remove = form.querySelector('.danger')
  const pin = form.querySelector('[data-act="pin-note"]')
  const related = form.querySelector('[data-act="note-links"]')
  const instance = s.instance
  const output = form.querySelector('output')
  const snapshot = () => ({
    title: title.value, body: body.value, date: date.value, time: time.value,
    pinned, folderId: folderId ? Number(folderId.value) : record.folderId || 0,
  })
  let saved = snapshot()
  const changed = () => {
    const current = snapshot()
    return !!retry || Object.keys(saved).some((key) => saved[key] !== current[key])
  }

  function refreshStatus() {
    status.textContent = deleting ? '删除中…' : running ? '保存中…' : failed ? '保存失败'
      : changed() ? '未保存' : record.id ? '已保存' : '新备忘录'
    status.classList.toggle('failed', failed)
    form.querySelector('.writer-error').hidden = !failed
    form.querySelector('.save-here').textContent = failed ? '重试' : '保存'
    related.hidden = !record.id
    related.disabled = !!running || deleting || failed
    remove.hidden = !record.id
    remove.disabled = !!running || deleting
  }

  function refresh() {
    refreshStatus()
    pin.setAttribute('aria-pressed', String(pinned))
    pin.title = pinned ? '取消置顶' : '置顶'
    pin.setAttribute('aria-label', pin.title)
    pin.innerHTML = icon(pinned ? 'pin-off' : 'pin', 16) + (pinned ? '已置顶' : '置顶')
    form.querySelector('.writer-time').textContent = record.id
      ? `创建 ${timestamp(record.created)} · 修改 ${timestamp(record.updated)}` : ''
  }

  function countWords() {
    form.querySelector('.word-count').textContent = [...body.value.replace(/\s/g, '')].length + ' 字'
  }

  function font(direction) {
    if (direction) size = Math.min(26, Math.max(16, size + (direction === 'up' ? 2 : -2)))
    body.style.fontSize = size + 'px'
    form.querySelector('.font-size').textContent = size + ' px'
    form.querySelector('[data-act="font:up"]').disabled = size === 26
    form.querySelector('[data-act="font:down"]').disabled = size === 16
  }

  function focus() {
    const active = form.classList.toggle('focused')
    const toggle = form.querySelector('[data-act="focus-mode"]')
    toggle.setAttribute('aria-pressed', String(active))
    toggle.title = active ? '退出专注' : '专注模式'
    toggle.setAttribute('aria-label', toggle.title)
    toggle.innerHTML =
      icon(active ? 'minimize-2' : 'maximize-2', 17) + '<span>' + (active ? '退出专注' : '专注') + '</span>'
    body.focus()
  }

  function failure(e) {
    failed = true
    output.textContent = e.message === 'PAIR' ? '配对已失效，请先复制内容再重新配对。'
      : e instanceof TypeError || e.name === 'TimeoutError' ? '连接中断，请检查网络并重试。'
      : e.message
    clearTimeout(timer)
    return false
  }

  // 串行提交，回包仅推进已保存快照，绝不重填输入框。新建丢失回包时先重放原请求。
  async function drain() {
    while (changed()) {
      if (composing) return false
      if (!form.checkValidity()) return failure(new Error('请检查日期和时间。'))
      const values = retry?.values || snapshot()
      const payload = retry?.payload || { ...record, ...values, kind: 'note' }
      if (!record.id && !retry) {
        payload.requestId = crypto.randomUUID?.() || crypto.getRandomValues(new Uint32Array(4)).join('-')
      }
      // textarea 将 CRLF 规范为 LF。只改标题、日期或分类时保留原始正文。
      if (record.id && values.body === saved.body) payload.body = record.body
      try {
        const result = await api('save', payload, undefined, AbortSignal.timeout(20000))
        if (!record.id && s.page === 'calendar') selectDay(result.date)
        record = result
        saved = values
        retry = null
        onSaved(record)
      } catch (e) {
        if (!e.status || e.status >= 500) retry = { payload, values }
        else retry = null
        return failure(e)
      }
    }
    return true
  }

  function flush() {
    clearTimeout(timer)
    if (deleting || composing) return Promise.resolve(false)
    if (running) return running
    failed = false
    if (!changed()) {
      refresh()
      return Promise.resolve(true)
    }
    running = drain().catch(failure).finally(() => {
      running = null
      refresh()
    })
    refresh()
    return running
  }

  function schedule(event) {
    clearTimeout(timer)
    failed = false
    refreshStatus()
    if (event?.target === body || !event) countWords()
    if (!composing && changed()) timer = setTimeout(flush, 550)
  }

  async function leave() {
    if (deleting || failed) return false
    return flush()
  }

  async function discard() {
    if (running || deleting || !record.id || !confirm('确定删除这条备忘录？此操作无法撤销。')) return
    clearTimeout(timer)
    deleting = true
    form.inert = true
    refresh()
    try {
      await api('delete', { id: record.id, version: record.version }, undefined, AbortSignal.timeout(20000))
    } catch (e) {
      deleting = false
      form.inert = false
      failure(e)
      refresh()
      return
    }
    finish('备忘录已删除', { deleted: true })
  }

  async function close() {
    if (await leave()) finish()
    else if (failed) output.focus()
  }

  form.addEventListener('input', schedule)
  form.addEventListener('compositionstart', () => { composing = true; clearTimeout(timer) })
  form.addEventListener('compositionend', () => { composing = false; schedule() })
  form.addEventListener('invalid', () => {
    if (form.classList.contains('focused')) focus()
  }, true)
  title.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.isComposing) {
      e.preventDefault()
      body.focus()
    }
  })
  form.addEventListener('click', (e) => {
    e.stopPropagation()
    const act = e.target.closest('[data-act]')?.dataset.act
    if (act === 'close') close()
    if (act === 'focus-mode') focus()
    if (act?.startsWith('font:')) font(act.split(':')[1])
    if (act === 'save-note') flush()
    if (act === 'note-links') leave().then(ready => {
      if (ready && record.id && form.isConnected)
        return openRelated(related,{kind:'note',instance,id:String(record.id),version:record.version},()=>!changed() && !deleting)
    })
    if (act === 'discard-note') discard()
    if (act === 'abandon' && failed && confirm('确定放弃尚未保存的更改？已保存的内容会保留。')) finish()
    if (act === 'pin-note') {
      pinned = !pinned
      refresh()
      flush()
    }
  })
  form.addEventListener('submit', async (e) => {
    e.preventDefault()
    e.stopPropagation()
    if (await flush()) finish(record.id ? '备忘录已保存' : '')
  })
  font()
  refresh()
  countWords()
  fitKeyboard()
  return {
    close, leave, flush, changed: () => !!running || deleting || changed(),
    escape: () => (form.classList.contains('focused') ? focus() : close()),
  }
}
