import { s } from '../../shared/state.js'
import { toast } from '../../app/dialog.js'
import { mobileLayer, sheetViewport } from '../../shared/habit-layers.js'
import { esc, icon } from '../../shared/ui.js'
import { add, date, diff, monthStart } from '../../shared/dates.js'
import { announceHealth } from '../../shared/health-sync.js'
import { subscribeChange } from '../../shared/changes.js'
import { syncRecords, writeRecord } from '../../shared/habit-data.js'
import { bindOutbox } from '../../shared/habit-offline.js'
import { saveMoodShortcut } from '../../shared/habit-db.js'
import { requestId } from '../tasks/drafts.js'
import { refreshNotices } from '../tasks/notices.js'
import { healthRequest } from '../tasks/habit-measurements.js'
import { dashboard } from './view.js'
import { goalForm, goalBody, recordForm, recordBody, syncGoal } from './forms.js'
import { selectPoint } from './trend.js'

const explain = e => e.message==='PAIR'?'配对已失效，请重新连接':e.status===409?'记录或目标已变化，请重新读取后核对':
  e.status===404?'这条记录已不存在，请重新读取':e.status?e.message:'连接失败，请检查个人服务或网络'
const button = (action,label)=>`<button type="button" class="soft" data-hp="${action}">${label}</button>`

