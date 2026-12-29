import { $, empty, esc } from '../shared/ui.js'
import { pageSize, s, selectDay } from '../shared/state.js'
import { add, monthStart } from '../shared/dates.js'
import { dialog } from '../shared/forms.js'
import { api, startSession, records } from '../shared/api.js'
import { writeOnce } from '../shared/async.js'
import { subscribeChange } from '../shared/changes.js'
import { templates } from '../pages/home/overview.js'
import { chooser, editor, saveRecord } from '../pages/records/editor.js'
import { search } from '../pages/records/list.js'
import { openNote, writing } from './note-dialog.js'
import { saveSettings, settingsAction, tests } from '../pages/settings/channels.js'
import { closeBinding, error, modal, show, toast } from './dialog.js'
import { activeCalendar, activeCounts, activeNotebook, currentPage, go, navigate, render } from './navigation.js'
import { countEvents } from '../pages/countdown/api.js'
import { announceHealth } from '../shared/health-sync.js'
import { connectRecords, syncRecords, writeRecord } from '../shared/habit-data.js'
import { offlineHome } from '../shared/habit-offline.js'
import { initHabitInstall } from '../shared/habit-install.js'
import { requestId } from '../pages/tasks/drafts.js'
import { startNotices } from '../pages/tasks/notices.js'
import { bookAction, canLeave, changeMonth, dirty, edited, financialForm, ledgerAction, ledgerSubmit, openMoney } from '../pages/ledger/ledger.js'

let editing

// 复用主导航。选择目的地时替换临时项，避免返回时多退一次。
let closeHabitMenu
function openHabitMenu(trigger) {
  const side = $('#side'), url = location.href
  const mobile = matchMedia('(max-width: 980px)')
  const owner = new AbortController()
  const {signal} = owner
  history.pushState({...history.state,habitMenu:true},'',url)
  document.body.classList.add('open')
  const behind = [...document.querySelectorAll('main:not([inert]),#bottom:not([inert])')]
  behind.forEach(el=>{ el.inert=true })
  side.setAttribute('role','dialog')
  side.setAttribute('aria-modal','true')
  side.setAttribute('aria-label','导航')
  side.querySelector('.selected')?.focus()
  closeHabitMenu = destination => {
    owner.abort()
    closeHabitMenu = null
    document.body.classList.remove('open')
    behind.forEach(el=>{ el.inert=false })
    for (const key of ['role','aria-modal','aria-label']) side.removeAttribute(key)
    if (location.href!==url) return
    trigger?.focus({preventScroll:true})
    if (destination && location.hash!=='#'+destination) location.replace('#'+destination)
    else if (history.state?.habitMenu) history.back()
  }
  side.querySelector('.brand').addEventListener('click',e=>{
    e.preventDefault()
    closeHabitMenu('home')
  },{signal})
  window.addEventListener('popstate',()=>closeHabitMenu(),{signal})
  mobile.addEventListener('change',()=>closeHabitMenu(),{signal})
}

async function init(code,reconnecting=false) {
  let info
  try { info = await startSession(code) }
  catch (e) {
    if (!code && !reconnecting && e instanceof TypeError && await offlineHome(()=>init(undefined,true))) return
    throw e
  }
  Object.assign(s,info)
  connectRecords(info)
  modal.close()
  try { await navigate(location.hash.slice(1)) }
  finally { syncRecords() }
  startNotices()
}

