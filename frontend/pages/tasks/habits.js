import { esc, icon } from '../../shared/ui.js'
import { sheetViewport } from '../../shared/habit-layers.js'
import { mountHabitTools } from '../../shared/habit-appearance.js'
import { badgeReader, reportNav } from '../habit-report/nav.js'
import { announceHealth } from '../../shared/health-sync.js'
import { isRecord, syncRecords, writeRecord } from '../../shared/habit-data.js'
import { bindOutbox, quickBody, rememberHabits } from '../../shared/habit-offline.js'
import { requestId } from './drafts.js'
import { message } from './store.js'
import { refreshNotices } from './notices.js'
import { advance } from './calendar-time.js'
import { measurements, measurementAction, measurementBody, measurementDirty } from './habit-measurements.js'
import { moodRecord, moodLabels } from '../../shared/mood.js'
import { bindTimer, timerTarget } from '../../shared/habit-timer.js'
import { prepareLinks, previewLinks, linkRequest } from './habit-links.js'
import { createHome, isBinary } from './habit-home.js'
import { habitDetail, button, dayStep } from './habits-view.js'
import { definition, entry, fillPreset, readDefinition, reminder, syncGoal } from './habits-form.js'

const success = {
  link:'已保存健康关联', unlink:'已保存解除日期',
  create:'已新建习惯', update:'已保存习惯', archive:'已归档', restore:'已恢复', delete:'已删除习惯',
  editEvent:'已修改记录', revokeEvent:'已撤销记录', confirm:'已确认零值', pause:'已暂停', resume:'已继续',
  up:'已调整顺序', down:'已调整顺序', check:'已打卡', set:'已保存记录', cancel:'已取消打卡',
}

// 在线和离线快捷操作使用相同的原件类型、步长及版本。需要实测值的指标保留表单入口。
function quickCheck(h,link,date) {
  if (!link) {
    const binary=isBinary(h.day.goal)
    return {path:'tasks/habits',binary,body:{action:'check',id:h.id,version:h.version,date,amount:binary?1:dayStep(h)}}
  }
  const {metric,mode}=link
  if (mode==='exists' || ['sleep','distance','kcal'].includes(metric)) return null
  const action=metric==='water'?{action:'drink'}:{action:'create',metric}
  return {path:'health',body:{...action,date,habitId:h.id,habitVersion:h.version,amount:dayStep(h)}}
}

