import { groupBy, s } from '../../shared/state.js'
import { cn } from '../../shared/dates.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { readScope } from '../../shared/async.js'
import { rememberHomeEntry } from '../../app/positions.js'
import { error, toast } from '../../app/dialog.js'
import { requestId } from '../tasks/drafts.js'
import { watchUnread, refreshNotices, openInbox } from '../tasks/notices.js'
import { writeRecord, recordInstance } from '../../shared/habit-data.js'
import { announceHealth } from '../../shared/health-sync.js'
import { quickBody } from '../../shared/habit-offline.js'
import { openHabitSync, watchHabitSync } from '../../shared/habit-sync-panel.js'
import { ensureScope } from '../calendar/knowledge.js'
import { bindPriorities } from './priorities.js'
import { cards, quickForm, loadDay, boundedRead } from './cards.js'
import { homeLayout, editLayout } from './layout.js'
export { templates } from './cards.js'

const mobile = () => matchMedia('(max-width: 760px)')
const loading = '<span class="home-hint" role="status">读取中…</span>'
const retry = (id,label) => `<button type="button" class="home-link home-retry" data-home-refresh="${id}">${icon('refresh-cw',15)}${esc(label)} · 重试</button>`
const refresh = (id,title) => `<button type="button" class="plain" data-home-refresh="${id}" title="刷新${title}" aria-label="刷新${title}">${icon('refresh-cw',15)}</button>`

function panel(card,size) {
  const {id,page,title,add} = card
  const name = s.day === s.today ? title : title.replace('今日','当日')
  const route = page === 'calendar' ? 'calendar/day/'+s.day : page
  const actions = [
    add ? btn('new:'+add,icon('plus',17),'plain','新增'+name) : '',
    ['quick','sync'].includes(id) ? '' : refresh(id,name),
    page ? btn('go:'+route,icon('chevron-right',17),'plain','查看'+name) : '',
  ].join('')
  return `<section data-home-card="${id}" class="panel-${page || id} home-${size}" aria-labelledby="home-${id}">
    <div class="section-title">${icon(card.icon,19)}<h2 id="home-${id}">${name}</h2>
      ${actions ? '<div class="section-actions">'+actions+'</div>' : ''}</div>
    ${id==='tasks'?quickForm():''}<div class="home-content">${loading}</div></section>`
}

export function home(failed) {
  const layout = homeLayout(cards,s.instance,mobile().matches)
  const date = cn(s.day)
  const captionDate = esc(date).replace('星期','<span>星期</span><span>周</span>')
  const tasks = s.rows.filter(r => r.kind === 'task')
  const pending = tasks.filter(r => !r.done).length
  const caption = failed ? '当天记录未载入' : tasks.length ? (pending ? pending+' 项待办未完成' : '待办已全部完成') : '暂无待办'
  return `<div class="hero home-head"><div class="date">
    ${btn('prev',icon('chevron-left',17),'mini','前一天')}
    ${btn('jump',captionDate,'date-jump',date+'，跳转日期')}
    ${btn('next',icon('chevron-right',17),'mini','后一天')}
    ${btn('today','今天','mini','返回今天')}</div>
    <span class="summary">${caption}</span><button type="button" class="line" data-home-layout>${icon('layout-dashboard',16)}自定义布局</button>
    </div><div data-home-error role="status">${failed?retry('day','当天记录无法读取'):''}</div>
    ${layout.some(c=>c.id==='tasks')?'':quickForm()}
    <div class="home-grid columns">${layout.map(({id,size}) => panel(cards.find(c => c.id === id),size)).join('')}</div>`
}

