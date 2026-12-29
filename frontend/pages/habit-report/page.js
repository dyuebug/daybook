import { s } from '../../shared/state.js'
import { esc } from '../../shared/ui.js'
import { diff } from '../../shared/dates.js'
import { announceHealth } from '../../shared/health-sync.js'
import { subscribeChange } from '../../shared/changes.js'
import { requestId } from '../tasks/drafts.js'
import { healthRequest } from '../tasks/habit-measurements.js'
import { selectPoint } from '../health/trend.js'
import { reportNav, badgeReader, setBadge } from './nav.js'
import { summary, healthChart, moodChart } from './summary.js'
import { reportExporter } from './export.js'
import { calendar, dayDetail } from './calendar.js'
import { awards, notices } from './awards.js'

const errorText=e=>e.message==='PAIR'?'配对已失效，请重新连接':e.status===409?'数据已变化，请重新读取':
  e.status?e.message:'无法读取个人服务，请检查网络连接'
const retryButton=key=>'<button type="button" class="soft" data-hr="'+key+'">重试</button>'

export function mountReport(view,page) {
  const instance=s.instance, owner=new AbortController()
  const {signal}=owner
  const stats=page==='habit-stats', streak=page==='streak', inbox=page==='habit-notices'
  const report=stats||streak
  view.innerHTML=`<div id="habit-report">${reportNav(page)}
    <div class="hr-status" role="status" hidden></div>
    <div class="hr-content" aria-busy="true"></div></div>`
  const root=view.querySelector('#habit-report')
  const content=root.querySelector('.hr-content'), status=root.querySelector('.hr-status')
  const readBadge=badgeReader(root,signal)
  const exporter=stats?reportExporter(root,signal,errorText):null
  let query={range:stats?'week':'year'}, filter='all', selected='', metric='water'
  let data, loading, chart, pending, writing, changed, editingRange, lastHTML, onlyUnread=false
  let applied, retrySelection
  const note=(text='',retry=false)=>{
    status.hidden=!text
    status.innerHTML=esc(text)+(retry?retryButton('retry'):'')
  }
  const check=out=>{
    if (out.instance!==instance) throw Object.assign(Error('数据目录已切换'),{status:409})
    return out
  }

  async function health() {
    const slot=root.querySelector('.hr-health')
    if (!slot) return
    chart?.abort()
    const ctl=chart=new AbortController()
    const {from,to}=data
    const mood=root.querySelector('.hr-mood')
    slot.setAttribute('aria-busy','true')
    slot.textContent='正在读取健康趋势…'
    mood.hidden=true
    try {
      const params=new URLSearchParams({instance,view:'trends',metric,from,to})
      const out=check(await healthRequest('health?'+params,undefined,ctl.signal))
      if (signal.aborted || ctl!==chart || ctl.signal.aborted) return
      metric=out.metric||'water'
      slot.innerHTML=healthChart(out)
      mood.innerHTML=moodChart(out)
      mood.hidden=!out.mood
      exporter.metrics=out.metrics
    } catch(e) {
      if (ctl===chart && !signal.aborted && !ctl.signal.aborted) slot.innerHTML=esc(errorText(e))+retryButton('health')
    } finally {
      if (ctl===chart) {
        chart=null
        slot.removeAttribute('aria-busy')
      }
    }
  }

  function render() {
    if (!report) setBadge(root,data.unread)
    const picker=stats && content.querySelector('[data-hr-range]')
    const markup=stats?summary(data):streak?calendar(data,filter,selected):inbox?notices(data,onlyUnread):awards(data)
    if (markup!==lastHTML || editingRange || (picker && picker.value!==picker.querySelector('option[selected]')?.value)
        || (streak && content.querySelector('[data-hr-filter]')?.value!==filter)) {
      content.innerHTML=lastHTML=markup
      const bars=content.querySelector('.hr-bars')
      if (bars) bars.scrollLeft=bars.scrollWidth
    }
    editingRange=false
    if (stats) {
      exporter.metrics=[]
      return health()
    }
  }

  async function load(body,refreshBadge=false) {
    if (writing || signal.aborted) return
    loading?.abort()
    exporter?.close()
    const ctl=loading=new AbortController()
    retrySelection=null
    writing=!!body
    content.setAttribute('aria-busy','true')
    const download=content.querySelector('[data-hr=export]')
    if (download) download.disabled=true
    note(body?'正在标记已读…':data?'':'正在读取…')
    try {
      const params=new URLSearchParams({instance,...query})
      if (streak) {
        params.set('view','streak')
        if (filter!=='all') params.set(filter.startsWith('h:')?'id':'category',filter.slice(2))
      }
      const path=report?'tasks/habit-report?'+params:'tasks/awards'+(body?'':'?'+new URLSearchParams({instance}))
      const result=check(await healthRequest(path,body,ctl.signal))
      if (signal.aborted || ctl!==loading || ctl.signal.aborted) return
      if (report && (refreshBadge || !data || data.today!==result.today)) readBadge(instance)
      data=result
      applied={filter,query}
      pending=null
      if (body) announceHealth(instance)
      note()
      await render()
    } catch(e) {
      if (signal.aborted || ctl!==loading || ctl.signal.aborted) return
      pending=body && e.message!=='PAIR' && (!e.status || e.status>=500 || e.status===408)?body:null
      if (streak && filter!=='all' && e.status===404) {
        filter='all'
        return load()
      }
      if (report && applied) {
        retrySelection={filter,query}
        filter=applied.filter
        query=applied.query
        const picker=content.querySelector('[data-hr-range],[data-hr-filter]')
        if (picker) picker.value=stats?(picker.querySelector('option[selected]')?.value||data.range):filter
        note(errorText(e)+'。仍显示上次读取的结果。',true)
      } else note(pending?'已读状态待确认，请重试。':errorText(e),true)
    } finally {
      if (ctl===loading) {
        loading=null
        writing=false
        content.removeAttribute('aria-busy')
        const exportButton=content.querySelector('[data-hr=export]')
        if (exportButton) exportButton.disabled=false
        if (changed && !pending && !editingRange) refresh()
      }
    }
  }
  function refresh() {
    if (loading || pending || editingRange) {
      changed=true
      return
    }
    changed=false
    return load(undefined,true)
  }

  root.addEventListener('change',e=>{
    const el=e.target
    if (el.matches('[data-hr-range]')) {
      if (el.value==='custom') {
        exporter.close()
        loading?.abort()
        note()
        editingRange=true
        const form=root.querySelector('#hr-custom')
        form.hidden=false
        return form.elements.from.focus({preventScroll:true})
      }
      query={range:el.value}
      return load()
    }
    if (el.matches('[data-hr-filter]')) {
      filter=el.value
      return load()
    }
    if (el.matches('[data-hr-metric]')) {
      metric=el.value
      return health()
    }
    if (el.matches('[data-hr-unread]')) {
      onlyUnread=el.checked
      render()
    }
  })
  root.addEventListener('input',e=>{
    if (e.target.form?.id==='hr-custom') {
      exporter.close()
      editingRange=true
    }
  })
  root.addEventListener('submit',e=>{
    e.preventDefault()
    e.stopPropagation()
    const {from,to}=Object.fromEntries(new FormData(e.target))
    if (from>to || diff(to,from)>366) return note('请选择先后有序且不超过 367 天的区间')
    query={range:'custom',from,to}
    load()
  })
  root.addEventListener('click',e=>{
    const el=e.target.closest('button')
    if (!el || writing) return
    const {hr,month,period,hrDay,bar,readAward,readHabit,point,step}=el.dataset
    if (hr==='retry') {
      if (retrySelection) {
        filter=retrySelection.filter
        query=retrySelection.query
      }
      return load(pending)
    }
    if (hr==='health') return health()
    if (!data || pending) return
    if (stats && hr==='export') {
      if (loading) return
      if (editingRange) return note('请先查询所选日期，再导出报告')
      return exporter.toggle(data,applied.query)
    }
    if (stats && (el.dataset.report || hr==='prev' || hr==='next')) {
      const range=el.dataset.report || (['week','lastWeek'].includes(data.range)?'week':'month')
      query=el.dataset.report?{range}:{range,date:data[hr]}
      return load()
    }
    if (point!=null || step) return selectPoint(el,Number(step||0))
    if (bar) {
      content.querySelector('.hr-day-text').textContent=el.title
      content.querySelector('[data-bar][aria-pressed]')?.removeAttribute('aria-pressed')
      return el.setAttribute('aria-pressed','true')
    }
    if (hrDay) {
      selected=hrDay
      const day=data.days.find(d=>d.date===hrDay)
      root.querySelector('.hr-detail [aria-pressed=true]')?.setAttribute('aria-pressed','false')
      el.setAttribute('aria-pressed','true')
      const id=filter.startsWith('h:')?Number(filter.slice(2)):0
      root.querySelector('.hr-day-text').innerHTML=dayDetail(day,id,data.today)
      return
    }
    if (streak) {
      if (period===data.range || (hr==='today' && data.from<=data.today && data.to>=data.today && !selected)) return
      const focus=selected && selected<=data.today?selected:data.to>=data.today?data.today:query.date
      const anchor=month || (period?focus:hr==='today'?'':data[hr])
      selected=''
      query={range:month?'month':period||data.range,...(anchor?{date:anchor}:{})}
      return load()
    }
    if (inbox && (hr==='readAll'||readAward||readHabit)) {
      const values=readAward?{id:Number(readAward)}:{date:data.today,...(readHabit?{habitId:Number(readHabit)}:{})}
      return load({instance,requestId:requestId(),action:hr==='readAll'?'readAll':'read',...values})
    }
  })
  root.addEventListener('keydown',e=>{
    if (e.target.dataset.point==null || !['ArrowLeft','ArrowRight'].includes(e.key)) return
    e.preventDefault()
    selectPoint(e.target,e.key==='ArrowLeft'?-1:1)
  })
  subscribeChange('daybook:health-change', { instance, signal }, refresh)
  window.addEventListener('online',refresh,{signal})
  window.addEventListener('offline',()=>{
    if (!pending && !writing) note('已离线，恢复连接后将重新读取')
  },{signal})
  return {refresh,destroy(){ owner.abort(); loading?.abort(); chart?.abort(); root.remove() }}
}
