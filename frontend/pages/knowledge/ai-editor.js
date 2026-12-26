import { api } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { toast } from '../../app/dialog.js'
import { copy } from './viewer.js'
import { normalize, validate } from './autosave.js'
import { query, ref } from './tree.js'
import { actions, buildPrompt } from './ai-writing.js'
import { writerLayout, showSummary, templatesPanel, toggleDiff, showCandidates } from './ai-panel.js'
import { checkOriginal, prepareChange, unchanged } from './ai-apply.js'

const bytes = text => new TextEncoder().encode(text).length

export function bindWriter(editor) {
  const { source, reader, bar, signal, composing, overlay } = editor
  function open(action) {
    if (signal.aborted || composing() || overlay.dialog.open) return
    if (!s.local) return toast('请在运行日序服务的本机使用 AI 文档助手')
    if (reader.closest('.kb-cached') || navigator.onLine === false) return toast('请联网并打开在线文档后使用 AI')
    const editing = !source.closest('.kb-draft').hidden
    const start = editing ? source.selectionStart : source.value.length
    const end = editing ? source.selectionEnd : start
    showWriter(editor, { body: source.value, title: editor.title.value, start, end }, action)
  }
  // 固定在格式栏中，不覆盖拖选手柄，也不拦截系统复制和上下文菜单。
  const menu = document.createElement('select')
  menu.className = 'kb-selection-ai'
  menu.setAttribute('aria-label', '选区 AI 操作')
  menu.innerHTML = '<option value="" disabled selected>选区 AI</option>'
  for (const id of ['polish', 'rewrite', 'expand', 'summarize', 'translate', 'explain', 'custom']) {
    menu.add(new Option(actions.find(a => a.id === id).label, id))
  }
  menu.hidden = true
  bar.prepend(menu)
  const sync = () => {
    menu.hidden = !s.local || composing() || source.selectionStart === source.selectionEnd
  }
  for (const event of ['select', 'keyup', 'pointerup', 'input', 'compositionend'])
    source.addEventListener(event, sync, { signal })
  menu.onchange = event => {
    event.stopPropagation()
    const id = menu.value
    menu.value = ''
    if (source.selectionStart !== source.selectionEnd) open(id)
  }
  return () => open()
}