export function mountHealth(view,metric='water',day) {
  const owner=new AbortController()
  const {signal}=owner, instance=s.instance
  view.innerHTML=`<div id="health-page">
    <div class="hp-status" role="status" hidden></div>
    <div class="hp-content" aria-busy="true"></div>
    <dialog id="hp-dialog" aria-labelledby="hp-heading"></dialog>
  </div>`
  const root=view.querySelector('#health-page')
  bindOutbox(root,instance,signal)
  const content=root.querySelector('.hp-content'), dialog=root.querySelector('dialog')
  const status=root.querySelector('.hp-status')
  const fit=sheetViewport(dialog,signal)
  const editLayer=mobileLayer('healthEdit',closeEdit,signal)
  const selected=day && day>='1900-01-01' && day<='9998-12-31' && !isNaN(date(day)) && add(day,0)===day
  let data, current=selected ? {metric,span:'custom',from:day,to:day,offset:0} : {metric,span:'7',offset:0}, loading, writing=false, pending, undo
  let lastHTML, retry, stale=false, edit, dirty=false, lastCup=0, changed=false, customRange=false
  const notify = (text='',actions='',error=false)=>{
    status.hidden=!text && !actions && !undo
    status.classList.toggle('hp-error',error)
    status.innerHTML=(text?'<span>'+esc(text)+'</span>':'')+actions+(!actions && !writing && undo?button('undo','撤销删除'):'')
  }
  const busy = flag=>flag?content.setAttribute('aria-busy','true'):content.removeAttribute('aria-busy')
  const warn = text=>{
    const output=dialog.querySelector('output')
    output.textContent=text
    if (text) output.scrollIntoView({block:'nearest'})
  }
  const canLeave = ()=>!writing && (!(pending||dirty) || confirm(pending?'保存结果待核对，确认离开？':'放弃未保存的修改？'))
  function clearEdit() {
    dirty=false
    edit=null
    if (dialog.open) dialog.close()
    editLayer(false)
  }
  function closeEdit() {
    if (!canLeave()) return editLayer(true)
    const reload=!!pending || stale || changed
    pending=null
    clearEdit()
    if (reload) load()
  }
  function openEdit(type,record,metric=data.metric) {
    const m=data.metrics.find(m=>m.code===metric)
    const goal=type==='goal'||type==='custom'
    const target=type==='custom'?null:m
    // 快捷记录心情时，表单指标可能与下方分析区不同。
    edit={goal,target,record,snapshot:{...data,metric}}
    const title=goal?target?'目标设置 · '+m.name:'自定义指标':(record?'编辑':'新增')+m.name
    dialog.innerHTML=`<form autocomplete="off">
      <div class="hp-bar"><h2 id="hp-heading">${esc(title)}</h2>
      <button type="button" data-hp="close" aria-label="关闭">${icon('x')}</button></div>
      <div class="hp-fields"><fieldset>${goal?goalForm(target):recordForm(edit.snapshot,record)}</fieldset></div>
      <output role="alert"></output>
      <div class="hp-footer">${button('close','取消')}<button type="submit" class="primary">保存</button></div>
    </form>`
    const form=dialog.querySelector('form')
    if (goal && target && metric===data.moodMetric) {
      for (const input of [form.elements.minimum,form.elements.maximum]) {
        input.min=1
        input.max=5
      }
    }
    if (goal) {
      syncGoal(form)
      if (target?.code==='water' && !s.local) {
        form.elements.minimum.readOnly=true
        form.elements.minimum.closest('label').append('仅本机可修改')
      }
    }
    dialog.showModal()
    editLayer(true)
    fit()
    const focus=form.querySelector('[name=amount]:checked') || form.querySelector('fieldset input:not([disabled]),fieldset select')
    focus?.focus({preventScroll:true})
    form.querySelector('.hp-fields').scrollTop=0
  }

  // 健康和关联习惯来自同一个服务端快照。表单打开时只标记外部变更，不覆盖输入。
  async function load(next=current,notice='',scrollTo='',rollover=false) {
    if (signal.aborted || pending || dialog.open || writing) return
    loading?.abort()
    // 这次快照已覆盖此前收到的更新，只为读取期间的新变更补读。
    changed=false
    const ctl=loading=new AbortController()
    busy(true)
    if (!data) notify('正在读取健康记录…')
    const day=data?.today||s.habitToday||s.today
    const {metric,span,offset}=next
    const from=span==='custom'?next.from:add(day,1-Number(span))
    const to=span==='custom'?next.to:day
    const params=new URLSearchParams({view:'summary',metric,instance,from,to,offset})
    try {
      const result=await healthRequest('health?'+params,undefined,ctl.signal)
      if (ctl!==loading || signal.aborted) return
      if (result.instance!==instance)
        throw Object.assign(Error('数据目录已切换，请重新加载'),{status:409})
      if (span!=='custom' && day!==result.today) {
        if (rollover) throw Object.assign(Error('服务日期未同步，请重新读取'),{status:400})
        if (data) data.today=result.today
        else s.habitToday=result.today
        return load(next,notice,scrollTo,true)
      }
      if (offset && !result.items.length) return load({...next,offset:Math.max(0,offset-50)},notice,scrollTo)
      const html=dashboard(result,span,offset,content.querySelector('.hp-more')?.open)
      if (current.metric!==metric) undo=null
      if (customRange || html!==lastHTML) content.innerHTML=lastHTML=html
      data=result
      const mood=data.metrics.find(m=>m.code===data.moodMetric)
      saveMoodShortcut(instance,mood && !mood.hidden ? mood.code : null).catch(()=>{
        if (!signal.aborted) toast('心情快捷入口未保存，请检查本机存储权限')
      })
      current={metric,span,offset,from,to}
      s.habitToday=result.today
      s.goal=result.metrics.find(m=>m.code==='water')?.minimum??s.goal
      stale=customRange=false
      notify(undo?notice:'')
      if (notice && !undo) toast(notice)
      if (scrollTo) content.querySelector(scrollTo)?.scrollIntoView({block:'start'})
    } catch(e) {
      if (ctl!==loading || signal.aborted) return
      if (!rollover && e.status===400 && !data && metric!=='water') return load({...next,metric:'water'},'找不到该指标，已打开饮水记录')
      retry=()=>load(next,notice,scrollTo)
      stale=true
      notify((notice?'已保存，重新读取失败。':'')+explain(e),button('retry','重新读取'),true)
    } finally {
      if (ctl===loading) {
        loading=null
        busy(false)
        if (changed && !stale) refresh()
      }
    }
  }

  async function write(values) {
    if (writing||loading||signal.aborted) return
    const body=pending||{...values,requestId:requestId(),instance}
    const config=body.action==='metric'
    if (config && !navigator.onLine) return warn('修改指标和目标需要联网，请连接后保存')
    const form=dialog.open?dialog.querySelector('form'):null
    writing=true
    busy(true)
    if (form) { form.inert=true; warn('正在保存…') }
    else notify('正在保存…')
    let out
    try {
      if (config) out=await healthRequest('health',body,signal)
      else {
        const action=({create:'新增',update:'修改',delete:'删除',restore:'恢复'})[body.action]
        const metric=edit?.target || data.metrics.find(m=>m.code===data.metric)
        const label=body.action==='drink'?'饮水 +'+body.amount+' mL':action+(metric?.name || '测量')+'记录'
        out=await writeRecord('health',body,label)
      }
      if (signal.aborted) return
    } catch(e) {
      if (signal.aborted) return
      const unknown=config && e.message!=='PAIR' && (!e.status || e.status>=500 || e.status===408)
      const conflict=[404,409].includes(e.status)
      pending=unknown?body:null
      stale=conflict
      const text=unknown?'保存结果尚未确认，请用原请求重试。':explain(e)
      if (form) {
        form.querySelector('fieldset').disabled=unknown||conflict
        form.querySelector('.primary').textContent=unknown?'重试保存':'保存'
        form.querySelector('.primary').disabled=conflict
        warn(text)
      } else {
        retry=unknown?()=>write():()=>load()
        notify(text,button('retry',unknown?'重试保存':'重新读取')+(unknown?button('verify','核对记录'):''),true)
      }
      return
    } finally {
      writing=false
      if (form) form.inert=false
      busy(false)
    }
    pending=null
    clearEdit()
    if (out.pendingSync) {
      undo=null
      retry=syncRecords
      if (out.needsPair) notify('记录已暂存，请重新配对后同步')
      else notify('记录已存到本机，待同步后更新统计',navigator.onLine?button('retry','重试同步'):'')
      return
    }
    undo=body.action==='delete'?{action:'restore',id:out.id,version:out.version}:null
    announceHealth(instance)
    if ((body.metric||data.metric)==='med') refreshNotices()
    const text=({delete:'记录已删除',restore:'记录已恢复',metric:'指标已保存',update:'记录已更新'})[body.action]||'记录已保存'
    let next={...current}
    if (body.action==='metric') next={...next,metric:body.definition.code,offset:0}
    if (body.metric && body.metric===data.moodMetric) next.metric=body.metric
    if (out.item && (out.item.date<current.from || out.item.date>current.to)) {
      next={...next,span:'custom',from:out.item.date,to:out.item.date,offset:0}
    } else if (['drink','create'].includes(body.action)) next.offset=0
    return load(next,text)
  }

  function refresh() {
    if ((!navigator.onLine && data) || loading || writing || pending || dialog.open || (customRange && !stale)) {
      changed=true
      return
    }
    return load()
  }
  root.addEventListener('click',e=>{
    const el=e.target.closest('button')
    if (!el || writing || loading) return
    const {hp,span,hpMetric,point,step}=el.dataset
    if (hp==='close') return closeEdit()
    if (hp==='retry') return retry?.()
    if (hp==='verify') { pending=null; return load() }
    if (!data || pending || stale) return
    if (point!=null || step) return selectPoint(el,Number(step||0))
    if (hpMetric===current.metric && !current.offset && !customRange && !changed)
      return content.querySelector('.hp-analysis').scrollIntoView({block:'start'})
    if (hpMetric) return load({...current,metric:hpMetric,offset:0},'','.hp-analysis')
    if (span==='custom') {
      customRange=true
      const f=content.querySelector('#hp-range')
      f.hidden=false
      content.querySelectorAll('[data-span]').forEach(b=>b.setAttribute('aria-pressed',String(b===el)))
      return f.elements.from.focus({preventScroll:true})
    }
    if (hp==='week' || hp==='month') {
      const to=data.today
      const from=hp==='week'?add(to,-((date(to).getUTCDay()+6)%7)):monthStart(to)
      return load({...current,span:'custom',from,to,offset:0})
    }
    if (span===current.span && !current.offset && !customRange && !changed) return
    if (span) return load({...current,span,offset:0})
    if (hp==='next'||hp==='prev') return load({...current,offset:current.offset+(hp==='next'?50:-50)},'','.hp-history')
    if (hp==='undo' && undo) return write(undo)
    if (hp==='drink') {
      if (performance.now()-lastCup<550 && lastCup) return
      lastCup=performance.now()
      return write({action:'drink',date:data.today,amount:250})
    }
    if (hp==='noteMood') return openEdit('add',null,data.moodMetric)
    if (['custom','goal','add'].includes(hp)) return openEdit(hp)
    const id=Number(el.closest('[data-hp-id]')?.dataset.hpId)
    const r=data.items.find(v=>v.id===id)
    if (!r) return
    if (hp==='edit') return openEdit(hp,r)
    if (hp==='delete' && confirm('删除 '+r.date+' 的这笔'+(r.metric==='sport'?'完整运动':'')+'记录？关联习惯会同步更新。'))
      return write({action:'delete',id,version:r.version})
  })
  root.addEventListener('submit',e=>{
    e.preventDefault()
    e.stopPropagation()
    if (writing || loading) return
    const form=e.target
    if (form.id==='hp-range') {
      if (pending || stale) return
      const from=form.elements.from.value, to=form.elements.to.value
      if (from>to || diff(to,from)>366) return notify('请选择先后有序且不超过 367 天的区间','',true)
      return load({...current,span:'custom',from,to,offset:0})
    }
    if (!edit || !dialog.open || form.querySelector('.primary').disabled) return
    if (pending) return write()
    try {
      return write(edit.goal?goalBody(form,edit.target,requestId()):recordBody(form,edit.snapshot,edit.record))
    } catch(err) { warn(err.message) }
  })
  root.addEventListener('input',e=>{
    if (e.target.form?.id==='hp-range') customRange=true
  })
  root.addEventListener('keydown',e=>{
    if (e.target.dataset.point==null || !['ArrowLeft','ArrowRight'].includes(e.key)) return
    e.preventDefault()
    selectPoint(e.target,e.key==='ArrowLeft'?-1:1)
  })
  dialog.addEventListener('cancel',e=>{ e.preventDefault(); closeEdit() })
  dialog.addEventListener('input',()=>{ dirty=true; warn('') })
  dialog.addEventListener('change',e=>{
    const {form,name,checked}=e.target
    if (name==='trend') syncGoal(form)
    if (name==='remind' && checked) form.elements.done.checked=false
    if (name==='done' && checked) form.elements.remind.checked=false
  })
  subscribeChange('daybook:health-change', { instance, signal }, refresh)
  window.addEventListener('online',refresh,{signal})
  window.addEventListener('offline',()=>{
    if (!pending && !writing && !stale) notify('网络已断开，恢复连接后将同步','',true)
  },{signal})
  window.addEventListener('beforeunload',e=>{
    if (writing||pending||dirty) { e.preventDefault(); e.returnValue=true }
  },{signal})
  return {refresh,leave:canLeave,destroy() { owner.abort(); loading?.abort(); root.remove() }}
}
