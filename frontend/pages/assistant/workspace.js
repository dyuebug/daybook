import { api } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { esc, icon } from '../../shared/ui.js'

const states = {
  received: '已接收', processing: '处理中', waiting_input: '待补充', waiting_confirmation: '待确认',
  executing: '执行中', succeeded: '已完成', failed: '失败', partial: '部分完成',
  unknown: '结果未确认', cancelled: '已取消', expired: '已过期',
}
const labels = {
  'task.list': '查看任务', 'task.create': '新建任务', 'task.update': '修改任务',
  'task.complete': '完成任务', 'task.undo': '撤销完成', 'calendar.query': '查询日历',
  'health.drink': '记录饮水', 'habit.check': '习惯打卡', 'note.create': '新建备忘录',
  'finance.preview': '记账预览', 'finance.confirm': '确认记账',
}
const params = {
  title: '标题', body: '正文', date: '日期', from: '开始', to: '结束', amount: '金额', kind: '收支',
  category: '分类', categoryId: '分类编号', accountId: '账户编号', unit: '单位', id: '对象编号',
  version: '版本', listId: '清单编号', ml: '毫升',
}
const stamp = value => new Date(value).toLocaleString('zh-CN', { dateStyle: 'short', timeStyle: 'short' })
const btn = (action, label, cls = 'wx-button') =>
  `<button type="button" class="${cls}" data-aw="${action}">${label}</button>`
const option = (value, text) => `<option value="${esc(value)}">${esc(text)}</option>`
const local = option('local', '仅本地规则')
const toolsView = tools => tools.map(t => `<li><strong>${esc(labels[t.id] || t.id)}</strong>
  ${t.confirmation ? '需确认' : '只读'}${t.undo ? ' · 可撤销' : ''}
  <small>${esc(t.id)} · ${esc((t.parameters || []).map(k => params[k] || k).join('、') || '无需参数')}</small></li>`).join('')

function stepView(step) {
  const fields = Object.entries(step.args || {}).filter(([key, value]) =>
    key !== 'title' || !step.preview?.includes(value)).map(([key, value]) =>
    `<span>${esc(params[key] || key)} <b>${esc(value)}</b></span>`).join('')
  return `<li><strong>${esc(labels[step.tool] || step.tool)}</strong>
    <div class="aw-text">${esc(step.preview)}</div><div class="aw-params">${fields}</div></li>`
}

function turn(plan) {
  const waiting = plan.state === 'waiting_confirmation' && plan.steps?.length > 0
  const receipts = plan.receipts || []
  const actions = waiting || plan.state === 'waiting_input'
    ? btn('edit', '修改计划') + btn('cancel', '取消计划') + (waiting ? btn('confirm', '确认执行', 'wx-primary') : '')
    : ''
  return `<article tabindex="-1" data-plan="${esc(plan.id)}" data-state="${esc(plan.state)}">
    <div class="aw-user aw-text">${esc(plan.text)}</div>
    <div class="aw-result">
      <div class="aw-line"><strong>${states[plan.state]}</strong><small>${stamp(plan.createdAt)} · 第 ${esc(plan.version)} 版</small></div>
      <div class="aw-text">${esc(plan.reply)}</div>
      ${plan.steps?.length ? `<ol>${plan.steps.map(stepView).join('')}</ol>` : ''}
      ${receipts.map(r => `<div class="aw-receipt" data-state="${esc(r.state)}"><strong>${esc(labels[r.tool] || r.tool)} · ${esc(states[r.state] || r.state)}</strong><div class="aw-text">${esc(r.message)}</div></div>`).join('')}
      ${actions && plan.expiresAt ? `<small>有效至 ${stamp(plan.expiresAt)}</small>` : ''}
      <div class="aw-line">${btn('check', '回查结果', 'aw-link')}${actions}</div>
    </div></article>`
}

function empty() {
  return `<div class="aw-empty">
    <h2>先从一件事开始</h2>
    <p>查询会直接返回结果。新增或修改记录时，请先核对计划，再确认执行。</p>
    <div class="aw-line">${['查看任务', '查询日历', '新建任务 买牛奶', '饮水 300'].map(t => btn('example', t)).join('')}</div>
    <small>点击示例填入输入框。多个操作用分号分隔。</small>
  </div>`
}