function showWriter(editor, selection, initial) {
  const { overlay, signal, request, current, pending } = editor
  const { body, start, end } = selection
  const selected = end > start
  overlay.show(writerLayout(selected))
  const panel = overlay.dialog.querySelector('.kb-writer')
  if (!panel) return
  const find = key => panel.querySelector('[data-ai="' + key + '"]')
  const active = () => panel.isConnected && overlay.dialog.open && !signal.aborted
  const model = () => config.models.find(item => item.id === find('model').value)
  const action = find('action')
  action.value = initial || (selected ? 'polish' : 'summarize')
  find('library').open = action.value === 'custom'
  let config, writeTemplate, completed, generating, busy = false
  const stop = () => generating?.abort()
  const cleanup = () => {
    stop()
    signal.removeEventListener('abort', cleanup)
    overlay.dialog.removeEventListener('close', cleanup)
  }
  signal.addEventListener('abort', cleanup, { once: true })
  overlay.dialog.addEventListener('close', cleanup, { once: true })

  function notice(text, error = false) {
    find('notice').textContent = text || ''
    find('notice').classList.toggle('kb-writer-error', error)
  }
  function payload() {
    const m = model()
    const partial = find('scope').value === 'selection'
    const text = partial ? body.slice(start, end) : body
    const scope = partial ? '选区' : '全文（正文）'
    const prompt = buildPrompt(action.value, text, find('instruction').value)
    const data = { id: m.id, documentId: current().id, revision: config.revision, stream: m.stream, confirmRemote: !m.local, prompt }
    return { m, text, scope, partial, data, action: action.value }
  }
  function update() {
    if (!config) return
    const m = model()
    find('controls').disabled = busy
    find('review').inert = busy
    find('generate').hidden = !!generating || !config.enabled
    find('stop').hidden = !generating
    find('generate').disabled = true
    find('generate').textContent = completed ? '重新生成' : '开始生成'
    if (!m || !config.enabled) {
      find('controls').hidden = true
      return
    }
    const partial = find('scope').value === 'selection'
    find('target').textContent = `${m.local ? '本机' : '远程'} · ${m.baseUrl} · ${partial ? '选区' : '全文（正文）'} · 查看发送内容`
    find('hint').firstChild.textContent = action.value === 'custom' ? '自定义指令' : '补充要求'
    find('prompt').textContent = ''
    try {
      const { data, text } = payload()
      const size = bytes(data.prompt)
      const limit = m.contextLimit - m.maxTokens - 16
      if (size > limit || bytes(JSON.stringify(data)) > 128 * 1024)
        throw new Error('超出输入限制，请在编辑器选择更短的段落后重试。不会截断正文。')
      if (!text.trim() && action.value !== 'custom') throw new Error('当前范围没有正文，可使用自定义指令。')
      find('prompt').textContent = data.prompt
      find('budget').textContent = `输入 ${size} / ${limit} 字节 · 不发送附件文件`
      find('generate').disabled = busy
    } catch (e) {
      find('budget').textContent = e.message
    }
  }

  function reset() {
    completed = null
    find('output').hidden = find('review').hidden = find('diff').hidden = true
    find('changes').hidden = find('suggestions').hidden = true
    find('changes').replaceChildren()
    find('result').hidden = false
    find('result').textContent = ''
    find('diff').setAttribute('aria-pressed', 'false')
  }

  async function generate() {
    if (find('generate').disabled) return
    const job = payload()
    const { m, scope, data } = job
    if (!m.local && !confirm(`将本次指令和${scope}发送至远程模型 ${m.model}（${m.baseUrl}）。包含范围内的链接文字，不含附件文件。可能产生费用，确认发送？`)) return
    const controller = new AbortController()
    let timeout
    generating = controller
    reset()
    update()
    notice('正在核对文档…')
    try {
      if (pending()) await editor.save()
      const snapshot = { ...selection, doc: current(), ...job }
      if (!active() || controller.signal.aborted) return notice('已停止生成')
      if (!unchanged(editor, snapshot)) throw new Error('文档已变化或尚未保存，请处理修改后重新打开助手。')
      find('origin').textContent = `${m.model} · ${scope} · ${action.selectedOptions[0].textContent}`
      find('output').hidden = false
      notice('生成中…')
      timeout = setTimeout(() => controller.abort('timeout'), (m.timeoutSeconds + 5) * 1000)
      const output = document.createTextNode('')
      find('result').replaceChildren(output)
      const response = await api('knowledge/ai/generate', data, undefined, controller.signal, delta => {
        if (active() && !controller.signal.aborted) output.appendData(delta)
      })
      clearTimeout(timeout)
      if (!active() || controller.signal.aborted) return notice('已停止生成')
      if (!response.text?.trim() || response.text.includes('\0')) throw new Error('模型没有返回可用文本')
      const result = normalize(response.text)
      const requestId = 'ai-' + (crypto.randomUUID?.() || crypto.getRandomValues(new Uint32Array(4)).join('-'))
      completed = { ...snapshot, result, generatedAt: Date.now(), requestId }
      find('result').textContent = result
      find('diff').hidden = find('review').hidden = false
      find('replace').hidden = find('below').hidden = !selected || !job.partial
      find('use-title').hidden = job.action !== 'title'
      find('save-summary').hidden = job.action !== 'summary' || job.partial
      notice(job.partial && job.action === 'summary' ? '仅总结了选区。保存文档摘要请选择全文。' : '请核对结果，原文尚未修改。')
      if (job.action === 'tags') {
        const tags = await request(query('tags', { documentId: snapshot.doc.id }))
        if (active()) showCandidates(find, result, tags)
      }
      find('output').scrollIntoView({ block: 'nearest' })
    } catch (e) {
      if (controller.signal.reason === 'timeout') notice('生成超时，请检查连接后重试。', true)
      else if (controller.signal.aborted) notice('已停止生成，未应用任何内容。')
      else if (completed) notice('标签读取失败，请重新打开助手。', true)
      else throw e
    } finally {
      clearTimeout(timeout)
      generating = null
    }
  }

  async function apply(key) {
    const snapshot = completed
    const { doc, result, generatedAt, m, requestId } = snapshot
    if (key === 'copy') return notice(await copy(result, false) ? '已复制' : '')
    if (key === 'diff') return toggleDiff(find, snapshot.text, result)
    if (key === 'all-tags') {
      for (const box of find('candidates').querySelectorAll('input[type=checkbox]')) box.checked = true
      return
    }
    await checkOriginal(editor, snapshot)
    if (!active()) return
    if (key === 'save-summary') {
      const summary = await request('ai/summary', { ...ref(doc), generatedAt, content: result, model: m.model })
      showSummary(find, summary, current(), pending())
      find('summary').open = true
      find('save-summary').hidden = true
      notice('摘要已独立保存')
    } else if (key === 'accept-tags') {
      const names = [...find('candidates').querySelectorAll('input:checked')].map(box => box.nextElementSibling.value.trim())
      if (!names.length || names.includes('')) throw new Error('请勾选标签并填写名称')
      await request('ai/tags', { ...ref(doc), names })
      find('suggestions').hidden = true
      if (active()) editor.refreshTags?.()
      notice('已添加选中标签')
    } else if (key === 'new') {
      const title = prompt('在当前目录创建新文档', Array.from(doc.title).slice(0, 188).join('') + ' · AI')
      if (!title) return
      validate({ title: title.trim(), body: result })
      const { instanceId, userId, bookId, parentId } = doc
      const saved = await request('documents/create', {
        requestId, instanceId, userId, bookId, parentId, title: title.trim(), body: result,
      })
      if (active()) editor.visit(saved.bookId + '/' + saved.id)
    } else prepareChange(editor, snapshot, key)
  }

  async function run(key) {
    if (key === 'close') { stop(); return overlay.close() }
    if (key === 'stop') return stop()
    if (key === 'settings') {
      if (pending()) return notice('请先保存文档并完成上传，再前往 AI 设置。', true)
      return editor.visit('ai')
    }
    if (busy || !config) return
    busy = true
    try {
      if (key === 'generate') return await generate()
      update()
      if (key === 'discard') { reset(); notice('已放弃结果') }
      else if (key === 'save-template' || key === 'delete-template') notice(await writeTemplate(key === 'delete-template'))
      else if (completed) await apply(key)
    } catch (e) {
      if (active()) notice(e instanceof TypeError ? '请求失败，请检查连接后重试。' : e.message, true)
    } finally {
      busy = false
      if (active()) update()
    }
  }

  panel.onclick = event => {
    const key = event.target.closest('button[data-ai]')?.dataset.ai
    if (key) run(key)
  }
  find('instruction').oninput = event => { if (!event.isComposing) update() }
  find('instruction').oncompositionend = update
  action.onchange = () => {
    if (action.value === 'custom') find('library').open = true
    update()
  }
  find('model').onchange = find('scope').onchange = update
  Promise.all([request('ai/settings'), request(query('ai/document', { id: current().id }))])
    .then(([settings, meta]) => {
      if (!active()) return
      config = settings
      find('disabled').hidden = settings.enabled
      for (const m of settings.models) find('model').add(new Option(m.name + ' · ' + m.model, m.id))
      find('model').value = settings.defaultId
      showSummary(find, meta.summary, current(), pending())
      writeTemplate = templatesPanel(find, meta.templates, request, update)
      notice('')
    })
    .catch(e => notice('助手加载失败，请关闭后重试。' + e.message, true))
}
