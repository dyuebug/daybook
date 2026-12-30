import { openPalette, paletteOpen, paletteDirty, leavePalette } from '../pages/palette/panel.js'
import { general, startup } from '../shared/preferences.js'
import { openRecordDetail, detailOpen, leaveDetail, restoreDetail } from './detail.js'
import { $, empty, esc, icon } from '../shared/ui.js'
import { s, selectDay } from '../shared/state.js'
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
import { confirmDialog, error, feedback, modal, rememberTrigger, show, toast } from './dialog.js'
import { activeCalendar, activeCounts, activeNotebook, currentPage, go, navigate, render, turnPage } from './navigation.js'
import { countEvents } from '../pages/countdown/api.js'
import { announceHealth } from '../shared/health-sync.js'
import { connectRecords, syncRecords, writeRecord } from '../shared/habit-data.js'
import { offlineHome } from '../shared/habit-offline.js'
import { initHabitInstall } from '../shared/habit-install.js'
import { requestId } from '../pages/tasks/drafts.js'
import { startNotices } from '../pages/tasks/notices.js'
import { bookAction, canLeave, changeMonth, dirty, edited, financialForm, ledgerAction, ledgerSubmit, openMoney } from '../pages/ledger/ledger.js'

let editing, editingInstance

// 记录弹窗可跨 Hash 切页，保存和删除都应使用打开时的记录版本与实例。
function updateEditor(path, body, msg) {
  if (editingInstance !== s.instance)
    throw Object.assign(new Error('数据实例已改变，请先复制编辑内容，再刷新页面。'), { status: 409 })
  return update(path, body, msg, editing.kind)
}

// 移动菜单使用同地址的临时历史项。选择目的地时替换它，返回时不再经过空菜单。
let closeMenu
const narrow = matchMedia('(max-width: 980px)')
const touchTablet = matchMedia('(pointer: coarse) and (max-width: 1280px)')
const menuScreen = () => narrow.matches || (s.page === 'knowledge' && touchTablet.matches)
function openMenu(trigger, restore = false) {
  if (closeMenu || !menuScreen()) return
  const side = $('#side'), url = location.href
  const owner = new AbortController()
  const { signal } = owner
  if (!restore) history.pushState({ ...history.state, daybookMenu: true }, '', url)
  document.body.classList.add('open')
  const behind = [...document.querySelectorAll('main:not([inert]),#bottom:not([inert])')]
  behind.forEach(el => { el.inert = true })
  side.setAttribute('role', 'dialog')
  side.setAttribute('aria-modal', 'true')
  const selected = side.querySelector('.selected')
  const focus = selected?.getClientRects().length ? selected : side.querySelector('.brand')
  focus?.focus()
  closeMenu = (destination, popped = false) => {
    owner.abort()
    closeMenu = null
    document.body.classList.remove('open')
    behind.forEach(el => { el.inert = false })
    side.removeAttribute('role')
    side.removeAttribute('aria-modal')
    if (location.href !== url) return
    const fallback = $('#bottom [data-act=menu]')
    ;(trigger?.isConnected ? trigger : fallback)?.focus({ preventScroll: true })
    if (popped) return
    if (destination && location.hash !== '#' + destination) location.replace('#' + destination)
    else if (history.state?.daybookMenu) history.back()
  }
  side.addEventListener('click', e => {
    if (!e.target.closest('.brand')) return
    e.preventDefault()
    closeMenu('home')
  }, { signal })
  side.addEventListener('keydown', e => {
    if (e.key !== 'Tab') return
    const controls = [...side.querySelectorAll('a,button:enabled')].filter(el => el.getClientRects().length)
    const first = controls[0], last = controls.at(-1)
    if (e.target === (e.shiftKey ? first : last)) {
      e.preventDefault()
      ;(e.shiftKey ? last : first).focus()
    }
  }, { signal })
  const resized = () => { if (!menuScreen()) closeMenu() }
  narrow.addEventListener('change', resized, { signal })
  touchTablet.addEventListener('change', resized, { signal })
}

window.addEventListener('popstate', event => {
  if (closeMenu) closeMenu(null, true)
  else if (event.state?.daybookMenu && !modal.open) openMenu($('#bottom [data-act=menu]'), true)
})

