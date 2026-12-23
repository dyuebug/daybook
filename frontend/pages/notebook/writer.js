import { s, selectDay } from '../../shared/state.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { api } from '../../shared/api.js'

export function writer(r) {
  return `<form id="writer" aria-label="写笔记">
    <div class="writer-bar">
      ${btn('close', icon('arrow-left') + '<span>返回</span>', 'writer-tool', '返回')}
      <small class="writer-status" role="status"></small>
      ${btn('save-note', '保存', 'writer-tool save-here', '原地保存（Ctrl / ⌘ + S）')}
      ${btn('focus-mode', icon('maximize-2', 17) + '<span>专注</span>', 'writer-tool', '专注模式')}
      <button class="primary" type="submit">保存并返回</button>
    </div>
    <div class="manuscript">
      <input name="title" aria-label="笔记标题" value="${esc(r.title)}" maxlength="120" required placeholder="笔记标题" ${r.id ? '' : 'autofocus'}>
      <textarea aria-label="正文" name="body" placeholder="从这里开始写…" maxlength="18000" ${r.id ? 'autofocus' : ''}>
${esc(r.body)}</textarea>
    </div>
    <output role="alert"></output>
    <div class="writer-footer actions">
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
      ${btn('discard-note', icon('trash-2', 17), 'danger', '删除笔记')}
    </div>
  </form>`
}

const values = (form) => Object.fromEntries(new FormData(form))
let size = 18
export function writingSession(form, original, finish) {
  let record = original
  let saved = values(form)
  let busy = false
  const body = form.elements.body
  const status = form.querySelector('.writer-status')
  const remove = form.querySelector('.danger')
  const saveHere = form.querySelector('.save-here')
  const output = form.querySelector('output')
  const changed = () => Object.keys(saved).some((key) => saved[key] !== form.elements[key].value)
  function refresh() {
    if (!busy) status.textContent = changed() ? '未保存' : record.id ? '已保存' : '新笔记'
    form.querySelector('.word-count').textContent = [...body.value.replace(/\s/g, '')].length + ' 字'
    remove.hidden = !record.id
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
  function close() {
    if (busy) return
    if (!changed() || confirm('笔记有未保存的修改，确定放弃并返回？')) return finish()
  }
  async function persist(exit, deleting = false) {
    if (busy || (!deleting && !form.reportValidity())) return
    if (deleting && (!record.id || !confirm('确定删除这篇笔记？'))) return
    // 只确认本次提交的快照。保存途中继续输入的内容仍应显示未保存。
    const snapshot = values(form)
    busy = true
    output.textContent = ''
    status.textContent = deleting ? '删除中…' : '保存中…'
    const controls = form.querySelectorAll('input, textarea')
    if (exit) controls.forEach((el) => (el.readOnly = true))
    form.querySelector('.primary').disabled = saveHere.disabled = remove.disabled = true
    try {
      if (deleting) await api('delete', { id: record.id })
      else {
        const result = await api('save', { ...record, ...snapshot, kind: 'note' })
        if (!record.id && s.page === 'calendar') selectDay(result.date)
        record = result
        saved = snapshot
      }
    } catch (e) {
      output.textContent =
        e.message === 'PAIR'
          ? '配对已失效，请先复制正文再重新配对。'
          : e instanceof TypeError
            ? '连接中断，操作结果未确认。请先复制正文，再检查网络和记录。'
            : e.message
      return
    } finally {
      busy = false
      controls.forEach((el) => (el.readOnly = false))
      form.querySelector('.primary').disabled = saveHere.disabled = remove.disabled = false
      refresh()
    }
    if (exit) return finish(deleting ? '笔记已删除' : '笔记已保存')
  }
  form.addEventListener('input', refresh)
  form.addEventListener(
    'invalid',
    (e) => {
      if (form.classList.contains('focused') && e.target.closest('.paper-date')) focus()
    },
    true,
  )
  form.elements.title.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.isComposing) {
      e.preventDefault()
      body.focus()
    }
  })
  font()
  refresh()
  return {
    close,
    focus,
    font,
    persist,
    changed,
    escape: () => (form.classList.contains('focused') ? focus() : close()),
  }
}
