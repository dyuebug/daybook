import { s, pageSize } from '../../shared/state.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { api } from '../../shared/api.js'
import { error, toast } from '../../app/dialog.js'
import { timestamp, writer, writingSession } from './writer.js'

const all = { id: -1, name: '全部备忘录' }
const other = { id: 0, name: '未分类' }

function card(r, selected) {
  const preview = r.body.trim().slice(0, 180).replace(/\s+/g, ' ')
  return `<button type="button" class="note-card" data-act="read:${r.id}" aria-current="${r.id === selected}">
    <b>${esc(r.title || '无标题')}</b><span>${esc(preview) || '暂无正文'}</span>
    <small>${r.pinned ? icon('pin', 14) + '置顶 · ' : ''}${timestamp(r.updated)}</small>
  </button>`
}

export function notebook(view) {
  view.innerHTML = `<div class="memo" data-pane="list">
    <nav class="memo-folders" aria-label="备忘录文件夹"></nav>
    <div class="memo-list" role="region" aria-label="备忘录列表">
      <div class="memo-heading">
        ${btn('show-folders', icon('chevron-left') + '文件夹', 'memo-mobile')}
        <h2></h2>
      </div>
      <label class="memo-search">${icon('search', 17)}
        <input type="search" aria-label="搜索备忘录" placeholder="搜索标题和正文" maxlength="100">
      </label>
      <div class="note-grid" aria-live="polite"></div>
    </div>
    <div class="memo-editor"></div>
  </div>`
  const root = view.querySelector('.memo')
  const nav = root.querySelector('.memo-folders')
  const grid = root.querySelector('.note-grid')
  const editor = root.querySelector('.memo-editor')
  const search = root.querySelector('.memo-search input')
  let folders = [], folder = all, rows = [], offset = 0, more = false
  let session, selected, timer, sequence = 0, busy = false, ready = false
  const mobile = matchMedia('(max-width: 800px)')

  function paintFolders() {
    root.querySelector('h2').textContent = folder.name
    nav.innerHTML = `<div class="memo-heading">
      ${btn('show-list', icon('arrow-left'), 'memo-mobile', '返回列表')}<h2>文件夹</h2>
      ${btn('folder-add', icon('folder-plus'), 'plain', '新建文件夹')}</div>
      <div class="folder-items">${[all, other, ...folders].map((f) =>
        `<button type="button" data-act="folder:${f.id}" aria-current="${f.id === folder.id}">
        ${icon(f.id < 0 ? 'notebook-pen' : f.id === folder.id ? 'folder-open' : 'folder', 17)}
        <span>${esc(f.name)}</span></button>`).join('')}</div>
      ${folder.id > 0 ? `<div class="folder-tools">
        ${btn('folder-rename', icon('square-pen', 15) + '重命名')}
        ${btn('folder-delete', icon('trash-2', 15) + '删除')}</div>` : ''}`
  }

  function paintList() {
    const empty = search.value.trim() ? '没有匹配的备忘录' : '这里还没有备忘录'
    grid.innerHTML = rows.map((r) => card(r, selected)).join('') ||
      `<p class="memo-message">${empty}</p>`
    if (more || offset) grid.insertAdjacentHTML('beforeend', `<div class="pager">
      ${offset ? btn('previous-page', '上一页', 'line') : ''}
      ${more ? btn('next-page', '下一页', 'line') : ''}</div>`)
  }

  function showList() {
    session = selected = null
    root.dataset.pane = 'list'
    editor.innerHTML = `<div class="memo-idle">
      ${icon('notebook-pen', 38)}<h2>写下此刻的想法</h2>
      ${btn('compose', icon('pencil-line', 17) + '新建备忘录', 'soft')}</div>`
    paintList()
  }

  function open(r, auto = false) {
    selected = r.id
    root.dataset.pane = 'editor'
    editor.innerHTML = writer(r, folders)
    const form = editor.querySelector('form')
    const current = writingSession(form, r, (message) => {
      if (session !== current) return
      const id = selected
      showList()
      if (message) toast(message)
      const previous = grid.querySelector(`[data-act="read:${id}"]`)
      const target = previous || root.querySelector('[data-act="show-folders"]')
      target.focus({ preventScroll: true })
      load()
    }, (result) => {
      selected = result.id
      // 同一分类首页的常规编辑可以直接更新列表，避免每次停顿重传 50 篇全文。
      const previous = rows.find((item) => item.id === result.id)
      if (search.value || offset || !previous || previous.folderId !== result.folderId || previous.pinned !== result.pinned) {
        rows = rows.map((item) => item.id === result.id ? result : item)
        load()
        return
      }
      sequence++
      rows = rows.filter((item) => item.id !== result.id)
      const first = result.pinned ? 0 : rows.findIndex((item) => !item.pinned)
      rows.splice(first < 0 ? rows.length : first, 0, result)
      paintList()
    })
    session = current
    paintList()
    if (auto) form.querySelector('[autofocus]')?.removeAttribute('autofocus')
    else (r.id ? form.elements.body : form.elements.title).focus()
  }

  // 搜索、翻页、后台刷新和保存都可能触发读取。只让最近一次请求更新列表。
  async function load({ refreshFolders = false, reset = false, initial = false } = {}) {
    clearTimeout(timer)
    const id = ++sequence
    if (reset || !ready) grid.innerHTML = '<p class="memo-message" role="status">正在加载…</p>'
    try {
      if (refreshFolders || !ready) {
        const data = await api('note-folders')
        if (id !== sequence) return
        folders = data
        if (folder.id > 0) folder = folders.find((f) => f.id === folder.id) || other
        paintFolders()
        ready = true
      }
      const params = new URLSearchParams({ kind: 'note', day: s.today, q: search.value.trim(), offset })
      if (folder.id >= 0) params.set('folderId', folder.id)
      const data = await api('list?' + params)
      if (id !== sequence) return
      if (!data.length && offset) {
        offset -= pageSize
        return load({ reset: true })
      }
      rows = data.slice(0, pageSize)
      more = data.length > pageSize
      paintList()
      if (reset) grid.scrollTop = 0
      if (initial && !session && rows.length && !mobile.matches) open(rows[0], true)
    } catch (e) {
      if (id !== sequence) return
      grid.innerHTML = `<div class="memo-message" role="alert">加载失败
        ${btn('retry-notes', '重试', 'line')}</div>`
      error(e)
    }
  }

  async function organize(act) {
    if (!ready) return load({ refreshFolders: true })
    if (act === 'folder-delete') {
      if (!confirm(`删除文件夹“${folder.name}”？其中的备忘录将移至未分类。`)) return
      await api('note-folders/delete', { id: folder.id })
      folder = other
    } else {
      const rename = act === 'folder-rename'
      const name = prompt(rename ? '重命名文件夹' : '新建文件夹', rename ? folder.name : '')
      if (name === null) return
      if (!name.trim()) return toast('请输入文件夹名称')
      folder = await api('note-folders/save', { id: rename ? folder.id : 0, name })
    }
    search.value = ''
    offset = 0
    await load({ refreshFolders: true, reset: true })
  }

  async function action(act) {
    if (busy) return
    busy = true
    try {
      const [cmd, value] = act.split(':')
      if (cmd === 'retry-notes') return await load({ refreshFolders: true, reset: true })
      if (cmd === 'show-list' || cmd === 'show-folders') {
        root.dataset.pane = cmd === 'show-list' ? 'list' : 'folders'
        root.querySelector(cmd === 'show-list' ? '.memo-list button' : '.folder-items [aria-current=true]')?.focus()
        return
      }
      if (session && !(await session.leave())) {
        root.dataset.pane = 'editor'
        return
      }
      if (!root.isConnected) return
      if (cmd === 'compose') {
        if (!ready) await load({ refreshFolders: true })
        if (ready) {
          if (search.value || offset) {
            search.value = ''
            offset = 0
            load({ reset: true })
          }
          open({ folderId: Math.max(0, folder.id) })
        }
        return
      }
      if (cmd === 'read') {
        const row = rows.find((r) => r.id === +value)
        if (row) open(row)
        return
      }
      showList()
      if (cmd.startsWith('folder-')) return await organize(cmd)
      if (cmd === 'folder') {
        folder = [all, other, ...folders].find((f) => f.id === +value)
        search.value = ''
        offset = 0
        paintFolders()
      } else {
        offset += cmd === 'next-page' ? pageSize : -pageSize
      }
      await load({ reset: true })
    } catch (e) {
      error(e)
    } finally {
      busy = false
    }
  }

  root.addEventListener('click', (e) => {
    const button = e.target.closest('[data-act]')
    if (!button) return
    e.stopPropagation()
    action(button.dataset.act)
  })
  search.addEventListener('input', () => {
    sequence++
    clearTimeout(timer)
    offset = 0
    timer = setTimeout(() => load({ reset: true }), 200)
  })
  showList()
  paintFolders()
  load({ initial: true })
  return {
    compose: () => action('compose'),
    refresh: () => !busy && !session?.changed() && load({ refreshFolders: true }),
    writing: () => session,
    escape() {
      if (root.dataset.pane === 'folders') action('show-list')
      else if (session && (!mobile.matches || root.dataset.pane === 'editor')) session.escape()
    },
    async leave() {
      if (session && !(await session.leave())) return false
      sequence++
      clearTimeout(timer)
      return true
    },
  }
}
