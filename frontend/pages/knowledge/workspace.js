import { esc, icon } from '../../shared/ui.js'
import { button } from './tree.js'
import { star } from './shelf.js'

function handle(side, name) {
  return `<div class="kb-resize" role="separator" aria-orientation="vertical" tabindex="0" data-resize="${side}"
    aria-label="调整${name}宽度" aria-controls="kb-${side}-panel" title="拖动或用左右方向键调整宽度，双击恢复默认"></div>`
}

export function workspace() {
  return `<div class="kb-work">
    <div class="kb-bar">
      ${button('drawer', 'panel-left', '目录', '', false, 'kb-handheld')}
      ${button('left', 'panel-left', '切换目录', '', false, 'kb-desktop')}
      <div class="kb-crumbs"></div>
      ${button('graph-here', 'link-2', '查看当前知识图谱')}
      <button type="button" data-kb="links" hidden title="项目与标签" aria-label="项目与标签">${icon('tag', 17)}</button>
      <button type="button" data-kb="ask" hidden title="AI 知识助手" aria-label="AI 知识助手">${icon('brain', 17)}</button>
      <button type="button" data-kb="locate" hidden title="定位当前文档" aria-label="定位当前文档">${icon('locate-fixed', 17)}</button>
      ${button('right', 'panel-right', '切换文档大纲', '', false, 'kb-desktop')}
    </div>
    <button type="button" data-kb="dismiss" class="kb-curtain" aria-label="收起目录"></button>
    <aside class="kb-nav" id="kb-left-panel" aria-label="知识库目录">
      <div class="kb-book-heading">
        <button type="button" data-kb="book-switch" aria-haspopup="dialog" title="切换知识库">
          ${icon('library', 17)}<bdi>切换知识库</bdi>${icon('chevron-down', 14)}
        </button>
        ${button('dismiss', 'x', '关闭目录', '', false, 'kb-handheld')}
      </div>
      <nav class="kb-journal-nav" aria-label="快捷访问">
        ${button('notes', 'sticky-note', '快速笔记', '', true)}
        ${button('daily', 'calendar-days', '每日笔记', '', true)}
        <button type="button" data-kb="nav-favorites" aria-haspopup="dialog">${star}我的收藏</button>
        ${button('nav-recent', 'clock-3', '最近访问', '', true)}
        ${button('nav-tags', 'tag', '标签管理', '', true)}
        ${button('recycle', 'trash-2', '回收站', '', true)}
      </nav>
      <div class="kb-tools">
        <b>目录</b>
        ${button('new-folder', 'folder-plus', '新建目录')}
        ${button('new-doc', 'file-plus', '新建文档')}
      </div>
      <div class="kb-tree" role="tree" aria-label="目录树" aria-describedby="kb-tree-guide"></div>
      <span id="kb-tree-guide" hidden>方向键移动与展开，回车打开，Shift 加 F10 打开菜单，F2 重命名。</span>
    </aside>
    ${handle('left', '目录')}
    <article class="kb-reader"></article>
    ${handle('right', '文档大纲')}
    <aside class="kb-outline" id="kb-right-panel" aria-label="文档大纲">
      <b>${icon('list', 16)}文档大纲</b>
      <small>暂无大纲</small>
    </aside>
  </div>`
}

export function breadcrumbs(root, book, tree, doc) {
  const switcher = root.querySelector('[data-kb=book-switch]')
  switcher.querySelector('bdi').textContent = book.name
  switcher.title = '切换知识库 · ' + book.name
  switcher.setAttribute('aria-label', switcher.title)
  const path = []
  let parent = tree.nodes.get(doc?.parentId)
  while (parent && path.length < 64 && !path.includes(parent)) {
    path.unshift(parent)
    parent = tree.nodes.get(parent.parentId)
  }
  const crumbs = [
    doc ? `<button type="button" data-kb="back">${esc(book.name)}</button>` : `<span>${esc(book.name)}</span>`,
  ]
  if (path.length > 2) crumbs.push('<span>…</span>')
  for (const folder of path.slice(path.length > 2 ? -1 : 0))
    crumbs.push(
      `<button type="button" data-kb="visit" data-id="${esc(folder.id)}" title="定位目录 · ${esc(folder.title)}">${esc(folder.title)}</button>`,
    )
  if (doc) crumbs.push(`<span>${esc(doc.title)}</span>`)
  const trail = root.querySelector('.kb-crumbs')
  trail.innerHTML = crumbs.join(icon('chevron-right', 13))
  trail.title = [book.name, ...path.map((n) => n.title), doc?.title].filter(Boolean).join(' / ')
  root.querySelector('[data-kb=locate]').hidden = !doc
  root.querySelector('[data-kb=links]').hidden = !doc || root.classList.contains('kb-cached')
}

export function renderIntro(root, book, tree, start = 0) {
  const article = root.querySelector('.kb-reader')
  const nodes = tree.levels.get('').nodes
  const end = Math.min(start + 100, nodes.length)
  article.innerHTML = `<div class="kb-intro">
      <div class="kb-mark" style="--cover:${esc(book.color)}">${icon(esc(book.icon), 30)}</div>
      <h2>${esc(book.name)}</h2>
      ${book.description ? '<p>' + esc(book.description) + '</p>' : ''}
      <div class="kb-shortcuts">
        ${button('new-doc', 'plus', '新建文档', '', true, 'primary')}
        ${button('new-folder', 'folder-plus', '新建目录', '', true, 'line')}
      </div>
      ${
        nodes.length
          ? `<div class="kb-index"><b>根目录${nodes.length > 100 ? ' · ' + (start + 1) + '–' + end + ' / ' + nodes.length : ''}</b>
              ${start ? button('index-page', 'chevron-left', '上一页', String(start - 100), true) : ''}${nodes
                .slice(start, end)
                .map(
                  (n) =>
                    `<button type="button" data-kb="visit" data-id="${esc(n.id)}">${icon(n.kind === 'folder' ? 'folder' : 'file-text', 17)}
        <span>${esc(n.title)}</span>${icon('chevron-right', 15)}</button>`,
                )
                .join('')}
              ${end < nodes.length ? button('index-page', 'chevron-right', '下一页', String(end), true) : ''}</div>`
          : '<small>还没有内容，创建第一篇文档或用目录整理资料。</small>'
      }
    </div>`
  article.scrollTop = 0
}
