import { esc, icon } from '../../shared/ui.js'
import { date, diff } from '../../shared/dates.js'
import { openLinkedTask } from '../tasks/notices.js'
import { message } from '../tasks/store.js'
import { report, taskRows, pager, focusRows } from './insight-views.js'
import { dailyRows, heatmap, selectTrend, hourNote, arrow } from './insight-charts.js'

const tabs = {overview:'总览',tasks:'任务',focus:'专注',habits:'习惯'}
const ranges = {today:'今天',yesterday:'昨天',week:'本周',lastWeek:'上周',seven:'最近 7 天',thirty:'最近 30 天',month:'本月',lastMonth:'上月',custom:'自定义日期'}
const titles = {overdue:'当前逾期',pending:'当前待完成',completed:'完成任务',created:'新增任务',today:'今日完成',week:'本周完成',all:'累计完成',stale:'长期未完成',list:'清单',priority:'优先级'}
const controls = `<div class="ir-tools">
  <div class="ir-tabs" role="group" aria-label="统计分类">${Object.entries(tabs).map(([k,v])=>'<button data-tab="'+k+'">'+v+'</button>').join('')}</div>
  <div class="ir-picker"><select aria-label="统计时间范围">${Object.entries(ranges).map(([k,v])=>'<option value="'+k+'">'+v+'</option>').join('')}</select>
    <button data-refresh aria-label="刷新统计">${icon('refresh-cw',17)}</button></div>
</div>
<form class="ir-custom" hidden><label>开始日期<input name="from" type="date" min="1900-01-01" required></label>
  <label>结束日期<input name="to" type="date" min="1900-01-01" required></label>
  <button class="soft">应用</button><small>含首尾两天，最晚至今天，最多 3660 天</small></form>
<div class="ta-summary"><div class="ir-caption"></div><button data-ai="review">AI 复盘</button></div><div class="ir-status" role="status" hidden></div>
<div class="ir-report"></div><div class="ir-drill" hidden></div>`

function previous() {
  try {
    const p = JSON.parse(sessionStorage.getItem('daybook.insights'))
    if (p && Object.hasOwn(tabs,p.tab) && Object.hasOwn(ranges,p.range)) return p
  } catch { /* 禁用本地存储时使用默认视图 */ }
  return {tab:'overview',range:'seven'}
}

