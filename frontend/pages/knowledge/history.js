import { esc } from '../../shared/ui.js'
import { button, query } from './tree.js'

// 先剥离共同的完整行，长文只比较实际变化的部分。保留行尾以区分末尾换行。
export function compareLines(before, after) {
  let prefix = 0,
    suffix = 0
  const limit = Math.min(before.length, after.length)
  while (prefix < limit && before[prefix] === after[prefix]) prefix++
  if (prefix === before.length && prefix === after.length) return { chunks: [], grouped: false }
  prefix = prefix ? before.lastIndexOf('\n', prefix - 1) + 1 : 0
  while (suffix < limit - prefix && before.at(-1 - suffix) === after.at(-1 - suffix)) suffix++
  while (suffix && (before.at(-1 - suffix) !== '\n' || after.at(-1 - suffix) !== '\n')) suffix--
  const left = before.slice(prefix, before.length - suffix)
  const right = after.slice(prefix, after.length - suffix)
  const chunks = []
  const append = (kind, text) => {
    if (!text) return
    if (chunks.at(-1)?.kind === kind) chunks.at(-1).text += text
    else chunks.push({ kind, text })
  }
  append('same', before.slice(0, prefix))
  // 单次比较最多一百万个 LCS 单元，限制移动端内存和渲染节点数。
  const split = (text) => text.split(/(?<=\n)/, 4001).filter(Boolean)
  const a = split(left),
    b = split(right)
  const grouped = a.length > 4000 || b.length > 4000 || a.length * b.length > 1000000
  if (grouped) {
    append('remove', left)
    append('add', right)
  } else {
    const width = b.length + 1
    const lengths = new Uint16Array((a.length + 1) * width)
    for (let i = a.length - 1; i >= 0; i--) {
      for (let j = b.length - 1; j >= 0; j--) {
        const pos = i * width + j
        lengths[pos] = a[i] === b[j] ? lengths[pos + width + 1] + 1 : Math.max(lengths[pos + width], lengths[pos + 1])
      }
    }
    let i = 0,
      j = 0
    while (i < a.length || j < b.length) {
      const pos = i * width + j
      if (a[i] === b[j]) {
        append('same', a[i++])
        j++
      } else if (j === b.length || (i < a.length && lengths[pos + width] >= lengths[pos + 1])) append('remove', a[i++])
      else append('add', b[j++])
    }
  }
  if (suffix) append('same', before.slice(-suffix))
  return { chunks, grouped }
}

function compare(content, version, doc) {
  const { chunks, grouped } = compareLines(version.body, doc.body)
  const note = document.createElement('small')
  note.textContent = `版本 ${version.revision} → 当前版本 ${doc.revision}　− 移除　+ 新增`
  if (grouped) note.textContent += '　变动范围较大，按段展示'
  const normalize = (body) => body.replace(/\r\n?/g, '\n').replace(/\n$/, '')
  if (chunks.length && normalize(version.body) === normalize(doc.body)) note.textContent += '　正文仅换行不同'
  content.append(note)
  function block(kind, text) {
    const line = document.createElement('div')
    line.className = 'kb-history-' + kind
    line.textContent = text
    content.append(line)
  }
  if (doc.title !== version.title) {
    block('remove', '标题 · ' + version.title)
    block('add', '标题 · ' + doc.title)
  } else block('same', '标题 · ' + doc.title)
  if (!chunks.length) block('same', '正文没有变化')
  for (const { kind, text } of chunks) block(kind, text)
}

const reasonLabels = {
  auto: '自动保存',
  manual: '手动保存',
  restore: '恢复版本',
  before_restore: '恢复前',
  before_save: '变更前',
  rename: '重命名',
  initial: '初始版本',
}
const dates = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'medium' })
function row(item) {
  return `<button type="button" data-version="${esc(item.revision)}" title="${esc(item.title)}">
    <strong>版本 ${esc(item.revision)}</strong><span>${esc(reasonLabels[item.reason] || '历史记录')}</span>
    <small>${dates.format(item.createdAt)}</small></button>`
}