async function update(path, body, msg) {
  const page = currentPage(), instance = s.instance
  const owner = modal.open ? modal.firstElementChild : null
  const quick = $('#quick input')
  const initialTitle = owner ? editing?.title : body.title
  const kind = body.kind || s.rows.find(r=>r.id===body.id)?.kind
  if (path==='health' && body.action==='drink') {
    const result=await writeRecord(path,body,'饮水 +250 mL')
    if (result.needsPair) return toast('饮水已暂存，请重新配对后同步')
    if (result.pendingSync) return toast('饮水已保存在本机，可在健康管理查看同步状态')
  } else await writeOnce(async () => {
    const receipt = await api(path, body)
    const valid = path === 'save'
      ? Number.isSafeInteger(receipt?.id) && receipt.id > 0 && (!body.id || receipt.id === body.id) && receipt.kind === body.kind
      : receipt?.ok === true
    if (!valid) throw new TypeError('写入回执不完整')
  })
  if (path==='health' || path==='settings' && body.goal!=null ||
      ['save','delete','check'].includes(path) && ['water','weight','sport','med','habit'].includes(kind)) {
    announceHealth(instance)
  }
  const current = owner && modal.open && owner === modal.firstElementChild
  if (current) modal.close()
  if (page !== currentPage() || instance !== s.instance) return toast(msg)
  if (path === 'save' && !body.id) {
    if (current && body.date && s.page === 'calendar') selectDay(body.date)
    if (body.kind === 'task' && quick && quick.value === initialTitle) quick.value = ''
  }
  if (s.page === 'ledger' && path === 'save' && ['expense', 'income'].includes(body.kind)) {
    selectDay(body.date)
    s.offset = 0
    changeMonth()
  }
  if (path === 'settings' && body.kind) delete tests[body.kind]
  try {
    if (path === 'settings') {
      const info = await page.info.run(({ signal }) => api('info', null, undefined, signal))
      if (!info || page !== currentPage()) return toast(msg)
      Object.assign(s, info)
    }
    await render()
  } catch (e) {
    if (e.message === 'PAIR') throw e
    toast(msg + '，列表刷新失败，请重新加载页面')
    return
  }
  toast(msg)
}

function openEditor(k, r = {}) {
  if (k === 'count') {
    editing = undefined
    if (!r.id && activeCounts()) return activeCounts().create()
    const owner = modal.firstElementChild, open = modal.open
    return currentPage().countEditor.run(async ({ current }) => {
      const { editCount } = await import('../pages/countdown/page.js')
      if (!current() || modal.firstElementChild !== owner || modal.open !== open) return
      await editCount(r.id, render, () => current() && modal.open === open)
    })
  }
  if (['expense','income'].includes(k)) return openMoney(k, r, render)
  editing = { kind: k, ...r }
  if (k === 'note') {
    if (activeNotebook()) return activeNotebook().compose()
    openNote(r, async (_, message) => {
      try {
        await render()
      } catch (e) {
        if (e.message === 'PAIR') return error(e)
        toast((message ? message + '，' : '') + '列表刷新失败，请重新加载页面')
      }
    })
    return
  }
  show(editor(k, r))
  if (k === 'task') modal.querySelector('#editor').dataset.task = ''
  if (k === 'habit') modal.querySelector('#editor').dataset.habit = ''
}
let waterBusy = false
async function quickWater() {
  if (waterBusy) return
  waterBusy = true
  try {
    await update('health', {action:'drink',instance:s.instance,requestId:requestId(),date:s.day,amount:250}, '已记录 250 mL')
  } finally { waterBusy = false }
}
// 切页和切日期时，旧首页会保留到新列表就绪。禁止将其输入提交到另一天或实例。
function staleHome() {
  const form = $('#quick')
  if (!form) return false
  const quick = currentPage().quick
  return quick?.form !== form || quick.day !== s.day || quick.instance !== s.instance
}

