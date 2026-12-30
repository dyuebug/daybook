import { modal, show, toast, feedback } from '../../app/dialog.js'
import { api, knowledgeScope } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { esc } from '../../shared/ui.js'
import { fields, bindFields, operation } from '../palette/capture-fields.js'

const targets = { task: '待办', event: '日程', note: '备忘录', document: '知识文档', project: '项目引用' }
const choices = rows => rows.map(([id, name]) => `<option value="${esc(id)}">${esc(name)}</option>`).join('')

async function configuration(kind, item, read) {
  const { title, description } = item
  const long = [...title].length > 120
  const original = long ? [title,description].filter(Boolean).join('\n') : description
  if (kind === 'document') {
    const identity = await read('knowledge/scope')
    const scope = knowledgeScope()
    if (!scope || scope.instanceId !== identity.instanceId || scope.userId !== identity.userId)
      throw Error('知识库身份已变更，请重新打开。')
    const books = (await read('knowledge/books')).filter(b => !b.archived)
    if (!books.length) throw Error('请先新建或恢复一个知识库。')
    return { scope, html: `<label>知识库<select name="bookId" required>
      <option value="">请选择知识库</option>${choices(books.map(b => [b.id, b.name]))}</select></label>` }
  }
  if (kind === 'project') {
    return { html: `<label>项目名称<input data-search type="search"></label>
      <div class="qc-actions"><button type="button" class="line" data-search-project>查找</button>
      <button type="button" class="line" data-prev>上一页</button>
      <button type="button" class="line" data-next>下一页</button></div>
      <label>引用到项目<select name="project" required></select></label>` }
  }
  const config = await fields(kind, kind === 'note' ? original || title : '', item.ref.instance, read)
  if (kind === 'note') config.html = '<label>标题<input name="title" required maxlength="120"></label>' + config.html
  else config.html += `<label>说明<textarea name="${kind === 'event' ? 'description' : 'body'}" rows="3">\n${esc(original)}</textarea></label>`
  return config
}

function destination(form, kind, config, item) {
  const { ref, title, description } = item
  const { instance } = ref
  // 相同源版本与目标类型始终用同号。改目标参数时由原领域拒绝与已提交快照不一致的重试。
  const requestId = `inbox-${ref.id}-${ref.version}-${kind}`
  if (kind === 'project') {
    const project = config.projects.find(p => p.ref.id === form.elements.project.value)
    if (!project) throw Error('请选择可用项目。')
    return ['links', { instance, action:'link', ref:project.ref, target:ref,
      requestId:requestId+'-'+project.ref.id+'-'+project.ref.version }]
  }
  if (kind === 'document') return ['knowledge/documents/create', { ...config.scope, requestId,
    title, body:description, bookId:form.elements.bookId.value }]
  return operation(form, kind, config, instance, requestId)
}

function confirmed(path, body, receipt, instance) {
  if (!receipt || (receipt.instance && receipt.instance !== instance)) return false
  if (path === 'links') return receipt.instance === instance && receipt.ref?.id === body.ref.id &&
    receipt.ref.instance === instance && receipt.ref.kind === body.ref.kind
  if (path === 'tasks' || path === 'save') return Number.isSafeInteger(receipt.id) && receipt.id > 0
  if (path === 'knowledge/documents/create' &&
      (receipt.instanceId !== body.instanceId || receipt.userId !== body.userId || receipt.bookId !== body.bookId)) return false
  return typeof receipt.id === 'string' && !!receipt.id.trim()
}

