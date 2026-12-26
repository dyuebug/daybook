import { esc, icon } from '../../shared/ui.js'
import { add, cn, date } from '../../shared/dates.js'
import { button, query } from './tree.js'
import { form } from './forms.js'

const zone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || ''
const control = (action, text, label = text) =>
  `<button type="button" data-day="${action}" aria-label="${label}">${text}</button>`

export function daily({ overlay, request, signal, visit, search, problem }) {
  const { dialog } = overlay
  let opening = false
  async function open(day = '', panel) {
    if (opening) return
    opening = true
    if (panel) panel.inert = true
    try {
      const entry = await request('daily/open', { date: day, zone: zone() })
      if (!signal.aborted && (!panel || panel.isConnected)) visit(entry.bookId + '/' + entry.id)
    } catch (e) {
      if (!panel || panel.isConnected) problem(e)
    } finally {
      opening = false
      if (panel) panel.inert = false
    }
  }

  function settings(info, books, selected) {
    const s = info.settings
    const options = books
      .map((b) => `<option value="${esc(b.id)}" ${s.bookId === b.id ? 'selected' : ''}>${esc(b.name)}</option>`)
      .join('')
    overlay.show(
      form(
        '每日笔记设置',
        `
      <label>新笔记保存到<select name="bookId" required>${options}</select></label>
      <small>按「每日笔记 / 年 / 月」归档。已有笔记保持原位置。</small>
      <label>时区<input name="timezone" maxlength="96" autocomplete="off" placeholder="跟随设备 · ${esc(zone())}" value="${esc(s.timezone)}"></label>
      <small>留空跟随设备，也可填写 Asia/Shanghai 等时区名。</small>
      <label>Markdown 模板<textarea name="template" rows="9" maxlength="16384"></textarea></label>
      <small>{{date}} 为日期，{{weekday}} 为星期。最多 16 KiB。${control('default', '还原默认模板')}</small>`,
        '保存设置',
      ),
    )
    const editor = dialog.querySelector('form')
    editor.elements.template.value = s.template
    editor.querySelector('[data-day=default]').onclick = () => {
      editor.elements.template.value = info.defaultTemplate
    }
    editor.onsubmit = async (e) => {
      e.preventDefault()
      e.stopPropagation()
      if (editor.inert) return
      editor.inert = true
      try {
        const data = Object.fromEntries(new FormData(editor))
        if (new Blob([data.template]).size > 16384) return problem(new Error('每日笔记模板不能超过 16 KiB，请缩短内容'))
        await request('daily/settings', { ...data, revision: s.revision })
        if (editor.isConnected) await show(data.timezone.trim() === s.timezone ? selected : '')
      } catch (err) {
        if (editor.isConnected) problem(err)
      } finally {
        editor.inert = false
      }
    }
  }

  async function show(selected = '') {
    overlay.show(`<div class="kb-daily">
      <div class="kb-heading"><h2>每日笔记</h2>${control('search', icon('search', 17), '搜索每日笔记')}${control('settings', icon('settings', 17), '每日笔记设置')}${button('cancel', 'x', '关闭')}</div>
      <div class="kb-day-month">${control('back', icon('chevron-left', 17), '上个月')}<input type="date" min="0001-01-01" max="9999-12-31" aria-label="选择日期">${control('next', icon('chevron-right', 17), '下个月')}</div>
      <div class="kb-day-grid"></div>
      <div class="kb-day-shortcuts">${control('yesterday', '昨天')}${control('today', '今天')}${control('tomorrow', '明天')}</div>
      <div class="kb-day-picked"><small></small><bdi></bdi><button class="primary" data-day="open" disabled>正在读取…</button></div>
      <output role="alert"></output></div>`)
    const panel = dialog.firstElementChild
    const find = (s) => panel.querySelector(s)
    const grid = find('.kb-day-grid')
    const field = find('input')
    const submit = find('[data-day=open]')
    const output = find('output')
    let info,
      books,
      month,
      days,
      serial = 0
    async function render(day) {
      if (!/^\d{4}-\d{2}-\d{2}$/.test(day) || day.startsWith('0000')) return
      selected = field.value = day
      const current = day.slice(0, 7)
      const seq = ++serial
      output.textContent = ''
      if (current !== month) {
        submit.disabled = true
        grid.textContent = '正在加载…'
        try {
          const rows = await request(query('daily/month', { month: current }))
          if (seq !== serial || !panel.isConnected) return
          days = new Map(rows.map((row) => [row.date, row.title]))
          month = current
        } catch (err) {
          if (seq !== serial || !panel.isConnected) return
          grid.innerHTML = control('retry', '重试')
          return problem(err)
        }
      }
      const start = current + '-01'
      const offset = (date(start).getUTCDay() + 6) % 7
      let html = Array.from('一二三四五六日', (x) => '<small>' + x + '</small>').join('')
      for (let i = 0; i < 31; i++) {
        const d = add(start, i)
        if (!d.startsWith(current)) break
        html += `<button data-date="${d}" aria-label="${cn(d)}${days.has(d) ? ' 已有笔记' : ''}" aria-pressed="${d === day}" class="${days.has(d) ? 'has-note' : ''}" ${i === 0 ? 'style="grid-column:' + (offset + 1) + '"' : ''} ${d === info.today ? 'aria-current="date"' : ''}>${i + 1}</button>`
      }
      grid.innerHTML = html
      find('.kb-day-picked small').textContent = cn(day) + ' · ' + (info.settings.timezone || zone() || '本地')
      find('bdi').textContent = days.get(day) || '这一天还没有笔记'
      submit.disabled = false
      submit.textContent = days.has(day) ? '打开笔记' : '新建笔记'
    }
    async function setup() {
      try {
        ;[info, books] = await Promise.all([request(query('daily', { zone: zone() })), request('books')])
        if (!panel.isConnected) return
        await render(selected || info.today)
      } catch (err) {
        if (panel.isConnected) {
          grid.innerHTML = control('retry', '重试')
          problem(err)
        }
      }
    }
    field.onchange = () => {
      if (info && field.validity.valid && field.value) render(field.value)
      else field.value = selected
    }
    panel.onclick = (e) => {
      const key = e.target.closest('button')?.dataset
      if (!key) return
      if (key.day === 'search') return search('', 'daily')
      if (key.day === 'retry') return setup()
      if (!info) return
      if (key.date) return render(key.date)
      switch (key.day) {
        case 'back':
          return render(add(selected.slice(0, 7) + '-01', -1).slice(0, 7) + '-01')
        case 'next':
          return render(add(selected.slice(0, 7) + '-01', 32).slice(0, 7) + '-01')
        case 'yesterday':
          return render(add(info.today, -1))
        case 'today':
          return render(info.today)
        case 'tomorrow':
          return render(add(info.today, 1))
        case 'open':
          return open(selected, panel)
        case 'settings':
          if (!books.length) {
            output.textContent = '请先返回首页新建知识库'
            return
          }
          return settings(info, books, selected)
      }
    }
    await setup()
  }
  return { show, open }
}
