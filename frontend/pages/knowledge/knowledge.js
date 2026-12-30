import { api, knowledgeScope } from '../../shared/api.js'
import { bindNetwork, offlinePage, cacheDialog, disconnected, rememberPage } from './offline.js'
import { hasCache, readCache } from './offline-store.js'
import { useOfflineImages } from './viewer.js'
import { esc, icon, btn } from '../../shared/ui.js'
import { error, toast } from '../../app/dialog.js'
import { shelf } from './shelf.js'
import { home, docTools, quickCreate } from './home.js'
import { compactScreen, mobileNav, moreMenu, quickMenu, starControl, syncStar } from './mobile.js'
import { discovery } from './discovery.js'
import { daily } from './daily.js'
import { attachmentManager } from './manager.js'
import { Directory, button, preference, remember, ref, query } from './tree.js'
import { form, bookForm, nodeForm, nodeMenu, movePicker } from './forms.js'
import { workspace, breadcrumbs, renderIntro } from './workspace.js'
import { openRelated } from '../links/entries.js'
import { bindGestures, treeFocus } from './gestures.js'
import { treeView } from './tree-view.js'
import { bindPanels, navPicker, markDeleted, showUndo } from './workspace-ux.js'
import { layers } from './layers.js'
import { aiSettings } from './ai.js'
import { s } from '../../shared/state.js'

// 跨文档定位只传递一次，不把搜索词写入地址或浏览器历史。
let nextMatch

