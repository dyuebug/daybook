import { api } from '../../shared/api.js'
import { icon, esc } from '../../shared/ui.js'
import { requestId } from './drafts.js'

// 定时器只检查服务器已投递的站内消息。离开页面后由 Go 调度器继续处理。
let started, timer, reading, again, target, workspace, banner, current, instance
// 首页订阅既有轮询。只保留计数，不缓存任务或用药正文。
let unreadState
function reportUnread(value) {
  unreadState = value
  window.dispatchEvent(new Event('daybook:unread'))
}
export function watchUnread(callback, signal) {
  const notify = () => callback(unreadState)
  window.addEventListener('daybook:unread', notify, { signal })
  notify()
}
globalThis.addEventListener?.('daybook:unpair', () => reportUnread(undefined))
export function openInbox(id) {
  if (!id || id !== instance) return
  target = { instance:id, inbox:true }
  location.hash = 'task'
}
const seen = new Set()
const settings = new Map()
const key = 'daybook.taskNotices.'
const unread = item => item.state === 'sent' && !item.read && !item.dismissed
function setting(name,value) {
  if (value !== undefined) settings.set(name,value)
  try {
    if (value === undefined) return localStorage.getItem(key+name) ?? settings.get(name)
    localStorage.setItem(key+name,value)
  } catch { return settings.get(name) }
}
function permission() {
  if (!window.isSecureContext || typeof window.Notification !== 'function' ||
      typeof Notification.requestPermission !== 'function') return 'unsupported'
  return Notification.permission
}
export function openLinkedTask(id,instance,archived=false) {
  openTask({taskId:id,archived},instance)
}
function openTask(item,instance) {
  if (document.querySelector('dialog[open]')) return
  if (item.medicineId) {
    location.hash = 'med'
    return
  }
  if (item.habitId || item.focus) {
    // 从习惯详情返回列表后，地址可能仍指向该习惯。重复设置同一 hash 不会触发导航。
    if (item.habitId && location.hash === '#habit/'+item.habitId) {
      window.dispatchEvent(new CustomEvent('daybook:open-habit',{detail:{id:item.habitId,instance}}))
      return
    }
    location.hash = item.focus ? 'focus' : 'habit/'+item.habitId
    return
  }
  const to = {id:item.taskId,instance,archived:item.archived}
  if (workspace && location.hash === '#task') workspace.open(to)
  else {
    target = to
    location.hash = 'task'
    setTimeout(() => { if (target === to) target = null },15000)
  }
}

function clearBanner() {
  current = target = null
  banner.hidden = true
  banner.querySelector('span').textContent = ''
}
function announce(data) {
  // 主页也会轮询。先校验实例，再更新横幅、系统通知和去重记录。
  const owner = workspace?.instance()
  if (!data.instance || (instance && data.instance !== instance) || (owner && data.instance !== owner)) {
    reportUnread({ failed:true })
    clearBanner()
    workspace?.failed({status:409,message:'数据已切换，请重新加载页面'})
    return
  }
  instance = data.instance
  // 与任务提醒共享一次读取和权限入口。前缀隔离不同表中相同的编号。
  const extra = (data.habits || []).map(a=>({...a,id:'h'+a.id,noticeId:a.id,
    title:'习惯 · '+a.title,sentAt:a.at,state:'sent'}))
  for (const a of data.medicines || []) {
    extra.push({...a,id:'m'+a.id,medicineId:a.id,title:'用药计划待确认',sentAt:a.at,state:'sent'})
  }
  if (data.focus && setting(data.instance+'.closedFocus') !== String(data.focus.id)) {
    const f = data.focus
    extra.push({id:'f'+f.id,focus:true,title:f.mode==='pomodoro'?'专注已结束，该休息了':'休息结束，可以开始下一轮',
      sentAt:f.endedAt,state:'sent'})
  }
  if (extra.length) data.items = [...extra,...data.items].sort((a,b)=>(b.sentAt || 0)-(a.sentAt || 0))
  const items = data.items.filter(unread)
  reportUnread({ instance, count:items.length })
  workspace?.update(data)
  const next = items[0]
  if (!next) {
    banner.hidden = true
    current = null
    return
  }
  const keys = items.map(item => item.id+'-'+item.sentAt+(item.medicineId ? '-'+item.version : ''))
  const batch = data.instance+'.shown'
  let previous
  try { previous = new Set(JSON.parse(setting(batch) || '[]')) } catch { previous = new Set() }
  const fresh = items.filter((item,i) => !previous.has(keys[i]) && !seen.has(data.instance+':'+keys[i]))
  if (fresh.length) {
    seen.clear()
    keys.forEach(id => seen.add(data.instance+':'+id))
    setting(batch,JSON.stringify(keys))
    banner.hidden = false
    // 同批补发合并为一条，系统通知不显示任务正文。
    if (permission() === 'granted' && setting(data.instance+'.enabled') === '1') {
      try {
        const privateNotice = fresh[0].medicineId || fresh[0].habitId
        const notice = new Notification(privateNotice ? '日序 · 提醒' : fresh[0].focus ? '日序 · 专注计时' : '日序 · 任务提醒',{
          body:fresh.length > 1 ? fresh.length+' 条新提醒' : privateNotice ? '有一条新提醒，请打开日序查看' : fresh[0].title,
          tag:'daybook-'+data.instance+'-'+fresh[0].id+'-'+fresh[0].sentAt,
        })
        notice.onclick = () => { window.focus(); openTask(fresh[0],data.instance); notice.close() }
      } catch { setting(data.instance+'.enabled','unsupported') }
    }
  }
  current = {item:fresh[0] || next,instance:data.instance}
  banner.querySelector('strong').textContent = items.length+' 条未读提醒'
  banner.querySelector('span').textContent = current.item.title
}
async function poll() {
  if (reading) { again = true; return }
  clearTimeout(timer)
  const ctl = reading = new AbortController()
  const stop = setTimeout(() => ctl.abort(),15000)
  try {
    const data = await api('tasks/alerts'+(workspace?.isOpen() ? '' : '?unread=1'),undefined,undefined,ctl.signal)
    if (!ctl.signal.aborted && !again) announce(data)
  } catch (err) {
    if (again) return
    if (err.message === 'PAIR') clearBanner()
    reportUnread({ failed:true })
    workspace?.failed(err)
  } finally {
    clearTimeout(stop)
    reading = null
    const delay = again ? 60 : 20000
    again = false
    timer = setTimeout(() => {
      if (!document.hidden || permission() === 'granted') poll()
    },delay)
  }
}
export function refreshNotices() {
  if (!started) return
  clearTimeout(timer)
  timer = setTimeout(poll,100)
}
export function startNotices() {
  if (started) {
    clearBanner()
    instance = null
    reportUnread(undefined)
    return poll()
  }
  started = true
  banner = document.createElement('aside')
  banner.id = 'task-arrival'
  banner.hidden = true
  banner.setAttribute('aria-live','polite')
  banner.innerHTML = '<button type="button"><strong></strong><span></span></button><button type="button" aria-label="暂时隐藏提示">'+icon('x',18)+'</button>'
  banner.firstElementChild.onclick = () => {
    if (current) openTask(current.item,current.instance)
    banner.hidden = true
  }
  banner.lastElementChild.onclick = () => { banner.hidden = true }
  document.body.append(banner)
  window.addEventListener('online',refreshNotices)
  window.addEventListener('focus',refreshNotices)
  window.addEventListener('pageshow',refreshNotices)
  document.addEventListener('visibilitychange',() => { if (!document.hidden) refreshNotices() })
  poll()
}