export function createInsights(host,{store,signal,initial}) {
  host.classList.add('ir')
  host.innerHTML = controls
  const find = q=>host.querySelector(q)
  const select = find('.ir-picker select'), form = find('form'), status = find('.ir-status')
  const main = find('.ir-report'), detail = find('.ir-drill'), caption = find('.ir-caption')
  let {tab,range,from,to} = initial || previous()
  let response, rows, keys, month, drill, ctl, retry, scroll, origin, historyOffset=0
  select.value = range
  form.hidden = range!=='custom'
  const fields = form.elements
  fields.from.value = from || ''
  fields.to.value = to || ''
  function notice(text='',again,label='重试') {
    retry = again
    status.hidden = !text
    status.innerHTML = esc(text)+(again?'<button class="soft" data-retry>'+label+'</button>':'')
  }
  async function read(params,apply,again) {
    ctl?.abort()
    const current = ctl = new AbortController()
    const obsolete = ()=>current!==ctl || current.signal.aborted || signal.aborted
    const q = new URLSearchParams(params)
    if (store.model.instance) q.set('instance',store.model.instance)
    host.setAttribute('aria-busy','true')
    notice('正在读取统计…')
    try {
      const result = await store.request('/insights?'+q,undefined,current.signal)
      if (obsolete()) return
      if (!result?.instance || result.section!==params.section || !result.data || !result.from || !result.to || !result.today) {
        throw Object.assign(new Error('统计响应不完整，请重试'),{status:502})
      }
      if (store.model.instance && result.instance!==store.model.instance) {
        throw Object.assign(new Error('数据已切换，请重新加载'),{status:409})
      }
      store.model.instance = result.instance
      notice()
      apply(result)
    } catch(err) {
      if (obsolete()) return
      if (err.status===409) {
        clearReport()
        notice('数据已切换，请重新加载',()=>location.reload(),'重新加载')
      } else notice(message(err),again)
      status.scrollIntoView({block:'nearest'})
    } finally {
      if (current===ctl) { ctl = null; host.removeAttribute('aria-busy') }
    }
  }
  function paint(result) {
    const same = response && response.from===result.from && response.to===result.to && response.section===tab && response.timezone===result.timezone
    const selected = same ? find('.ir-graph input')?.value : undefined
    const hour = same ? find('.ir-hour-read select')?.value : undefined
    const day = same ? find('[data-heat][aria-pressed=true]')?.dataset.heat : ''
    if (!same || !month) month = result.to.slice(0,7)
    response = result
    updateCaption()
    fields.from.max = fields.to.max = result.today
    if (form.hidden) {
      fields.from.value = result.from
      fields.to.value = result.to
    }
    const source = tab==='overview'?result.data.tasks:result.data
    rows = tab==='habits'?[]:dailyRows(result,source.daily)
    keys = tab==='overview'?['completed']:tab==='tasks'?['completed','created']:['seconds']
    const html = report(result,rows,month)
    if (!same || main._html!==html || historyOffset) {
      main.innerHTML = main._html = html
      historyOffset = 0
      selectTrend(find('.ir-trend'),rows,keys,selected===undefined?rows.length-1:+selected)
      if (hour!=null && find('.ir-hour-read')) showHour(hour)
    }
    // 热力图只显示数量，同一天的习惯 ID 可能已变，选中日需独立核对。
    if (day) showDay(day)
    main.hidden = false
    try { sessionStorage.setItem('daybook.insights',JSON.stringify({tab,range,from,to})) } catch {}
  }
  function clearReport() {
    main.hidden = detail.hidden = true
    caption.textContent = ''
    drill = origin = response = null
    historyOffset = 0
    main._html = null
    main.replaceChildren()
    detail.replaceChildren()
    host.scrollTop = 0
  }
  function load(reset=false) {
    if (reset) clearReport()
    for (const btn of host.querySelectorAll('.ir-tabs button')) btn.setAttribute('aria-pressed',String(btn.dataset.tab===tab))
    const params = {section:tab,range}
    if (range==='custom') Object.assign(params,{from,to})
    return read(params,paint,()=>load(true))
  }
  function showDay(day) {
    const {days,items} = response.data
    const ids = new Set(days.find(d=>d.date===day)?.ids)
    for (const el of host.querySelectorAll('[data-heat]')) el.setAttribute('aria-pressed',String(el.dataset.heat===day))
    const target = find('.ir-day')
    const html = '<strong>'+day+' · '+ids.size+' 个习惯有记录</strong>'+
      items.filter(h=>ids.has(h.id)).map(h=>`<button data-act="go:habit/${h.id}/${day}">${esc(h.name)}${arrow}</button>`).join('')
    if (target._html!==html) target.innerHTML = target._html = html
  }
  function showHour(hour) {
    for (const el of host.querySelectorAll('[data-hour]')) el.setAttribute('aria-pressed',String(el.dataset.hour===hour))
    find('.ir-hour-read select').value = hour
    find('.ir-hour-note').textContent = hourNote(response.data.hours,+hour)
  }
  function queryRows(offset=0) {
    const params = {section:drill?'taskRows':'focusRows',range:'custom',from:response.from,to:response.to,offset}
    if (drill) {
      params.kind = drill.kind
      if (drill.id!=null) params.id = drill.id
      if (drill.day) params.from = params.to = drill.day
    }
    return read(params,({data,today,timezone})=>{
      // 跨午夜或更改个人时区时，旧区间的标题和新快照不能混在一起。
      if (today!==response.today || timezone!==response.timezone) return load(true)
      if (drill) {
        drill.offset = offset
        detail.querySelector('.ir-results').innerHTML = taskRows(data.items)+pager(offset,data.more)
        detail.querySelector('button').focus({preventScroll:true})
        host.scrollTop = 0
      } else {
        historyOffset = offset
        const history = find('.ir-history')
        history.innerHTML = focusRows(data,offset)
        history.scrollIntoView({block:'start'})
        history.querySelector('button')?.focus({preventScroll:true})
      }
    },()=>queryRows(offset))
  }
  function back() {
    ctl?.abort()
    notice()
    drill = null
    updateCaption()
    detail.hidden = true
    main.hidden = false
    host.scrollTop = scroll
    origin?.focus({preventScroll:true})
  }
  function open(btn) {
    const {drill:kind,id,day,name} = btn.dataset
    drill = {kind,id,day,offset:0}
    scroll = host.scrollTop
    origin = btn
    main.hidden = true
    detail.hidden = false
    detail.innerHTML = `<div class="ir-heading"><button data-return>${icon('arrow-left',17)}返回</button>
      <h2>${esc(day || '')} ${titles[kind]} ${esc(name || '')}</h2></div><div class="ir-results"></div>`
    if (day) caption.textContent = day+' · '+response.timezone
    else if (!['list','priority','created','completed'].includes(kind)) caption.textContent = '截至 '+response.today+' · '+response.timezone
    host.scrollTop = 0
    return queryRows()
  }

  select.addEventListener('change',()=>{
    form.hidden = select.value!=='custom'
    if (form.hidden) { range = select.value; return load(true) }
    if (drill) back()
    if (response) updateCaption()
    fields.from.focus()
  },{signal})
  form.addEventListener('submit',e=>{
    e.preventDefault()
    e.stopPropagation()
    const a = fields.from.value,b = fields.to.value
    if (a>b) return notice('开始日期不能晚于结束日期')
    if (diff(b,a)>=3660) return notice('一次最多查看 3660 个自然日')
    from = a
    to = b
    range = 'custom'
    load(true)
  },{signal})
  host.addEventListener('input',e=>{
    if (e.target.matches('input[type=range]')) selectTrend(find('.ir-trend'),rows,keys,+e.target.value)
    if (e.target.matches('.ir-hour-read select')) showHour(e.target.value)
  },{signal})
  host.addEventListener('keydown',e=>{
    if (e.key==='Escape' && drill && !e.isComposing) back()
  },{signal})
  host.addEventListener('click',e=>{
    const btn = e.target.closest('button')
    if (!btn || btn.disabled || btn.form || btn.dataset.act) return
    const d = btn.dataset
    if ('retry' in d) return retry?.()
    if ('return' in d) return back()
    if (d.tab) {
      if (d.tab===tab && !drill && !retry && (response || ctl)) return
      if (d.range) {
        select.value = range = d.range
        form.hidden = true
      }
      tab = d.tab
      return load(true)
    }
    if ('refresh' in d) {
      if (ctl) return
      return drill ? queryRows(drill.offset) : load()
    }
    if (!response) return
    if (d.drill) return open(btn)
    if (d.offset!=null && !ctl) return queryRows(+d.offset)
    if (d.task) return openLinkedTask(+d.task,response.instance,d.archived==='true')
    if (d.month) {
      const dt = date(month+'-01')
      dt.setUTCMonth(dt.getUTCMonth()+Number(d.month))
      month = dt.toISOString().slice(0,7)
      find('.ir-calendar').innerHTML = heatmap(month,response.data.days,response.from,response.to)
      const next = find('[data-month="'+d.month+'"]:enabled') || find('[data-month]:enabled')
      next?.focus({preventScroll:true})
    }
    if (d.heat) showDay(d.heat)
    if (d.hour!=null) showHour(d.hour)
    if (d.step) {
      const slider = find('.ir-graph input')
      selectTrend(find('.ir-trend'),rows,keys,+slider.value+Number(d.step))
      const next = find('[data-step="'+d.step+'"]:enabled') || slider
      next.focus({preventScroll:true})
    }
  },{signal})
  function updateCaption() {
    caption.textContent = '统计区间 · '+(response.from===response.to?response.from:response.from+' 至 '+response.to)+' · '+response.timezone
  }
  signal.addEventListener('abort',()=>ctl?.abort(),{once:true})
  return {
    refresh:()=>{
      if (ctl || drill || historyOffset || retry) return
      if (response && !form.hidden && (range!=='custom' || fields.from.value!==from || fields.to.value!==to)) return
      return load()
    },
    busy:()=>false,pending:()=>false,
  }
}