export function showHistory({ overlay, request, doc, restore, signal }) {
  overlay.show(`<div class="kb-history">
    <div class="kb-heading"><h2>历史版本</h2><small>当前版本 ${esc(doc.revision)}</small>${button('cancel', 'x', '关闭')}</div>
    <div class="kb-history-grid">
      <div class="kb-history-list" aria-label="版本列表"></div>
      <div class="kb-history-detail">
        <div class="kb-history-controls" hidden>
          <button type="button" data-history="view">查看原文</button>
          <button type="button" data-history="diff">对比当前版本</button>
        </div>
        <div class="kb-history-content" tabindex="0"></div>
        <div class="kb-history-restore" hidden>
          <small></small>
          <button type="button" class="primary" data-history="restore">恢复此版本</button>
          <button type="button" class="line" data-history="back" hidden>取消</button>
          <button type="button" class="primary" data-history="confirm" hidden>确认恢复</button>
        </div>
        <output role="alert"></output>
      </div>
    </div>
  </div>`)
  const panel = overlay.dialog.querySelector('.kb-history')
  const find = (selector) => panel.querySelector(selector)
  const action = (key) => find('[data-history=' + key + ']')
  const list = find('.kb-history-list')
  const content = find('.kb-history-content')
  const controls = find('.kb-history-controls')
  const footer = find('.kb-history-restore')
  const note = footer.querySelector('small')
  const error = find('output')
  let sequence = 0,
    version,
    comparing = false,
    busy = false
  const active = (id) => !signal.aborted && panel.isConnected && id === sequence
  function reveal() {
    list.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }
  const observer = new ResizeObserver(reveal)
  observer.observe(list)
  overlay.dialog.addEventListener('close', () => observer.disconnect(), { once: true })

  function confirm(enabled) {
    action('restore').hidden = enabled
    action('confirm').hidden = action('back').hidden = !enabled
    note.textContent = enabled ? `将恢复版本 ${version.revision} 的标题和正文。当前内容会保留为历史版本。` : ''
  }
  function draw() {
    confirm(false)
    action('view').setAttribute('aria-pressed', String(!comparing))
    action('diff').setAttribute('aria-pressed', String(comparing))
    content.replaceChildren()
    if (comparing) compare(content, version, doc)
    else {
      const title = document.createElement('h3')
      title.textContent = version.title
      content.append(title, version.body || '（空白文档）')
    }
    content.scrollTop = 0
    const first = content.querySelector('.kb-history-remove, .kb-history-add')
    if (first) content.scrollTop = first.getBoundingClientRect().top - content.getBoundingClientRect().top - 80
  }
  async function load(target) {
    const id = ++sequence
    version = null
    controls.hidden = footer.hidden = true
    error.textContent = ''
    content.textContent = '正在读取…'
    try {
      if (!target) {
        const rows = await request(query('history', { id: doc.id }))
        if (!active(id)) return
        if (!rows?.length) {
          content.textContent = '暂无历史版本'
          return
        }
        list.innerHTML = rows.map(row).join('')
        target = list.firstElementChild
      }
      list.querySelector('[aria-current]')?.removeAttribute('aria-current')
      target.setAttribute('aria-current', 'true')
      reveal()
      const result = await request(query('version', { id: doc.id, revision: target.dataset.version }))
      if (!active(id)) return
      version = result
      controls.hidden = false
      footer.hidden = version.title === doc.title && version.body === doc.body
      draw()
    } catch (e) {
      if (!active(id)) return
      content.innerHTML = '<button type="button" class="line" data-history="retry">重试</button>'
      error.textContent = e.message === 'PAIR' ? '配对已失效，请重新配对。' : '读取版本失败，请重试。'
    }
  }
  async function submit() {
    busy = true
    panel.inert = true
    error.textContent = ''
    note.textContent = '正在恢复…'
    try {
      await restore(version.revision)
    } catch (e) {
      if (!panel.isConnected || signal.aborted) return
      busy = panel.inert = false
      confirm(false)
      error.textContent =
        e.status === 409
          ? '版本已改变，请查看最新内容后再恢复。'
          : e.message === 'PAIR'
            ? '配对已失效，请重新配对。'
            : e instanceof TypeError
              ? '连接失败，请检查网络后重试。'
              : e.message
    }
  }
  panel.onclick = (event) => {
    if (busy) return
    const target = event.target.closest('button')
    if (!target) return
    if (target.dataset.version) return load(target)
    const key = target.dataset.history
    if (key === 'retry') return load(list.querySelector('[aria-current]'))
    if (!version) return
    if (key === 'restore' || key === 'back') confirm(key === 'restore')
    if (key === 'confirm') return submit()
    if (key === 'view' || key === 'diff') {
      comparing = key === 'diff'
      draw()
    }
  }
  return load()
}
