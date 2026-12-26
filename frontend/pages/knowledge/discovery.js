import { esc, icon } from '../../shared/ui.js'
import { button, preference, remember, query } from './tree.js'
import { tagPanel, tagDot } from './tags.js'

const layout = `
<div class="kb-discovery">
  <header>${icon('search', 20)}
    <input autofocus data-search="query" type="search" placeholder="搜索文档、知识库、标签" aria-label="搜索关键词"
      autocomplete="off" maxlength="200" role="combobox" aria-expanded="true" aria-controls="kb-results" enterkeyhint="search">
    <button data-search="clear" aria-label="清空关键词" title="清空关键词">清空</button>
    <button data-search="filters" aria-expanded="false" aria-controls="kb-search-options">筛选</button>
    ${button('cancel', 'x', '关闭搜索')}
  </header>
  <div class="kb-search-options" id="kb-search-options" hidden>
    <label>范围<select name="scope"><option value="all">全部搜索</option><option value="title">仅标题</option><option value="body">仅正文</option><option value="daily">每日笔记</option></select></label>
    <label>知识库<select name="bookId"><option value="">所有知识库</option></select></label>
    <label>排序<select name="sort"><option value="relevance">相关度</option><option value="recent">最近修改</option></select></label>
    <label>更新自<input type="date" name="from" min="1970-01-01"></label>
    <label>更新至<input type="date" name="to" min="1970-01-01"></label>
    <button data-search="reset">重置筛选</button>
    <div class="kb-filter-tags"></div>
    <div class="kb-filter-error" role="alert"></div>
  </div>
  <div class="kb-discovery-body">
    <div class="kb-search-history"></div>
    <div id="kb-results" role="listbox" aria-label="搜索结果"></div>
    <div role="status"></div>
    <button data-search="more" hidden>加载更多</button>
  </div>
  <footer><small>↑ ↓ 选择　Enter 打开　Esc 关闭</small>
    <span aria-live="polite"></span><button data-search="rebuild">重建索引</button>
  </footer>
</div>`

// 先对原文做字面匹配，再逐段转义，避免把用户输入或文档内容当作 HTML。
function highlight(text, term) {
  if (!text || !term) return esc(text)
  const pattern = term.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return text
    .split(new RegExp('(' + pattern + ')', 'iu'))
    .map((part, i) => (i % 2 ? '<mark>' + esc(part) + '</mark>' : esc(part)))
    .join('')
}

function row(item, index, term) {
  const mark = (text) => highlight(text, term)
  const location =
    item.kind === 'document' || item.kind === 'note'
      ? [item.book, item.path, item.day].filter(Boolean).map(mark).join(' / ')
      : item.kind === 'tag'
        ? '标签 · 查看文档'
        : '知识库'
  const labels = (item.tags || []).map((t) => `<span>${tagDot(t.color)}${mark(t.name)}</span>`).join('')
  return `<button data-result="${index}" id="kb-result-${index}" role="option" aria-selected="false">
    <strong>${mark(item.title)}</strong>
    <small>${location || (item.kind === 'note' ? '快速笔记' : '文档')} · ${new Date(item.updatedAt).toLocaleString('zh-CN')}</small>
    ${item.summary ? '<span class="kb-snippet">' + mark(item.summary) + '</span>' : ''}
    ${labels ? '<span class="kb-result-tags">' + labels + '</span>' : ''}
  </button>`
}

function boundary(value, end = false) {
  if (!value) return ''
  const date = new Date(value + 'T00:00:00')
  if (end) date.setDate(date.getDate() + 1)
  return date.getTime()
}

