import { esc, icon } from '../../shared/ui.js'
import { preference, remember, button } from './tree.js'
import { renderMarkdown } from './markdown.js'
import { attachmentView } from './viewer.js'
import { api } from '../../shared/api.js'

// 大纲与进度只跟随独立的预览滚动区，不改动应用的 hash 路由。
export function reading(root, { id, instanceId, userId }, overlay, signal) {
  const preview = root.querySelector('.kb-preview')
  const body = preview.querySelector('.kb-body')
  const attachments = attachmentView(root, overlay, signal)
  const outline = root.querySelector('.kb-outline')
  const assistant = root.querySelector('[data-kb=ask]')
  const cached = root.classList.contains('kb-cached')
  outline.innerHTML = `<b>${icon('list', 16)}文档大纲</b>
    <div class="kb-toc"></div>
    <div class="kb-doc-inspector">
      <details open><summary>文档信息</summary>
        <dl><dt>创建</dt><dd data-doc-created></dd>
          <dt>更新</dt><dd data-doc-updated></dd>
          <dt>版本</dt><dd data-doc-version></dd></dl>
        ${cached ? '' : '<div class="kb-side-tags" aria-label="文档标签"></div>'}
      </details>
      <div class="kb-side-links"></div>
      ${assistant && !assistant.hidden ? `<a href="#knowledge/qa" class="kb-side-ask">${icon('brain',16)}AI 知识助手</a>` : ''}
    </div>`
  const toc = outline.querySelector('.kb-toc')
  const tags = outline.querySelector('.kb-side-tags')
  const sideLinks = outline.querySelector('.kb-side-links')
  outline.querySelector('.kb-side-ask')?.addEventListener('click', (event) => {
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    assistant.click()
  }, { signal })
  if (tags) root.addEventListener('kb-tags-updated', (event) => {
    tags.replaceChildren()
    for (const name of event.detail) {
      const tag = document.createElement('span')
      tag.textContent = name
      tags.append(tag)
    }
    if (!tags.childElementCount) tags.textContent = '暂无标签'
  }, { signal })
  function metadata(doc) {
    const date = (value) => value ? new Date(value).toLocaleDateString('zh-CN') : '—'
    outline.querySelector('[data-doc-created]').textContent = date(doc.createdAt)
    outline.querySelector('[data-doc-updated]').textContent = date(doc.updatedAt)
    outline.querySelector('[data-doc-version]').textContent = 'v' + doc.revision
  }
  // 从正文关联面板复用已校验的目标和跳转动作，不再请求或拼接新的关系。
  function relations(groups, follow) {
    const expanded = new Set(Array.from(sideLinks.querySelectorAll('details[open]'), (el) => el.dataset.group))
    const initial = !sideLinks.hasChildNodes()
    sideLinks.replaceChildren()
    if (cached) return
    for (const [name, rows] of groups) {
      const docs = new Map()
      for (const row of rows) {
        if (row.item.id && !row.item.broken && !docs.has(row.item.id)) docs.set(row.item.id, row)
      }
      if (!docs.size) continue
      const details = document.createElement('details')
      details.dataset.group = name
      details.open = initial || expanded.has(name)
      const summary = document.createElement('summary')
      summary.textContent = name + ' · ' + docs.size
      details.append(summary)
      for (const row of docs.values()) {
        const { item } = row
        const link = document.createElement('a')
        link.href = '#knowledge/' + encodeURIComponent(item.bookId) + '/' + encodeURIComponent(item.id)
        link.textContent = item.title
        link.title = [item.book, item.path, item.title].filter(Boolean).join(' / ')
        link.onclick = (event) => {
          if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
          event.preventDefault()
          follow(row)
        }
        details.append(link)
      }
      sideLinks.append(details)
    }
  }
  const key = ['progress', instanceId, userId, id].join('.')
  let headings = [],
    active = -1,
    frame,
    timer,
    last
  // KaTeX 渲染会改变标题的 textContent，内部链接使用渲染前的标题定位。
  const labels = new WeakMap()
  const previousProgress = preference(key, null)
  let fraction = Math.min(1, Math.max(0, Number(previousProgress?.position) || 0))
  const distance = () => preview.scrollHeight - preview.clientHeight
  let visit,
    touched = false,
    sending = false,
    queued,
    restoring = true
  async function report() {
    if (!visit || sending || queued === undefined) return
    const position = queued
    queued = undefined
    sending = true
    try {
      await api('knowledge/recent/visit', { id, visitedAt: visit.visitedAt, position })
    } catch {
      // 断网时仍保留本机进度。下次滚动或切后台再试。
      if (queued === undefined) queued = position
      sending = false
      return
    }
    sending = false
    report()
  }
  function persist() {
    if (!touched) return
    remember(key, { position: fraction })
    queued = fraction
    report()
  }
  api('knowledge/recent/visit', { id, initialPosition: fraction })
    .then((result) => {
      visit = result
      if (touched || signal.aborted) return report()
      fraction = result.position
      remember(key, { position: fraction })
      if (preview.closest('[data-mode=read]')) preview.scrollTop = distance() * fraction
    })
    .catch(() => {})
    .finally(() => {
      restoring = false
    })

  function highlight() {
    frame = null
    if (preview.hidden || !headings.length) return
    const top = preview.getBoundingClientRect().top + 36
    let low = 0,
      high = headings.length
    while (low < high) {
      const mid = (low + high) >> 1
      if (headings[mid].getBoundingClientRect().top <= top) low = mid + 1
      else high = mid
    }
    const end = distance() > 0 && preview.scrollTop >= distance() - 1
    const index = end ? headings.length - 1 : Math.max(0, low - 1)
    if (index === active) return
    active = index
    toc.querySelector('[aria-current]')?.removeAttribute('aria-current')
    const current = toc.querySelector('[data-section="' + index + '"]')
    current.setAttribute('aria-current', 'location')
    if (
      current.offsetTop < outline.scrollTop ||
      current.offsetTop + current.offsetHeight > outline.scrollTop + outline.clientHeight
    )
      outline.scrollTop = current.offsetTop - outline.clientHeight / 2
  }
  function schedule() {
    if (!frame) frame = requestAnimationFrame(highlight)
  }
  function scroll() {
    if (preview.hidden) return
    if (distance() > 0 && preview.closest('[data-mode=read]')) {
      if (!restoring || touched || Math.abs(preview.scrollTop - distance() * fraction) > 1) {
        touched = true
        fraction = Math.min(1, Math.max(0, preview.scrollTop / distance()))
      }
    }
    clearTimeout(timer)
    timer = setTimeout(persist, 350)
    schedule()
  }
  const rendered = {}
  function draw(markdown, read) {
    const changed = last !== markdown
    if (changed) {
      const previous = preview.scrollTop
      try {
        const next = renderMarkdown(body, markdown, true, rendered)
        if (!next) {
          last = markdown
          if (read) preview.scrollTop = distance() * fraction
          schedule()
          return false
        }
        headings = next
        for (const heading of headings) labels.set(heading, heading.textContent.trim())
        attachments(body, markdown)
      } catch {
        // 解析异常也要允许阅读和编辑原文。
        rendered.html = null
        headings = []
        const fallback = document.createElement('pre')
        fallback.textContent = markdown
        body.replaceChildren('无法预览，以下为 Markdown 原文。', fallback)
      }
      last = markdown
      preview.querySelector('.kb-blank').hidden = !!markdown.trim()
      preview.scrollTop = previous
      const level = headings.reduce((min, h) => Math.min(min, Number(h.tagName[1])), 6)
      const items = headings.map(
        (h, i) =>
          `<button type="button" data-section="${i}" style="--depth:${Number(h.tagName[1]) - level}">${esc(h.textContent.trim() || '无标题')}</button>`,
      )
      toc.innerHTML = items.join('') || '<small>暂无大纲</small>'
      active = -1
    }
    if (read) preview.scrollTop = distance() * fraction
    schedule()
    return changed
  }
  function jumpTo(target) {
    if (!target) return false
    touched = true
    preview.scrollTop += target.getBoundingClientRect().top - preview.getBoundingClientRect().top - 16
    scroll()
    return true
  }
  function section(label) {
    const normalized = label.trim().toLowerCase()
    return jumpTo(headings.find((h) => labels.get(h).toLowerCase() === normalized))
  }
  function locate(q, after) {
    if (!q) return
    if (typeof q === 'object') {
      const label = q.section?.split(' / ').at(-1)
      const heading = label && headings.find((h) => labels.get(h) === label)
      if (heading) jumpTo(heading)
      // 先找原文，再尝试跨 Markdown 标记的短句。找不到时保留章节定位。
      const lines = q.text.split('\n').map((line) => line.trim()).filter(Boolean)
      const phrases = lines.flatMap((line) => line.split(/[*_\x60|[\]]+/)).map((v) => v.trim())
      for (const word of [...lines.slice(0, 2), ...phrases.filter((v) => v.length > 2).slice(0, 3)]) {
        if (locate(word.slice(0, 80), heading)) return true
      }
      return
    }
    const word = q.toLowerCase()
    const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT)
    let node
    while ((node = walker.nextNode())) {
      if (after && !(after.compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING)) continue
      const start = node.data.toLowerCase().indexOf(word)
      if (start < 0 || start + q.length > node.length) continue
      const range = document.createRange()
      range.setStart(node, start)
      range.setEnd(node, start + q.length)
      const box = range.getBoundingClientRect()
      if (!box.height) continue
      touched = true
      preview.scrollTop += box.top - preview.getBoundingClientRect().top - preview.clientHeight / 3
      scroll()
      return true
    }
  }
  function jump(event) {
    const item = event.target.closest('[data-section]')
    if (!item) return
    const heading = headings[Number(item.dataset.section)]
    if (!heading) return
    const go = () => jumpTo(heading)
    if (overlay.dialog.open) overlay.close(false, go)
    else go()
  }
  function show() {
    overlay.show(
      `<div class="kb-heading"><h2>文档大纲</h2>${button('cancel', 'x', '关闭大纲')}</div><div class="kb-section-list"></div>`,
    )
    const list = overlay.dialog.querySelector('.kb-section-list')
    for (const item of toc.querySelectorAll('button,small')) list.append(item.cloneNode(true))
    list.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest' })
  }
  preview.addEventListener('scroll', scroll, { signal, passive: true })
  outline.addEventListener('click', jump, { signal })
  overlay.dialog.addEventListener('click', jump, { signal })
  window.addEventListener('resize', schedule, { signal })
  const resize = window.ResizeObserver && new ResizeObserver(schedule)
  resize?.observe(body)
  window.addEventListener('pagehide', persist, { signal })
  document.addEventListener(
    'visibilitychange',
    () => {
      if (document.hidden) persist()
    },
    { signal },
  )
  signal.addEventListener('abort', () => {
    clearTimeout(timer)
    cancelAnimationFrame(frame)
    resize?.disconnect()
    persist()
    outline.innerHTML = `<b>${icon('list', 16)}文档大纲</b><small>暂无大纲</small>`
  })
  return { draw, show, locate, section, jumpTo, metadata, relations }
}
