import { api } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { icon } from '../../shared/ui.js'
import { base64, paintQR } from '../../shared/images.js'
import { messages, pages, sidebar, tabs, workspaceTab } from './views.js'
import { openWorkspace } from './workspace.js'

async function attachment({ name, text, file }, model) {
  name = name.trim() || file.name || text.trim().split('\n')[0].slice(0, 60)
  if (file.name && text.trim()) throw new Error('请只选择文件或填写文本，分两次导入。')
  if (file.name) {
    if (!file.size) throw new Error('文件为空，请重新选择。')
    if (/\.(png|jpe?g)$/i.test(file.name)) {
      if (!model) throw new Error('请先在设置中配置支持视觉输入的模型服务。')
      if (file.size > 2 * 1024 * 1024) throw new Error('图片不能超过 2 MiB。')
      return { action: 'image', name, data: base64(new Uint8Array(await file.arrayBuffer())) }
    }
    if (!/\.(txt|md)$/i.test(file.name) || file.size > 60000)
      throw new Error('请选择 60 KB 内的 TXT、MD 文件，或上传 PNG、JPEG 图片。')
    try {
      text = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
    } catch {
      throw new Error('无法读取文本，请确认文件使用 UTF-8 编码。')
    }
  }
  if (!text.trim()) throw new Error('请输入文本或链接，或选择一个文件。')
  if (new TextEncoder().encode(text).length > 60000) throw new Error('正文超过 60 KB，请分段导入。')
  return { action: 'import', name, text }
}

const success = {
  configure: '助手设置已保存',
  import: '文档已导入备忘录',
  image: '已将图片识别结果保存到备忘录',
  task: '待办已添加',
  done: '任务状态已更新',
  disconnect: '已断开微信',
  'qq-connect': 'QQ 助手已连接',
  'qq-disconnect': '已停止 QQ 对话',
  cancel: '已取消连接',
  notify: '微信提醒设置已更新',
}