// 软键盘会压缩可视视口。只在编辑时收起快捷栏，避免地址栏伸缩或捏合缩放误触。
function syncKeyboard() {
  const viewport = window.visualViewport
  const editing = document.activeElement?.matches('textarea,input:not([type=radio],[type=checkbox]),[contenteditable=true]')
  document.body.classList.toggle('nav-keyboard', !!(editing && viewport?.scale === 1 &&
    window.innerHeight - viewport.height > 120))
}
window.visualViewport?.addEventListener('resize', syncKeyboard)
document.addEventListener('focusin', syncKeyboard)
document.addEventListener('focusout', syncKeyboard)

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
  try {
    if (!location.hash) {
      const start = startup(s.instance)
      if (start !== 'home') history.replaceState(null, '', '#' + start)
    }
    await navigate(location.hash.slice(1))
    // 菜单是临时浮层。重载只恢复业务页，避免遮住首个可见操作。
    if (history.state?.daybookMenu) history.back()
  }
  finally { syncRecords() }
  startNotices()
}

// 同名待办也可能是下一条输入。回执只能清空提交时的那一版。
// 写入响应丢失时，同一张表单再次提交原内容必须沿用原请求号。
const quickRequests = new WeakMap()
const quickEdits = new WeakMap()
document.addEventListener('input', ({ target }) => {
  if (target.matches?.('#quick input')) quickEdits.set(target, (quickEdits.get(target) || 0) + 1)
})

async function update(path, body, msg, recordKind) {
  const page = currentPage(), instance = s.instance
  const owner = modal.open ? modal.firstElementChild : null
  const quick = $('#quick input')
  const revision = quickEdits.get(quick)
  const initialTitle = owner ? editing?.title : body.title
  const kind = recordKind || body.kind || s.rows.find(r=>r.id===body.id)?.kind
  if (path==='health' && body.action==='drink') {
    const result=await writeRecord(path,body,'饮水 +250 mL')
    if (result.needsPair) return toast('饮水已暂存，请重新配对后同步', 'pending')
    if (result.pendingSync) return toast('饮水已保存在本机，可在健康管理查看同步状态', 'pending')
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
  if (quick && body.requestId && quickRequests.get(quick.form) === body) quickRequests.delete(quick.form)
  if (path === 'save' && !body.id && body.kind === 'task' && quick &&
      quickEdits.get(quick) === revision && quick.value === initialTitle) quick.value = ''
  // 切走又返回时，首页可能已重新挂载同一份快速输入。只刷新这份表单的列表。
  const resumedQuick = !owner && quick && quick.form === currentPage().quick?.form &&
    currentPage().quick.day === s.day && path === 'save' && !body.id && body.kind === 'task'
  if (instance !== s.instance || (page !== currentPage() && !resumedQuick)) return toast(msg, 'success')
  if (path === 'save' && !body.id) {
    if (current && body.date && s.page === 'calendar') selectDay(body.date)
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
      if (!info || page !== currentPage()) return toast(msg, 'success')
      Object.assign(s, info)
    }
    await render()
  } catch (e) {
    if (e.message === 'PAIR') throw e
    toast(msg + '，列表刷新失败，请重新加载页面', 'warning')
    return
  }
  toast(msg, 'success')
}