async function action(act,trigger) {
  if (staleHome() && /^(new|edit|mark|drink|template|jump)(:|$)/.test(act))
    return toast('页面正在切换或已失效，请刷新核对后再操作')
  if (bookAction(act)) return ledgerAction(act)
  const [cmd, arg] = act.split(':')
  const r = s.rows.find((x) => x.id === +arg)
  switch (cmd) {
    case 'retry-book':
      return render()
    case 'quick-money':
      return openMoney('', null, render)
    case 'go':
      if (closeHabitMenu) return closeHabitMenu(arg)
      document.body.classList.remove('open')
      return go(arg)
    case 'menu':
      if (closeHabitMenu) return closeHabitMenu()
      if (document.body.classList.contains('habit-shell') && matchMedia('(max-width: 980px)').matches)
        return openHabitMenu(trigger)
      document.body.classList.toggle('open')
      break
    case 'new':
      if (arg === 'choose') return show(chooser())
      if (arg === 'task' && $('#quick[aria-busy]')) return toast('待办正在保存，请稍候')
      return openEditor(arg, arg === 'task' ? { title: $('#quick input')?.value || '' } : {})
    case 'edit':
      if (r.habitManaged) {
        if (s.page === 'calendar' && s.day > s.today) return toast('不能提前打卡，请选择今天或过去的日期')
        return go('habit/'+r.id+(s.page === 'calendar' && s.day ? '/'+s.day : ''))
      }
      return openEditor(r.kind, r)
    case 'close':
      if (!canLeave()) return
      if (writing) return writing.close()
      if (!modal.querySelector('#pairing')) modal.close()
      break
    case 'remove': {
      const original = modal.open && editing?.kind === 'habit' && editing.id === +arg ? editing : r
      if (confirm(original.kind === 'habit' ? '确定删除此习惯？打卡历史会保留。' : '确定删除这条记录？'))
        return update('delete', { id: original.id, taskVersion: original.taskVersion, habitVersion: original.habitVersion }, '记录已删除')
      break
    }
    case 'mark':
      return update(
        'check',
        { id: r.id, date: s.day, done: !r.done, taskVersion: r.taskVersion, habitVersion: r.habitVersion },
        r.done ? '已撤销' : r.kind === 'habit' ? '打卡成功' : '已完成',
      )
    case 'drink':
      if (s.habitHealthVersion && s.instance) return quickWater()
      return update('save', { kind: 'water', title: '喝水', amount: 250, date: s.day }, '已记录 250 mL')
    case 'template':
      return openEditor('habit', { date: s.day, title: templates[+arg] })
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
      return action('day:' + s.today)
    case 'day':
      if (arg < '1900-01-01' || arg > '9998-12-31') return toast('日期超出范围')
      if (s.page === 'ledger') {
        changeMonth()
        s.offset = 0
      }
      selectDay(arg)
      return render()
    case 'ledger-chat':
      s.openChat = true
      return go('assistant')
    case 'prev':
    case 'next': {
      const n = cmd === 'prev' ? -1 : 1
      const byMonth = s.page === 'calendar' || s.page === 'ledger'
      const next = byMonth ? monthStart(add(s.month, n < 0 ? -1 : 32)) : add(s.day, n)
      return action('day:' + (s.page === 'ledger' && next === monthStart(s.today) ? s.today : next))
    }
    case 'more':
    case 'back':
      s.offset += cmd === 'more' ? pageSize : -pageSize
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
      const page = currentPage(), today = s.today
      const result = await page.alerts.run(({ signal }) => Promise.all([
        records(today, '', 0, '', signal), countEvents(signal), import('../pages/countdown/page.js'),
      ]), today)
      if (!result || page !== currentPage() || today !== s.today) return
      const [day, events, { todayReminders }] = result
      const rows = day.filter(r => r.kind !== 'count' && r.remind && !r.done)
        .concat(todayReminders(events)).sort((a, b) => a.time.localeCompare(b.time))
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
    default:
      return settingsAction(cmd, arg, update)
  }
}

async function submit(form, submitter) {
  if (financialForm(form)) return ledgerSubmit(form, submitter)
  const v = Object.fromEntries(new FormData(form))
  switch (form.id) {
    case 'jump':
      modal.close()
      return action('day:' + v.date)
    case 'pairing':
      return init(v.code)
    case 'quick': {
      if (form.hasAttribute('aria-busy')) return
      if (staleHome()) return toast('页面正在切换或已失效，请刷新核对后再操作')
      const page = currentPage()
      form.setAttribute('aria-busy', 'true')
      try {
        await update('save', { title: v.title, kind: 'task', date: s.day }, '待办已添加')
        if (page === currentPage() && form.isConnected && !modal.open) form.elements.title.focus()
      } finally {
        form.removeAttribute('aria-busy')
      }
      break
    }
    case 'find':
      modal.close()
      s.q = v.q
      return go('search')
    case 'editor': {
      if (form.inert) return
      const active = () => modal.open && form.isConnected
      if (editing.kind === 'task' || editing.kind === 'habit') form.inert = true
      try {
        return await saveRecord(editing, v, update, active)
      } finally {
        form.inert = false
      }
    }
    default:
      return saveSettings(form, v, update)
  }
}

modal.addEventListener('change', (e) => {
  if (editing?.kind !== 'med' || !e.target.checked) return
  if (e.target.name === 'done') modal.querySelector('[name=remind]').checked = false
  if (e.target.name === 'remind') modal.querySelector('[name=done]').checked = false
})