const template = `<div class="aw">
  <div class="aw-line aw-toolbar">
    <select aria-label="会话历史" title="最近 100 条计划涉及的会话" class="aw-history"></select>
    ${btn('new', icon('plus', 16) + '新会话')}
    <details><summary>工具能力</summary><ul tabindex="0"></ul></details>
  </div>
  <div class="aw-chat" role="region" aria-label="会话消息" tabindex="0"></div>
  <div class="aw-notice" role="status"></div>
  <button type="button" class="wx-button aw-reload" data-aw="reload" hidden>重新读取会话</button>
  <div class="aw-recover aw-line" hidden>${btn('lookup', '回查结果')}${btn('retry', '原请求重试')}${btn('dismiss', '稍后核对')}</div>
  <form autocomplete="off">
    <div class="aw-line aw-edit" hidden><strong>修改计划</strong>${btn('discard', '退出修改', 'aw-link')}</div>
    <textarea rows="2" aria-label="工作区消息" maxlength="2000" required placeholder="输入想办的事，Ctrl / ⌘ + Enter 发送"></textarea>
    <div class="aw-line aw-send">
      <select aria-label="选择模型">${local}</select>
      <a href="#settings/ai">模型设置</a>
      ${btn('stop', '停止等待')}
      <button class="wx-primary" type="submit">${icon('send', 15)}<span>发送</span></button>
    </div>
    <small class="aw-scope"></small>
  </form>
</div>`

function validPlan(p, instance) {
  return p?.instance === instance && p.id && p.conversationId && p.requestId && Object.hasOwn(states, p.state)
    && Number.isInteger(p.version) && p.version > 0 && typeof p.text === 'string' && typeof p.reply === 'string'
    && Number.isFinite(Date.parse(p.createdAt))
    && (p.steps == null || Array.isArray(p.steps) && p.steps.every(t => typeof t?.tool === 'string' && typeof t.preview === 'string'))
    && (p.receipts == null || Array.isArray(p.receipts) && p.receipts.every(r => typeof r?.tool === 'string' &&
      Object.hasOwn(states, r.state) && typeof r.message === 'string'))
}