// 桌面两列保持原位，只回收上行同列的空白。宽卡重置两列，手机和旧浏览器沿用普通网格。
function balanceCards(grid, signal) {
  if (!window.ResizeObserver || mobile().matches) return
  const panels = Array.from(grid.children)
  function balance() {
    const heights = panels.map(panel => panel.getBoundingClientRect().height)
    let free = [0,0], column = 0
    panels.forEach((panel,index) => {
      if (panel.classList.contains('home-wide')) {
        free = [0,0]
        column = 0
        return
      }
      const lift = free[column]
      panel.style.setProperty('--card-lift', lift + 'px')
      free[column] = lift - heights[index]
      if (column === 1) {
        const row = Math.max(0, -Math.min(...free))
        free = free.map(value => value + row)
      }
      column = 1 - column
    })
  }
  const size = new ResizeObserver(balance)
  panels.forEach(panel => size.observe(panel))
  signal.addEventListener('abort',() => size.disconnect(),{once:true})
  balance()
  return balance
}

// 页面读取作用域会在首屏提交后释放。卡片、订阅与计时器由独立挂载周期统一回收。
export function mountHome(root, reload, failed, entry) {
  const owner = new AbortController(), {signal} = owner
  const {day,instance,rows} = s
  const active = () => !signal.aborted && s.page === 'home' && s.day === day && s.instance === instance
  const devices = mobile()
  const slots = new Map()
  const checks = new Map()
  let scopeRead, dayRead
  function scope() {
    scopeRead ??= boundedRead(signal,ensureScope).finally(() => { scopeRead = undefined })
    return scopeRead
  }
  const ctx = {day,instance,rows,items:groupBy(rows,'kind'),scope,checks}
  function paint(slot) {
    if (!active()) return
    const {card,body,data,limit} = slot
    const model = {...ctx,limit}
    body.innerHTML = card.load ? card.render(data,model) : card.render(model)
  }
  async function refreshRecords(card) {
    dayRead ??= loadDay(day,signal).finally(() => { dayRead = undefined })
    const snapshot = await dayRead
    if (!active()) return
    const owns = row => card.kinds.includes(row.kind)
    const latest = snapshot.filter(owns)
    s.rows = s.rows.filter(row => !owns(row)).concat(latest)
    ctx.rows = s.rows
    ctx.items = groupBy(ctx.rows,'kind')
    if (card.id === 'tasks') {
      const count = latest.filter(r => !r.done).length
      root.querySelector('.home-head .summary').textContent = count ? count+' 项待办未完成' : latest.length ? '待办已全部完成' : '暂无待办'
    }
  }
  function read(slot,manual = false,reveal = false) {
    const {card,body,reader} = slot
    if (!active() || reader.busy) return
    return reader.run(async ticket => {
      body.setAttribute('aria-busy','true')
      try {
        if (card.id === 'finance' && !reveal) {
          slot.data = null
          body.innerHTML = loading
        }
        if (failed && card.kinds) {
          body.innerHTML = retry('day','当天记录无法读取')
          return
        }
        if (!card.available(ctx)) throw Error('当前实例不可用')
        if (manual && card.refresh === 'day') await refreshRecords(card)
        if (!active()) return
        if (card.id === 'habits') checks.clear()
        if (card.load) slot.data = await boundedRead(ticket.signal, abort =>
          card.load({...ctx,manual,reveal,signal:abort}))
        if (ticket.current()) paint(slot)
      } catch (e) {
        if (e.message === 'PAIR' && root.isConnected && !document.querySelector('dialog[open]')) return error(e)
        if (!active() || !ticket.current()) return
        slot.data = null
        body.innerHTML = retry(card.id, e.status===409 ? '实例或版本已变化' : card.failure)
      } finally {
        if (ticket.current()) body.removeAttribute('aria-busy')
      }
    })
  }
  const initial = []
  for (const card of cards) {
    const panel = root.querySelector('[data-home-card="'+card.id+'"]')
    if (!panel) continue
    const body = panel.querySelector('.home-content')
    const limit = panel.classList.contains('home-wide') ? 12 : 5
    const slot = {card,body,reader:readScope(),limit}
    slots.set(card.id,slot)
    if (card.core) initial.push(read(slot))
  }
  const balance = balanceCards(root.querySelector('.home-grid'),signal)
  // 首屏骨架的高度不等于日程加载后的高度。用户已开始操作时不抢回焦点。
  if (entry && entry.day === day && slots.has('timeline')) {
    const restore = new AbortController()
    const cancel = () => restore.abort()
    signal.addEventListener('abort',cancel,{once:true})
    for (const type of ['wheel','pointerdown','keydown','touchstart'])
      window.addEventListener(type,cancel,{signal:restore.signal,passive:true})
    Promise.allSettled(initial).then(() => {
      if (restore.signal.aborted) return
      cancel()
      if (!active() || document.activeElement !== document.body || document.querySelector('dialog[open]')) return
      const links = slots.get('timeline').body.querySelectorAll('.ht-entry')
      const link = Array.from(links).find(el => el.hash === entry.href)
      if (!link) return
      balance?.()
      link.focus({preventScroll:true})
      window.scrollBy(0,link.getBoundingClientRect().top - entry.top)
    })
  }
  window.addEventListener('daybook:links-changed',event=>{
    if (event.detail?.instance && event.detail.instance!==instance) return
    const slot = slots.get('links')
    if (!slot || !active()) return
    slot.reader.cancel()
    read(slot,true)
  },{signal})
  bindPriorities(root,{...ctx,signal,refresh:reload})
  const later = setTimeout(() => {
    for (const slot of slots.values()) {
      const {card,body} = slot
      if (card.core) continue
      if (card.id === 'sync') {
        watchHabitSync(({label}) => {
          if (active()) body.innerHTML = recordInstance() === instance ?
            `<button type="button" class="home-link" data-home-sync>习惯与健康 · ${esc(label)} ${icon('chevron-right',15)}</button>` : '同步暂停，请重新连接'
        },signal)
      } else if (card.id === 'notifications') {
        watchUnread(value => {
          if (!active()) return
          body.innerHTML = !value ? loading : value.instance !== instance || value.failed ?
            retry('notifications','提醒暂不可用') :
            `<button type="button" class="home-link" data-home-inbox>${value.count ? value.count+' 条未读提醒' : '暂无未读提醒'} ${icon('chevron-right',15)}</button>`
        },signal)
      } else read(slot)
    }
  },0)
  window.addEventListener('daybook:knowledge-invalid', () => {
    const docs = slots.get('documents')
    if (docs) {
      docs.data = null
      docs.body.textContent = '知识库范围已改变，请重新加载页面。'
    }
    const timeline = slots.get('timeline')
    if (timeline?.data) paint(timeline)
  },{signal})
  const clock = setInterval(() => {
    const timeline = slots.get('timeline')
    if (!document.hidden && timeline?.data && !timeline.reader.busy && !timeline.body.contains(document.activeElement)) paint(timeline)
  },30000)
  const modal = document.querySelector('#modal')
  function refreshPage() {
    if (!active()) return
    if (modal.open) modal.addEventListener('close',refreshPage,{signal,once:true})
    else reload().catch(error)
  }
  const mobileLayout = devices.matches
  devices.addEventListener('change',() => {
    if (devices.matches !== mobileLayout) refreshPage()
  },{signal})
  window.addEventListener('storage',e => {
    if ([`daybook.home.priorities.v1.${instance}.${day}`, 'tasks.focusVersion.'+instance,
      'daybook.home.v1.'+(devices.matches?'mobile.':'desktop.')+instance].includes(e.key)) refreshPage()
  },{signal})
  root.addEventListener('click',e => {
    const link = e.target.closest('a.ht-entry[href*="/event/"],a.ht-entry[href*="/task/"]')
    if (link && active() && !e.defaultPrevented && !e.ctrlKey && !e.metaKey && !e.shiftKey && !e.altKey)
      rememberHomeEntry(link,day)
    const button = e.target.closest('button')
    if (!button) return
    if (!active()) {
      if (button.dataset.act?.startsWith('home-')) e.stopPropagation()
      return
    }
    const id = button.closest('[data-home-card]')?.dataset.homeCard
    const slot = slots.get(id)
    if (slot?.reader.busy && button.closest('.home-content')) {
      e.stopImmediatePropagation()
      return
    }
    if (button.hasAttribute('data-home-layout')) {
      editLayout(cards,instance,devices.matches,() => {
        if (!active()) return
        reload().then(() => {
          if (s.page === 'home' && s.day === day && s.instance === instance &&
              document.activeElement === document.body && !document.querySelector('dialog[open]'))
            root.querySelector('[data-home-layout]')?.focus({preventScroll:true})
        }).catch(error)
      }).catch(error)
    }
    if (button.hasAttribute('data-home-more')) {
      const titles = () => slot.body.querySelectorAll('.rowbody')
      const count = titles().length
      slot.limit += 20
      paint(slot)
      // 列表重建后从新增内容继续，保留键盘阅读顺序。
      titles()[count]?.focus()
    }
    if (button.hasAttribute('data-home-sync')) openHabitSync()
    if (button.hasAttribute('data-home-inbox')) openInbox(instance)
    if (button.dataset.act === 'home-task') {
      e.stopPropagation()
      root.querySelector('#quick-title').focus()
    }
    if (button.dataset.act === 'home-habit') {
      e.stopPropagation()
      const card = slots.get('habits')?.body
      if (!card) location.hash = 'habit'
      else {
        card.scrollIntoView({block:'center'})
        card.querySelector('button')?.focus({preventScroll:true})
      }
    }
    if (id === 'finance' && button.dataset.homeMoney) {
      read(slot,true,button.dataset.homeMoney === 'show')?.then(() => {
        if (active() && document.activeElement === document.body)
          slot.body.querySelector('[data-home-money],button')?.focus({preventScroll:true})
      }).catch(error)
    }
    if (button.dataset.homeRefresh) {
      const key = button.dataset.homeRefresh
      if (key === 'notifications') refreshNotices()
      else if (key === 'day' || failed && slots.get(key)?.card.kinds) refreshPage()
      else if (slots.has(key)) read(slots.get(key),true)
    }
    if (id === 'habits' && button.dataset.act?.startsWith('mark:')) {
      e.stopPropagation()
      const op = checks.get(+button.dataset.act.slice(5))
      if (op) checkHabit(op,instance,button,active,reload).catch(error)
    }
  },{signal})
  return {
    afterCapture(kind) {
      const affected = {task:'tasks',note:'notes',habit:'habits',expense:'finance',income:'finance',
        water:'water',health:'health',focus:'focus',countdown:'countdown'}
      const ids = new Set([affected[kind]])
      if (kind!=='knowledge') ids.add('timeline')
      for (const id of ids) {
        const slot = slots.get(id)
        if (!slot || slot.body.contains(document.activeElement)) continue
        slot.reader.cancel()
        read(slot,true)
      }
    },
    defer:refreshPage,
    retry() {
      root.querySelector('[data-home-error]').innerHTML = retry('day','刷新失败，已保留上次内容')
    },
    abort() {
      owner.abort()
      clearTimeout(later)
      clearInterval(clock)
      for (const slot of slots.values()) slot.reader.cancel()
    },
  }
}

let lastHabit
async function checkHabit(op,instance,button,active,reload) {
  const key = [instance,op.body.date,op.body.id || op.body.habitId].join('/')
  if (button.disabled || (lastHabit?.key===key && performance.now()-lastHabit.at<550)) return
  const body = quickBody(op,op.dayEnd)
  if (!body) return toast('已跨日，请先刷新计划','warning')
  lastHabit = {key,at:performance.now()}
  button.disabled = true
  try {
    const receipt = await writeRecord(op.path,{...body,instance,requestId:requestId()},op.name+' · 打卡')
    if (receipt.pendingSync) return toast(receipt.needsPair?'记录已暂存，请重新配对后同步':'打卡已暂存，等待同步','pending')
    announceHealth(instance)
    if (!active()) return
    try { await reload() }
    catch { return toast('已保存，首页刷新失败，请刷新核对','warning') }
    toast(body.action==='cancel'?'已撤销打卡':'打卡成功','success')
  } finally { button.disabled=false }
}