function addChooserReturn(kind) {
  const form = modal.querySelector('#editor')
  const back = document.createElement('button')
  back.type = 'button'
  back.className = 'plain choice-back'
  back.setAttribute('aria-label', '返回记录类型')
  back.innerHTML = icon('arrow-left')
  modal.querySelector('.section-title').prepend(back)
  let changed = false
  form.addEventListener('input', () => { changed = true }, { once: true })
  back.onclick = async () => {
    if (form.hasAttribute('aria-busy')) return
    if (changed && !await confirmDialog({
      title: '返回记录类型？',
      message: '返回后会放弃这次填写的内容。取消可继续编辑。',
      confirmText: '放弃并返回',
    })) return
    if (!modal.open || !form.isConnected) return
    show(chooser())
    modal.querySelector(`[data-act="new:${CSS.escape(kind)}"]`)?.focus()
  }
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
  editingInstance = s.instance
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
  const fromChooser = modal.open && modal.querySelector('.chooser')
  show(editor(k, r))
  if (fromChooser) addChooserReturn(k)
  if (k === 'task') modal.querySelector('#editor').dataset.task = ''
  if (k === 'habit') modal.querySelector('#editor').dataset.habit = ''
}
let waterBusy = false, lastWater = -Infinity
async function quickWater() {
  if (waterBusy || performance.now() - lastWater < 550) return
  lastWater = performance.now()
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

function palette(mode,trigger) {
  if (closeMenu) {
    closeMenu()
    trigger = $('#bottom [data-act=menu]')
  }
  openPalette({mode,trigger,go,legacy:()=>show(search()),committed:kind=>{
    // 首页只重读受影响的卡片，独立工作区保留原草稿、选择区和滚动位置。
    if (s.page==='home' && !modal.open) currentPage().home?.afterCapture(kind)
  }})
}

async function action(act,trigger) {
  if (staleHome() && /^(new|edit|mark|drink|home-drink|template|jump)(:|$)/.test(act))
    return toast('页面正在切换或已失效，请刷新核对后再操作')
  if (bookAction(act)) return ledgerAction(act)
  const [cmd, arg] = act.split(':')
  if (['close','qq-mode'].includes(cmd) && !canDiscardConnection()) return
  const r = s.rows.find((x) => x.id === +arg)
  switch (cmd) {
    case 'detail':
      return openRecordDetail(r, trigger, render)
    case 'retry-panel':
      return turnPage('retry')
    case 'retry-book':
      return render()
    case 'quick-money':
      return openMoney('', null, render)
    case 'go':
      if (closeMenu) return closeMenu(arg)
      document.body.classList.remove('open')
      return go(arg)
    case 'unpair':
      if (await confirmDialog({
        title: '断开这台设备的配对？',
        message: '断开后需重新配对才能访问电脑端。请先确认离线记录已同步。',
        confirmText: '断开配对',
      })) return settingsAction(cmd, arg, update)
      break
    case 'menu':
      if (closeMenu) return closeMenu()
      return openMenu(trigger)
    case 'new':
      if (arg === 'choose' && general.create !== 'choose' && trigger?.closest('#top, #bottom'))
        return action('new:' + general.create, trigger)
      if (arg === 'choose') return show(chooser())
      if (arg === 'task' && $('#quick[aria-busy]')) return toast('待办正在保存，请稍候')
      return openEditor(arg, arg === 'task' ? { title: $('#quick input')?.value || '' } : {})
    case 'edit':
      if (r.habitManaged) {
        if (s.page === 'calendar' && s.day > s.today) return toast('不能提前打卡，请选择今天或过去的日期')
        return go('habit/'+r.id+(['calendar','home'].includes(s.page) && s.day && s.day <= s.habitToday ? '/'+s.day : ''))
      }
      return openEditor(r.kind, r)
    case 'close':
      if (!canLeave()) return
      if (writing) return writing.close()
      if (!modal.querySelector('#pairing')) modal.close()
      break
    case 'remove': {
      const form = modal.querySelector('#editor')
      if (!modal.open || !form || editing?.id !== +arg) throw new Error('记录已变更，请重新打开。')
      if (form.inert || form.hasAttribute('aria-busy')) return
      const { id, kind, taskVersion, habitVersion } = editing
      if (!confirm(kind === 'habit' ? '确定删除此习惯？打卡历史会保留。' : '确定删除这条记录？')) return
      // 删除和保存竞争同一份记录，确认后到回执前共用表单锁。
      form.inert = true
      form.setAttribute('aria-busy', 'true')
      try {
        return await updateEditor('delete', { id, taskVersion, habitVersion }, '记录已删除')
      } finally {
        form.inert = false
        form.removeAttribute('aria-busy')
      }
    }
    case 'mark':
      return update(
        'check',
        { id: r.id, date: s.day, done: !r.done, taskVersion: r.taskVersion, habitVersion: r.habitVersion },
        r.done ? '已撤销' : r.kind === 'habit' ? '打卡成功' : '已完成',
      )
    case 'home-drink':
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
      window.scrollTo(0, 0)
      return turnPage(cmd)
    case 'span':
      s.span = +arg
      return render()
    case 'chart':
      s.chart = arg
      return render()
    case 'palette':
      return palette('search',trigger)
    case 'search':
      if (trigger?.closest('.listing')) return show(search())
      return palette('search',trigger)
    case 'capture':
      if (modal.querySelector('.chooser')) {
        modal.close()
        return palette('create',$('#top [data-act="new:choose"]'))
      }
      return palette('create',trigger)
    case 'alerts': {
      const page = currentPage(), today = s.today
      const result = await page.alerts.run(({ signal }) => Promise.all([
        records(today, '', 0, '', signal), countEvents(signal), import('../pages/countdown/page.js'),
      ]), today)
      if (!result || page !== currentPage() || today !== s.today) return
      const [day, events, { todayReminders }] = result
      const rows = day.filter(r => r.kind !== 'count' && r.remind && !r.done)
        .concat(todayReminders(events)).sort((a, b) => a.time.localeCompare(b.time))
      if (closeMenu || document.querySelector('dialog[open]')) return
      show(
        dialog(
          '今日提醒',
          rows.map((r) => `<div class="row"><b>${esc(r.time)}</b>${esc(r.title)}</div>`).join('') ||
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
  if (!['editor', 'goal', 'connection', 'qq-assistant', 'pairing'].includes(form.id)) return submitForm(form)
  if (form.hasAttribute('aria-busy')) return
  const button = form.querySelector('.primary')
  const caption = button?.textContent
  form.querySelector('output[data-kind]')?.remove()
  form.setAttribute('aria-busy', 'true')
  const status = setTimeout(() => {
    if (button?.isConnected) button.textContent = form.id === 'pairing' ? '连接中…' : '保存中…'
  }, 180)
  try {
    await submitForm(form)
  } finally {
    clearTimeout(status)
    if (button) button.textContent = caption
    form.removeAttribute('aria-busy')
  }
}

async function submitForm(form) {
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
        let command = quickRequests.get(form)
        if (!command || command.title !== v.title || command.date !== s.day || command.instance !== s.instance) {
          command = { title:v.title, kind:'task', date:s.day, instance:s.instance, requestId:requestId() }
          quickRequests.set(form, command)
        }
        await update('save', command, '待办已添加')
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
      form.inert = true
      try {
        return await saveRecord(editing, v, updateEditor, active)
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
  rememberTrigger(button)
  const owner = modal.open ? modal.firstElementChild : null
  if (button) button.disabled = true
  try {
    await handle()
  } catch (err) {
    if (modal.open && owner !== modal.firstElementChild) {
      const { message, kind } = feedback(err)
      toast(err.message === 'PAIR' ? '配对已失效' : message, kind)
    } else error(err)
  } finally {
    if (button) button.disabled = false
  }
}
modal.addEventListener('input', edited)
modal.addEventListener('change', edited)
const composing = new WeakSet()
document.addEventListener('compositionstart', e => composing.add(e.target))
document.addEventListener('compositionend', e => composing.delete(e.target))
document.addEventListener('submit', (e) => {
  e.preventDefault()
  if (composing.has(document.activeElement) && document.activeElement.form === e.target) return
  run(e.submitter, () => submit(e.target, e.submitter))
})
document.addEventListener('click', (e) => {
  if (!e.target.closest('.book-more')) $('.book-more[open]')?.removeAttribute('open')
  const button = e.target.closest('[data-act]')
  // 确认层本身限制重复点击，保留触发按钮的焦点供原生 dialog 返回。
  if (button?.dataset.act === 'unpair') return run(null, () => action('unpair', button))
  // 路由按钮不执行写入。临时禁用会夺走键盘焦点，外壳重绘时无法还焦。
  const navigation = (button?.dataset.act?.startsWith('go:') && button.closest('#side,#bottom')) ||
    ['palette','search','capture'].includes(button?.dataset.act)
  if (button) run(navigation ? null : button, () => action(button.dataset.act,button))
})
document.addEventListener('keydown', (e) => {
  if (paletteOpen() || detailOpen() || document.querySelector('#nav-editor[open]')) return
  if (closeMenu) {
    if (e.key === 'Escape' && !e.isComposing) closeMenu()
    return
  }
  if (e.defaultPrevented || e.keyCode===229 || e.isComposing || composing.has(e.target) || $('.db-confirm[open]')) return
  const key = e.key.toLowerCase()
  const mod = (e.ctrlKey || e.metaKey) && !e.altKey
  const alternate = e.altKey && e.shiftKey && !e.ctrlKey && !e.metaKey
  const quickAdd = (alternate || mod && e.shiftKey) && (key==='a' || e.code==='KeyA')
  const command = (alternate || mod && !e.shiftKey) && (key==='k' || e.code==='KeyK')
  if (general.shortcut==='on' && (quickAdd || command)) {
    if (e.target.closest?.('#pairing') || (!alternate && (e.target.isContentEditable ||
        e.target.closest?.('.kb-source,.kb-doc-title,[role=textbox]')))) return
    e.preventDefault()
    if (e.repeat || (command && $('dialog[open]'))) return
    return palette(quickAdd?'create':'search',e.target)
  }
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
  if (e.key === 'Escape' && !e.isComposing) {
    if (!modal.open && !document.body.classList.contains('open') && e.target.type !== 'search') activeNotebook()?.escape()
    document.body.classList.remove('open')
    $('.book-more[open]')?.removeAttribute('open')
  }
})
window.addEventListener('popstate', () => {
  if (location.hash === '#water' && !detailOpen() && history.state?.daybookDetail) restoreDetail(render)
})
function unsavedConnection() {
  const form = modal.open && modal.querySelector('#connection, #qq-assistant')
  if (form?.elements?.ticket?.value) return true
  return form && [...form.querySelectorAll('input:not([type=hidden]),select')].some(el =>
    el.type === 'checkbox' ? el.checked !== el.defaultChecked :
    el.tagName === 'SELECT' ? el.value !== (el.querySelector('[selected]') || el.options[0]).value :
    el.value !== el.defaultValue)
}
function canDiscardConnection() {
  return !unsavedConnection() || confirm('放弃尚未保存的连接配置？')
}
window.addEventListener('hashchange', (event) => {
  if (!leavePalette()) return history.replaceState(history.state, '', event.oldURL)
  if (!leaveDetail(event)) return
  if (writing || !canLeave())
    return history.replaceState(null, '', event.oldURL)
  if (modal.open && financialForm(modal.querySelector('form'))) modal.close()
  // 设置页与其连接弹窗共用一次确认，取消时两份输入都保留。
  navigate(location.hash.slice(1), unsavedConnection()).catch(error)
})
modal.addEventListener('cancel', (e) => {
  if (composing.has(document.activeElement)) return e.preventDefault()
  // 在途写入仍由原表单持有，Esc 可离开，迟到的回执不得关闭下一个弹窗。
  if (modal.querySelector('#editor[aria-busy=true]:not([data-trade])')) return
  const back = modal.querySelector('.choice-back')
  if (back) {
    e.preventDefault()
    return back.click()
  }
  if (!canLeave() || !canDiscardConnection()) e.preventDefault()
  if (writing) {
    e.preventDefault()
    Promise.resolve(writing.escape()).catch(error)
  }
  if (modal.querySelector('#pairing')) e.preventDefault()
})
window.addEventListener('beforeunload', (e) => {
  if (!paletteDirty() && !unsavedConnection() && !writing?.changed() && !activeNotebook()?.writing()?.changed() && !dirty()) return
  e.preventDefault()
  e.returnValue = true
})
document.addEventListener('visibilitychange', () => {
  const session = writing || activeNotebook()?.writing()
  if (document.hidden && session?.changed()) session.flush().catch(error)
})

async function refresh() {
  if (paletteOpen() || detailOpen() || document.body.classList.contains('open') || document.querySelector('#nav-editor[open]')) return
  if ($('#assistant-models[aria-busy], #model-service')) return
  if (document.hidden || modal.open || !s.today || $('input:focus, textarea:focus, select:focus, .book input:checked, .book form[data-dirty]') || $('#quick input')?.value) return
  const counts = activeCounts()
  const workspace = activeCalendar()
  if (workspace?.busy()) return
  const page = currentPage(), version = page.view.version
  if (page.info.busy) return
  return page.info.run(async ({ signal, current }) => {
    const info = await api('info', null, undefined, signal)
    if (paletteOpen() || detailOpen() || !current() || version !== page.view.version) return
    if (counts !== activeCounts() || workspace !== activeCalendar() || workspace?.busy() || modal.open || $('#quick input')?.value) return
    if (workspace && info.instance !== s.instance) return workspace.lock()
    if (!workspace && s.day === s.today && info.today !== s.today) selectDay(info.today)
    const stable = s.instance === info.instance && s.local === info.local
    Object.assign(s, info)
    if (stable && s.page === 'settings' && page.route.startsWith('settings/') && page.rendered) return
    await render()
  })
}
window.addEventListener('focus', () => refresh().catch(error))
subscribeChange('daybook:health-change', { instance: () => s.instance }, () => {
  if ((s.page==='home' || activeCalendar()?.valid()) && !paletteOpen() && !modal.open) render().catch(error)
})
setInterval(() => {
  if (!activeCounts()) refresh().catch(error)
}, 60000)
initHabitInstall()
init().catch(error)
