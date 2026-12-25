import { esc, icon } from '../../shared/ui.js'
import { button } from './tree.js'

export function workspace() {
  return `<div class="kb-work">
    <div class="kb-bar">
      ${button('drawer', 'panel-left', '目录', '', false, 'kb-handheld')}
      ${button('left', 'panel-left', '切换目录', '', false, 'kb-desktop')}
      <div class="kb-crumbs"></div>
      <button type="button" data-kb="locate" hidden title="定位当前文档" aria-label="定位当前文档">${icon('locate-fixed', 17)}</button>
      ${button('right', 'panel-right', '切换文档大纲', '', false, 'kb-desktop')}
    </div>
    <button type="button" data-kb="dismiss" class="kb-curtain" aria-label="收起目录"></button>
    <aside class="kb-nav" aria-label="知识库目录">
      <div class="kb-tools">
        <b>目录</b>
        ${button('new-folder', 'folder-plus', '新建目录')}
        ${button('new-doc', 'file-plus', '新建文档')}
        ${button('dismiss', 'x', '关闭目录', '', false, 'kb-handheld')}
      </div>
      <div class="kb-tree" role="tree" aria-label="目录树"></div>
    </aside>
    <article class="kb-reader"></article>
    <aside class="kb-outline" aria-label="文档大纲">
      <b>${icon('list', 16)}文档大纲</b>
      <small>暂无大纲</small>
    </aside>
  </div>`
}

export function renderReader(root, book, tree, doc) {
  const path = []
  let parent = tree.nodes.get(doc?.parentId)
  while (parent) {
    path.unshift(parent.title)
    parent = tree.nodes.get(parent.parentId)
  }
  const crumbs = [book.name, ...path, doc?.title].filter(Boolean)
  const visible = crumbs.length > 4 ? [book.name, '…', ...crumbs.slice(-2)] : crumbs
  root.querySelector('.kb-crumbs').innerHTML = visible
    .map((title, i) =>
      !i && doc ? `<button type="button" data-kb="back">${esc(title)}</button>` : `<span>${esc(title)}</span>`,
    )
    .join(icon('chevron-right', 13))
  root.querySelector('.kb-crumbs').title = crumbs.join(' / ')
  root.querySelector('[data-kb=locate]').hidden = !doc
  const article = root.querySelector('.kb-reader')
  if (!doc) {
    const nodes = tree.levels.get('').nodes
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
          ? `<div class="kb-index"><b>根目录</b>${nodes
              .map(
                (n) =>
                  `<button type="button" data-kb="visit" data-id="${esc(n.id)}">${icon(n.kind === 'folder' ? 'folder' : 'file-text', 17)}
        <span>${esc(n.title)}</span>${icon('chevron-right', 15)}</button>`,
              )
              .join('')}</div>`
          : '<small>还没有内容，创建第一篇文档或用目录整理资料。</small>'
      }
    </div>`
  } else {
    const date = new Date(doc.updatedAt).toLocaleString('zh-CN', { dateStyle: 'medium', timeStyle: 'short' })
    article.innerHTML = `<div class="kb-paper">
      <div class="kb-title"><h2>${esc(doc.title)}</h2>${button('more', 'ellipsis', '文档操作', doc.id)}</div>
      <div class="kb-meta">${icon('clock-3', 14)}更新于 ${date}<span>只读</span></div>
      ${doc.body ? '<div class="kb-body"></div>' : '<p class="kb-blank">这篇文档还没有正文。</p>'}
    </div>`
    if (doc.body) article.querySelector('.kb-body').textContent = doc.body
  }
  article.scrollTop = 0
}