export function openKnowledge(view, top, [route, docId, source]) {
  const controller = new AbortController()
  const { signal } = controller
  // 新建是一次性动作，弹窗历史和关闭后的刷新都应落在时间线。
  let quick = route === 'notes' && docId === 'new'
  if (quick) {
    history.replaceState(null, '', '#knowledge/notes')
    docId = ''
  }
  const routeHash = location.hash
  let editor, personal, qa
  async function assistant(panel = false) {
    if (!s.local) throw new Error('仅日序本机可使用知识助手')
    const seq = loading
    const { mountQA } = await import('./qa.js')
    if (seq !== loading || signal.aborted) return
    if (panel && (!editor || editor.pending())) return toast('请先保存文档，再打开知识助手')
    qa?.close()
    qa = mountQA({
      root,
      request,
      overlay,
      signal,
      problem,
      openResult,
      doc: panel ? doc : null,
      insert: panel ? editor.answerTarget() : null,
    })
    return qa.ready
  }
  const match = docId && nextMatch?.id === docId ? nextMatch.q : ''
  nextMatch = null
  async function request(path, body, operation) {
    // 弱网下不能让保存锁无限期阻止切换文档。超时不代表服务端一定未提交。
    const attempt = new AbortController()
    const cancel = () => attempt.abort()
    if (signal.aborted) cancel()
    else signal.addEventListener('abort', cancel, { once: true })
    if (operation?.aborted) cancel()
    else operation?.addEventListener('abort', cancel, { once: true })
    const timeout = setTimeout(
      cancel,
      /^(backups|import|portable)/.test(path) ? 1200000 : path === 'search/rebuild' ? 120000 : 30000,
    )
    try {
      return await api('knowledge/' + path, body, undefined, attempt.signal)
    } catch (e) {
      if (attempt.signal.aborted && !signal.aborted && !operation?.aborted)
        throw Object.assign(new Error('请求超时，请核对结果后重试。'), { network: true })
      throw e
    } finally {
      clearTimeout(timeout)
      signal.removeEventListener('abort', cancel)
      operation?.removeEventListener('abort', cancel)
    }
  }
  const deleted = route === 'deleted'
  const managing = route === 'attachments'
  const notebook = route === 'notes'
  const lazy = (load, name) => async (options) => {
    const seq = loading
    const module = await load()
    if (seq === loading && !options.signal.aborted) return module[name](options)
  }
  const tools = new Map([
    ['graph', ['知识图谱', lazy(() => import('./graph.js'), 'graphPage')]],
    ['stats', ['知识统计', lazy(() => import('./knowledge-stats.js'), 'statsPage')]],
    ['templates', ['模板中心', lazy(() => import('./templates.js'), 'templatesPage')]],
    ['offline', ['离线阅读', offlinePage]],
    ['recycle', ['回收站', lazy(() => import('./recycle.js'), 'recycle')]],
    ['import', ['导入 Markdown', lazy(() => import('./import.js'), 'importPage')]],
    ['export', ['导出 Markdown', lazy(() => import('./portable.js'), 'portable')]],
    ['backups', ['备份与恢复', lazy(() => import('./backups.js'), 'backups')]],
    ['ai', ['AI 设置', aiSettings()]],
    ['qa', ['AI 知识助手', () => assistant()]],
  ])
  const tool = tools.get(route)
  const bookId = deleted || managing || notebook || tool ? '' : route
  const mobile = matchMedia(compactScreen)
  const system = matchMedia('(prefers-color-scheme: dark)')
  let localDark = preference('dark')
  function effectiveDark() {
    if (typeof localDark === 'boolean') return localDark
    const theme = document.documentElement.dataset.theme
    return theme ? theme === 'dark' : system.matches
  }
  let dark = effectiveDark()
  let books = [],
    book,
    tree,
    doc,
    busy = false,
    submit,
    loading = 0
  document.body.classList.add('kb-page')
  document.body.classList.toggle('kb-compact', preference('density', 'comfortable') === 'compact')
  view.innerHTML = `<div class="kb"><div class="kb-content">${bookId ? workspace() : ''}</div><dialog aria-label="知识库操作"></dialog></div>`
  const root = view.firstElementChild
  const find = (selector) => root.querySelector(selector)
  const overlay = layers(root, signal)
  const manager = managing && attachmentManager(root, request, overlay, signal, problem, docId)
  const { dialog } = overlay
  const work = find('.kb-work')
  const treeBox = find('.kb-tree')
  const directoryView = treeBox && treeView(treeBox, signal)
  const network = bindNetwork({
    root,
    signal,
    request,
    docId,
    refresh: () => {
      if (route === 'offline' && !dialog.open && !signal.aborted) refresh()
    },
  })
  const visit = (path = '', movedCurrent = false) =>
    overlay.close(true, () => {
      const hash = '#knowledge' + (path ? '/' + path : '')
      // 删除当前文档时目标就是本库，直接替换位置以触发路由更新。
      if (movedCurrent && path === bookId) return location.replace(hash)
      // 当前文档已离开原库，浏览器返回时应打开原库首页。
      if (movedCurrent) history.replaceState(null, '', '#knowledge/' + bookId)
      if (hash === location.hash) locate()
      else location.hash = hash
    })
  function openResult(item, q) {
    if (item.kind === 'note') {
      if (notebook && docId === item.id) return overlay.close(true, () => refresh())
      return visit('notes/' + item.id)
    }
    if (item.kind === 'book') return visit(item.id)
    if (item.kind === 'tag') return search(item.id)
    if (item.id === doc?.id) return overlay.close(true, () => editor?.locateText(q))
    nextMatch = { id: item.id, q }
    visit(item.bookId + '/' + item.id)
  }
  const { search, tags } = discovery({
    root,
    overlay,
    request,
    signal,
    problem,
    openResult,
    refresh: () => personal?.refresh().catch(problem),
  })
  const journal = daily({ overlay, request, signal, visit, search, problem })
  let favorite
  // 仅更新配色和切换按钮，不重建标题栏或打断编辑器输入。
  function syncTheme() {
    dark = effectiveDark()
    document.body.classList.toggle('kb-dark', dark)
    const toggle = top.querySelector('[data-kb=theme]')
    if (!toggle) return
    toggle.title = dark ? '切换浅色主题' : '切换深色主题'
    toggle.setAttribute('aria-label', toggle.title)
    toggle.innerHTML = icon(dark ? 'sun' : 'moon', 17)
  }
  window.addEventListener('daybook:appearance', syncTheme, { signal })
  if (!document.documentElement.dataset.theme) system.addEventListener('change', syncTheme, { signal })
  window.addEventListener('storage', e => {
    if (e.key !== 'daybook.kb.dark' && e.key !== null) return
    localDark = preference('dark')
    syncTheme()
  }, { signal })
  function onFavorite(active) {
    favorite = active
    syncStar(top.querySelector('[data-kb=mobile-star]'), active)
  }
  function heading() {
    document.body.classList.toggle('kb-dark', dark)
    const subpage = bookId || managing || notebook || tool || deleted
    const name =
      tool?.[0] || (notebook ? '快速笔记' : managing ? '附件管理' : deleted ? '已删除' : book?.name || '知识库')
    const compact = mobile.matches
    const cached = root.classList.contains('kb-cached')
    top.innerHTML = `${compact && subpage ? '' : btn('menu', icon('menu'), 'mobile', '打开导航')}
      ${subpage ? button('shelf', 'arrow-left', '返回知识库首页') : ''}
      <h1>${esc((compact && doc?.title) || name)}</h1>
      <button type="button" data-kb="search" aria-label="搜索知识库" aria-keyshortcuts="Control+k">
        ${icon('search', 17)}<span>搜索知识库</span><kbd>Ctrl K</kbd></button>
      ${compact && doc ? (cached ? '' : starControl(favorite)) : button('refresh', 'refresh-cw', '刷新知识库')}
      ${button('theme', dark ? 'sun' : 'moon', dark ? '切换浅色主题' : '切换深色主题')}
      ${compact ? button('mobile-more', 'ellipsis', '更多操作') : ''}`
    document.title = (tool ? tool[0] : notebook ? '快速笔记' : doc?.title || book?.name || '知识库') + ' · 日序'
  }
  const sidebar = work && bindPanels(work, mobile, signal, !!docId)
  function locate() {
    if (doc && !root.classList.contains('kb-cached')) directoryView?.reveal(doc.id)
  }
  function drawTree(focusId) {
    directoryView.draw(tree, doc?.id, focusId)
  }
  function setReady(ready) {
    if (!work) return
    find('.kb-reader').inert = !ready
    for (const control of work.querySelectorAll('.kb-tools [data-kb^=new-], [data-kb=locate]')) {
      control.disabled = !ready
    }
  }
  function problem(e) {
    if (signal.aborted || e.name === 'AbortError') return
    if (e.message === 'PAIR') return overlay.close(true, () => error(e))
    const message = e instanceof TypeError ? '连接失败，请检查网络后重试' : e.message
    if (dialog.open && dialog.querySelector('output')) dialog.querySelector('output').textContent = message
    else toast(message)
  }

  let toolPage
  async function refresh(focusId) {
    if (editor && !editor.canLeave()) return
    qa?.close()
    editor?.close()
    editor = null
    personal = null
    const seq = ++loading
    const content = bookId ? find('.kb-reader') : find('.kb-content')
    root.setAttribute('aria-busy', 'true')
    setReady(false)
    if (!content.firstElementChild)
      content.innerHTML = '<div class="kb-status kb-loading" role="status">正在读取知识库…</div>'
    try {
      if (!knowledgeScope() && !docId) await request('scope')
      if (seq !== loading) return
      // 仅有本机副本时预热阅读依赖，以便本页断网后仍能打开缓存。
      if (seq === 1 && !bookId && knowledgeScope() && navigator.onLine) {
        hasCache(knowledgeScope())
          .then((found) => {
            if (found && !signal.aborted) return import('./editor.js')
          })
          .catch(() => {})
      }
      if (['graph', 'stats', 'backups', 'import', 'export'].includes(route)) {
        toolPage?.abort()
        toolPage = new AbortController()
        const current = toolPage
        signal.addEventListener('abort', () => current.abort(), { once: true, signal: current.signal })
        return await tool[1]({
          root,
          request: (path, body, operation = current.signal) => request(path, body, operation),
          overlay,
          problem,
          visit,
          signal: current.signal,
          mode: docId,
          id: route === 'graph' || route === 'stats' ? source : docId,
        })
      }
      if (tool) return await tool[1]({ root, request, overlay, signal, problem, visit, id: docId })
      if (managing) return await manager.refresh()
      if (!bookId) {
        const result = await request(deleted ? 'books?deleted=1' : 'books')
        if (seq !== loading) return
        books = result
        if (notebook) {
          const { notes } = await import('./notes.js')
          if (seq !== loading) return
          const capture = quick
          quick = false
          return await notes({
            root,
            overlay,
            request,
            signal,
            problem,
            visit,
            quick: capture,
            id: docId,
          })
        }
        if (deleted) content.innerHTML = shelf(books, true)
        else {
          personal = home({ root, request, overlay, signal, problem, visit, search, tags, books })
          await personal.refresh()
        }
        return
      }
      const directory = new Directory(bookId, request)
      let info, current, cached
      const local = source === 'local' && seq === 1 && docId
      if (local && !knowledgeScope()) await request('scope')
      try {
        if (local || (docId && navigator.onLine === false && knowledgeScope()))
          cached = await readCache(knowledgeScope(), docId)
        if (!cached) {
          ;[info, current] = await Promise.all([
            request(query('book', { id: bookId })),
            docId ? request(query('document', { id: docId })) : null,
            directory.branch(''),
          ])
          if (seq !== loading) return
          if (current && current.bookId !== bookId)
            return location.replace('#knowledge/' + current.bookId + '/' + current.id)
          if (current) await directory.reveal(current)
        }
      } catch (e) {
        if (!docId || !disconnected(e) || !knowledgeScope()) throw e
        cached = await readCache(knowledgeScope(), docId)
        if (!cached) throw e
      }
      if (seq !== loading) return
      root.classList.toggle('kb-cached', !!cached)
      useOfflineImages(root, cached)
      if (cached) {
        current = cached.doc
        info = cached.book
        if (current.bookId !== bookId)
          return location.replace('#knowledge/' + current.bookId + '/' + current.id + '/local')
      }
      book = info
      tree = directory
      doc = current
      heading()
      if (cached) treeBox.replaceChildren()
      else drawTree(focusId)
      breadcrumbs(root, book, tree, doc)
      find('[data-kb=ask]').hidden = !doc || !s.local || !!cached
      find('[data-kb=graph-here]').hidden = !!cached
      if (doc) {
        const { openEditor } = await import('./editor.js')
        if (seq !== loading) return
        editor = openEditor(
          root,
          doc,
          request,
          overlay,
          (saved) => {
            const renamed = doc.title !== saved.title
            doc = saved
            rememberPage(root, saved, book, signal)
            const node = tree.nodes.get(saved.id)
            if (node) Object.assign(node, { title: saved.title, updatedAt: saved.updatedAt, revision: saved.revision })
            if (renamed) {
              heading()
              if (!cached) drawTree()
              breadcrumbs(root, book, tree, doc)
            }
          },
          visit,
          async (saved) => {
            const current = tree
            await current.branch(saved.parentId)
            if (!signal.aborted && current === tree) drawTree()
          },
          () => personal?.refresh().catch(problem),
        )
        if (!cached) {
          personal = docTools({ root, request, signal, problem, tags, doc, onFavorite })
          personal.refresh().catch(problem)
          rememberPage(root, doc, book, signal)
        } else {
          find('.kb-cache-stamp').textContent = '本机缓存 · ' + new Date(cached.cachedAt).toLocaleString('zh-CN')
        }
        if (match && seq === 1) editor.locateText(match)
        if (!cached && seq === 1 && history.state?.qaPanel === doc.id) assistant(true).catch(problem)
      } else renderIntro(root, book, tree)
      setReady(true)
      if (!focusId) locate()
      if (!cached)
        showUndo(root, bookId, signal, (change, dismiss) =>
          write(
            () => request('nodes/restore', change),
            () => {
              dismiss()
              toast('已撤销移到回收站')
              refresh(change.id)
            },
          ),
        )
    } catch (e) {
      if (signal.aborted || seq !== loading) return
      if (e.message === 'PAIR') return problem(e)
      if (disconnected(e) && !tool && !docId && knowledgeScope()) {
        if (work) return location.replace('#knowledge/offline')
        return offlinePage({ root, request, signal, overlay, visit }).catch(problem)
      }
      if (treeBox) treeBox.replaceChildren()
      if (work) {
        find('.kb-crumbs').replaceChildren()
        find('[data-kb=locate]').hidden = true
        if (overlay.drawer) overlay.close(true)
      }
      tree = null
      content.inert = false
      content.innerHTML = `<div class="kb-status" role="alert">${icon('circle-help', 28)}
        <b>无法读取${docId ? '文档' : '知识库'}</b>
        <small>${esc(e instanceof TypeError ? '请检查网络连接' : e.message)}</small>
        ${button('refresh', 'refresh-cw', '重试', '', true, 'line')}
        ${knowledgeScope() ? button('offline', 'book-open', '离线阅读', '', true) : ''}
        ${bookId ? button('back', 'arrow-left', docId ? '返回库首页' : '返回知识库列表', '', true) : ''}
      </div>`
    } finally {
      if (seq === loading) root.setAttribute('aria-busy', 'false')
      if (seq === loading) network()
    }
  }

  async function write(send, done) {
    if (busy) return
    if (editor?.pending()) return problem(new Error('请先保存当前文档，再修改目录'))
    busy = true
    if (work) find('.kb-reader').inert = true
    dialog.inert = true
    const output = dialog.querySelector('output')
    if (output) output.textContent = '正在保存…'
    try {
      const result = await send()
      if (!signal.aborted) overlay.close(false, () => done(result))
    } catch (e) {
      if (signal.aborted) return
      if (e.status === 409 || e.status === 404 || e instanceof TypeError || !dialog.open) {
        overlay.close(false, () => {
          problem(e)
          refresh()
        })
      } else problem(e)
    } finally {
      busy = false
      if (work && root.ariaBusy !== 'true') find('.kb-reader').inert = false
      dialog.inert = false
    }
  }

  function edit(html, save) {
    submit = save
    overlay.show(html)
  }
  function menu(id, x, y) {
    const node = tree?.nodes.get(id)
    if (!node || busy || dialog.open || root.ariaBusy === 'true') return
    treeFocus(treeBox, id)
    overlay.show(nodeMenu(node), true)
    const star = dialog.querySelector('[data-kb=favorite-node]')
    if (star) {
      request(query('personal', { id }))
        .then((state) => {
          if (star.isConnected) syncStar(star, state.favorite)
        })
        .catch((e) => {
          if (star.isConnected) problem(e)
        })
    }
    const siblings = tree.levels.get(node.parentId).nodes
    find('[data-kb=up]').disabled = siblings[0].id === id
    find('[data-kb=down]').disabled = siblings.at(-1).id === id
    if (!mobile.matches) {
      dialog.style.left = Math.max(8, Math.min(x, innerWidth - dialog.offsetWidth - 8)) + 'px'
      dialog.style.top = Math.max(8, Math.min(y, innerHeight - dialog.offsetHeight - 8)) + 'px'
    }
  }
  function move(node, target, level) {
    const destination = target.bookId || bookId
    write(
      () => tree.move(node, target, level),
      () => {
        const expanded = destination === bookId ? tree : new Directory(destination, request)
        for (const ancestor of target.ancestors || []) expanded.expanded.add(ancestor)
        if (target.parentId) expanded.expanded.add(target.parentId)
        expanded.persist()
        if (destination !== bookId) {
          toast('「' + node.title + '」已移动到目标知识库')
          const movedCurrent = tree.contains(node.id, doc)
          const selected = movedCurrent ? doc.id : node.kind === 'document' ? node.id : ''
          visit(destination + (selected ? '/' + selected : ''), movedCurrent)
        } else {
          const parent = tree.nodes.get(target.parentId)
          toast(
            node.parentId === target.parentId
              ? '已调整顺序'
              : '「' + node.title + '」已移至' + (parent?.title || '根目录'),
          )
          refresh(node.id)
        }
      },
    )
  }
  function drop(id, targetId, position) {
    if (!tree || busy || dialog.open || root.ariaBusy === 'true') return
    const node = tree.nodes.get(id)
    const target = tree.nodes.get(targetId)
    if (!node || (targetId && !target)) return
    move(node, tree.destination(node, target, position))
  }

  async function action(key, id, control) {
    if (busy) return
    if (key === 'cache' && doc) {
      if (editor?.pending()) return problem(new Error('请先保存修改再更新离线阅读。'))
      return cacheDialog({ root, doc, book, overlay, signal })
    }
    if (tools.has(key)) return visit(key + (id ? '/' + id : ''))
    if (editor?.pending() && ['new-doc', 'new-folder', 'rename', 'move', 'up', 'down', 'copy-node'].includes(key)) {
      return overlay.close(true, () => toast('请先保存当前文档，再修改目录'))
    }
    const selected = books.find((b) => b.id === id)
    const node = tree?.nodes.get(id)
    switch (key) {
      case 'book-switch':
      case 'nav-favorites':
      case 'nav-recent':
        return navPicker(key, { overlay, request, visit, bookId, problem })
      case 'nav-tags':
        return tags()
      case 'links': {
        if (!doc || root.classList.contains('kb-cached')) return toast('请联网重新打开文档')
        if (editor?.pending()) return toast('请先保存当前文档')
        const target = doc
        if (!knowledgeScope()) await request('scope')
        const owner = knowledgeScope()
        if (!owner || signal.aborted || target !== doc) return
        return openRelated(control,{kind:'document',instance:s.instance,knowledgeInstance:owner.instanceId,
          id:String(doc.id),version:doc.revision},()=>!signal.aborted && owner===knowledgeScope() && target===doc)
      }
      case 'graph-here':
        return visit('graph/' + (doc ? 'document/' + doc.id : 'book/' + bookId))
      case 'graph-node':
        if (node) return visit('graph/' + node.kind + '/' + node.id)
        return
      case 'archive-book':
        if (!selected) return
        return edit(
          form(
            selected.archived ? '取消归档' : '归档知识库',
            '<p>「' +
              esc(selected.name) +
              '」将移到' +
              (selected.archived ? '常用列表' : '首页的已归档分组') +
              '，仍可打开、搜索和编辑。</p>',
            selected.archived ? '取消归档' : '归档',
          ),
          () =>
            write(
              () => request('books/archive', { ...ref(selected), archived: !selected.archived }),
              () => refresh(),
            ),
        )
      case 'ask':
        if (!find('.kb-qa')) return assistant(true)
        return
      case 'mobile-home':
        return visit()
      case 'mobile-notes':
        return visit('notes')
      case 'mobile-offline':
        return visit('offline')
      case 'mobile-add':
        return overlay.show(quickMenu(!!tree, !!books.length), true)
      case 'mobile-document':
        return quickCreate({ books, overlay, request, visit, problem }, false)
      case 'mobile-more':
        return overlay.show(moreMenu(doc, root.classList.contains('kb-cached')), true)
      case 'mobile-star':
        return find('[data-personal=favorite]')?.click()
      case 'mobile-refresh':
        return overlay.close(true, () => refresh())
      case 'capture':
        if (notebook) return find('[data-note=new]')?.click()
        return visit('notes/new')
      case 'notes':
        return visit('notes')
      case 'daily':
        return journal.show(id)
      case 'today':
        return journal.open()
      case 'search':
        return search()
      case 'shelf':
        return visit()
      case 'deleted':
        return visit('deleted')
      case 'attachments':
        return visit('attachments')
      case 'open-book':
        return visit(id)
      case 'back':
        return visit(docId ? bookId : '')
      case 'refresh':
        return refresh()
      case 'theme':
        localDark = !dark
        remember('dark', localDark)
        syncTheme()
        top.querySelector('[data-kb=theme]')?.focus({ preventScroll: true })
        return
      case 'cancel':
      case 'dismiss':
        return overlay.close()
      case 'new-book':
      case 'edit-book':
        return edit(bookForm(selected), (data) =>
          write(
            () => request('books/save', { ...data, ...(selected ? ref(selected) : {}) }),
            (result) => (selected ? refresh() : visit(result.id)),
          ),
        )
      case 'delete-book':
        return edit(
          form(
            '删除知识库',
            `<p>将「${esc(selected.name)}」移到回收站？库内目录和文档将一并隐藏，可从回收站恢复。</p>`,
            '移到回收站',
            true,
          ),
          () =>
            write(
              () => request('books/delete', ref(selected)),
              () => {
                toast('知识库已移到回收站')
                refresh()
              },
            ),
        )
      case 'restore-book':
        return write(
          () => request('books/restore', ref(selected)),
          () => {
            toast('知识库已恢复')
            refresh()
          },
        )
      case 'left':
      case 'right':
        return sidebar(key, !work.classList.contains('kb-no-' + key))
      case 'drawer':
        overlay.showDrawer()
        return locate()
    }
    if (!tree) return
    switch (key) {
      case 'index-page':
        renderIntro(root, book, tree, Number(id))
        find('.kb-index [data-kb=visit]')?.focus({ preventScroll: true })
        return
      case 'locate': {
        const current = tree
        await current.reveal(doc)
        if (current !== tree || signal.aborted) return
        if (mobile.matches) overlay.showDrawer()
        else sidebar('left', false)
        drawTree(doc.id)
        return
      }
      case 'select':
      case 'visit':
        if (node.kind === 'document') return visit(bookId + '/' + id)
        if (key === 'visit') {
          if (mobile.matches) overlay.showDrawer()
          else sidebar('left', false)
        }
        if (key !== 'visit' || !tree.expanded.has(id)) {
          const current = tree
          if (control.getAttribute('aria-busy') === 'true') return
          control.setAttribute('aria-busy', 'true')
          try {
            await current.toggle(id)
          } finally {
            control.removeAttribute('aria-busy')
          }
          if (current !== tree || signal.aborted) return
        }
        drawTree(id)
        return
      case 'new-doc':
      case 'new-folder': {
        const folder = key === 'new-folder'
        return edit(nodeForm(folder ? '新建目录' : '新建文档', '', node?.title || book.name + ' / 根目录'), (data) =>
          write(
            () => request(folder ? 'folders/create' : 'documents/create', { bookId, parentId: id, title: data.title }),
            (result) => {
              if (id) tree.expanded.add(id)
              tree.persist()
              if (!folder) visit(bookId + '/' + result.id)
              else {
                toast('目录已创建')
                refresh(result.id)
              }
            },
          ),
        )
      }
      case 'more': {
        if (dialog.contains(control)) return overlay.close(false, () => menu(id, 0, 0))
        const rect = control.getBoundingClientRect()
        return menu(id, rect.left, rect.bottom)
      }
      case 'favorite-node': {
        control.disabled = true
        const enabled = control.getAttribute('aria-pressed') !== 'true'
        try {
          await request('favorites/set', { id, kind: 'document', enabled })
          if (control.isConnected) syncStar(control, enabled)
          if (id === doc?.id) await personal?.refresh()
          if (control.isConnected) overlay.close(false, () => toast(enabled ? '已收藏' : '已取消收藏'))
        } finally {
          control.disabled = false
        }
        return
      }
      case 'copy-node': {
        const treeRevision = tree.levels.get(node.parentId).treeRevision
        const name = Array.from(node.title).slice(0, 196).join('') + '（副本）'
        const hint = node.kind === 'folder' ? '复制当前目录及未删除的子内容到同级' : '将已保存的正文和标签复制到同级'
        return edit(nodeForm('创建副本', name, '', hint), (data) =>
          write(
            () => request('nodes/copy', { ...ref(node), treeRevision, title: data.title }),
            (result) => {
              toast('已创建副本')
              refresh(result.id)
            },
          ),
        )
      }
      case 'rename':
        return edit(nodeForm('重命名', node.title), (data) =>
          write(
            () => request('nodes/rename', { ...ref(node), title: data.title }),
            () => refresh(id),
          ),
        )
      case 'delete-node':
        if (editor?.pending()) return problem(new Error('请先保存当前文档'))
        return edit(
          form(
            '移到回收站',
            `<p>${node.kind === 'folder' ? '目录' : '文档'}「${esc(node.title)}」${node.kind === 'folder' ? '及全部未删除的子目录和文档' : ''}将移到回收站，可从回收站恢复。</p>`,
            '移到回收站',
            true,
          ),
          () =>
            write(
              () => request('nodes/delete', ref(node)),
              (removed) => {
                markDeleted(removed)
                if (tree.contains(node.id, doc)) visit(bookId, true)
                else overlay.close(true, () => refresh())
              },
            ),
        )
      case 'up':
      case 'down': {
        const siblings = tree.levels.get(node.parentId).nodes
        const index = siblings.findIndex((n) => n.id === id)
        const beforeId = siblings[index + (key === 'up' ? -1 : 2)]?.id || ''
        return move(node, { parentId: node.parentId, beforeId })
      }
      case 'move': {
        overlay.show('<div role="status">正在加载可选位置…</div>')
        const placeholder = dialog.firstElementChild
        try {
          const choices = await request('books')
          if (placeholder.isConnected)
            await movePicker(dialog, choices, node, request, (target, level) => move(node, target, level), problem)
        } catch (e) {
          if (!placeholder.isConnected) return
          if (e.message === 'PAIR') return problem(e)
          if (dialog.open)
            overlay.show(
              `<p>无法获取目标知识库</p>${button('move', 'refresh-cw', '重试', id, true)}${button('cancel', 'x', '取消', '', true)}`,
            )
        }
        return
      }
    }
  }

  function click(event) {
    const target = event.target.closest('[data-kb]')
    if (target) action(target.dataset.kb, target.dataset.id || '', target).catch(problem)
  }
  dialog.addEventListener('submit', (event) => {
    event.preventDefault()
    event.stopPropagation()
    const data = Object.fromEntries(new FormData(event.target))
    if (!(data.name ?? data.title ?? 'ok').trim()) return problem(new Error('请输入名称或标题'))
    submit(data)
  })
  bindGestures(root, {
    menu,
    drop,
    signal,
    navigate: directoryView?.navigate,
    rename: (id) => action('rename', id).catch(problem),
  })
  top.addEventListener('click', click, { signal })
  mobileNav(mobile, route, signal, click)
  root.addEventListener('click', click, { signal })
  window.addEventListener(
    'keydown',
    (e) => {
      if (
        e.altKey &&
        !e.metaKey &&
        !e.ctrlKey &&
        !e.shiftKey &&
        e.code === 'KeyN' &&
        !e.isComposing &&
        e.keyCode !== 229 &&
        !e.repeat &&
        !document.querySelector('dialog[open]')
      ) {
        e.preventDefault()
        action('capture').catch(problem)
        return
      }
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 'k') {
        if (e.target.closest?.('.kb-source,.kb-doc-title')) return
        e.preventDefault()
        e.stopPropagation()
        if (!document.querySelector('dialog[open]') && !e.repeat && !e.isComposing && e.keyCode !== 229) search()
      }
      if (e.key === 'Escape' && !e.isComposing && e.keyCode !== 229 && overlay.drawer && !dialog.open) overlay.close()
    },
    { signal, capture: true },
  )
  mobile.addEventListener(
    'change',
    () => {
      if (!mobile.matches && overlay.drawer) overlay.close(true)
      heading()
    },
    { signal },
  )
  heading()
  refresh()
  return {
    hash: routeHash,
    canLeave: () => !editor || editor.canLeave(),
    close() {
      loading++
      editor?.close()
      controller.abort()
      tree = doc = editor = personal = qa = null
      document.body.classList.remove('kb-page', 'kb-dark', 'kb-compact')
      root.remove()
    },
  }
}
