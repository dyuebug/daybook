import { $, s, esc, meta, label, shell, home, list, stats, add, date, empty } from './ui.js'
import { dialog, chooser, editor, search, pairing, connection, settings, templates } from './forms.js'
import { notebook, writer, writingSession } from './notebook.js'
import { setupQQBinding } from './qq-binding.js'
import { api, startSession, unpair, calendarURL, records, metrics } from './api.js'

const modal = $('#modal')
const tests = {}
let config = {},
  editing,
  writing,
  closeQQ,
  channel,
  seq = 0,
  timeout
function toast(msg) {
  clearTimeout(timeout)
  const el = $('#toast')
  el.textContent = msg
  el.classList.add('visible')
  timeout = setTimeout(() => el.classList.remove('visible'), 2600)
}
function clearQQ() {
  closeQQ?.()
  closeQQ = null
}
modal.addEventListener('close', () => {
  if (!modal.open) clearQQ()
})
function closeQQDialog() {
  if (!closeQQ) return
  clearQQ()
  modal.close()
}
window.addEventListener('pagehide', closeQQDialog)
const show = (html) => {
  clearQQ()
  modal.innerHTML = html
  if (!modal.open) modal.showModal()
  modal.querySelector('[autofocus]')?.focus()
}
function error(e) {
  if (e.message === 'PAIR') {
    if (writing) {
      $('#writer output').textContent = '配对已失效，请先复制正文再重新配对。'
      return
    }
    const retry = modal.querySelector('#pairing')
    show(pairing())
    if (retry) error(new Error('配对码无效，请重新输入'))
    return
  }
  const target = modal.querySelector('form')
  if (!modal.open || !target) {
    toast(e.message)
    return
  }
  let out = target.querySelector('output')
  if (!out) {
    out = document.createElement('output')
    target.querySelector('.actions').before(out)
  }
  out.textContent = e.message
}
const monthStart = (d) => d.slice(0, 7) + '-01'
async function render() {
  const id = ++seq
  const k = s.page
  let data, others, ms, html, monthView
  if (k === 'calendar') {
    const start = add(s.month, -((date(s.month).getUTCDay() + 6) % 7))
    const end = add(start, 41)
    ;[data, ms, monthView] = await Promise.all([
      records(s.day),
      metrics(start, end > '9998-12-31' ? '9998-12-31' : end),
      import('./calendar.js'),
    ])
  } else if (k === 'home') {
    ;[data, others] = await Promise.all([records(s.day), records(s.today, 'count')])
  } else if (k === 'stats') ms = await metrics(add(s.today, 1 - s.span), s.today)
  else if (k === 'settings') {
    if (s.local) config = await api('settings')
  } else data = await records(s.day, k === 'search' ? 'all' : k, s.offset, k === 'search' ? s.q : '')
  if (id !== seq) return
  s.rows = data || []
  if (k === 'home') html = home(others)
  else if (k === 'calendar') html = monthView.calendar(ms)
  else if (k === 'stats') html = stats(ms)
  else if (k === 'settings') html = settings(config, tests)
  else {
    s.rows = data.slice(0, 50)
    html = k === 'note' ? notebook(data.length > 50) : list(data.length > 50)
  }
  shell()
  $('#view').innerHTML = html
}
function navigate(page) {
  document.body.classList.remove('open')
  s.page = Object.hasOwn(meta, page) ? page : 'home'
  s.offset = 0
  s.day = s.today
  s.month = monthStart(s.day)
  window.scrollTo(0, 0)
  return render()
}
const go = (k) => {
  if (location.hash === '#' + k) return navigate(k)
  location.hash = k
}
async function init(code) {
  Object.assign(s, await startSession(code))
  modal.close()
  await navigate(location.hash.slice(1))
}
async function update(path, body, msg) {
  await api(path, body)
  if (path === 'settings' && body.kind) delete tests[body.kind]
  modal.close()
  if (path === 'settings') Object.assign(s, await api('info'))
  await render()
  toast(msg)
}
function displayTest(kind, result) {
  tests[kind] = result
  const group = $('#view [data-act="test:' + kind + '"]')?.closest('.channel-row')
  if (!group) return
  const busy = result.state === 'pending'
  group.querySelector('fieldset').disabled = busy
  group.querySelector('.soft span').textContent = busy ? '发送中…' : '发送测试消息'
  let out = group.querySelector('.test-result')
  if (!out) {
    out = document.createElement('small')
    out.setAttribute('role', 'status')
    group.append(out)
  }
  out.className = 'test-result ' + result.state
  out.textContent = result.text
}
async function testChannel(kind) {
  if (tests[kind]?.state === 'pending') return
  const pending = { state: 'pending', text: '等待平台响应，最多约 15 秒…' }
  displayTest(kind, pending)
  let result
  try {
    const response = await api('settings', { action: 'test', kind })
    if (!response.ok) throw new Error('没有收到有效回执，请检查接收端')
    result = {
      state: 'success',
      text:
        kind === 'email'
          ? '测试邮件已获服务器受理，请查看收件箱或垃圾邮件。'
          : '测试消息已获平台受理，请在接收端确认。',
    }
  } catch (e) {
    result = {
      state: 'failure',
      text: e instanceof TypeError ? '连接中断，测试结果未知，请先检查接收端。' : e.message,
    }
  }
  if (tests[kind] !== pending) return
  result.text = new Date().toLocaleTimeString('zh-CN', { hour12: false }) + ' · ' + result.text
  displayTest(kind, result)
}
function openEditor(k, r = {}) {
  editing = { kind: k, ...r }
  if (k === 'note') {
    show(writer(r))
    writing = writingSession($('#writer'), r, api, async (message) => {
      writing = null
      modal.close()
      if (message) toast(message)
      try {
        await render()
      } catch (e) {
        if (e.message === 'PAIR') throw e
        toast((message ? message + '，' : '') + '列表刷新失败，请重新加载页面')
      }
    })
    return
  }
  show(editor(k, r))
}
async function action(act) {
  const [cmd, arg] = act.split(':')
  const r = s.rows.find((x) => x.id === +arg)
  switch (cmd) {
    case 'go':
      document.body.classList.remove('open')
      return go(arg)
    case 'menu':
      document.body.classList.toggle('open')
      break
    case 'new':
      if (arg === 'choose') return show(chooser())
      return openEditor(arg, arg === 'task' ? { title: $('#quick input')?.value || '' } : {})
    case 'edit':
      return openEditor(r.kind, r)
    case 'close':
      if (writing) return writing.close()
      if (!modal.querySelector('#pairing')) modal.close()
      break
    case 'font':
      return writing.font(arg)
    case 'focus-mode':
      return writing.focus()
    case 'save-note':
      return writing.persist(false)
    case 'discard-note':
      return writing.persist(true, true)
    case 'remove':
      if (confirm(r.kind === 'habit' ? '确定删除习惯及其全部打卡历史？' : '确定删除这条记录？'))
        return update('delete', { id: r.id }, '记录已删除')
      break
    case 'mark':
      return update(
        'check',
        { id: r.id, date: s.day, done: !r.done },
        r.done ? '已撤销' : r.kind === 'habit' ? '打卡成功' : '已完成',
      )
    case 'drink':
      return update('save', { kind: 'water', title: '喝水', amount: 250, date: s.day }, '已记录 250 mL')
    case 'template':
      return update('save', { kind: 'habit', date: s.day, title: templates[+arg] }, '已添加每日习惯')
    case 'jump':
      return show(
        dialog(
          '跳转到指定日期',
          `<label>日期<input type="date" name="date" value="${s.day}" min="1900-01-01" max="9998-12-31" required></label>`,
          'jump',
          '查看',
        ),
      )
    case 'today':
      s.day = s.today
      s.month = monthStart(s.day)
      return render()
    case 'day':
      if (arg < '1900-01-01' || arg > '9998-12-31') return toast('日期超出范围')
      s.day = arg
      s.month = monthStart(arg)
      return render()
    case 'prev':
    case 'next': {
      const n = cmd === 'prev' ? -1 : 1
      if (s.page === 'calendar') {
        return action('day:' + monthStart(add(s.month, n < 0 ? -1 : 32)))
      } else s.day = add(s.day, n)
      return render()
    }
    case 'more':
    case 'back':
      s.offset += cmd === 'more' ? 50 : -50
      window.scrollTo(0, 0)
      return render()
    case 'span':
      s.span = +arg
      return render()
    case 'chart':
      s.chart = arg
      return render()
    case 'search':
      return show(search())
    case 'alerts': {
      const rows = (await records(s.today)).filter((r) => r.remind && !r.done)
      if (modal.open) return
      show(
        dialog(
          '今日提醒',
          rows.map((r) => `<div class="row"><b>${r.time}</b>${esc(r.title)}</div>`).join('') ||
            empty('calendar', '今天没有待发送的事项') + `<p>新建待办、习惯、用药或倒数日时可以开启通知。</p>`,
        ),
      )
      break
    }
    case 'copy':
      await navigator.clipboard.writeText(arg === 'feed' ? calendarURL(config.feed) : config.pair)
      toast('已复制，请妥善保管')
      break
    case 'reset':
      if (confirm('重置后旧' + (arg === 'pair' ? '配对码' : '订阅链接') + '将立即失效，继续？'))
        return update('settings', { action: arg }, '已重置')
      break
    case 'unpair':
      unpair()
      location.reload()
      break
    case 'connect':
      channel = arg
      show(connection(arg))
      if (arg === 'qq') closeQQ = setupQQBinding($('#connection'))
      break
    case 'test':
      return testChannel(arg)
    case 'disconnect':
      if (confirm('确定断开并删除该渠道的配置？'))
        return update('settings', { action: 'disconnect', kind: arg }, '通知渠道已断开')
      break
  }
}
async function submit(form) {
  const v = Object.fromEntries(new FormData(form))
  switch (form.id) {
    case 'writer':
      return writing.persist(true)
    case 'jump':
      modal.close()
      return action('day:' + v.date)
    case 'pairing':
      return init(v.code)
    case 'quick':
      await update('save', { title: v.title, kind: 'task', date: s.day }, '待办已添加')
      $('#quick input').focus()
      break
    case 'find':
      modal.close()
      s.q = v.q
      return go('search')
    case 'editor': {
      const k = editing.kind
      const rec = {
        title: label(k),
        ...editing,
        ...v,
        remind: !!v.remind,
        done: k === 'med' ? !!v.done : !!editing.done,
      }
      for (const key of ['amount', 'distance', 'kcal']) rec[key] = Number(rec[key] || 0)
      if (
        rec.remind &&
        s.local &&
        !Object.keys((await api('settings')).channels).length &&
        !confirm('尚未连接通知渠道。先保存记录，稍后去设置中连接？')
      )
        return
      if (rec.remind && !rec.time) throw new Error('请为提醒选择时间')
      if (rec.remind && rec.done && k === 'med') throw new Error('项目已完成，请取消提醒或取消完成状态')
      if (!rec.id && s.page === 'calendar') {
        s.day = rec.date
        s.month = monthStart(rec.date)
      }
      return update('save', rec, '已保存' + label(k))
    }
    case 'connection':
      if (form.dataset.binding) return
      if (v.port) v.port = Number(v.port)
      return update(
        'settings',
        { action: 'connect', kind: channel, config: v },
        form.querySelector('.qq-bind .success') ? 'QQ 机器人已绑定' : '已保存，可点击「发送测试消息」验证',
      )
    case 'goal':
      return update('settings', { action: 'goal', goal: +v.goal }, '饮水目标已更新')
  }
}
modal.addEventListener('change', (e) => {
  if (editing?.kind !== 'med' || !e.target.checked) return
  if (e.target.name === 'done') modal.querySelector('[name=remind]').checked = false
  if (e.target.name === 'remind') modal.querySelector('[name=done]').checked = false
})
document.addEventListener('submit', async (e) => {
  e.preventDefault()
  const button = e.submitter
  if (button?.disabled) return
  if (button) button.disabled = true
  try {
    await submit(e.target)
  } catch (err) {
    error(err)
  } finally {
    if (button) button.disabled = false
  }
})
document.addEventListener('click', async (e) => {
  const button = e.target.closest('[data-act]')
  if (!button) return
  const autoDisable = !button.closest('#writer')
  if (autoDisable) button.disabled = true
  try {
    await action(button.dataset.act)
  } catch (err) {
    error(err)
  } finally {
    if (autoDisable) button.disabled = false
  }
})
document.addEventListener('keydown', (e) => {
  if (writing && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    if (!e.isComposing && !e.repeat) writing.persist(false).catch(error)
    return
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    if (!modal.open) show(search())
  }
  if (e.key === 'Escape') document.body.classList.remove('open')
})
window.addEventListener('hashchange', () => {
  closeQQDialog()
  navigate(location.hash.slice(1)).catch(error)
})
modal.addEventListener('cancel', (e) => {
  if (writing) {
    e.preventDefault()
    Promise.resolve(writing.escape()).catch(error)
  }
  if (modal.querySelector('#pairing')) e.preventDefault()
})
window.addEventListener('beforeunload', (e) => {
  if (!writing?.changed()) return
  e.preventDefault()
  e.returnValue = true
})
async function refresh() {
  if (document.hidden || modal.open || !s.today || $('input:focus') || $('#quick input')?.value) return
  const info = await api('info')
  if (s.day === s.today && info.today !== s.today) {
    s.day = info.today
    s.month = monthStart(s.day)
  }
  Object.assign(s, info)
  await render()
}
window.addEventListener('focus', () => refresh().catch(error))
setInterval(() => refresh().catch(error), 60000)
init().catch(error)