function itemHTML(a) {
  const isSent = a.state === 'sent', failed = a.state === 'failed'
  const state = failed ? a.reason || '未送达' : isSent ? a.read ? '已读' : '未读' :
    a.reason || (a.snoozed ? '已延后' : a.state === 'processing' ? '处理中' : '待触发')
  const button = (action,text) => '<button type="button" data-notice="'+action+'">'+text+'</button>'
  const ops = a.focus ? button('dismiss','关闭提醒') : (unread(a) ? button('read','标为已读') : '')+
    (isSent || failed ? (a.habitId || a.medicineId ? '' : button('snooze','延后 10 分钟'))+button('dismiss','关闭提醒') : '')
  return '<li data-alert="'+a.id+'"><button type="button" data-notice="open"><strong>'+esc(a.title)+
    '</strong><small>'+esc((a.date ? a.date+' '+a.time+' · ' : '')+state)+'</small></button>'+
    (ops ? '<div>'+ops+'</div>' : '')+'</li>'
}

export function bindPermission(auth, instance, signal) {
  function authState() {
    const state = permission(), enabled = setting(instance()+'.enabled')
    const asked = state === 'default' && setting('asked')
    const unavailable = state === 'unsupported' || enabled === 'unsupported'
    const on = state === 'granted' && enabled === '1'
    auth.disabled = !!(unavailable || asked || state === 'denied')
    auth.textContent = auth.disabled ? '仅站内提醒' : on ? '停用浏览器通知' : '开启浏览器通知'
    auth.nextElementSibling.textContent = unavailable ? '当前浏览器或连接无法显示系统通知。' :
      auth.disabled ? '通知权限未授予，可在浏览器站点设置中更改。' :
        '此设备须保持页面打开。关闭页面后，可回来查看站内提醒。'
  }
  auth.onclick = async () => {
    auth.disabled = true
    const owner = instance()
    const name = owner+'.enabled'
    try {
      let value = permission()
      if (value === 'default' && !setting('asked')) {
        setting('asked','1')
        value = await Notification.requestPermission()
      }
      if (signal.aborted || owner !== instance()) return
      if (value === 'granted') {
        const next = setting(name) === '1' ? '0' : '1'
        try {
          localStorage.setItem(key + name, next)
          settings.set(name, next)
        } catch {
          authState()
          auth.nextElementSibling.textContent = '无法保存浏览器通知偏好，请检查存储权限。'
          return
        }
      }
    } catch { setting(name,'unsupported') }
    authState()
  }
  return authState
}

