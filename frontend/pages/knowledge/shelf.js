import { esc, icon } from '../../shared/ui.js'

function cover(book) {
  const color = /^#[\da-f]{6}$/i.test(book.color) ? book.color : '#12654e'
  const symbol = /^[a-z][a-z0-9-]{0,47}$/.test(book.icon) ? book.icon : 'book-open'
  const [r, g, b] = color
    .slice(1)
    .match(/../g)
    .map((channel) => parseInt(channel, 16))
  const ink = r * 0.299 + g * 0.587 + b * 0.114 > 145 ? '#152920' : '#fff'
  return `<span class="kb-volume" style="--cover:${color};color:${ink}" aria-hidden="true">${icon(symbol, 22)}</span>`
}

export const star = `<svg width="17" height="17" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-linejoin="round" stroke-width="1.8">
  <path d="m12 2.5 3 6.1 6.8 1-4.9 4.7 1.2 6.7-6.1-3.2L5.9 21l1.2-6.7-4.9-4.7 6.8-1z"/></svg>`

function bookRow(book, deleted, favorite) {
  const name = esc(book.name)
  const id = esc(book.id)
  const date = new Date(deleted ? book.deletedAt : book.createdAt).toLocaleDateString('zh-CN')
  const label = favorite ? '取消收藏' : '收藏知识库'
  const details = `${cover(book)}<span class="kb-shelf-copy">
    <b>${name}</b>${book.description ? `<span>${esc(book.description)}</span>` : ''}
    <small>${deleted ? '删除于' : '创建于'} ${date}</small>
  </span>`
  const action = (key, label, glyph) => `<button type="button" data-kb="${key}" data-id="${id}"
    title="${label}" aria-label="${label}「${name}」">${icon(glyph, 17)}${deleted ? label : ''}</button>`
  return `<li>
    ${
      deleted
        ? `<div class="kb-shelf-entry" title="${name}">${details}</div>`
        : `<button type="button" class="kb-shelf-entry" data-kb="open-book" data-id="${id}"
          title="${name}" aria-label="打开「${name}」">${details}</button>`
    }
    <div class="kb-shelf-actions">${
      deleted
        ? action('restore-book', '恢复', 'refresh-cw')
        : `<button type="button" data-home="book-favorite" data-id="${id}" aria-pressed="${favorite}"
          title="${label}" aria-label="${label}「${name}」">${star}</button>` +
          action('edit-book', '编辑', 'square-pen') +
          action('archive-book', book.archived ? '取消归档' : '归档', book.archived ? 'refresh-cw' : 'folder-input') +
          action('delete-book', '删除', 'trash-2')
    }</div>
  </li>`
}

function blank(deleted) {
  return `<div class="kb-shelf-blank">
    <svg viewBox="0 0 156 92" width="156" height="92" aria-hidden="true" stroke-width="1.5">
      <path d="M7 80h142M22 86h32m54 0h19"/>
      <g fill="var(--kb-soft)">
        <rect x="30" y="16" width="18" height="64" rx="3"/>
        <rect x="48" y="29" width="15" height="51" rx="2"/>
        <rect x="63" y="9" width="21" height="71" rx="3"/>
      </g>
      <path d="M30 25h18M30 67h18M36 32v19M53 70h5m-5-5h5M63 20h21M63 69h21M73 30v11"/>
      <g transform="rotate(-21 84 23)">
        <rect x="84" y="23" width="17" height="60" rx="3" fill="var(--kb-soft)"/>
        <path d="M84 32h17M84 72h17"/>
      </g>
      <path d="M111 32q1-12 14-16-1 13-14 16Zm0 0q1-10-8-14 0 10 8 14Zm0 0v6"/>
    </svg>
    <b>${deleted ? '没有已删除的知识库' : '创建你的第一个知识库'}</b>
    <p>${deleted ? '删除的知识库会保留在这里，随时可以恢复。' : '按项目或主题建立知识库，用目录整理文档。'}</p>
    ${deleted ? '' : createButton}
  </div>`
}

const createButton = `<button type="button" class="primary" data-kb="new-book">${icon('plus', 17)}新建知识库</button>`

export function shelf(books, deleted = false, favorites = new Set()) {
  const rows = (items) => `<ul>${items.map((book) => bookRow(book, deleted, favorites.has(book.id))).join('')}</ul>`
  const active = books.filter((b) => deleted || !b.archived)
  const archived = books.filter((b) => !deleted && b.archived)
  return `<div class="kb-shelf">
    <div class="kb-shelf-bar">
      <h2>${deleted ? '已删除' : '我的知识库'}<small>${books.length}</small></h2>
      ${
        deleted
          ? `<button type="button" data-kb="shelf">${icon('arrow-left', 16)}返回知识库</button>`
          : `<button type="button" data-kb="attachments">${icon('file-text', 16)}附件管理</button>
             <button type="button" data-kb="deleted">${icon('trash-2', 16)}已删除</button>${books.length ? createButton : ''}`
      }
    </div>
    ${books.length ? rows(active) : blank(deleted)}
    ${archived.length ? `<details class="kb-archived"><summary>已归档 · ${archived.length}</summary>${rows(archived)}</details>` : ''}
  </div>`
}
