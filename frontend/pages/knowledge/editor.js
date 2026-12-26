import { icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { downloadPortable } from './portable.js'
import { copy as copySource } from './viewer.js'
import { draftStore } from './drafts.js'
import { copyTitle } from './offline-sync.js'
import { readLatest, recovery } from './recovery.js'
import { showHistory } from './history.js'
import { normalize, content, validate, same, sameDraft, saveQueue } from './autosave.js'
import { button, ref } from './tree.js'
import { bindFormat, toolbar } from './format.js'
import { bindEditorTools } from './editor-tools.js'
import { bindSlash } from './slash.js'
import { bindUploads, sendAttachment } from './uploads.js'
import { reading } from './reading.js'
import { fitKeyboard } from './keyboard.js'
import { bindLinks } from './links.js'
import { bindWriter } from './ai-editor.js'
import { checkOriginal, prepareChange } from './ai-apply.js'

const modes = {
  read: ['book-open', '阅读'],
  edit: ['pencil-line', '编辑'],
  split: ['columns-2', '分屏'],
  preview: ['eye', '预览'],
}
function control(key, glyph, label, text = true) {
  return `<button type="button" data-editor="${key}" aria-label="${label}" title="${label}">${icon(glyph, 16)}${text ? label : ''}</button>`
}

function layout(id) {
  return `<div class="kb-editor-bar">
    <div class="kb-modes" role="group" aria-label="文档视图">
      ${Object.entries(modes)
        .map(([key, args]) => control(key, ...args))
        .join('')}
    </div>
    ${control('tools', 'settings', '文档工具', false)}
    ${control('ai', 'brain', 'AI')}
    ${control('history', 'clock-3', '历史版本', false)}
    ${control('outline', 'list-tree', '查看文档大纲', false)}
    ${control('fullscreen', 'maximize-2', '全屏阅读', false)}
    ${control('save', 'save', '保存')}
  </div>
  <div class="kb-notices">
    <div class="kb-connection" hidden><span class="kb-cache-stamp"></span><span class="kb-network-label"></span><button type="button" data-kb="offline">离线阅读<span class="kb-local-state"></span></button></div>
    <div class="kb-storage-error" role="alert" hidden></div>
    <div class="kb-draft-info" hidden><span></span>${control('drafts', 'eye', '查看草稿')}</div>
    <div class="kb-warning" role="alert" hidden><span></span>
      ${control('retry', 'refresh-cw', '重试')}
      ${control('latest', 'eye', '查看服务端')}
      ${control('copy', 'copy', '另存副本')}
    </div>
  </div>
  ${toolbar()}
  <div class="kb-panes">
    <div class="kb-draft">
      <input type="text" class="kb-doc-title" placeholder="文档标题" aria-label="文档标题" autocomplete="off" spellcheck="false">
      <textarea class="kb-source" aria-label="Markdown 正文" placeholder="用 Markdown 开始写作…" spellcheck="false" autocomplete="off" autocapitalize="off"></textarea>
    </div>
    <div class="kb-preview" tabindex="0" aria-label="文档内容">
      <div class="kb-paper">
        <div class="kb-title"><h2></h2>${button('more', 'ellipsis', '文档操作', id)}</div>
        <div class="kb-meta">${icon('clock-3', 14)}<time></time><span class="kb-read-count"></span>
        <div class="kb-doc-actions" role="group" aria-label="复制、离线与导出">
          <button type="button" data-links="copy" title="复制当前文档的内部链接">${icon('link-2', 16)}复制内链</button>
          ${control('source-copy', 'copy', '复制源码')}
          <button type="button" data-kb="cache">加入离线阅读</button>
          <button type="button" data-kb="offline">离线阅读<span class="kb-local-state"></span></button>
          ${control('markdown', 'download', 'Markdown')}
          ${control('export', 'download', '导出 ZIP')}</div></div>
        <div class="kb-body"></div>
        <p class="kb-blank">这篇文档还没有正文。点击「编辑」开始写作。</p>
        <div class="kb-related" aria-label="知识关联"></div>
      </div>
    </div>
  </div>
  <div class="kb-editor-info"><span>Markdown</span><span class="kb-count"></span><span class="kb-save-state" role="status"></span></div>`
}

export function openEditor(root, doc, request, overlay, onSaved, visit, onLinkedCreate, refreshTags) {
  const controller = new AbortController()
  const { signal } = controller
  const reader = root.querySelector('.kb-reader')
  reader.innerHTML = layout(doc.id)
  const find = (selector) => reader.querySelector(selector)
  const action = (key) => find('[data-editor=' + key + ']')
  const source = find('.kb-source')
  const title = find('.kb-doc-title')
  const preview = find('.kb-preview')
  const bar = find('.kb-format')
  const status = find('.kb-save-state')
  const warning = find('.kb-warning')
  const sections = reading(root, doc, overlay, signal)
  sections.metadata(doc)
  const small = matchMedia(
    '(max-width: 800px), (max-width: 980px) and (max-height: 500px), (pointer: coarse) and (max-width: 1280px)',
  )
  let mode,
    timer,
    composing = false,
    saving = false,
    full = false,
    returnAfterComposition = false
  let original = normalize(doc.body)
  source.value = original
  title.value = doc.title
  const links = bindLinks({
    reader,
    source,
    request,
    overlay,
    signal,
    sections,
    visit,
    onLinkedCreate,
    current: () => doc,
    composing: () => composing,
    pending: () => pending(),
  })
  const changed = () => title.value.trim() !== doc.title || source.value !== original
  let conflict = false,
    recovered,
    uncertain = false
  const scope = { instanceId: doc.instanceId, userId: doc.userId }
  let reconnect = root.classList.contains('kb-cached') || navigator.onLine === false
  let missing = false
  const uploads = bindUploads({
    reader,
    source,
    bar,
    signal,
    composing: () => composing,
    send: (file, abort) => sendAttachment(doc, file, abort),
    onChange: state,
    onInserted: () => toast('附件已上传并插入正文'),
  })
  const pending = () => saving || composing || conflict || uncertain || uploads.pending() || changed()
  const drafts = draftStore(doc, (message) => {
    const error = find('.kb-storage-error')
    if (signal.aborted) return toast(message)
    error.hidden = false
    error.textContent = message
  })
  const queue = saveQueue(save, signal)
  const panel = recovery({
    overlay,
    drafts,
    info: find('.kb-draft-info'),
    request,
    current: () => doc,
    recover,
    useServer,
    replace,
    signal,
  })
  const time = () => new Date(doc.updatedAt).toLocaleTimeString('zh-CN', { hour12: false })
  function backup() {
    if (changed() || saving || conflict || uncertain) {
      return drafts.put({
        title: title.value.trim(),
        body: source.value,
        revision: conflict && recovered ? recovered.revision : doc.revision,
        offline: !conflict && (reconnect || navigator.onLine === false),
      })
    }
    return drafts.clear()
  }

  function state() {
    const dirty = changed() || conflict || uncertain
    const offline = navigator.onLine === false
    const waiting = reconnect && !conflict && !root.classList.contains('kb-cached')
    find('.kb-connection').hidden = !offline && !root.classList.contains('kb-cached') && !waiting
    find('.kb-network-label').textContent = offline
      ? dirty
        ? '离线编辑 · 待同步'
        : '已离线'
      : waiting
        ? '等待重新连接'
        : ''
    const phase = saving ? 'saving' : conflict ? 'conflict' : !warning.hidden ? 'failed' : dirty ? 'dirty' : 'saved'
    const label = phase === 'saved' ? '已保存 · ' + time() :
      { saving:'保存中…', conflict:'版本冲突', failed:'保存失败', dirty:'未保存' }[phase]
    if (status.dataset.state !== phase) status.dataset.state = phase
    if (status.textContent !== label) status.textContent = label
    action('retry').hidden = conflict
    action('copy').hidden = action('latest').hidden = !conflict
    if (missing) action('latest').hidden = true
    action('history').disabled = pending()
    action('export').disabled = pending()
    action('markdown').disabled = pending()
    action('history').title = pending() ? '请先保存文档再查看历史' : '历史版本'
    status.classList.toggle('kb-unsaved', dirty)
    action('save').disabled = saving || conflict || !dirty
    action('save').hidden = mode === 'read' && !dirty && !saving
    find('.kb-editor-info').hidden = mode === 'read' && !dirty && !saving
    find('.kb-read-count').textContent = dirty ? '未保存草稿' : find('.kb-count').textContent
  }
  function update() {
    if (composing) return
    const text = source.value
    let count = 0
    for (const char of text) if (/\S/u.test(char)) count++
    find('.kb-count').textContent = count.toLocaleString('zh-CN') + ' 字 · 约 ' + Math.ceil(count / 400) + ' 分钟'
    find('.kb-title h2').textContent = title.value.trim() || '无标题'
    const time = find('.kb-meta time')
    time.dateTime = new Date(doc.updatedAt).toISOString()
    time.textContent =
      '更新于 ' + new Date(doc.updatedAt).toLocaleString('zh-CN', { dateStyle: 'medium', timeStyle: 'short' })
    state()
    if (!preview.hidden && sections.draw(text, mode === 'read')) links.draw()
  }
  function input() {
    clearTimeout(timer)
    backup()
    if (composing) return
    if (!conflict) {
      warning.hidden = true
      if (changed() || saving || uncertain) queue.input()
      else {
        queue.cancel()
        if (recovered) {
          recovered = null
          panel.scan()
        }
      }
    }
    state()
    timer = setTimeout(update, 200)
  }
  function setFull(enabled) {
    full = enabled
    reader.classList.toggle('kb-full', enabled)
    const toggle = action('fullscreen')
    toggle.title = enabled ? '退出全屏' : mode === 'edit' || mode === 'split' ? '全屏编辑' : '全屏阅读'
    toggle.setAttribute('aria-label', toggle.title)
    toggle.innerHTML = icon(enabled ? 'minimize-2' : 'maximize-2', 16)
  }
  function fullscreen(enabled) {
    if (!enabled && overlay.popView('fullscreen')) return
    if (enabled && small.matches) overlay.pushView('fullscreen', () => setFull(false), signal)
    setFull(enabled)
  }
  function rememberEdit() {
    // 编辑、分屏和预览共享一个历史项，组词期间延后切回阅读，保留最后一次 input。
    overlay.pushView(
      'editor',
      () => {
        if (composing) returnAfterComposition = true
        else setMode('read')
      },
      signal,
    )
  }
  function switchMode(next) {
    if (signal.aborted || composing || (mode === next && !full)) return
    if (full && overlay.popView('fullscreen', () => switchMode(next))) return
    if (full) setFull(false)
    if (next === 'read' && overlay.popView('editor')) return
    if (next !== 'read' && small.matches) rememberEdit()
    setMode(next)
  }
  function setMode(next) {
    clearTimeout(timer)
    links.dismiss()
    mode = next
    reader.dataset.mode = mode
    const editing = mode === 'edit' || mode === 'split'
    document.body.classList.toggle('kb-editing', editing && small.matches)
    for (const key of Object.keys(modes)) action(key).setAttribute('aria-pressed', String(key === mode))
    bar.hidden = find('.kb-draft').hidden = !editing
    preview.hidden = action('outline').hidden = mode === 'edit'
    setFull(full)
    if (!editing) tools.hideFind()
    update()
    if (editing && !small.matches) source.focus({ preventScroll: true })
  }
  function warn(message) {
    warning.querySelector('span').textContent = message
    warning.hidden = false
    state()
  }
  function baseline(saved) {
    doc = saved
    sections.metadata(doc)
    missing = reconnect = false
    find('.kb-cache-stamp').textContent = ''
    original = normalize(doc.body)
    conflict = uncertain = false
    warning.hidden = true
    onSaved(doc)
    links.refresh()
  }
  function load(saved) {
    baseline(saved)
    title.value = doc.title
    source.value = original
    update()
  }
  async function finishRecovery(confirmed) {
    const row = recovered
    if (!row) return
    recovered = null
    // 恢复 A 后另写 B，保存 B 不能作为删除 A 的凭据。
    if (sameDraft(row, confirmed)) await drafts.remove(row)
    if (!signal.aborted) panel.scan()
  }
  function recover(row) {
    if (pending()) return toast('请先处理当前修改')
    recovered = row
    find('.kb-draft-info').hidden = true
    title.value = row.title
    source.value = normalize(row.body)
    conflict = row.revision !== doc.revision
    if (conflict) warn('草稿版本冲突，自动保存已暂停。')
    switchMode('edit')
    input()
    if (!conflict) toast('已恢复本地草稿')
  }
  function useServer(remote) {
    uploads.clear()
    queue.cancel()
    load(remote)
    drafts.clear()
    finishRecovery(recovered)
    state()
  }
  function replace(remote) {
    baseline(remote)
    if (!changed()) {
      drafts.clear()
      finishRecovery(remote)
      return update()
    }
    backup()
    queue.flush()
  }
  function failed(e) {
    if (e.code === 'ATTACHMENT_CONFLICT') return warn(e.message)
    if (e.status === 404) {
      missing = conflict = true
      queue.cancel()
      return warn('服务端文档已删除。可另存副本，或从离线阅读页选择其他知识库。')
    }
    if (e.status === 409) {
      conflict = true
      queue.cancel()
      warn(
        e.code === 'SCOPE_CONFLICT'
          ? '服务器身份已变化，已暂停提交。请复制内容后重新连接。'
          : '版本冲突，自动保存已暂停。',
      )
    } else if (e.message === 'PAIR') warn('配对已失效。请先复制草稿，再重新配对。')
    else warn(e instanceof TypeError ? '连接失败，当前修改尚未确认。请检查网络后重试。' : e.message)
  }
  async function submit(snapshot, auto) {
    if (navigator.onLine === false) throw new TypeError('离线')
    if (uncertain || reconnect) {
      const remote = await readLatest(request, doc)
      if (same(snapshot, remote)) return remote
      if (remote.revision !== doc.revision || !same(doc, remote))
        throw Object.assign(new Error('版本冲突'), { status: 409, code: 'REVISION_CONFLICT' })
    }
    return request('documents/save', { ...ref(doc), ...scope, ...snapshot, auto })
  }
  async function save(auto) {
    if (signal.aborted || saving || composing || conflict || reader.inert || (!changed() && !uncertain)) return
    const snapshot = content(doc, title.value, source.value)
    try {
      validate(snapshot)
    } catch (e) {
      return warn(e.message)
    }
    saving = true
    warning.hidden = true
    state()
    try {
      const saved = await submit(snapshot, auto)
      if (signal.aborted) return
      if (!same(snapshot, saved) || saved.id !== doc.id) throw new Error('保存结果不一致，请核对后重试。')
      baseline(saved)
      finishRecovery(snapshot)
      // 回包只能确认发送时的快照，后续输入仍以新 revision 保留。
      if (!changed() && !composing) {
        drafts.clear()
        queue.cancel()
      } else {
        backup()
      }
      update()
    } catch (e) {
      if (signal.aborted) return
      uncertain = !e.status || e.status >= 500
      if (e instanceof TypeError || e.network) {
        reconnect = true
        backup()
      }
      failed(e)
    } finally {
      saving = false
      if (!signal.aborted) state()
    }
  }
  async function exclusive(operation) {
    if (saving || composing || signal.aborted) return
    queue.cancel()
    saving = true
    bar.inert = find('.kb-draft').inert = true
    state()
    try {
      await operation()
    } finally {
      saving = false
      if (!signal.aborted) {
        bar.inert = find('.kb-draft').inert = false
        state()
      }
    }
  }
  async function restore(version) {
    if (pending()) throw new Error('请先处理当前修改')
    await exclusive(async () => {
      const saved = await request('documents/restore-version', { ...ref(doc), ...scope, version })
      if (signal.aborted) return
      load(saved)
      panel.scan()
      if (overlay.dialog.open) overlay.close()
      toast('已恢复为版本 ' + saved.revision)
    })
  }
  async function copy() {
    if (!conflict || saving) return
    if (uploads.pending()) return toast('请等待上传完成或取消上传')
    const local = content(doc, title.value, source.value)
    const snapshot = { ...local, title: copyTitle(local.title) }
    try {
      validate(snapshot)
      await exclusive(async () => {
        const result = await request('documents/create', {
          requestId: drafts.copyKey,
          ...scope,
          ...snapshot,
          bookId: doc.bookId,
          parentId: doc.parentId,
        })
        if (signal.aborted) return
        if (!same(snapshot, result)) throw new Error('副本保存结果不一致。')
        await finishRecovery(local)
        await drafts.clear()
        if (signal.aborted) return
        conflict = uncertain = false
        source.value = original
        title.value = doc.title
        location.hash = '#knowledge/' + result.bookId + '/' + result.id
      })
    } catch (e) {
      if (!signal.aborted) warn('另存副本失败，请核对目录和网络后重试。' + (e instanceof TypeError ? '' : e.message))
    }
  }

  const writerEditor = {
    bar, source, title, reader, signal, request, overlay, visit, pending, refreshTags,
    current: () => doc,
    composing: () => composing,
    save: () => queue.flush(),
    edit: () => {
      if (mode !== 'edit' && mode !== 'split') switchMode('edit')
    },
  }
  const writer = bindWriter(writerEditor)
  bindFormat(bar, source, signal, () => composing)
  const tools = bindEditorTools(writerEditor, () => fullscreen(!full), (run) => {
    const ready = () => {
      if (signal.aborted || composing || bar.inert) return
      writerEditor.edit()
      run()
    }
    if (full && mode !== 'edit' && mode !== 'split' && overlay.popView('fullscreen', ready)) return
    ready()
  })
  bindSlash({
    ...writerEditor,
    openTemplates: tools.openTemplates,
    currentDate: tools.currentDate,
    async openAI() {
      await queue.flush()
      if (signal.aborted) return
      if (pending()) return toast('请先完成保存，再打开 AI 助手')
      action('ai').click()
    },
  })
  fitKeyboard(reader, source, signal, () => composing)
  find('.kb-draft').addEventListener(
    'compositionstart',
    () => {
      composing = true
      queue.cancel()
      clearTimeout(timer)
    },
    { signal },
  )
  find('.kb-draft').addEventListener(
    'compositionend',
    () => {
      composing = false
      if (small.matches && mode === 'split') switchMode('edit')
      input()
      if (returnAfterComposition) {
        returnAfterComposition = false
        setTimeout(() => switchMode('read'), 0)
      }
    },
    { signal },
  )
  // 先完成按钮操作再切换焦点，避免键盘提前收起导致点击落空。
  find('.kb-editor-bar').addEventListener(
    'pointerdown',
    (event) => {
      if (event.target.closest('button') && find('.kb-draft').contains(document.activeElement)) event.preventDefault()
    },
    { signal },
  )
  find('.kb-draft').addEventListener('input', input, { signal })
  reader.addEventListener(
    'click',
    (e) => {
      const key = e.target.closest('[data-editor]')?.dataset.editor
      if (!key || composing || bar.inert) return
      if (key === 'save' || key === 'retry') queue.flush()
      else if (key === 'tools') tools.show()
      else if (key === 'ai') {
        if (full && overlay.popView('fullscreen', () => { if (!signal.aborted) writer() })) return
        if (full) setFull(false)
        writer()
      }
      else if (key === 'source-copy') {
        copySource(source.value, false).then((ok) => {
          if (ok && !signal.aborted) toast('已复制 Markdown 源码')
        })
      } else if (key === 'markdown' && !pending()) visit('export/' + doc.id)
      else if (key === 'export' && !pending()) {
        const button = action('export')
        button.disabled = true
        downloadPortable({ scope: 'single', id: doc.id }, doc.title, signal)
          .catch((e) => {
            if (!signal.aborted) toast(e.message === 'PAIR' ? '请重新配对' : e.message)
          })
          .finally(() => {
            button.disabled = pending()
          })
      } else if (key === 'drafts') panel.inspect()
      else if (key === 'latest' && !saving) panel.latest()
      else if (key === 'copy') copy()
      else if (key === 'history' && !pending()) showHistory({ overlay, request, doc, restore, signal })
      else if (key === 'fullscreen') fullscreen(!full)
      else if (key === 'outline') sections.show()
      else if (Object.hasOwn(modes, key)) switchMode(key)
    },
    { signal },
  )
  small.addEventListener(
    'change',
    () => {
      document.body.classList.toggle('kb-editing', small.matches && (mode === 'edit' || mode === 'split'))
      if (small.matches && mode === 'split') switchMode('edit')
      if (!small.matches || overlay.drawer || overlay.dialog.open) return
      if (mode !== 'read') rememberEdit()
      if (full) overlay.pushView('fullscreen', () => setFull(false), signal)
    },
    { signal },
  )
  window.addEventListener(
    'keydown',
    (e) => {
      if (overlay.drawer || document.querySelector('dialog[open]')) return
      if (tools.shortcut(e)) return
      if (e.key === 'Escape' && full && !e.isComposing && e.keyCode !== 229) return fullscreen(false)
      if (!(e.ctrlKey || e.metaKey) || e.altKey) return
      const key = e.key.toLowerCase()
      if (key === 'k' && e.target === title) {
        e.preventDefault()
        e.stopPropagation()
      }
      if (key !== 's' || (mode === 'read' && !pending())) return
      e.preventDefault()
      e.stopPropagation()
      if (!e.isComposing && !e.repeat && e.keyCode !== 229) queue.flush()
    },
    { signal, capture: true },
  )
  window.addEventListener(
    'beforeunload',
    (event) => {
      if (!pending()) return
      event.preventDefault()
      event.returnValue = true
    },
    { signal },
  )
  const background = () => {
    if (pending() && !bar.inert) backup()
  }
  document.addEventListener(
    'visibilitychange',
    () => {
      if (document.hidden) background()
    },
    { signal },
  )
  window.addEventListener('pagehide', background, { signal })
  window.addEventListener(
    'offline',
    () => {
      reconnect = true
      background()
      state()
    },
    { signal },
  )
  window.addEventListener(
    'online',
    () => {
      state()
      if (reconnect && !conflict && !composing && !uploads.pending() && (changed() || uncertain)) queue.flush(true)
      else if (!changed() && !uncertain && !root.classList.contains('kb-cached')) {
        reconnect = false
        state()
      }
    },
    { signal },
  )
  switchMode('read')
  panel.scan()
  return {
    pending,
    answerTarget() {
      const snapshot = { doc, title: title.value, body: source.value, start: source.selectionStart, end: source.selectionEnd }
      const kind = mode === 'read' ? 'append' : 'insert'
      return async (result, close) => {
        const position = kind === 'append' ? '文档末尾' : '打开助手时的光标处'
        if (!confirm('将回答写入「' + doc.title + '」的' + position + '并保存？')) return
        await checkOriginal(writerEditor, snapshot)
        close(() => prepareChange(writerEditor, { ...snapshot, result }, kind))
      }
    },
    locateText(q) {
      if (composing) return
      if (mode !== 'read') switchMode('read')
      sections.locate(q)
    },
    canLeave() {
      if (saving || composing) {
        toast(saving ? '正在保存，请稍后再试' : '请先完成输入')
        return false
      }
      if (!pending()) return true
      if (drafts.busy) {
        toast('正在写入本地草稿，请稍后再试')
        return false
      }
      const cancel = uploads.pending() ? '离开将取消未完成的附件上传。' : ''
      if (cancel && !changed() && !conflict && !uncertain) return confirm(cancel + '确定离开？')
      const leave = confirm(
        cancel +
          (find('.kb-storage-error').hidden
            ? '尚未保存到服务器。保留本地草稿并离开？'
            : '本地存储不可用，离开将丢失未保存内容。确定离开？'),
      )
      if (leave && !conflict && !uploads.pending()) drafts.enqueueOffline()
      return leave
    },
    close() {
      clearTimeout(timer)
      controller.abort()
      overlay.discardViews()
      document.body.classList.remove('kb-editing')
      reader.classList.remove('kb-full')
      delete reader.dataset.mode
      reader.replaceChildren()
    },
  }
}