export function discovery({ root, overlay, request, signal, problem, openResult, refresh }) {
  const viewport = window.visualViewport
  const resize = () => root.style.setProperty('--kb-dvh', (viewport?.height || window.innerHeight) + 'px')
  viewport?.addEventListener('resize', resize, { signal })
  resize()
  const tags = (docId = '') => tagPanel({ overlay, request, search, refresh, docId, problem })
  function search(tagId = '', scope = 'all') {
    overlay.show(layout)
    const panel = overlay.dialog.firstElementChild
    const find = (s) => panel.querySelector(s)
    const input = find('[data-search=query]')
    const options = find('.kb-search-options')
    const list = find('#kb-results')
    const status = find('[role=status]')
    const more = find('[data-search=more]')
    const history = find('.kb-search-history')
    const selected = new Set(tagId ? [tagId] : [])
    let rows = [],
      cursor = -1,
      generation = 0,
      timer,
      composing = false
    const key = 'search.history'
    const stored = preference(key, [])
    let recent = Array.isArray(stored) ? stored.filter((x) => typeof x === 'string').slice(0, 8) : []
    const term = () => input.value.trim()

    function filters(open) {
      options.hidden = !open
      find('[data-search=filters]').setAttribute('aria-expanded', String(open))
    }
    async function loadOptions() {
      const error = find('.kb-filter-error')
      error.textContent = ''
      try {
        const [books, labels] = await Promise.all([request('books'), request('tags')])
        if (!panel.isConnected) return
        find('[name=bookId]').insertAdjacentHTML(
          'beforeend',
          books.map((b) => `<option value="${esc(b.id)}">${esc(b.name)}</option>`).join(''),
        )
        find('.kb-filter-tags').innerHTML = labels.length
          ? '同时包含 ' +
            labels
              .map(
                (t) =>
                  `<label><input type="checkbox" value="${esc(t.id)}" ${selected.has(t.id) ? 'checked' : ''}>${tagDot(t.color)}${esc(t.name)}</label>`,
              )
              .join('')
          : '暂无标签'
      } catch (e) {
        if (!panel.isConnected) return
        if (e.message === 'PAIR') return problem(e)
        error.innerHTML = esc(e.message) + '<button data-search="options">重试加载选项</button>'
      }
    }
    function showHistory() {
      history.innerHTML =
        term() || selected.size || !recent.length
          ? ''
          : '最近搜索 ' +
            recent.map((q, i) => `<button data-search="recent" data-index="${i}">${esc(q)}</button>`).join('') +
            '<button data-search="forget">清除历史</button>'
    }
    function select(index) {
      list.children[cursor]?.setAttribute('aria-selected', 'false')
      cursor = index
      const active = list.children[index]
      active.setAttribute('aria-selected', 'true')
      input.setAttribute('aria-activedescendant', active.id)
      active.scrollIntoView({ block: 'nearest' })
    }
    function open(index) {
      if (!rows[index] || composing) return
      const q = term()
      if (q) {
        recent = [q, ...recent.filter((x) => x !== q)].slice(0, 8)
        remember(key, recent)
      }
      openResult(rows[index], q)
    }
    async function load() {
      if (!panel.isConnected || composing) return
      const seq = ++generation
      const value = (name) => find('[name=' + name + ']').value
      const from = boundary(value('from')),
        to = boundary(value('to'), true)
      if (to && from >= to) {
        status.textContent = '结束日期不能早于开始日期'
        return
      }
      const q = term(),
        offset = rows.length
      status.textContent = '正在搜索…'
      more.hidden = true
      try {
        const data = await request(
          query('search', {
            q,
            scope: value('scope'),
            bookId: value('bookId'),
            sort: value('sort'),
            tags: [...selected].join(','),
            from,
            to,
            offset,
          }),
        )
        if (seq !== generation || !panel.isConnected) return
        list.insertAdjacentHTML('beforeend', data.items.map((item, i) => row(item, offset + i, q)).join(''))
        rows.push(...data.items)
        more.hidden = !data.more
        status.textContent = rows.length
          ? (data.more ? '已显示 ' : '共 ') +
            rows.length +
            ' 项' +
            (data.engine === 'fallback' ? ' · 当前使用兼容搜索' : '')
          : '没有匹配结果，请调整关键词或筛选条件'
        if (rows.length && !offset) {
          cursor = 0
          list.children[0].setAttribute('aria-selected', 'true')
          input.setAttribute('aria-activedescendant', list.children[0].id)
        }
      } catch (e) {
        if (seq !== generation || !panel.isConnected) return
        if (e.message === 'PAIR') return problem(e)
        status.innerHTML = esc(e.message) + '<button data-search="retry">重试</button>'
      }
    }
    function reset(delay = 0) {
      ++generation
      clearTimeout(timer)
      rows = []
      cursor = -1
      input.removeAttribute('aria-activedescendant')
      list.replaceChildren()
      status.textContent = ''
      more.hidden = true
      list.parentElement.scrollTop = 0
      showHistory()
      const count =
        selected.size +
        [...options.querySelectorAll('select,input[type=date]')].filter((el) =>
          el.tagName === 'SELECT' ? el.selectedIndex > 0 : !!el.value,
        ).length
      find('[data-search=filters]').textContent = count ? '筛选·' + count : '筛选'
      if (!composing) timer = setTimeout(load, delay)
    }
    async function rebuild(control) {
      const note = find('footer span')
      control.disabled = true
      note.textContent = '重建中…'
      try {
        const result = await request('search/rebuild', {})
        if (!panel.isConnected) return
        note.textContent = result.engine === 'trigram' ? '索引已重建' : '当前环境使用兼容搜索'
        reset()
      } catch (e) {
        if (!panel.isConnected) return
        if (e.message === 'PAIR') return problem(e)
        note.textContent = e.message
      } finally {
        control.disabled = false
      }
    }
    input.oncompositionstart = () => {
      composing = true
      reset()
    }
    input.oncompositionend = () => {
      composing = false
      reset(220)
    }
    input.oninput = () => reset(220)
    input.onkeydown = (e) => {
      if (composing || e.isComposing || e.keyCode === 229) return
      if (e.key === 'Escape') {
        e.preventDefault()
        overlay.close()
      }
      if (!rows.length) return
      if (['ArrowDown', 'ArrowUp', 'Enter'].includes(e.key)) {
        e.preventDefault()
        if (e.key === 'Enter') open(cursor)
        else select((cursor + (e.key === 'ArrowDown' ? 1 : -1) + rows.length) % rows.length)
      }
    }
    options.onchange = (e) => {
      const el = e.target
      if (el.type === 'checkbox') {
        if (el.checked) selected.add(el.value)
        else selected.delete(el.value)
      }
      reset()
    }
    panel.onclick = (e) => {
      const control = e.target.closest('button')
      if (!control) return
      if (control.hasAttribute('data-result')) return open(+control.dataset.result)
      switch (control.dataset.search) {
        case 'clear':
        case 'recent':
          input.value = recent[control.dataset.index] || ''
          input.focus()
          return reset()
        case 'forget':
          recent = []
          remember(key, recent)
          return showHistory()
        case 'filters':
          return filters(options.hidden)
        case 'reset':
          selected.clear()
          options.querySelectorAll('select').forEach((el) => (el.selectedIndex = 0))
          options.querySelectorAll('input').forEach((el) => {
            if (el.type === 'checkbox') el.checked = false
            else el.value = ''
          })
          return reset()
        case 'options':
          return loadOptions()
        case 'more':
        case 'retry':
          return load()
        case 'rebuild':
          return rebuild(control)
      }
    }
    find('[name=scope]').value = scope
    filters(!!tagId || scope !== 'all')
    loadOptions()
    reset()
  }
  return { search, tags }
}
