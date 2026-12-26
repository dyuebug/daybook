import { api } from '../../shared/api.js'
import { esc, icon, btn } from '../../shared/ui.js'
import { error, toast } from '../../app/dialog.js'
import { shelf } from './shelf.js'
import { home, docTools } from './home.js'
import { discovery } from './discovery.js'
import { notes } from './notes.js'
import { daily } from './daily.js'
import { attachmentManager } from './manager.js'
import { Directory, button, preference, remember, ref, query } from './tree.js'
import { form, bookForm, nodeForm, nodeMenu, movePicker } from './forms.js'
import { workspace, breadcrumbs, renderIntro } from './workspace.js'
import { openEditor } from './editor.js'
import { bindGestures } from './gestures.js'
import { layers } from './layers.js'
import { recycle } from './recycle.js'
import { portable } from './portable.js'
import { importPage } from './import.js'
import { backups } from './backups.js'

// 跨文档定位只传递一次，不把搜索词写入地址或浏览器历史。
let nextMatch

export function openKnowledge(view, top, [route, docId]) {
  const controller = new AbortController()
  const { signal } = controller
  // 新建是一次性动作，弹窗历史和关闭后的刷新都应落在时间线。
  let quick = route === 'notes' && docId === 'new'
  if (quick) {
    history.replaceState(null, '', '#knowledge/notes')
    docId = ''
  }
  const routeHash = location.hash
  let editor, personal
  const match = docId && nextMatch?.id === docId ? nextMatch.q : ''
  nextMatch = null
  async function request(path, body) {
    // 弱网下不能让保存锁无限期阻止切换文档。超时不代表服务端一定未提交。
    const attempt = new AbortController()
    const cancel = () => attempt.abort()
    if (signal.aborted) cancel()
    else signal.addEventListener('abort', cancel, { once: true })
    const timeout = setTimeout(
      cancel,
      /^(backups|import|portable)/.test(path) ? 1200000 : path === 'search/rebuild' ? 120000 : 30000,
    )
    try {
      return await api('knowledge/' + path, body, undefined, attempt.signal)
    } catch (e) {
      if (attempt.signal.aborted && !signal.aborted) throw new Error('请求超时，请核对结果后重试。')
      throw e
    } finally {
      clearTimeout(timeout)
      signal.removeEventListener('abort', cancel)
    }
  }
  const deleted = route === 'deleted'
  const managing = route === 'attachments'
  const notebook = route === 'notes'
  const tools = new Map([
    ['recycle', ['回收站', recycle]],
    ['import', ['导入 Markdown', importPage]],
    ['export', ['导出 Markdown', portable]],
    ['backups', ['备份与恢复', backups]],
  ])
  const tool = tools.get(route)
  const bookId = deleted || managing || notebook || tool ? '' : route
  const mobile = matchMedia('(max-width: 800px)')
  const system = matchMedia('(prefers-color-scheme: dark)')
  let dark = preference('dark', system.matches)
  let books = [],
    book,
    tree,
    doc,
    busy = false,
    submit,
    loading = 0
  document.body.classList.add('kb-page')
  view.innerHTML = `<div class="kb"><div class="kb-content">${bookId ? workspace() : ''}</div><dialog aria-label="知识库操作"></dialog></div>`
  const root = view.firstElementChild
  const find = (selector) => root.querySelector(selector)
  const overlay = layers(root, signal)
  const manager = managing && attachmentManager(root, request, overlay, signal, problem)
  const { dialog } = overlay
  const work = find('.kb-work')
  const treeBox = find('.kb-tree')
  const visit = (path = '', movedCurrent = false) =>
    overlay.close(true, () => {
      const hash = '#knowledge' + (path ? '/' + path : '')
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
  function heading() {
    document.body.classList.toggle('kb-dark', dark)
    top.innerHTML = `${btn('menu', icon('menu'), 'mobile', '打开导航')}
      ${bookId || managing || notebook || tool ? button('shelf', 'arrow-left', '返回知识库首页') : ''}
      <h1>${tool ? tool[0] : notebook ? '快速笔记' : bookId ? esc(book?.name || '知识库') : '知识库'}</h1>
      <button type="button" data-kb="search" aria-label="搜索知识库" aria-keyshortcuts="Control+k">
        ${icon('search', 17)}<span>搜索知识库</span><kbd>Ctrl K</kbd></button>
      ${button('refresh', 'refresh-cw', '刷新知识库')}
      ${button('theme', dark ? 'sun' : 'moon', dark ? '切换浅色主题' : '切换深色主题')}`
    document.title = (tool ? tool[0] : notebook ? '快速笔记' : doc?.title || book?.name || '知识库') + ' · 日序'
  }
  function sidebar(side, closed) {
    work.classList.toggle('kb-no-' + side, closed)
    find('[data-kb=' + side + ']').setAttribute('aria-expanded', String(!closed))
    remember(side, closed)
  }
  if (work) {
    sidebar('left', preference('left', false))
    sidebar('right', preference('right', false))
  }
  function locate() {
    const current = find('[aria-current=page]')
    if (current) current.scrollIntoView({ block: 'nearest' })
  }
  function drawTree(focusId) {
    const scroll = treeBox.scrollTop
    treeBox.innerHTML =
      `<div data-kb-root>${icon('library', 15)}根目录</div>` + (tree.rows(doc?.id) || '<small>暂无目录或文档</small>')
    treeBox.scrollTop = scroll
    if (focusId) find(`[data-kb=select][data-id="${CSS.escape(focusId)}"]`)?.focus({ preventScroll: true })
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

  async function refresh(focusId) {
    if (editor && !editor.canLeave()) return
    editor?.close()
    editor = null
    personal = null
    const seq = ++loading
    const content = bookId ? find('.kb-reader') : find('.kb-content')
    root.setAttribute('aria-busy', 'true')
    setReady(false)
    if (!content.firstElementChild) content.innerHTML = '<div class="kb-status" role="status">正在读取知识库…</div>'
    try {
      if (tool) return await tool[1]({ root, request, overlay, signal, problem, visit, id: docId })
      if (managing) return await manager.refresh()
      if (!bookId) {
        const result = await request(deleted ? 'books?deleted=1' : 'books')
        if (seq !== loading) return
        books = result
        if (notebook) {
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
      const [info, current] = await Promise.all([
        request(query('book', { id: bookId })),
        docId ? request(query('document', { id: docId })) : null,
        directory.branch(''),
      ])
      if (seq !== loading) return
      if (current && current.bookId !== bookId)
        return location.replace('#knowledge/' + current.bookId + '/' + current.id)
      if (current) await directory.reveal(current)
      if (seq !== loading) return
      book = info
      tree = directory
      doc = current
      heading()
      drawTree()
      breadcrumbs(root, book, tree, doc)
      if (doc) {
        editor = openEditor(
          root,
          doc,
          request,
          overlay,
          (saved) => {
            doc = saved
            const node = tree.nodes.get(saved.id)
            if (node) Object.assign(node, { title: saved.title, updatedAt: saved.updatedAt, revision: saved.revision })
            heading()
            drawTree()
            breadcrumbs(root, book, tree, doc)
          },
          visit,
          async (saved) => {
            const current = tree
            await current.branch(saved.parentId)
            if (!signal.aborted && current === tree) drawTree()
          },
        )
        personal = docTools({ root, request, signal, problem, tags, doc })
        personal.refresh().catch(problem)
        if (match && seq === 1) editor.locateText(match)
      } else renderIntro(root, book, tree)
      setReady(true)
      locate()
      if (focusId) find(`.kb-node[data-id="${CSS.escape(focusId)}"]`)?.scrollIntoView({ block: 'nearest' })
    } catch (e) {
      if (signal.aborted || seq !== loading) return
      if (e.message === 'PAIR') return problem(e)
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
        ${bookId ? button('back', 'arrow-left', docId ? '返回库首页' : '返回知识库列表', '', true) : ''}
      </div>`
    } finally {
      if (seq === loading) root.setAttribute('aria-busy', 'false')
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
    overlay.show(nodeMenu(node), true)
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
          toast('已移动到目标知识库')
          const movedCurrent = tree.contains(node.id, doc)
          const selected = movedCurrent ? doc.id : node.kind === 'document' ? node.id : ''
          visit(destination + (selected ? '/' + selected : ''), movedCurrent)
        } else refresh(node.id)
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
    if (tools.has(key)) return visit(key + (id ? '/' + id : ''))
    if (editor?.pending() && ['new-doc', 'new-folder', 'rename', 'move', 'up', 'down'].includes(key)) {
      return overlay.close(true, () => toast('请先保存当前文档，再修改目录'))
    }
    const selected = books.find((b) => b.id === id)
    const node = tree?.nodes.get(id)
    switch (key) {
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
        dark = !dark
        remember('dark', dark)
        return heading()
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
            `<p>将「${esc(selected.name)}」移到已删除？库内目录和文档将一并隐藏，可随时恢复。</p>`,
            '删除',
            true,
          ),
          () =>
            write(
              () => request('books/delete', ref(selected)),
              () => refresh(),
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
      case 'locate':
        await tree.reveal(doc)
        drawTree()
        if (mobile.matches) overlay.showDrawer()
        else sidebar('left', false)
        return locate()
      case 'select':
      case 'visit':
        if (node.kind === 'document') return visit(bookId + '/' + id)
        if (key === 'visit') {
          if (mobile.matches) overlay.showDrawer()
          else sidebar('left', false)
        }
        if (key !== 'visit' || !tree.expanded.has(id)) {
          const current = tree
          control.disabled = true
          try {
            await current.toggle(id)
          } finally {
            control.disabled = false
          }
          if (current !== tree) return
        }
        drawTree(id)
        if (key === 'visit') find(`.kb-node[data-id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'nearest' })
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
        const rect = control.getBoundingClientRect()
        return menu(id, rect.left, rect.bottom)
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
        if (!confirm('将「' + node.title + '」及其子内容移到回收站？')) return
        return write(
          () => request('nodes/delete', ref(node)),
          () => (tree.contains(node.id, doc) ? visit(bookId, true) : refresh()),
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
  bindGestures(root, { menu, drop, signal })
  top.addEventListener('click', click, { signal })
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
      if (e.key === 'Escape' && overlay.drawer && !dialog.open) overlay.close()
    },
    { signal, capture: true },
  )
  mobile.addEventListener(
    'change',
    () => {
      if (!mobile.matches && overlay.drawer) overlay.close(true)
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
      document.body.classList.remove('kb-page', 'kb-dark')
      root.remove()
    },
  }
}
