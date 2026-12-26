import { btn, esc, icon } from '../../shared/ui.js'
import { button } from './tree.js'
import { star } from './shelf.js'

export const compactScreen =
  '(max-width: 800px), (max-width: 980px) and (max-height: 500px), (pointer: coarse) and (max-width: 1280px)'

export function mobileNav(mobile, route, signal, click) {
  const bar = document.getElementById('bottom')
  if (!bar) return
  const before = bar.innerHTML
  const item = (key, glyph, label, active) => button(key, glyph, label, '', true, active ? 'active' : '')
  const draw = () => {
    bar.innerHTML = mobile.matches
      ? item('mobile-home', 'library', '知识库', !route) +
        item('mobile-notes', 'sticky-note', '笔记', route === 'notes') +
        item('mobile-add', 'plus', '新建') +
        item('mobile-offline', 'smartphone', '离线', route === 'offline') +
        btn('menu', icon('menu', 19) + '导航', '', '打开日序导航')
      : before
    if (mobile.matches) bar.querySelector('button.active')?.setAttribute('aria-current', 'page')
  }
  bar.addEventListener('click', click, { signal })
  mobile.addEventListener('change', draw, { signal })
  signal.addEventListener(
    'abort',
    () => {
      bar.innerHTML = before
    },
    { once: true },
  )
  draw()
}

export function starControl(active) {
  const label = active ? '取消收藏' : '收藏文档'
  return `<button type="button" data-kb="mobile-star" aria-pressed="${!!active}" aria-label="${label}"
    title="${label}" ${active === undefined ? 'disabled' : ''}>${star}</button>`
}

export function syncStar(control, active) {
  if (!control) return
  control.disabled = false
  control.setAttribute('aria-pressed', String(active))
  control.title = active ? '取消收藏' : '收藏文档'
  control.setAttribute('aria-label', control.title)
  if (control.dataset.kb === 'favorite-node') control.innerHTML = star + control.title
}

const item = (key, glyph, title, id = '') => button(key, glyph, title, id, true)

export function quickMenu(inBook, hasBooks) {
  const options = inBook
    ? item('new-doc', 'file-plus', '在根目录新建文档') + item('new-folder', 'folder-plus', '在根目录新建目录')
    : hasBooks
      ? item('mobile-document', 'file-plus', '新建文档')
      : ''
  return `<div class="kb-context"><small>快速新增</small>
    ${item('capture', 'square-pen', '快速笔记')}${item('today', 'calendar-days', '今日笔记')}
    ${options}${item('new-book', 'library', '新建知识库')}
    <output role="alert"></output></div>`
}

export function moreMenu(doc, cached) {
  const actions = [item('offline', 'smartphone', '离线阅读与同步')]
  if (doc && !cached) {
    actions.unshift(item('cache', 'download', '加入离线阅读'))
    actions.push(item('more', 'file-text', '文档操作', doc.id), item('export', 'download', '导出文档', doc.id))
  }
  actions.push(item('mobile-refresh', 'refresh-cw', '刷新当前页面'))
  if (!cached) {
    if (!doc) actions.push(item('import', 'upload', '导入 Markdown'), item('export', 'download', '导出 Markdown'))
    actions.push(
      item(doc ? 'graph-here' : 'graph', 'link-2', doc ? '当前文档图谱' : '知识图谱'),
      item('stats', 'chart-no-axes-combined', '知识统计'),
      item('templates', 'copy', '模板中心'),
      item('attachments', 'file-text', '附件管理'),
      item('recycle', 'trash-2', '回收站'),
      item('backups', 'clock-3', '备份与恢复'),
    )
  }
  return `<div class="kb-context"><small>${esc(doc?.title || '更多操作')}</small>${actions.join('')}<output role="alert"></output></div>`
}