export function createHabits(host,{store,signal,layer,toast,openTask}) {
  const m = store.model
  const root = host.closest('#tasks')
  root.classList.add('hh-page')
  const heading = root.querySelector('.te-heading')
  heading.insertAdjacentHTML('beforeend','<a class="hl-health" href="#health" aria-label="健康管理">'+icon('heart-pulse',17)+'健康管理</a>'+
    button('add','新建习惯','plus','id="th-add" hidden'))
  const addButton = heading.querySelector('#th-add')
  mountHabitTools(heading,heading.querySelector('.hl-health'))
  addButton.addEventListener('click',()=>{
    if (data && !loading && !writing && !retry) edit('add')
  },{signal})
  host.classList.add('th-habits')
  host.innerHTML = '<div class="th-status" role="status" hidden></div>'+
    '<div class="th-grid"><div class="th-list"></div><aside id="th-details" tabindex="-1" hidden></aside></div>'+
    '<dialog id="th-dialog" aria-labelledby="th-title"></dialog>'
  const find = selector => host.querySelector(selector)
  const dialog = find('#th-dialog'), list = find('.th-list'), panel = find('#th-details')
  const status = find('.th-status'), grid = find('.th-grid')
  const home = createHome(list,host,signal)
  list.querySelector('.hh-head').insertAdjacentHTML('afterend',reportNav('habit'))
  const readBadge = badgeReader(list,signal)
  bindOutbox(host,m.instance,signal,home.showPending)
  list.querySelector('.hh-head').insertAdjacentHTML('afterend','<div class="hh-timer-slot"></div>')
  let startTimer, lastMood=-Infinity
  let filter = 'all', category = '', scroll = 0, returnDate = '', returnCell = ''
  let active = false, archived = false, data, selected = 0, offset = 0
  let healthChanged = false
  let loading, writing = false, lastCheck, retry, dirty = false, composing = false, editing
  const item = id => data?.items.find(h=>h.id===id)
  const busy = () => writing
  const pending = () => !!retry || dialog.open && dirty
  async function closeDetail() {
    if (!selected) return
    if (!writing && !retry && !dialog.open) {
      loading?.abort()
      await back(item(selected))
    }
    if (selected) layer.habitDetail(closeDetail)
  }

  function notify(text='',actions='') {
    status.hidden = !text
    status.innerHTML = esc(text)+actions
  }
  function paint() {
    const h = item(selected)
    const focus = document.activeElement
    const row = focus?.closest('[data-th-id]')?.dataset.thId
    const target = focus?.dataset.th
    grid.classList.toggle('th-open',!!h)
    home.render(data,selected,archived,filter,category)
    panel.hidden = !h
    const detail = h ? habitDetail(data,h,m.items,offset) : ''
    if (panel._html!==detail) panel.innerHTML = panel._html = detail
    if (focus && !focus.isConnected) {
      const container = row ? list.querySelector('[data-th-id="'+row+'"]') : panel
      const next = focus.dataset.filter ? list.querySelector('[data-filter="'+filter+'"]')
        : ['hh-category','th-date','th-archive'].includes(focus.id) ? find('#'+focus.id)
        : focus.dataset.metric ? list.querySelector('[data-metric="'+focus.dataset.metric+'"]')
        : container?.querySelector('[data-th="'+target+'"]') || container?.querySelector('[data-th=open]')
          || list.querySelector('[data-filter][aria-pressed=true]')
      next?.focus({preventScroll:true})
    }
  }

  function apply(out,id,page=0,refreshBadge=true) {
    if (out.instance!==m.instance) throw Object.assign(new Error('数据目录已切换，请重新加载'),{status:409})
    if (!out.home) throw Object.assign(new Error('请更新配套的习惯服务后重试'),{status:400})
    // 切换历史日期、打开详情和翻页不会改变未读数。
    if (refreshBadge || out.today!==data?.today) readBadge(m.instance)
    data = out
    startTimer ??= bindTimer(find('.hh-timer-slot'),m.instance,signal,result=>{
      if (!result.pendingSync) announceHealth(m.instance)
      if (signal.aborted) return
      toast(result.pendingSync?'计时已暂存，等待同步':'计时已保存')
      if (!result.pendingSync) {
        healthChanged = true
        flushHealth()
        refreshNotices()
      }
    })
    if (category && !data.categories?.includes(category.slice(1))) category = ''
    addButton.hidden = false
    data.items ||= []
    rememberHabits(data,quickCheck)?.catch(()=>notify('无法保存离线卡片，请检查本机存储'))
    const h = item(id)
    selected = h?.id || 0
    if (!selected) layer.habitDetail(null)
    if (h) archived = !!h.archived
    offset = page
    notify()
    paint()
  }

  function homePath(date,id,page) {
    const params = new URLSearchParams({instance:m.instance,compact:1,view:'home'})
    if (date) params.set('date',date)
    if (id) params.set('id',id)
    if (page) params.set('offset',page)
    return '/habits?'+params
  }

  async function load(date='',id=selected,page=0,focus=false,refreshBadge=false) {
    if (!active || writing || retry || dialog.open || !m.instance) return
    const path = homePath(date,id,page)
    if (loading?.key===path) return
    loading?.abort()
    const ctl = loading = new AbortController()
    ctl.key = path
    grid.setAttribute('aria-busy','true')
    if (!data) notify('正在读取习惯…')
    try {
      const result = await store.request(path,undefined,ctl.signal)
      if (loading!==ctl || !active || signal.aborted) return
      apply(result,id,page,refreshBadge)
      if (focus && selected) {
        host.scrollTop = 0
        panel.focus({preventScroll:true})
      }
    } catch(err) {
      if (loading===ctl && !signal.aborted) {
        if (err.status===404 && id) {
          toast('该习惯已不存在，已返回习惯列表')
          return load(date,0)
        }
        notify(navigator.onLine ? message(err) : '网络已断开，连接后重试',button('retry','重试'))
        if (find('#th-date')) find('#th-date').value = data.date
        status.retry = ()=>load(date,id,page,focus,refreshBadge)
      }
    } finally {
      if (loading===ctl) {
        loading = null
        grid.removeAttribute('aria-busy')
        flushHealth()
      }
    }
  }
  // 窗口重新激活或定时刷新不能抢占正在进行的日期、详情、历史分页请求。
  const refresh = () => {
    if (loading || !navigator.onLine) return
    if (!data) return status.retry?.()
    return load(data.date===data.today ? '' : data.date,selected,offset,false,true)
  }

  // 其他标签页的测量可能影响卡片和详情，当前表单与待重试的原请求不能被覆盖。
  function flushHealth() {
    if (!healthChanged || !active || signal.aborted || loading || writing || retry || dialog.open || !navigator.onLine) return
    healthChanged = false
    refresh()
  }
  window.addEventListener('daybook:health-change',({detail})=>{
    if (detail?.instance!==m.instance) return
    healthChanged = true
    flushHealth()
  },{signal})

  function report(text) {
    const el = dialog.querySelector('output')
    el.textContent = text
    if (text) el.scrollIntoView({block:'nearest'})
  }
  window.addEventListener('offline',()=>{
    if (!retry && !writing) {
      notify('网络已断开，恢复连接后将同步')
      if (dialog.open) report('网络已断开，记录可暂存本机，配置需联网保存')
    }
  },{signal})
  window.addEventListener('online',()=>{
    if (!retry && !writing && !loading) {
      notify()
      if (dialog.open) report('')
      else refresh()
    }
  },{signal})

  // 保存结果未知时保留原参数和请求号，禁止改写或叠加另一笔记录。
  async function write(action,h,values={}) {
    if (!active || writing || loading || signal.aborted) return
    const health = retry?.health ?? (action==='health')
    const record = health || isRecord('tasks/habits',retry?.body.action || action)
    if (!navigator.onLine && !record) {
      const text = '网络已断开，请连接后保存'
      if (dialog.open) report(text)
      else if (!retry) notify(text)
      return
    }
    const detailId = ['archive','delete','restore','create'].includes(action) ? 0 : selected
    const body = retry?.body || (health ? {instance:m.instance,requestId:requestId(),...values} : {
      instance:m.instance,requestId:requestId(),action,date:data.date,...values,home:true,
      detailId,offset:detailId && detailId!==h?.id ? offset : 0,
      ...(h ? {id:h.id,version:h.version} : {}),
    })
    let saved = retry?.saved || false
    const form = dialog.open ? dialog.querySelector('form') : null
    const habitId = health ? body.habitId : body.id
    const card = habitId && list.querySelector('[data-th-id="'+habitId+'"]')
    const wasDone = item(habitId)?.day.done
    writing = true
    grid.setAttribute('aria-busy','true')
    if (form) { form.inert = true; report('正在保存…') }
    else {
      if (card && !selected) {
        card.setAttribute('aria-busy','true')
        status.classList.add('hh-saving')
      }
      notify('正在保存…')
    }
    try {
      let result
      if (record && !saved) {
        const name=h?.name || body.metric || '健康记录'
        const label=health && body.metric && body.metric===data.home.health.moodMetric && body.action==='create'
          ? '心情 · '+moodLabels[body.amount-1]
          : ['drink','create','check'].includes(body.action) && body.amount!=null
          ? name+' +'+body.amount+' '+(h?.day.goal.unit || '')
          : name+' · '+({delete:'撤销测量',create:'新增测量',update:'修改测量',editEvent:'修改',set:'校正',
              revokeEvent:'撤销',confirm:'确认零值',cancel:'取消打卡',skip:'跳过'}[body.action] || body.action)
        result=await writeRecord(health?'health':'tasks/habits',body,label)
        if (result.pendingSync) {
          retry=null
          dirty=false
          if (form) dialog.close()
          status.retry=syncRecords
          if (result.needsPair) notify('记录已暂存，请重新配对后同步')
          else notify('已保存在本机，等待同步',navigator.onLine?button('retry','重试同步'):'')
          return
        }
        if (health) {
          saved = true
          announceHealth(m.instance)
        }
      }
      if (health) result = await store.request(homePath(data.date,selected,0),undefined,signal)
      else if (!record) result = await store.request('/habits',body)
      if (signal.aborted) return
      if (!health) announceHealth(m.instance)
      if (!health && ['create','restore'].includes(body.action)) {
        archived = false
        filter = 'all'
        category = ''
      }
      apply(result,health?selected:body.detailId,health?0:body.offset)
      const completed = wasDone===false && item(habitId)?.day.done &&
        (health || ['check','confirm','set','editEvent'].includes(body.action))
      if (completed && card?.isConnected) card.classList.add('hh-completed')
      retry = null
      dirty = false
      if (form) dialog.close()
      refreshNotices()
      const text = health ? body.action==='delete'?'已撤销测量':body.metric && body.metric===data.home.health.moodMetric?'已记录心情':'已保存测量' : success[body.action]
      toast(completed ? text+'，目标已达成' : text)
    } catch(err) {
      if (signal.aborted) return
      const failed = saved || (!record && (!err.status || err.status>=500 || err.status===408))
      retry = failed ? {health,body,saved} : null
      const conflict = !saved && [404,409].includes(err.status)
      const text = saved ? '测量已保存，请重新读取首页' : failed ? '保存结果尚未确认，请重试核对' : conflict ? (form?'记录已变化，请关闭并重新核对':'记录已变化，请刷新后核对') : message(err)
      if (form) {
        form.querySelector('fieldset').disabled = failed || conflict
        form.querySelector('.primary').textContent = saved ? '重新读取' : failed ? '重试保存' : '保存'
        form.querySelector('.primary').disabled = conflict
        if (!failed && !conflict && editing?.links) previewLinks(form,data,editing.h,editing.links)
        report(text)
      } else {
        status.retry = failed ? ()=>write() : refresh
        notify(text,button('retry',saved?'重新读取':failed?'重试保存':'刷新')+(failed&&!saved?button('verify','重新核对'):''))
      }
    } finally {
      writing = false
      if (card) card.removeAttribute('aria-busy')
      status.classList.remove('hh-saving')
      grid.removeAttribute('aria-busy')
      if (form) form.inert = false
      flushHealth()
    }
  }

  const fit = sheetViewport(dialog,signal)
  layer.navMode.addEventListener('change',()=>{
    if (dialog.open) layer.filterOpen(layer.navMode.matches)
  },{signal})

  async function measure(metric,h,links=false) {
    const ctl = loading = new AbortController()
    grid.setAttribute('aria-busy','true')
    notify(links?'正在读取健康指标…':'正在读取测量记录…')
    try {
      const fields = links ? await prepareLinks(data,h,ctl.signal) : await measurements(data,metric,ctl.signal,h)
      if (ctl!==loading || signal.aborted) return
      notify()
      edit(links?'links':'health',h,null,fields)
    } catch(err) {
      if (ctl!==loading || signal.aborted) return
      notify(message(err),button('retry','重新读取'))
      status.retry = err.status===409 ? refresh : ()=>measure(metric,h,links)
    } finally {
      if (ctl===loading) {
        loading = null
        grid.removeAttribute('aria-busy')
        flushHealth()
      }
    }
  }

  function edit(action,h,event,fields) {
    if (dialog.open) return
    const record = action==='entry' || !!event
    const links = action==='links' ? fields : null
    const health = action==='health'
    const title = links?'健康指标关联':health?'健康记录':event?'修改这笔记录':record ? '记录打卡' : h?'编辑习惯':'新建习惯'
    editing = {record,h,event,health,links}
    dirty = composing = false
    dialog.innerHTML = '<div class="th-line"><h2 id="th-title">'+title+'</h2>'+button('close','关闭','x')+
      '</div><form autocomplete="off"><div class="th-fields"><fieldset>'+(links?.fields || fields || (record?entry(h):definition(h,m.items,data.date,data.items)))+
      '</fieldset></div><output role="alert"></output><div class="th-line">'+button('close','取消')+
      '<button type="submit" class="primary">保存</button></div></form>'
    const form = dialog.querySelector('form')
    if (links) previewLinks(form,data,h,links)
    else if (!record && !health) syncGoal(form)
    if (event) {
      const f = form.elements
      f.action.disabled = true
      if (f.action.closest('label')) f.action.closest('label').hidden = true
      f.amount.value = event.amount
      f.note.value = event.note
    }
    dialog.showModal()
    layer.filterOpen(true)
    fit()
  }
  dialog.addEventListener('input',event=>{
    dirty = true
    if (event.target.name==='amount') editing.amountEdited = true
    report('')
  })
  dialog.addEventListener('change',event=>{
    const f = event.target.form
    if (editing.links) return previewLinks(f,data,editing.h,editing.links,event.target.name)
    if (event.target.name==='preset') return fillPreset(f)
    if (['kind','recordType','icon','color','startDate'].includes(event.target.name) && !editing.health) syncGoal(f,event.target.name)
    if (event.target.name==='action') {
      const amount = f.elements.amount
      const adding = event.target.value==='check'
      if (adding) amount.min = amount.step
      else if (['limit','quit'].includes(editing.h.day.goal.recordType) && !editing.h.day.amount) amount.min = '0'
      if (!editing.amountEdited) amount.value = adding ? String(dayStep(editing.h)) : amount.defaultValue
    }
  })
  dialog.addEventListener('click',event=>{
    if (writing) return
    const measureButton = event.target.closest('[data-measure]')
    if (measureButton && !retry) {
      try {
        const body = measurementAction(dialog.querySelector('form'),measureButton)
        dirty = measurementDirty(dialog.querySelector('.th-measure-editor'))
        report('')
        if (body && confirm((dirty?'放弃当前修改并':'')+'撤销这笔健康记录？关联习惯会同步更新。')) return write('health',null,body)
      } catch(err) { report(err.message) }
      return
    }
    const el = event.target.closest('[data-th]')
    const action = el?.dataset.th
    if (action==='close') return dialog.close()
    if (action!=='alarm' && action!=='remove') return
    if (action==='alarm') {
      find('.th-alarms').insertAdjacentHTML('beforeend',reminder())
      find('.th-alarms').lastElementChild.querySelector('input').focus()
    } else el.closest('.th-alarm').remove()
    dirty = true
    syncGoal(dialog.querySelector('form'))
  })
  dialog.addEventListener('compositionstart',()=>{ composing = true })
  dialog.addEventListener('compositionend',()=>{ composing = false })
  dialog.addEventListener('keydown',e=>{
    if (e.key==='Enter' && (composing || e.isComposing || e.repeat || e.keyCode===229)) e.preventDefault()
  })
  dialog.addEventListener('submit',e=>{
    e.preventDefault()
    e.stopPropagation()
    if (writing || composing || !dialog.open || dialog.querySelector('.primary').disabled) return
    if (retry) return write()
    const {record,h} = editing
    const f = e.target.elements
    try {
      if (editing.links) {
        const request = linkRequest(e.target,editing.links)
        if (request) return write(request.action,h,request.values)
        return
      }
      if (editing.health) return write('health',null,measurementBody(e.target))
      if (editing.event) {
        const values = {eventId:editing.event.id,amount:+f.amount.value}
        if (f.note.value!==editing.event.note) values.note = f.note.value.trim()
        return write('editEvent',h,values)
      }
      if (record) {
        const amount = +f.amount.value
        const action = f.action.value==='set' && amount===0 ? 'confirm' : f.action.value
        return write(action,h,{amount,note:f.note.value.trim()})
      }
      return write(h?'update':'create',h,{habit:readDefinition(e.target)})
    } catch(err) { report(err.message) }
  })
  dialog.addEventListener('cancel',e=>{ if (writing || composing) e.preventDefault() })
  dialog.addEventListener('close',()=>{
    if (dialog.open || signal.aborted) return
    if (writing || ((dirty || retry) && !confirm(retry?.saved?'已保存测量，关闭并重新读取？':retry?'保存结果未知，关闭并刷新核对？':'放弃未保存的修改？'))) {
      dialog.showModal()
      layer.filterOpen(true)
      return fit()
    }
    const stale = retry || find('#th-dialog fieldset').disabled || healthChanged
    dirty = false
    editing = retry = null
    layer.filterOpen(false)
    if (stale) {
      healthChanged = false
      refresh()
    }
  })

  host.addEventListener('change',e=>{
    if (e.target.id==='hh-category') {
      category = e.target.value
      return paint()
    }
    if (e.target.id!=='th-date') return
    if (e.target.value && e.target.validity.valid && !writing && !retry) {
      const date = e.target.value
      e.target.value = data.date
      load(date)
    }
    else e.target.value = data.date
  })
  async function openDetail(h,date,cell='') {
    if (!selected) {
      scroll = host.scrollTop
      returnCell = cell
      returnDate = data.date===data.today?'':data.date
    }
    await load(date,h.id,0,true)
    if (selected===h.id) layer.habitDetail(closeDetail)
  }

  async function back(h) {
    if (data.date!==(returnDate||data.today)) await load(returnDate,0)
    else {
      selected = 0
      paint()
    }
    if (selected || signal.aborted) return
    layer.habitDetail(null)
    host.scrollTop = scroll
    home.restoreFocus(h.id,returnCell)
  }

  host.addEventListener('click',e=>{
    const el = e.target.closest('button')
    if (!el || dialog.contains(el) || writing) return
    const action = el.dataset.th
    if (action==='retry' && !loading) return status.retry?.()
    if (action==='verify') { retry = null; return refresh() }
    if (!data || loading || retry) return
    const h = item(+(el.closest('[data-th-id]')?.dataset.thId || selected))
    const info = h && data.home.cards[h.id]
    if (el.dataset.heatDate) return openDetail(h,el.dataset.heatDate,el.dataset.heatDate)
    if (el.dataset.thDay) return load(el.dataset.thDay,selected,offset)
    switch(action) {
      case 'today': return load()
      case 'prev-month': return load(advance('month',data.date,-1))
      case 'next-month': {
        const date = advance('month',data.date,1)
        return load(date>data.today?data.today:date)
      }
      case 'older': return load(data.date,selected,offset+50)
      case 'newer': return load(data.date,selected,Math.max(0,offset-50))
      case 'open':
      case 'manage': return openDetail(h,data.date)
      case 'back': return back(h)
      case 'reset':
        category = ''
        filter = 'all'
        return paint()
      case 'filter':
        filter = el.dataset.filter
        return paint()
      case 'archived':
        archived = !archived
        selected = 0
        return paint()
      case 'add': return edit(action)
      case 'edit': return edit(action,h)
      case 'links': return measure(null,h,true)
      case 'health': return measure(el.dataset.metric)
      case 'timer': return startTimer(timerTarget(h,info),data.date,data.home.dayEnd)
      case 'mood': {
        if (performance.now()-lastMood<550) return
        lastMood=performance.now()
        return write('health',null,moodRecord(data.home.health.moodMetric,+el.dataset.score))
      }
      case 'entry':
      case 'review': return info.link ? measure(info.link.metric,h) : edit('entry',h)
      case 'editEvent': return edit(action,h,data.events.find(v=>v.id===+el.dataset.event))
      case 'undo':
      case 'revokeEvent': {
        if (info.link) return measure(info.link.metric,h)
        const eventId = +el.dataset.event || info.lastEventId
        if (eventId && confirm('撤销「'+h.name+'」在 '+data.date+' 的这笔记录？'))
          return write('revokeEvent',h,{eventId})
        return
      }
      case 'task': return openTask(h.taskId)
      case 'check': {
        if (lastCheck?.id===h.id && lastCheck.date===data.date && performance.now()-lastCheck.at<550) return
        lastCheck = {id:h.id,date:data.date,at:performance.now()}
        const quick=quickCheck(h,info.link,data.date)
        if (!quick || (info.link && data.date!==data.today)) return measure(info.link.metric,h)
        const body=quickBody(quick,data.home.dayEnd)
        if (!body) return notify('已跨日，请联网读取今天的计划后再记录测量')
        return write(info.link?'health':action,h,body)
      }
      case 'cancel':
        if (confirm('取消 '+data.date+' 的全部打卡及备注？')) return write(action,h)
        return
      case 'delete':
        if (confirm('删除「'+h.name+'」？打卡历史会保留。')) return write(action,h)
        return
      case 'pause':
      case 'resume':
      case 'confirm':
      case 'up':
      case 'down':
      case 'archive':
      case 'restore': return write(action,h)
    }
  },{signal})

  window.addEventListener('daybook:open-habit',({detail})=>{
    if (detail.instance === m.instance && active) load('',detail.id,0,true)
  },{signal})
  function show(id=0,date='') {
    active = true
    archived = false
    return load(date,id,0,!!id,true)
  }
  function hide() {
    active = false
    loading?.abort()
    loading = null
    grid.removeAttribute('aria-busy')
    if (dialog.open && !pending()) dialog.close()
  }
  signal.addEventListener('abort',hide,{once:true})
  return {show,hide,busy,pending,refresh}
}