export function openWorkspace(panel, instance) {
  panel.innerHTML = template
  const root = panel.firstElementChild
  const find = selector => root.querySelector(selector)
  const chat = find('.aw-chat')
  const history = find('.aw-history')
  const form = find('form')
  const input = find('textarea')
  const model = find('form select')
  const status = find('.aw-notice')
  let active, editing, modelRevision, uncertain, conversation, ready = false
  let plans = [], sessions = [], anchor
  const stale = () => editing && !plans.some(p => p.id === editing.id && p.version === editing.version &&
    p.state === editing.state && (p.state !== 'waiting_confirmation' || p.steps?.length))
  const changed = () => !!(input.value || uncertain || active?.writing || editing)
  const leave = () => !changed() || confirm(uncertain || active?.writing
    ? '还有操作未核对。离开后请从会话历史检查结果，避免重复提交。确定离开？'
    : '离开智能工作区会放弃未发送的内容，确定离开？')
  function current() {
    if (!root.isConnected) return false
    if (s.local && s.instance === instance) return true
    ready = false
    chat.replaceChildren()
    history.replaceChildren()
    controls()
    notify('实例或权限发生变化，请重新加载页面。', true)
    return false
  }
  const request = (path, body) => api(path, body, undefined, active.signal, undefined, instance)

  function notify(message = '', error = false) {
    status.setAttribute('role', error ? 'alert' : 'status')
    status.textContent = message
  }
  const reload = find('.aw-reload')
  function controls() {
    root.setAttribute('aria-busy', String(!!active))
    const locked = !!active || !!uncertain || !ready
    for (const el of root.querySelectorAll('button,select')) el.disabled = locked
    reload.disabled = !!active
    reload.hidden = ready || !!active || !!uncertain || !s.local || s.instance !== instance
    find('.aw-recover').hidden = !uncertain || !!active
    for (const el of find('.aw-recover').querySelectorAll('button')) el.disabled = !!active
    input.readOnly = !!active?.writing || !!uncertain
    const stop = find('[data-aw=stop]')
    stop.hidden = !active
    stop.disabled = !active
    find('.aw-edit').hidden = !editing
    find('[type=submit]').hidden = !!active
    if (stale()) find('[type=submit]').disabled = true
    find('[type=submit] span').textContent = editing ? '更新计划' : '发送'
    if (editing) for (const el of chat.querySelectorAll('button')) el.disabled = true
    model.title = model.selectedOptions[0]?.textContent || ''
    find('.aw-scope').textContent = model.value === 'local'
      ? '仅在本机解析和保存会话。请勿输入密钥或配对码。'
      : '本地规则未命中时发送至 ' + model.title + '。请勿输入敏感信息。'
  }
  function alignTurn() {
    if (!anchor || !chat.contains(anchor)) return
    const section = anchor.offsetHeight <= chat.clientHeight ? anchor : anchor.querySelector('.aw-result')
    const offset = section.getBoundingClientRect().top - chat.getBoundingClientRect().top
    const extra = section.offsetHeight - chat.clientHeight
    if (extra > 0 || offset < 0) chat.scrollTop += offset
    else if (offset + extra > 0) chat.scrollTop += offset + extra
  }
  const resize = new ResizeObserver(alignTurn)
  resize.observe(chat)
  // 手动翻阅历史后，尺寸变化不应把读者带回最新消息。
  for (const name of ['wheel', 'pointerdown', 'keydown']) {
    chat.addEventListener(name, () => { anchor = null }, { passive: true })
  }
  function render(planId) {
    // 同一分钟内可能有多个会话，短屏也要看得见区分编号。
    history.innerHTML = option('', '新会话') + sessions.map(c =>
      option(c.id, c.id.slice(0, 4) + ' · ' + c.title.replace(/^会话 /, '').split(' · ')[0])).join('')
    history.value = conversation || ''
    history.title = history.selectedOptions[0]?.textContent + '（最近 100 条计划涉及的会话）'
    const turns = plans.filter(p => p.conversationId === conversation).reverse()
    chat.innerHTML = turns.map(turn).join('') || empty()
    const target = Array.from(chat.querySelectorAll('article')).find(el => el.dataset.plan === planId)
    anchor = target || chat.querySelector('article:last-child')
    if (target) alignTurn()
    else chat.scrollTop = turns.length ? chat.scrollHeight : 0
    return target
  }
  function setModels(config) {
    const prior = model.value
    const models = config?.enabled && config.instance === instance ? config.models : []
    const route = config?.routes?.agent?.modelId || config?.defaultId
    const scene = models?.find(m => m.id === route)
    const backup = models?.find(m => m.id === config?.routes?.agent?.fallbackId)
    const name = m => (m.local ? '本机 · ' : '远程 · ') + m.model + ' · ' + m.name
    model.innerHTML = local + (scene ? option('', '场景默认 · ' + name(scene) + (backup ? ' · 备用 ' + name(backup) : '')) : '') +
      (models || []).map(m => option(m.id, name(m))).join('')
    if (modelRevision === config?.revision && [...model.options].some(o => o.value === prior)) model.value = prior
    modelRevision = config?.revision
  }

  async function perform(writing, run) {
    if (active || !current()) return
    active = new AbortController()
    active.writing = writing
    controls()
    notify(writing ? '正在提交，请稍候…' : '正在读取…')
    try {
      await run()
    } catch (error) {
      if (!current()) return
      const aborted = active.signal.aborted
      const unknown = writing && (!error.status || error.status >= 500)
      if (!unknown && writing) uncertain = undefined
      if ([403, 409].includes(error.status)) {
        chat.replaceChildren()
        history.replaceChildren()
        ready = false
        // 保留编辑上下文。刷新核对前不能把这段文本变成一次新建。
        plans = []
      }
      notify(unknown ? (aborted ? '已停止等待。' : '') + '结果未确认，请先回查。' :
        aborted ? '已停止读取。' : error.status ? error.message : '暂时无法读取，请刷新后重试。', true)
    } finally {
      active = undefined
      if (current()) controls()
    }
  }

  function refresh() {
    return perform(false, async () => {
      const [data, config] = await Promise.all([request('agent'), request('assistant/models').catch(() => null)])
      if (!current() || active.signal.aborted) return
      if (data?.instance !== instance || !Array.isArray(data.tools) ||
          !Array.isArray(data.conversations) || !data.conversations.every(c => typeof c?.id === 'string' && typeof c.title === 'string') ||
          !Array.isArray(data.plans) || !data.plans.every(p => validPlan(p, instance)))
        throw new Error('invalid workspace')
      setModels(config)
      find('details ul').innerHTML = toolsView(data.tools)
      plans = data.plans || []
      sessions = data.conversations || []
      conversation ??= plans[0]?.conversationId || ''
      // 旧会话可能已滚出最近 100 条，不能把该会话的输入误投至新会话。
      if (conversation && !sessions.some(c => c.id === conversation)) {
        sessions.push({id: conversation, title: '当前会话（较早）'})
      }
      render()
      ready = true
      if (stale()) notify('原计划已变化或不在最近记录中，已保留输入。请复制草稿后退出修改。', true)
      else notify(config ? '' : '未能读取模型设置，仍可使用本地规则。', !config)
    })
  }

  function accept(plan, body) {
    if (!validPlan(plan, instance) || (body?.planId && plan.id !== body.planId)
      || (body?.conversationId && plan.conversationId !== body.conversationId)) throw new Error('invalid plan')
    if (body?.text) {
      if (plan.state !== 'expired' && plan.state !== 'failed') input.value = ''
      editing = undefined
    }
    uncertain = undefined
    conversation = plan.conversationId
    const session = sessions.find(c => c.id === conversation) ||
      { id: conversation, title: stamp(plan.createdAt).replace(/^\d{4}\//, '') }
    sessions = [session, ...sessions.filter(c => c.id !== conversation)]
    const index = plans.findIndex(p => p.id === plan.id)
    if (index < 0) plans.unshift(plan)
    else plans[index] = plan
    const failed = ['failed', 'partial', 'unknown', 'expired'].includes(plan.state)
    notify(failed ? states[plan.state] + '，请检查上方回执。' : '', failed)
    const target = render(plan.id)
    if (document.activeElement === document.body || root.contains(document.activeElement)) {
      const focus = body?.text ? input : target
      focus?.focus({ preventScroll: true })
    }
  }

  function submit(body) {
    return perform(true, async () => {
      uncertain = body
      const plan = await request('agent', body)
      if (current()) accept(plan, body)
    })
  }

  function lookup(requestId) {
    return perform(false, async () => {
      const plan = await request('agent?requestId=' + encodeURIComponent(requestId))
      if (current() && !active.signal.aborted) accept(plan, uncertain)
    })
  }

  function send() {
    if (active || uncertain || !ready || stale() || !current()) return
    const text = input.value.trim()
    if (!text) {
      notify('请输入要查询或办理的事项。', true)
      return input.focus()
    }
    submit({
      instance, action: editing ? 'edit' : 'send', conversationId: conversation, requestId: crypto.randomUUID(),
      modelId: model.value, modelRevision: model.value === 'local' ? undefined : modelRevision, text,
      planId: editing?.id, version: editing?.version,
    })
  }

  function changeSession(id) {
    if (changed() && !confirm('切换会话将放弃尚未发送的内容，确定切换？')) {
      history.value = conversation
      return
    }
    conversation = id
    editing = undefined
    input.value = ''
    notify()
    render()
    controls()
    input.focus()
  }

  history.onchange = () => changeSession(history.value)
  model.onchange = controls
  const details = find('details')
  details.onkeydown = e => {
    if (e.key === 'Escape' && details.open) {
      e.stopPropagation()
      details.open = false
      find('summary').focus()
    }
  }
  details.onfocusout = e => { if (!details.contains(e.relatedTarget)) details.open = false }
  form.onsubmit = e => { e.preventDefault(); e.stopPropagation(); send() }
  input.onkeydown = e => {
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && !e.isComposing && !e.repeat) {
      e.preventDefault()
      send()
    }
  }
  root.onclick = e => {
    if (!details.contains(e.target)) details.open = false
    const target = e.target.closest('[data-aw]')
    if (!target) return
    const { aw: action } = target.dataset
    if (action === 'stop') return active?.abort()
    if (active) return
    if (action === 'reload') return refresh()
    if (action === 'lookup') return lookup(uncertain.requestId)
    if (action === 'retry') return submit(uncertain)
    if (action === 'dismiss' && confirm('请先核对会话历史与业务记录。继续后将不再保留原请求，确定继续？')) {
      uncertain = undefined
      controls()
      return refresh()
    }
    if (!current() || !ready || uncertain) return
    if (action === 'new') return changeSession('')
    const plan = plans.find(p => p.id === target.closest('article')?.dataset.plan)
    if (action === 'check') return lookup(plan.requestId)
    if (['confirm', 'cancel'].includes(action))
      return submit({ instance, action, requestId: crypto.randomUUID(), conversationId: conversation, planId: plan.id, version: plan.version })
    if (['edit', 'example', 'discard'].includes(action)) {
      if (input.value && input.value !== editing?.text && !confirm('放弃尚未发送的内容？')) return
      editing = action === 'edit' ? plan : undefined
      notify()
      input.value = editing?.text || (action === 'example' ? target.textContent : '')
      controls()
      input.focus()
    }
  }
  refresh()
  return { refresh, changed, leave, destroy() { resize.disconnect(); active?.abort(); root.remove() } }
}
