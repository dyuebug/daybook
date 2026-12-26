import { esc } from '../../shared/ui.js'
import { query, button } from './tree.js'
import { form } from './forms.js'
import { bindDestination } from './destination.js'

// 复用内链搜索。只发送标题查询，重名项显示知识库、目录和稳定编号。
export function chooseDocument({ overlay, request, signal }, title, confirm, except = '') {
  overlay.show(`<div class="kb-rel-picker">
    <div class="kb-heading"><h2>${esc(title)}</h2>${button('cancel', 'x', '关闭')}</div>
    <input autofocus type="search" placeholder="按文档标题查找" aria-label="查找目标文档" maxlength="200">
    <div class="kb-rel-results"></div><output role="alert"></output>
    <footer><button data-pick="prev">上一页</button><button data-pick="next">下一页</button></footer></div>`)
  const box = overlay.dialog.firstElementChild
  const input = box.querySelector('input'),
    list = box.querySelector('.kb-rel-results'),
    status = box.querySelector('output')
  let offset = 0,
    token = 0,
    timer,
    rows = []
  async function load() {
    const seq = ++token
    if (!box.isConnected || signal.aborted) return
    box.querySelector('footer').hidden = true
    list.textContent = '正在查找…'
    status.textContent = ''
    try {
      const page = await request(query('links/search', { q: input.value.trim(), offset }))
      if (seq !== token || !box.isConnected) return
      rows = page.items.filter((d) => d.id !== except)
      list.innerHTML =
        rows
          .map(
            (d, i) => `<button type="button" data-pick="${i}"><b>${esc(d.title)}</b>
        <small>${esc([d.book, d.path, d.id.slice(-8)].filter(Boolean).join(' / '))}</small></button>`,
          )
          .join('') || '没有符合条件的文档'
      box.querySelector('footer').hidden = !offset && !page.more
      box.querySelector('[data-pick=prev]').disabled = !offset
      box.querySelector('[data-pick=next]').disabled = !page.more
    } catch (e) {
      if (seq !== token || !box.isConnected) return
      status.textContent = e.message
      list.innerHTML = '<button data-pick="retry">重试</button>'
    }
  }
  input.oninput = (e) => {
    token++
    clearTimeout(timer)
    list.replaceChildren()
    box.querySelector('footer').hidden = true
    offset = 0
    if (!e.isComposing) timer = setTimeout(load, 180)
  }
  input.oncompositionend = () => input.oninput({})
  box.onclick = (e) => {
    const key = e.target.closest('[data-pick]')?.dataset.pick
    if (key === undefined) return
    if (key === 'prev') offset = Math.max(0, offset - 20)
    else if (key === 'next') offset += 20
    else if (key !== 'retry') return confirm(rows[Number(key)])
    load()
  }
  load()
}

export function chooseFolder({ overlay, request, problem }, books, done) {
  overlay.show(
    form(
      '选择图谱目录',
      `<label>知识库<select name="bookId">${books.map((b) => `<option value="${esc(b.id)}">${esc(b.name)}</option>`).join('')}</select></label>
    <label>目录<select name="parentId"></select></label><small>包含子目录。选择根目录将查看整个知识库。</small>`,
      '查看图谱',
    ),
  )
  const box = overlay.dialog.firstElementChild
  const folder = bindDestination(box, books, request, problem)
  box.onsubmit = (e) => {
    e.preventDefault()
    e.stopPropagation()
    if (box.querySelector('[type=submit]').disabled) return
    const { bookId, parentId } = box.elements
    overlay.close(false, () =>
      done(
        parentId.value
          ? { kind: 'folder', id: parentId.value, title: folder() }
          : { kind: 'book', id: bookId.value, title: bookId.selectedOptions[0].textContent },
      ),
    )
  }
}
