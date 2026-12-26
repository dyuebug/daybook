import { esc } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { form } from './forms.js'
import { ref } from './tree.js'
import { bindDestination } from './destination.js'
import { expandTemplate, templateValues } from './template-values.js'
import { validate } from './autosave.js'

function submitWith(editor, send) {
  const hint = editor.querySelector('output')
  editor.onsubmit = async (event) => {
    event.preventDefault()
    event.stopPropagation()
    if (editor.inert || editor.querySelector('[type=submit]').disabled) return
    editor.inert = true
    hint.textContent = '正在保存…'
    try {
      await send(Object.fromEntries(new FormData(editor)))
    } catch (error) {
      hint.textContent = error instanceof TypeError ? '网络异常，请先核对保存结果' : error.message
    } finally {
      editor.inert = false
    }
  }
}

export function editTemplate({ overlay, request }, item = {}, saved) {
  const fields = `<div class="kb-tpl-fields">
    <label>模板名称<input name="name" autofocus required maxlength="200" value="${esc(item.name || '')}"></label>
    <label>分类<input name="category" required maxlength="200" value="${esc(item.category || '个人')}"></label></div>
    <label>Markdown 正文<textarea name="body" spellcheck="false" rows="12" placeholder="在此输入可复用的内容"></textarea></label>
    <div class="kb-tpl-vars" aria-label="插入变量">${Object.keys(templateValues())
      .map((key) => `<button type="button">{{${key}}}</button>`)
      .join('')}</div>`
  overlay.show(form(item.id ? '编辑模板' : '新建模板', fields, '保存模板'))
  const editor = overlay.dialog.firstElementChild
  editor.classList.add('kb-tpl-edit')
  const field = editor.elements.body
  field.value = item.body || ''
  editor.querySelector('.kb-tpl-vars').onclick = (e) => {
    if (e.target.tagName !== 'BUTTON') return
    field.setRangeText(e.target.textContent, field.selectionStart, field.selectionEnd, 'end')
    field.focus()
  }
  submitWith(editor, async (data) => {
    validate({ title: data.name.trim(), body: data.body })
    const result = await request('templates/save', { ...(item.id ? ref(item) : {}), ...data })
    if (!editor.isConnected) return
    overlay.close(false, () => {
      saved?.(result)
      toast('已保存模板')
    })
  })
}

export async function createFromTemplate({ overlay, request, visit }, item, zone) {
  overlay.show('<div>正在读取知识库…</div>')
  const slot = overlay.dialog.firstElementChild
  const books = await request('books').catch((error) => {
    if (slot.isConnected) overlay.close()
    throw error
  })
  if (!slot.isConnected) return
  const fields = `<label>文档标题<input autofocus name="title" required maxlength="200" value="${esc(item.name)}"></label>
    <label>知识库<select name="bookId">${books.map((b) => `<option value="${esc(b.id)}">${esc(b.name)}</option>`).join('')}</select></label>
    <label>目标目录<select name="parentId"></select></label>
    <small>按所选位置和当前时间填入变量 · ${esc(zone || '设备时区')}</small>`
  overlay.show(form('从模板创建文档', fields, '创建并打开'))
  const editor = overlay.dialog.firstElementChild
  const folder = bindDestination(
    editor,
    books,
    request,
    (e) => (editor.querySelector('output').textContent = e.message),
  )
  submitWith(editor, async ({ title, bookId, parentId }) => {
    title = title.trim()
    const book = books.find((b) => b.id === bookId).name
    const body = expandTemplate(item.body, { title, book, folder: folder(), zone })
    validate({ title, body })
    const doc = await request('documents/create', { title, bookId, parentId, body })
    if (editor.isConnected) visit(doc.bookId + '/' + doc.id)
  })
}
