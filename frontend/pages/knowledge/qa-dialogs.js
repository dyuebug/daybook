import { esc } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { action, choices, option, modelName, sources } from './qa-view.js'
import { internalRef } from './links-picker.js'

const bookOptions = (books) => books.map((b) => option(b.bookId, b.name)).join('')
const checked = (box) => Array.from(box.querySelectorAll('input:checked'), (el) => el.value)

function dialog(overlay, title, html, key, label, submit) {
  overlay.show(`<div class="qa-dialog"><h3>${title}</h3>${html}<output role="alert"></output>
    <div class="qa-buttons"><button type="button" data-kb="cancel">取消</button>${action(key, label, '', 'primary')}</div></div>`)
  const box = overlay.dialog.querySelector('.qa-dialog')
  if (!box) return
  const button = box.querySelector('[data-qa=' + key + ']')
  button.onclick = async () => {
    button.disabled = true
    try {
      await submit(box)
      if (box.isConnected) overlay.close()
    } catch (e) {
      box.querySelector('output').textContent = e.message
      button.disabled = false
    }
  }
  return box
}

export function chooseScope(overlay, items, ids, done) {
  dialog(
    overlay,
    '检索所选范围内的任一项',
    choices(items, ids) || '暂无可选项',
    'apply-scope',
    '使用所选范围',
    (box) => {
      const selected = checked(box)
      if (!selected.length || selected.length > 128) throw new Error('请选择 1 至 128 项')
      done(selected)
    },
  )
}

export function editPolicy({ overlay, request, settings, books, doc }) {
  const remote = settings.models
    .filter((m) => !m.local)
    .map((m) => ({ id: m.id, name: modelName(m) + ' · ' + m.baseUrl }))
  const box = dialog(
    overlay,
    '知识库 AI 使用权限',
    `
    <label>知识库<select>${bookOptions(books)}</select></label>
    <label>允许使用的模型<select>${option('deny', '禁止使用 AI')}${option('local', '仅本机模型')}${option('selected', '本机及选定的远程模型')}</select></label>
    <div class="qa-grants"></div><small>同时适用于文档助手与知识问答。修改后会停止正在生成的请求。远程调用仍需逐次确认。</small>`,
    'apply-policy',
    '保存权限',
    async () => {
      const book = books.find((b) => b.bookId === bookInput.value)
      const mode = modeInput.value
      const modelIds = mode === 'selected' ? checked(box) : []
      if (mode === 'selected' && !modelIds.length) throw new Error('请选定远程模型')
      await request('ai/policy', { bookId: book.bookId, mode, modelIds, revision: settings.revision })
      Object.assign(book, { mode, modelIds })
      toast('已更新「' + book.name + '」的 AI 权限')
    },
  )
  const [bookInput, modeInput] = box.querySelectorAll('select')
  if (doc) bookInput.value = doc.bookId
  const render = () => {
    const book = books.find((b) => b.bookId === bookInput.value)
    box.querySelector('.qa-grants').innerHTML =
      modeInput.value !== 'selected' ? '' : choices(remote, book.modelIds) || '请先在 AI 设置添加远程模型'
  }
  bookInput.onchange = () => {
    modeInput.value = books.find((b) => b.bookId === bookInput.value).mode
    render()
  }
  modeInput.onchange = render
  bookInput.onchange()
}

export function saveAnswer({ overlay, request, books, doc }, turn) {
  // 编号只查本轮的后端映射，禁止使用模型提供的标题、地址或文档 ID 作为来源目标。
  const used = new Set(Array.from(turn.answer.matchAll(/\[([1-9]\d*)\]/g), (m) => Number(m[1])))
  const references = []
  turn.sources.forEach((source, i) => {
    if (!used.has(i + 1) || !/^[a-zA-Z0-9_-]+$/.test(source.documentId)) return
    const label = source.section.split(' / ').at(-1)
    const section = /[\[\]|\r\n]/.test(label) ? '' : label
    const link = internalRef({ id: source.documentId, title: source.title }, section)
    references.push(`- [${i + 1}] ${link} · r${source.revision}`)
  })
  const box = dialog(
    overlay,
    '保存回答为新文档',
    `<label>知识库<select data-qa="save-book">${bookOptions(books)}</select></label>
    <label>文档标题<input data-qa="save-title" value="${esc(Array.from(turn.question).slice(0, 60).join(''))}"></label>
    ${references.length ? '<label><input type="checkbox" data-qa="save-links">附上来源文档链接和引用版本</label>' : ''}
    <small>确认后将把此回答作为 Markdown 保存到所选知识库根目录。</small>`,
    'confirm-save',
    '确认保存',
    async (box) => {
      const title = box.querySelector('input').value.trim()
      if (!title) throw new Error('请输入文档标题')
      const appendix = box.querySelector('[data-qa=save-links]')?.checked
        ? '\n\n## 参考来源\n\n' + references.join('\n')
        : ''
      await request('documents/create', {
        bookId: box.querySelector('select').value,
        title,
        body: turn.answer + appendix,
      })
      toast('已保存为新文档')
    },
  )
  if (doc) box.querySelector('select').value = doc.bookId
}

// 关闭、后退或销毁面板均视为拒绝。对话框仅展示将发送的用户数据，不附带库名和内部 ID。
export function confirmRemote(overlay, signal, model, question, plan) {
  return new Promise((resolve) => {
    let allowed = false
    const finish = () => {
      signal.removeEventListener('abort', finish)
      overlay.dialog.removeEventListener('close', finish)
      resolve(allowed && !signal.aborted)
    }
    const box = dialog(
      overlay,
      '确认发送到远程模型',
      `<b>${esc(modelName(model))}</b>
      <small>${esc(model.baseUrl)} · 服务可能收费</small>
      <p>将发送本次问题、下列追问上下文与 ${plan.sources.length} 个资料片段。</p>
      <div class="qa-query">${esc(question)}</div>
      ${(plan.previous || []).map((q) => '<p>' + esc(q) + '</p>').join('')}
      ${sources(plan.sources, true)}`,
      'send-remote',
      '确认发送',
      () => {
        allowed = true
      },
    )
    if (!box) return resolve(false)
    signal.addEventListener('abort', finish, { once: true })
    overlay.dialog.addEventListener('close', finish, { once: true })
  })
}
