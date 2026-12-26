import { api, knowledgeScope } from '../../shared/api.js'
import { esc } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { preference, remember, query } from './tree.js'
import { copy } from './viewer.js'
import { shell, sessions, sources, message, option, welcome, modelName } from './qa-view.js'
import { chooseScope, editPolicy, saveAnswer, confirmRemote } from './qa-dialogs.js'

// 返回来源时只在浏览器历史中保留随机标识或会话 ID，临时回答仅保留一份、仅限同一登录实例。
let transient
export const resumePanel = (id) => history.state?.qaPanel === id

export function mountQA({ root, request, overlay, signal: parent, openResult, problem, doc, insert }) {
  const owner = new AbortController()
  const returning = history.state
  if (returning?.qaToken) {
    const state = { ...returning }
    delete state.qaSession
    delete state.qaToken
    delete state.qaPanel
    history.replaceState(state, '', location.href)
  }
  const { signal } = owner
  const el = document.createElement('div')
  el.className = 'kb-qa' + (doc ? ' qa-panel' : '')
  el.innerHTML = shell(!!doc)
  const content = root.querySelector('.kb-content')
  if (doc) {
    root.append(el)
    content.inert = true
    overlay.pushView('qa', close, signal)
  } else content.replaceChildren(el)
  const find = (selector) => el.querySelector(selector)
  const control = (key) => find('[data-qa=' + key + ']')
  const log = find('.qa-log')
  const field = control('question')
  const historyBox = control('history')
  const compact = matchMedia('(max-width: 900px), (max-height: 500px)')
  const narrow = () => !!doc || el.classList.contains('qa-small')
  const main = find('.qa-main')
  let sourceOpener
  const home = knowledgeScope()
  const preferenceKey = 'qaHistory.' + home?.userId + '.' + home?.instanceId
  let settings,
    books,
    tags,
    running,
    displayed,
    sessionId = '',
    turns = [],
    rows = []
  let selected = [],
    loading = false,
    layer = '',
    lastTarget = ''
  historyBox.checked = preference(preferenceKey, false) === true
  const notice = (text = '') => {
    control('notice').textContent = text
  }
  const model = () => settings.models.find((m) => m.id === control('model').value)
  const enabled = () => settings.enabled && !!model()
  const scopeKind = () => control('scope').value
  control('scope').value = doc ? 'document' : 'all'
  const options = () => (scopeKind() === 'tags' ? tags : books.map((b) => ({ id: b.bookId, name: b.name })))
  const params = () => ({ overlay, request, books, doc, settings })
  const bottom = () => {
    log.scrollTop = log.scrollHeight
  }
  const fail = (e) => {
    if (signal.aborted) return
    if (e.message === 'PAIR') return problem(e)
    notice(e.name === 'AbortError' ? '已停止生成' : '操作失败 · ' + e.message)
  }
  function close() {
    if (signal.aborted) return
    owner.abort()
    running?.abort()
    parent.removeEventListener('abort', close)
    el.remove()
    if (doc) content.inert = false
    overlay.discardViews()
  }
  parent.addEventListener('abort', close, { once: true })
  function dismiss(after) {
    if (!layer || !overlay.popView('qa-drawer', after)) after?.()
  }
  function announceHistory() {
    const visible = narrow() ? layer === 'history' : !el.classList.contains('qa-hide-history')
    control('sessions').setAttribute('aria-expanded', String(visible))
  }
  function drawer(name, opener) {
    if (!narrow()) {
      el.classList.toggle('qa-hide-' + name, name === 'history' && !el.classList.contains('qa-hide-history'))
      if (name === 'evidence') sourceOpener = opener
      announceHistory()
      if (!el.classList.contains('qa-hide-' + name)) find('.qa-' + name + ' button').focus()
      return
    }
    if (!layer)
      overlay.pushView(
        'qa-drawer',
        () => {
          layer = ''
          delete el.dataset.drawer
          main.inert = false
          announceHistory()
          if (!signal.aborted && el.isConnected) opener.focus({ preventScroll: true })
        },
        signal,
      )
    layer = name
    el.dataset.drawer = name
    main.inert = true
    announceHistory()
    find('.qa-' + name + ' button').focus({ preventScroll: true })
  }
  function fit() {
    el.classList.toggle('qa-small', compact.matches || el.clientWidth < 840)
    announceHistory()
    const viewport = window.visualViewport
    const top = doc ? 0 : Math.max(0, el.getBoundingClientRect().top - (viewport?.offsetTop || 0))
    const available = Math.floor((viewport?.height || innerHeight) - top - (narrow() ? 0 : 16))
    el.classList.toggle('qa-short', available < 400)
    el.style.setProperty('--qa-height', available + 'px')
    if (doc) el.style.top = (viewport?.offsetTop || 0) + 'px'
    if (!narrow() && layer) dismiss()
  }
  for (const source of [window, window.visualViewport]) source?.addEventListener('resize', fit, { signal })
  window.visualViewport?.addEventListener('scroll', fit, { signal })
  compact.addEventListener('change', fit, { signal })
  if (window.ResizeObserver) {
    const observer = new ResizeObserver(fit)
    observer.observe(el)
    signal.addEventListener('abort', () => observer.disconnect(), { once: true })
  }
  fit()

  function scope() {
    const kind = scopeKind()
    if (kind === 'document') return { kind, documentId: doc.id }
    if (kind === 'book') return { kind, bookId: doc.bookId }
    if (kind === 'folder') return { kind, bookId: doc.bookId, ...(doc.parentId ? { folderId: doc.parentId } : {}) }
    if (kind === 'all') return { kind }
    if (!selected.length) throw new Error('请先选择检索范围')
    return kind === 'books' ? { kind, bookIds: selected } : { kind, tagIds: selected }
  }
  function choose() {
    chooseScope(overlay, options(), selected, (ids) => {
      selected = ids
      update()
    })
  }
  function update() {
    const busy = !!running || loading
    for (const node of el.querySelectorAll('button,select,input')) {
      node.disabled = busy && !['stop', 'close', 'dismiss'].includes(node.dataset.qa)
    }
    control('policy').disabled = busy || !books.length
    control('send').hidden = !!running
    control('send').disabled = busy || !enabled()
    control('stop').hidden = !running
    field.disabled = busy || !enabled()
    const picker = control('choose')
    picker.hidden = !['books', 'tags'].includes(scopeKind())
    picker.textContent = '选择' + (selected.length ? ' (' + selected.length + ')' : '')
    const names = picker.hidden
      ? ''
      : options()
          .filter((it) => selected.includes(it.id))
          .map((it) => it.name)
          .join('、')
    control('hint').textContent =
      (historyBox.checked ? '保存记录' : '临时对话') +
      ' · ' +
      (names || (scopeKind() === 'folder' && !doc?.parentId ? '根目录含子目录' : '仅检索获准资料')) +
      (model() && !model().local ? ' · 发送前将确认远程内容' : '')
  }
  function showSources(turn) {
    displayed = turn
    find('.qa-docs').innerHTML = turn ? sources(turn.sources) : '<small>提问后可在此核对检索片段。</small>'
    find('.qa-docs').scrollTop = 0
  }
  function list() {
    find('.qa-list').innerHTML = sessions(rows, sessionId)
  }
  function restoreOptions(last) {
    const range = last.scope
    const current =
      range.kind === 'document'
        ? doc && range.documentId === doc.id
        : range.kind === 'folder'
          ? doc && range.bookId === doc.bookId && (range.folderId || '') === (doc.parentId || '')
          : range.kind === 'book'
            ? doc && range.bookId === doc.bookId
            : true
    control('mode').value = last.mode
    if (settings.models.some((m) => m.id === last.modelId)) control('model').value = last.modelId
    control('scope').value = current ? range.kind : 'books'
    selected = current ? range.tagIds || range.bookIds || [] : []
    if (!current) notice('原文档或目录不在当前页面，请重新选择检索范围。')
    if (last.settingsRevision !== settings.revision || model()?.id !== last.modelId) {
      notice('原模型配置已改变，请核对模型和检索范围。不会携带旧问题。')
      return
    }
    for (const turn of turns) {
      if (turn.settingsRevision === settings.revision) turn.target = JSON.stringify([turn.modelId, turn.scope])
    }
    lastTarget = last.target
  }
  function reset(id = '', messages = []) {
    sessionId = id
    turns = messages
    lastTarget = ''
    field.value = ''
    notice()
    if (turns.length) restoreOptions(turns.at(-1))
    list()
    log.innerHTML = turns.length ? turns.map((t, i) => message(t, i, !!doc)).join('') : welcome(enabled(), doc)
    showSources(turns.at(-1))
    bottom()
    update()
  }
  async function load(id) {
    loading = true
    update()
    try {
      const data = await request(query('ai/session', { id }))
      if (!signal.aborted) reset(data.id, data.messages)
    } finally {
      loading = false
      update()
    }
  }
  async function changeSession(id, remove) {
    const current = rows.find((r) => r.id === id)
    const name = remove ? '' : prompt('会话名称', current.name)?.trim()
    if (remove ? !confirm('删除此会话及其所有来源快照？') : !name) return
    await request('ai/session', { id, name, remove })
    rows = await request('ai/sessions')
    if (remove && sessionId === id) reset()
    else list()
  }
  function openSource(source) {
    if (!source || running) return
    const jump = () => {
      const token = crypto.randomUUID?.() || String(performance.now())
      transient = sessionId ? undefined : { token, home, turns }
      history.replaceState(
        { ...history.state, qaSession: sessionId, qaToken: token, qaPanel: doc?.id },
        '',
        location.href,
      )
      openResult({ id: source.documentId, bookId: source.bookId }, source)
    }
    dismiss(() => (doc ? overlay.close(true, jump) : jump()))
  }

  async function send(question, index = turns.length) {
    if (!question || running || loading || !enabled()) return
    const m = model()
    const range = scope()
    const target = JSON.stringify([m.id, range])
    const previous = []
    // 只有相同服务、相同范围的连续提问可以携带上文。历史中不重放旧回答或旧资料。
    if (target === lastTarget) {
      for (let i = index - 1; i >= 0 && previous.length < 2; i--) {
        if (turns[i].target !== target) break
        previous.unshift(turns[i].question)
      }
    }
    const input = {
      id: m.id,
      revision: settings.revision,
      scope: range,
      mode: control('mode').value,
      question,
      previous,
      history: historyBox.checked,
      sessionId: historyBox.checked ? sessionId : '',
    }
    const controller = new AbortController()
    running = controller
    const abort = controller.signal
    const pending = document.createElement('div')
    pending.className = 'qa-turn'
    pending.innerHTML = `<div class="qa-query">${esc(question)}</div><small>正在生成 · 引用尚未校验</small><div data-qa="answer"></div>`
    update()
    notice('正在检索获准资料…')
    try {
      const plan = await api('knowledge/ai/retrieve', input, undefined, abort)
      if (abort.aborted) return
      showSources(plan)
      if (!m.local && (plan.sources.length || input.mode === 'mixed')) {
        notice('请确认远程发送范围')
        if (!(await confirmRemote(overlay, abort, m, question, plan))) {
          showSources(turns.at(-1))
          return notice('已取消发送')
        }
      }
      if (abort.aborted) return
      log.append(pending)
      bottom()
      notice('正在生成…')
      const output = pending.lastElementChild
      const data = await api(
        'knowledge/ai/ask',
        { ...input, digest: plan.digest, confirmRemote: !m.local },
        undefined,
        abort,
        (text) => {
          if (abort.aborted) return
          const follow = log.scrollHeight - log.scrollTop - log.clientHeight < 60
          output.append(text)
          if (follow) bottom()
        },
      )
      if (abort.aborted) return
      if (!data.turn) throw new Error('未收到完整回答')
      sessionId = data.sessionId
      lastTarget = target
      const turn = { ...data.turn, target }
      find('.qa-welcome')?.remove()
      pending.outerHTML = message(turn, turns.length, !!doc)
      turns.push(turn)
      showSources(turn)
      if (field.value.trim() === question) field.value = ''
      notice()
      bottom()
      if (sessionId) {
        rows = [
          {
            id: sessionId,
            name: rows.find((r) => r.id === sessionId)?.name || question.slice(0, 40),
            updatedAt: turn.createdAt,
          },
          ...rows.filter((r) => r.id !== sessionId),
        ]
        list()
      }
    } catch (e) {
      showSources(turns.at(-1))
      fail(e)
    } finally {
      pending.remove()
      running = null
      update()
    }
  }

  async function act(button) {
    const key = button.dataset.qa
    if (key === 'close') return overlay.popView('qa')
    if (key === 'stop') return running?.abort()
    if (key === 'dismiss') {
      if (layer) return dismiss()
      const history = button.closest('.qa-history')
      el.classList.add(history ? 'qa-hide-history' : 'qa-hide-evidence')
      announceHistory()
      const target = !history && sourceOpener?.isConnected ? sourceOpener : control('sessions')
      target.focus({ preventScroll: true })
      return
    }
    if (loading || running || !settings) return
    const id = button.closest('[data-id]')?.dataset.id
    const index = Number(button.closest('[data-turn]')?.dataset.turn)
    const turn = turns[index]
    switch (key) {
      case 'new':
        return dismiss(() => reset())
      case 'session':
        return dismiss(() => load(id).catch(fail))
      case 'rename':
      case 'delete':
        return changeSession(id, key === 'delete')
      case 'sessions':
        return drawer('history', button)
      case 'choose':
        return choose()
      case 'policy':
        return editPolicy(params())
      case 'send':
        return send(field.value.trim())
      case 'retry':
        return send(turn.question, index)
      case 'sources':
        showSources(turn)
        return drawer('evidence', button)
      case 'source':
        return openSource(displayed.sources[button.dataset.index])
      case 'citation':
        return openSource(turn.sources[button.dataset.index])
      case 'copy':
        if (await copy(turn.answer, false)) toast('已复制回答')
        return
      case 'save':
        return saveAnswer(params(), turn)
      case 'insert':
        return insert(turn.answer, (after) => overlay.popView('qa', after))
    }
  }
  el.addEventListener('click', (e) => {
    const button = e.target.closest('button[data-qa],.qa-shade')
    if (button) act(button).catch(fail)
  })
  el.addEventListener('change', (e) => {
    if (!settings || loading || running) return
    if (e.target === historyBox) {
      remember(preferenceKey, historyBox.checked)
      reset()
      if (layer) dismiss()
    }
    if (e.target === control('scope')) {
      selected = []
      if (['books', 'tags'].includes(scopeKind())) choose()
    }
    update()
  })
  el.addEventListener('keydown', (e) => {
    if (e.isComposing || e.keyCode === 229) return
    if (e.key === 'Escape') {
      if (layer) dismiss()
      else if (doc) overlay.popView('qa')
    }
    if (e.target === field && e.key === 'Enter' && !e.shiftKey && (!narrow() || e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      if (!e.repeat) send(field.value.trim()).catch(fail)
    }
  })
  async function init() {
    el.inert = true
    notice('正在加载模型与会话…')
    control('stop').hidden = true
    try {
      ;[settings, books, tags, rows] = await Promise.all([
        request('ai/settings'),
        request('ai/policies'),
        request('tags'),
        request('ai/sessions'),
      ])
      if (signal.aborted) return
      control('model').innerHTML =
        settings.models.map((m) => option(m.id, modelName(m))).join('') || option('', '暂无模型')
      if (settings.defaultId) control('model').value = settings.defaultId
      reset()
      if (returning?.qaSession && rows.some((r) => r.id === returning.qaSession)) {
        await load(returning.qaSession)
      } else if (transient && transient.token === returning?.qaToken && transient.home === home) {
        reset('', transient.turns)
        transient = undefined
      }
      fit()
    } catch (e) {
      if (signal.aborted) return
      if (doc) overlay.popView('qa', () => problem(e))
      else throw e
    } finally {
      el.inert = false
    }
  }
  return { close, ready: init() }
}