export function openAssistant(view, initialTab = 'help') {
  document.body.classList.add('assistant-open')
  view.innerHTML = `<div id="assistant"><div class="wx-side"></div>
    <div class="wx-main"><div class="wx-head"></div>
    <div class="wx-content"><div class="wx-feedback" role="status"></div><div class="wx-page"></div></div></div></div>`
  const root = view.querySelector('#assistant')
  const find = (selector) => root.querySelector(selector)
  const panel = find('.wx-page')
  const instance = s.instance
  let state, request, timer, retry, expected, workspace
  let tab = initialTab,
    pending = false

  function feedback(message = '', error = false) {
    const box = find('.wx-feedback')
    box.setAttribute('role', error ? 'alert' : 'status')
    box.textContent = message
  }
  function stop() {
    clearTimeout(timer)
    request?.abort()
  }
  function logs() {
    const query = find('#wx-search').value.trim().toLowerCase()
    const hits = (state.logs || []).filter((m) => m.text.toLowerCase().includes(query))
    find('#wx-logs').innerHTML =
      messages(hits.slice().reverse()) || `<p>${query ? '未找到匹配的消息。' : '还没有消息记录。'}</p>`
  }
  function chrome() {
    const [label, symbol, description] = tab === 'workspace' ? workspaceTab : tabs[tab]
    find('.wx-side').innerHTML = sidebar(tab, state?.wechat, state?.qq)
    find('.wx-head').innerHTML = `<h1>${icon(symbol, 15)}${label}</h1><small>${description}</small>
      <button type="button" data-wx="refresh" aria-label="刷新助手" title="刷新助手">${icon('refresh-cw', 15)}</button>`
    alignMenu()
    document.title = label + ' · 日序助手 · 日序'
  }
  function alignMenu() {
    const nav = find('.wx-side nav')
    const selected = find('[aria-current=page]')
    if (nav.contains(selected) && nav.scrollWidth > nav.clientWidth)
      nav.scrollLeft = selected.offsetLeft - nav.offsetLeft - (nav.clientWidth - selected.offsetWidth) / 2
  }
  function changed() {
    if (workspace) return workspace.changed()
    const taskDate = find('#wx-task [name=date]')
    if (taskDate && taskDate.value !== taskDate.defaultValue) return true
    if (find('#wx-chat textarea')?.value || find('#wx-task [name=title]')?.value ||
        find('#wx-task [name=time]')?.value || find('#wx-import input[name=name]')?.value ||
        find('#wx-import textarea')?.value || find('#wx-import [type=file]')?.files.length) return true
    const form = find('#wx-config')
    return form && (form.elements.agent.value !== form.querySelector('[selected]')?.value ||
      form.elements.welcome.value !== form.elements.welcome.defaultValue)
  }
  function beforeUnload(event) {
    if (!changed()) return
    event.preventDefault()
    event.returnValue = ''
  }
  const leave = () => workspace ? workspace.leave() : !changed() || confirm('放弃尚未发送的消息或未保存的助手表单？')
  function updateChat(old) {
    const form = find('#wx-config')
    if (form.elements.agent.value === old.agent && old.agent !== state.agent) {
      for (const option of form.elements.agent.options) option.defaultSelected = option.value === state.agent
      form.elements.agent.value = state.agent
      expected.agent = state.agent
    }
    if (JSON.stringify(old.current) === JSON.stringify(state.current)) return
    const box = find('#wx-current')
    box.innerHTML = messages(state.current) || '<p>当前没有消息。</p>'
    box.scrollTop = box.scrollHeight
  }
  function paint() {
    const draft = find('#wx-chat textarea')?.value
    chrome()
    if (tab === 'workspace') {
      workspace = openWorkspace(panel, instance)
      return
    }
    if (!state) return
    panel.innerHTML = pages[tab](state)
    const canvas = find('.wx-qr')
    if (canvas)
      paintQR(canvas, state.wechat.qr).catch(() => {
        if (canvas.isConnected) feedback('二维码显示失败，请取消连接后重新获取。', true)
      })
    if (tab === 'logs') logs()
    if (tab === 'agent') {
      expected = { instance, agent: state.agent, welcome: state.welcome }
      find('#wx-current').scrollTop = find('#wx-current').scrollHeight
      if (draft) find('#wx-chat textarea').value = draft
    }
  }
  function schedule() {
    clearTimeout(timer)
    if (tab === 'connect' && ['wait', 'scaned'].includes(state?.wechat.status)) {
      timer = setTimeout(() => run({ action: 'poll' }, true), 900)
    } else if ((state?.wechat.status === 'connected' || state?.qq.status === 'connected') && ['connect', 'agent', 'logs'].includes(tab)) {
      timer = setTimeout(() => (document.hidden ? schedule() : run(undefined, true)), 10000)
    }
  }

  // 扫码长轮询可以被切页或取消打断。写入请求期间只允许退出工作区。
  async function run(body, background = false, keepDraft = false) {
    if (pending) return
    stop()
    request = new AbortController()
    const { signal } = request
    let focusChat = false
    if (!background) {
      pending = true
      panel.inert = true
      root.setAttribute('aria-busy', 'true')
      feedback(
        body?.action === 'upload' && /\.(png|jpe?g)$/i.test(body.file.name) ? '正在识别图片…' : '正在处理…',
      )
    }
    try {
      if (body?.action === 'upload') body = await attachment(body, state.model)
      if (body?.action === 'chat') {
        // 网络中断时保留原请求编号。成功后再次发送相同文字是另一笔操作。
        if (retry?.text !== body.text) retry = { text: body.text, requestId: crypto.randomUUID() }
        body.requestId = retry.requestId
      }
      if (body?.action === 'configure') body.expected = expected
      const connection = ['login', 'poll', 'cancel', 'disconnect', 'notify'].includes(body?.action)
      if (connection) body = { ...body, instance, revision: state.wechat.revision }
      const data = await api(connection ? 'assistant?view=wechat' : 'assistant', body, undefined, signal)
      if (signal.aborted) return
      if (body?.action === 'configure' && (data?.agent !== body.agent || data?.welcome !== body.welcome.trim()))
        throw new Error('未确认助手设置保存结果，请保留输入并刷新核对。')
      if (!data?.wechat || !data?.qq) throw new Error('助手状态读取失败，请刷新后重试。')
      if (connection && (instance !== s.instance || data.instance !== instance || data.action !== body.action ||
        !data.wechat.revision || (body.action === 'disconnect' && data.wechat.bound) ||
        (body.action === 'notify' && data.wechat.notify !== body.enabled)))
        throw new Error('未确认微信操作结果，请刷新连接状态。')
      const old = state
      state = connection ? { ...state, wechat:data.wechat, qq:data.qq } : data
      if (background && tab === 'connect') {
        if (find('.wx-feedback').getAttribute('role') === 'alert') feedback()
        if (JSON.stringify(old.wechat) !== JSON.stringify(data.wechat) || JSON.stringify(old.qq) !== JSON.stringify(data.qq)) {
          feedback()
          paint()
        }
      } else if (background) {
        // 仅更新收到的消息，保留编辑中的欢迎语、草稿和搜索条件。
        if (old.wechat.status !== data.wechat.status || old.qq.status !== data.qq.status) chrome()
        if (tab === 'logs' && JSON.stringify(old.logs) !== JSON.stringify(data.logs)) logs()
        if (tab === 'agent') updateChat(old)
      } else if (body?.action === 'chat') {
        retry = undefined
        if (old.wechat.status !== data.wechat.status || old.qq.status !== data.qq.status) chrome()
        updateChat(old)
        if (!keepDraft) find('#wx-chat').reset()
        focusChat = true
        feedback(!data.current.length ? data.logs.at(-1)?.text : '')
      } else {
        feedback(success[body?.action])
        paint()
      }
      schedule()
    } catch (err) {
      if (signal.aborted) return
      const unknown = body?.action === 'configure' && (!err.status || err.status >= 500)
      feedback(unknown ? '未确认助手设置保存结果，请保留输入并刷新核对。' :
        err instanceof TypeError ? '暂时无法连接日序后端，请检查后刷新。' : err.message, true)
      if (background && !body) schedule()
      if (background && body?.action === 'poll')
        timer = setTimeout(() => run(undefined, true), 5000)
    } finally {
      if (!background && !signal.aborted) {
        pending = false
        panel.inert = false
        root.removeAttribute('aria-busy')
        if (focusChat) find('#wx-chat textarea').focus()
      }
    }
  }
  function select(key) {
    stop()
    workspace?.destroy()
    workspace = undefined
    tab = key === 'chat' ? 'agent' : key
    feedback()
    if (state) {
      // 详情响应只用于这一次查看。
      delete state.messages
      delete state.document
    }
    paint()
    if (tab === 'workspace') return
    if (!state) return run()
    if (key === 'chat') find('#wx-chat textarea').focus()
    if (['connect', 'logs', 'tasks', 'docs', 'sessions'].includes(tab))
      return run()
    schedule()
  }
  root.onclick = (e) => {
    const btn = e.target.closest('button')
    if (!btn) return
    const { wx, id, tab: page } = btn.dataset
    // 首次读取已包含全部页签数据。保留最新选择，避免请求未完成时点击无效。
    if (pending) {
      if (!state && page && (Object.hasOwn(tabs, page) || page === 'workspace')) {
        tab = page
        chrome()
      }
      return
    }
    if (workspace && (wx === 'refresh' || page === 'workspace')) return workspace.refresh()
    if (page === tab && changed()) return
    if ((wx === 'document' || wx === 'done') && !leave()) return
    if ((page || wx === 'refresh' || wx === 'chat' || Object.hasOwn(tabs, wx)) && !leave()) return
    if (page) return select(page)
    if (!wx) return
    if (wx === 'refresh') return run()
    if (wx === 'chat' || Object.hasOwn(tabs, wx)) return select(wx)
    if (wx === 'disconnect' && !confirm('解除微信绑定？将停止接收消息、关闭提醒并使未确认计划失效。')) return
    if (wx === 'qq-disconnect' && !confirm('停止 QQ 对话接收？QQ 通知提醒仍保持可用。')) return
    if (wx === 'clear' && !confirm('确定清空当前对话上下文？本次对话不会归档。')) return
    if (wx === 'new' || wx === 'clear') return run({ action: 'chat', text: '/' + wx }, false, true)
    if (wx === 'session') return run({ action: wx, id })
    if (wx === 'document') return run({ action: wx, id: +id })
    if (wx === 'done')
      return run({ action: wx, id: +id, enabled: !state.tasks.find((t) => t.id === +id).done })
    if (wx === 'notify') return run({ action: wx, enabled: !state.wechat.notify })
    run({ action: wx })
  }
  root.onsubmit = (e) => {
    e.preventDefault()
    e.stopPropagation()
    if (pending) return
    const values = Object.fromEntries(new FormData(e.target))
    const commands = {
      'wx-config': 'configure',
      'wx-chat': 'chat',
      'wx-task': 'task',
      'wx-import': 'upload',
      'wx-verify': 'poll',
    }
    const action = commands[e.target.id]
    if (action === 'chat' && values.text.trim() === '/clear' && !confirm('清空当前对话上下文且不归档？'))
      return
    if (action) run({ action, ...values })
  }
  root.oninput = (e) => {
    if (e.target.id === 'wx-search') logs()
  }
  root.onkeydown = (e) => {
    if (e.target.closest('#wx-chat') && (e.ctrlKey || e.metaKey) && !e.isComposing && e.key === 'Enter') {
      e.preventDefault()
      find('#wx-chat').requestSubmit()
    }
  }
  chrome()
  window.addEventListener('resize', alignMenu)
  run()
  window.addEventListener('beforeunload', beforeUnload)
  function close() {
    window.removeEventListener('beforeunload', beforeUnload)
    workspace?.destroy()
    stop()
    window.removeEventListener('resize', alignMenu)
    root.remove()
    document.body.classList.remove('assistant-open')
  }
  close.leave = leave
  return close
}