export function bindNotices(root,{store,signal,layer,openTask:showTask,toast}) {
  const entry = document.createElement('button')
  entry.id = 'task-inbox-alerts'
  entry.type = 'button'
  entry.setAttribute('aria-haspopup','dialog')
  entry.innerHTML = icon('bell',17)+'提醒中心<small></small>'
  root.querySelector('#task-global-search').after(entry)
  const dialog = document.createElement('dialog')
  dialog.id = 'task-notices'
  dialog.setAttribute('aria-labelledby','task-notices-title')
  dialog.innerHTML = '<header><h2 id="task-notices-title">提醒中心</h2><button type="button" aria-label="关闭提醒中心">'+icon('x',18)+'</button></header>'+
    '<div><button type="button" id="task-permission"></button><small></small></div>'+
    '<output role="status"></output><button type="button" data-retry hidden>重新加载</button><ul></ul>'
  root.append(dialog)
  const find = q => dialog.querySelector(q)
  const auth = find('#task-permission'), list = find('ul'), status = find('output')
  const model = store.model
  let items = [], busy = false, retry
  const authState = bindPermission(auth, () => model.instance, signal)
  function clearList() {
    items = []
    list.innerHTML = list._html = ''
  }
  function failed(err) {
    clearList()
    entry.querySelector('small').textContent = ''
    if (err.message === 'PAIR') clearBanner()
    if (!dialog.open) return
    status.textContent = err.message === 'PAIR' ? '配对已失效' : err.status ? err.message : '无法连接，请重试'
    find('[data-retry]').hidden = false
  }
  function update(data) {
    if (!model.instance) return
    const count = data.items.filter(unread).length
    entry.querySelector('small').textContent = count || ''
    if (!dialog.open || busy) return
    items = data.items
    authState()
    find('[data-retry]').hidden = true
    status.textContent = items.length ? count+' 条未读 · 共 '+items.length+' 条 · '+data.timezone : '暂无待处理提醒'
    const html = items.map(itemHTML).join('')
    if (list._html === html) return
    const old = document.activeElement
    const id = old?.closest('[data-alert]')?.dataset.alert
    list.innerHTML = list._html = html
    if (id) (find('[data-alert="'+id+'"] [data-notice="open"]') || auth).focus({preventScroll:true})
  }
  entry.disabled = true
  entry.onclick = () => {
    clearList()
    find('[data-retry]').hidden = true
    status.textContent = '正在读取…'
    authState()
    dialog.showModal()
    layer.filterOpen(true)
    poll()
  }
  find('header button').onclick = () => dialog.close()
  find('[data-retry]').onclick = () => poll()
  dialog.onclose = () => {
    if (dialog.open) return
    layer.filterOpen(false)
    if (entry.isConnected) entry.focus({preventScroll:true})
  }
  layer.navMode.addEventListener('change',() => {
    if (dialog.open) layer.filterOpen(layer.navMode.matches)
  },{signal})
  list.onclick = async event => {
    const btn = event.target.closest('[data-notice]')
    if (!btn || busy) return
    const item = items.find(a => String(a.id) === btn.closest('li').dataset.alert)
    if (!item) return
    const action = btn.dataset.notice
    if (action === 'open' && !item.medicineId) {
      dialog.close()
      if (current?.item.id === item.id) banner.hidden = true
      if (item.habitId || item.focus) return openTask(item,model.instance)
      return showTask(item.taskId)
    }
    busy = true
    list.inert = true
    const token = [item.id,item.version,item.revision,action].join('-')
    if (retry?.token !== token) retry = {token,id:requestId()}
    try {
      const base = {action,instance:model.instance,requestId:retry.id}
      if (item.focus) setting(model.instance+'.closedFocus',String(item.id).slice(1))
      else if (item.medicineId) {
        await api('health',{...base,action:'read',id:item.medicineId,version:item.version})
        if (action === 'open' && !signal.aborted) {
          dialog.close()
          if (current?.item.id === item.id) banner.hidden = true
          openTask(item,model.instance)
        }
      }
      else if (item.habitId) await store.request('/habits',{...base,id:item.noticeId})
      else await store.request('/alerts',{...base,alertId:item.id,revision:item.revision,version:item.version,
        ...(action==='snooze' ? {minutes:10} : {})})
      retry = null
      if (action === 'dismiss' && item.taskId) await store.syncItem(item.taskId)
      if (!signal.aborted) {
        clearList()
        status.textContent = '正在更新…'
        poll()
      }
    } catch (err) { failed(err) }
    finally { busy = false; list.inert = false }
  }
  const local = workspace = {
    update,failed,isOpen:() => dialog.open,instance:() => model.instance,
    open:to => {
      if (to.instance !== model.instance) return toast('数据已切换，无法打开原任务')
      showTask(to.id,to.archived)
    },
  }
  signal.addEventListener('abort',() => { if (workspace === local) workspace = null })
  return {ready() {
    if (entry.disabled) {
      entry.disabled = false
      if (started) refreshNotices()
    }
    if (!target) return
    const to = target
    target = null
    queueMicrotask(() => { if (!signal.aborted && to.instance === model.instance) to.inbox ? entry.click() : local.open(to) })
  }}
}