async function run(button, handle) {
  if (button?.disabled) return
  const owner = modal.open ? modal.firstElementChild : null
  if (button) button.disabled = true
  try {
    await handle()
  } catch (err) {
    if (modal.open && owner !== modal.firstElementChild) toast(err.message === 'PAIR' ? '配对已失效' : err.message)
    else error(err)
  } finally {
    if (button) button.disabled = false
  }
}
modal.addEventListener('input', edited)
modal.addEventListener('change', edited)
document.addEventListener('submit', (e) => {
  e.preventDefault()
  run(e.submitter, () => submit(e.target, e.submitter))
})
document.addEventListener('click', (e) => {
  if (!e.target.closest('.book-more')) $('.book-more[open]')?.removeAttribute('open')
  const button = e.target.closest('[data-act]')
  if (button) run(button, () => action(button.dataset.act,button))
})
document.addEventListener('keydown', (e) => {
  if (s.page === 'ledger' && !modal.open && !e.isComposing && e.key === 'n' && !e.ctrlKey && !e.altKey && !e.metaKey && !e.target.matches('input,select,textarea')) {
    e.preventDefault()
    run(null, () => action('quick-money'))
  }
  if (modal.open && modal.querySelector('#editor[data-trade]') && (e.ctrlKey || e.metaKey) && e.key === 'Enter') {
    e.preventDefault()
    if (!e.isComposing && !e.repeat) modal.querySelector('#editor .primary').click()
  }
  const session = writing || (!modal.open && activeNotebook()?.writing())
  if (session && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    if (!e.isComposing && !e.repeat) session.flush().catch(error)
    return
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    if (!modal.open && !document.querySelector('#cw dialog[open],#th-dialog[open],#hp-dialog[open],.habit-shell dialog[open]')) show(search())
  }
  if (e.key === 'Escape' && !e.isComposing) {
    if (closeHabitMenu && !modal.open) return closeHabitMenu()
    if (!modal.open && !document.body.classList.contains('open') && e.target.type !== 'search') activeNotebook()?.escape()
    document.body.classList.remove('open')
    $('.book-more[open]')?.removeAttribute('open')
  }
})
window.addEventListener('hashchange', (event) => {
  if (writing || !canLeave()) return history.replaceState(null, '', event.oldURL)
  if (modal.open && financialForm(modal.querySelector('form'))) modal.close()
  closeBinding()
  navigate(location.hash.slice(1)).catch(error)
})
modal.addEventListener('cancel', (e) => {
  if (!canLeave()) e.preventDefault()
  if (writing) {
    e.preventDefault()
    Promise.resolve(writing.escape()).catch(error)
  }
  if (modal.querySelector('#pairing')) e.preventDefault()
})
window.addEventListener('beforeunload', (e) => {
  if (!writing?.changed() && !activeNotebook()?.writing()?.changed() && !dirty()) return
  e.preventDefault()
  e.returnValue = true
})
document.addEventListener('visibilitychange', () => {
  const session = writing || activeNotebook()?.writing()
  if (document.hidden && session?.changed()) session.flush().catch(error)
})

async function refresh() {
  if ($('#assistant-models[aria-busy], #model-service')) return
  if (document.hidden || modal.open || !s.today || $('input:focus, textarea:focus, select:focus, .book input:checked, .book form[data-dirty]') || $('#quick input')?.value) return
  const counts = activeCounts()
  const workspace = activeCalendar()
  if (workspace?.busy()) return
  const page = currentPage(), version = page.view.version
  if (page.info.busy) return
  return page.info.run(async ({ signal, current }) => {
    const info = await api('info', null, undefined, signal)
    if (!current() || version !== page.view.version) return
    if (counts !== activeCounts() || workspace !== activeCalendar() || workspace?.busy() || modal.open || $('#quick input')?.value) return
    if (workspace && info.instance !== s.instance) return workspace.lock()
    if (!workspace && s.day === s.today && info.today !== s.today) selectDay(info.today)
    Object.assign(s, info)
    await render()
  })
}
window.addEventListener('focus', () => refresh().catch(error))
subscribeChange('daybook:health-change', { instance: () => s.instance }, () => {
  if ((s.page==='home' || activeCalendar()?.valid()) && !modal.open) render().catch(error)
})
setInterval(() => {
  if (!activeCounts()) refresh().catch(error)
}, 60000)
initHabitInstall()
init().catch(error)