export function openConvert(item, { instance, signal, refresh }) {
  if (signal.aborted || modal.open) return
  const { ref } = item
  const title = [...item.title]
  const source = title.length > 36
    ? `<details><summary>${esc(title.slice(0,12).join(''))}… 原标题</summary><small>${esc(item.title)}</small></details>`
    : `<small>${esc(item.title)}</small>`
  show(`<form id="inbox-convert" aria-label="整理收集箱" class="qc-form" autocomplete="off">
    <div class="qc-head"><h3>整理收集箱</h3></div>
    <div class="qc-scroll"><fieldset data-inputs>
      ${source}
      <div class="qc-pair"><label>目标<select data-kind>${choices(Object.entries(targets))}</select></label>
      <label>方式<select data-mode><option value="copy">复制 · 保留原件</option>
        <option value="move">移动 · 成功后归档原件</option></select></label></div>
      <small data-hint></small>
      <fieldset data-fields></fieldset>
    </fieldset></div>
    <output role="status"></output>
    <div class="qc-actions"><button type="button" class="line" data-close>取消</button>
      <button type="button" class="line" data-reload hidden>重新读取</button>
      <button type="submit" class="primary" disabled>复制</button></div></form>`, () => {
    const controller = new AbortController()
    const owner = controller.signal
    const find = selector => modal.querySelector('#inbox-convert '+selector)
    const form = modal.querySelector('#inbox-convert')
    const kind = find('[data-kind]'), mode = find('[data-mode]'), output = find('output')
    const box = find('[data-fields]'), inputs = find('[data-inputs]')
    const submit = find('[type=submit]'), close = find('[data-close]'), reload = find('[data-reload]')
    const active = () => !owner.aborted && !signal.aborted && form.isConnected && modal.open
    const end = () => { if (form.isConnected) modal.close(); controller.abort() }
    signal.addEventListener('abort', end, { signal:owner })
    window.addEventListener('daybook:unpair', end, { signal:owner })
    let config, pending, busy = false, changed = false, generation = 0, composing = false
    form.addEventListener('compositionstart', () => { composing = true }, { signal:owner })
    form.addEventListener('compositionend', () => { composing = false }, { signal:owner })
    const warn = msg => { output.textContent = msg; output.classList.toggle('qc-warning', !!msg) }
    const canClose = () => !busy && (!pending && !changed || confirm(pending ?
      '已提交的步骤请先到目标页面核对。确认关闭？' : '放弃对本次转换的调整？'))
    form.canLeave = canClose
    close.onclick = () => { if (canClose()) end() }
    modal.addEventListener('cancel', event => { if (!canClose()) event.preventDefault() }, { signal:owner })
    box.oninput = event => { if (!event.target.matches('[data-search]')) changed = true }
    function restoreFocus(target) {
      if (document.activeElement === document.body || document.activeElement === modal) target.focus()
    }
    function check() {
      if (!active() || !instance || ref.instance !== instance || instance !== s.instance)
        throw Error('工作区已变更，请重新打开。')
      if (config?.scope && config.scope !== knowledgeScope()) throw Error('知识库身份已变更，请重新打开。')
    }
    async function read(path) {
      check()
      const data = await api(path, null, undefined, AbortSignal.any([owner,AbortSignal.timeout(12000)]), undefined, instance)
      if (data.instance && data.instance !== instance) throw Error('工作区已变更，请重新打开。')
      return data
    }
    function explain() {
      const project = kind.value === 'project'
      mode.parentElement.hidden = project
      submit.textContent = project ? '引用' : mode.value === 'move' ? '移动' : '复制'
      find('[data-hint]').textContent = project ? '仅建立项目关联，保留原件。'
        : '同一版本只创建一份同类副本。' + (mode.value === 'move' ? '归档后可在收集箱恢复。' : '')
          + (title.length > 120 && kind.value !== 'document' ? '标题取前 120 字，全文保留在正文或说明中。' : '')
    }
    mode.onchange = explain
    async function search(offset = 0) {
      const id = ++generation
      const searchField = find('[data-search]')
      const q = searchField.value.trim()
      const project = form.elements.project
      const pageSize = 50
      find('[data-prev]').disabled = find('[data-next]').disabled = true
      submit.disabled = project.disabled = true
      project.innerHTML = '<option value="">正在查找…</option>'
      warn('')
      output.textContent = '正在读取项目列表…'
      try {
        const data = await read('links?'+new URLSearchParams({ kind:'project', q, offset, limit:pageSize }))
        if (!active() || generation !== id) return
        config.projects = data.items.filter(p => p.status !== 'archived')
        find('[data-prev]').disabled = offset === 0
        find('[data-next]').disabled = offset + data.items.length >= data.total
        find('[data-prev]').onclick = () => search(Math.max(0,offset-pageSize))
        find('[data-next]').onclick = () => search(offset+pageSize)
        if (!config.projects.length) {
          project.innerHTML = '<option value="">没有可选项目</option>'
          output.textContent = offset ? '本页没有项目，请返回上一页。'
            : q ? '未找到匹配的项目，请调整关键词。' : '暂无可选项目，请先创建或恢复项目。'
          restoreFocus(searchField)
          return
        }
        project.innerHTML = '<option value="">请选择项目</option>'+choices(config.projects.map(p =>
          [p.ref.id, p.title+' · '+p.ref.id.slice(-6)]))
        project.disabled = false
        project.onchange = () => { submit.disabled = !project.value }
        output.textContent = `第 ${offset/pageSize+1} / ${Math.ceil(data.total/pageSize)} 页 · 共 ${data.total} 个项目`
        restoreFocus(project)
      } catch (e) {
        if (!active() || generation !== id) return
        project.innerHTML = '<option value="">请重新查找</option>'
        warn(feedback(e).message)
        restoreFocus(searchField)
      }
    }
    async function load() {
      const id = ++generation
      const key = kind.value
      config = null
      changed = false
      reload.hidden = submit.disabled = true
      box.innerHTML = ''
      explain()
      warn('')
      output.textContent = '正在读取…'
      try {
        const next = await configuration(key,item,read)
        if (!active() || generation !== id) return
        config = next
        check()
        box.innerHTML = next.html
        warn('')
        if (key === 'project') {
          find('[data-search-project]').onclick = () => search()
          find('[data-search]').oninput = () => {
            generation++
            config.projects = []
            form.elements.project.innerHTML = '<option value="">等待查找</option>'
            submit.disabled = form.elements.project.disabled = true
            find('[data-prev]').disabled = find('[data-next]').disabled = true
            warn('')
            output.textContent = '按回车或点击「查找」更新项目列表。'
          }
          find('[data-search]').onkeydown = e => {
            if (e.key === 'Enter' && !e.isComposing && !composing) { e.preventDefault(); search() }
          }
          return search()
        }
        if (form.elements.title) form.elements.title.value = title.slice(0,120).join('')
        bindFields(form,key,config)
        submit.disabled = false
        restoreFocus(form.elements.title || box.querySelector('select'))
      } catch (e) {
        if (!active() || id !== generation) return
        warn(feedback(e).message)
        reload.hidden = false
        restoreFocus(reload)
      }
    }
    let previous = kind.value
    kind.onchange = () => {
      if (changed && !confirm('切换目标将放弃对当前副本的调整，继续吗？')) { kind.value = previous; return }
      previous = kind.value
      load()
    }
    reload.onclick = load
    async function write() {
      check()
      const [path, body] = pending
      const result = await api(path,body,undefined,AbortSignal.timeout(20000),undefined,instance)
      if (!confirmed(path,body,result,instance)) throw Error('未收到完整写入回执。')
    }
    form.onsubmit = async event => {
      event.preventDefault()
      event.stopPropagation()
      if (!active() || busy || composing || submit.disabled) return
      let command
      try { command = pending || destination(form,kind.value,config,item) }
      catch (e) { return warn(feedback(e).message) }
      busy = submit.disabled = inputs.disabled = close.disabled = true
      warn('')
      output.textContent = '正在整理…'
      const move = kind.value !== 'project' && mode.value === 'move'
      let checking = command[1].action !== 'archive'
      try {
        if (checking) {
          const data = await read('links?kind=inbox&id='+encodeURIComponent(ref.id))
          if (data.instance !== instance || data.item?.ref?.version !== ref.version || data.item.ref.id !== ref.id ||
              data.item.ref.instance !== instance || data.item.ref.kind !== 'inbox' || data.item.title !== item.title ||
              data.item.description !== item.description ||
              data.item.status === 'archived') throw Error('原件已变更或归档，请刷新后重试。')
          check()
          pending = command
          checking = false
        }
        await write()
        if (move && pending[1].action !== 'archive') {
          pending = ['links', { action:'archive', ref, instance, requestId:command[1].requestId+'-archive' }]
          await write()
        }
      } catch (e) {
        if (!active()) return
        busy = submit.disabled = close.disabled = false
        const archive = pending?.[1].action === 'archive'
        if (!archive && e.status && e.status < 500 && e.status !== 408 && !checking) pending = null
        inputs.disabled = !!pending
        if (!pending) explain()
        if (!pending || checking) warn((pending ? '上次结果未知，请先核对目标。' : '')+feedback(e).message)
        else {
          submit.textContent = archive ? '仅重试归档' : '按原请求重试'
          warn(archive ? '目标已保存。原件归档未确认，重试不会再次创建目标。'+feedback(e).message
            : '写入结果未知，请核对目标或按原请求重试。')
        }
        restoreFocus(submit)
        return
      }
      if (!active()) return
      // 原生关闭先归还焦点，再刷新会替换触发按钮的收集箱详情。
      const closed = new Promise(resolve => modal.addEventListener('close', resolve, {once:true}))
      end()
      toast(kind.value === 'project' ? '已关联项目' : move ? '目标已保存，原件已归档' : '副本已保存，原件已保留','success')
      window.dispatchEvent(new CustomEvent('daybook:links-changed',{detail:{instance,kind:kind.value === 'project' ? 'project' : 'inbox'}}))
      await closed
      if (signal.aborted || modal.open) return
      try { await refresh?.() } catch { toast('整理已完成，列表刷新失败，请重新加载。','warning') }
      if (!signal.aborted && !modal.open && document.activeElement === document.body)
        document.querySelector('[data-links-page="inbox"] :is([data-convert],[data-op="restore"],[data-op="refresh"])')?.focus()
    }
    load()
    return () => controller.abort()
  })
}
