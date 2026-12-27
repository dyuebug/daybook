import { add } from '../../shared/dates.js'
import { esc } from '../../shared/ui.js'
import { requestId } from './drafts.js'
import { message } from './store.js'
import { refreshNotices } from './notices.js'
import { advance } from './calendar-time.js'
import { habitList, habitDetail, button } from './habits-view.js'
import { definition, entry, readDefinition, reminder, syncGoal } from './habits-form.js'

const success = {
  create:'已新建习惯', update:'已保存习惯', archive:'已归档', restore:'已恢复', delete:'已删除习惯',
  up:'已调整顺序', down:'已调整顺序', check:'已打卡', set:'已保存记录', cancel:'已取消打卡',
}

export function createHabits(host,{store,signal,layer,toast,openTask}) {
  const m = store.model
  host.classList.add('th-habits')
  host.innerHTML = '<div class="th-status" role="status" hidden></div>'+
    '<div class="th-grid"><div class="th-list"></div><aside id="th-details" tabindex="-1" hidden></aside></div>'+
    '<dialog id="th-dialog" aria-labelledby="th-title"></dialog>'
  const find = selector => host.querySelector(selector)
  const dialog = find('#th-dialog'), list = find('.th-list'), panel = find('#th-details')
  const status = find('.th-status'), grid = find('.th-grid')
  let active = false, archived = false, data, selected = 0, offset = 0
  let loading, writing = false, lastCheck, retry, dirty = false, composing = false, editing
  const item = id => data?.items.find(h=>h.id===id)
  const busy = () => writing
  const pending = () => !!retry || dialog.open && dirty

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
    const html = habitList(data,selected,archived)
    if (list._html!==html) list.innerHTML = list._html = html
    panel.hidden = !h
    const detail = h ? habitDetail(data,h,m.items,offset) : ''
    if (panel._html!==detail) panel.innerHTML = panel._html = detail
    if (focus && !focus.isConnected && target) {
      const container = row ? list.querySelector('[data-th-id="'+row+'"]') : panel
      const next = container?.querySelector('[data-th="'+target+'"]') || container?.querySelector('[data-th=open]')
      next?.focus({preventScroll:true})
    }
  }

  function apply(out,id,page=0) {
    if (out.instance!==m.instance) throw Object.assign(new Error('数据目录已切换，请重新加载'),{status:409})
    data = out
    data.items ||= []
    const h = item(id)
    selected = h?.id || 0
    if (h) archived = !!h.archived
    offset = page
    notify()
    paint()
  }

  async function load(date='',id=selected,page=0,focus=false) {
    if (!active || writing || retry || dialog.open || !m.instance) return
    const params = new URLSearchParams({instance:m.instance})
    if (date) params.set('date',date)
    if (id) params.set('id',id)
    if (page) params.set('offset',page)
    if (loading?.key===String(params)) return
    loading?.abort()
    const ctl = loading = new AbortController()
    ctl.key = String(params)
    grid.setAttribute('aria-busy','true')
    if (!data) notify('正在读取习惯…')
    try {
      const result = await store.request('/habits?'+params,undefined,ctl.signal)
      if (loading!==ctl || !active || signal.aborted) return
      apply(result,id,page)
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
        notify(message(err),button('retry','重试'))
        if (find('#th-date')) find('#th-date').value = data.date
        status.retry = ()=>load(date,id,page,focus)
      }
    } finally {
      if (loading===ctl) {
        loading = null
        grid.removeAttribute('aria-busy')
      }
    }
  }
  // 窗口重新激活或定时刷新不能抢占正在进行的日期、详情、历史分页请求。
  const refresh = () => {
    if (loading) return
    if (!data) return status.retry?.()
    return load(data.date===data.today ? '' : data.date,selected,offset)
  }

  function report(text) {
    const el = dialog.querySelector('output')
    el.textContent = text
    if (text) el.scrollIntoView({block:'nearest'})
  }
  // 保存结果未知时保留原参数和请求号，禁止改写或叠加另一笔记录。
  async function write(action,h,values={}) {
    if (!active || writing || loading || signal.aborted) return
    const body = retry || {
      instance:m.instance,requestId:requestId(),action,date:data.date,...values,
      ...(h ? {id:h.id,version:h.version} : {}),
    }
    const form = dialog.open ? dialog.querySelector('form') : null
    let reloadDetail = false
    writing = true
    grid.setAttribute('aria-busy','true')
    if (form) { form.inert = true; report('正在保存…') }
    else notify('正在保存…')
    try {
      const result = await store.request('/habits',body)
      if (signal.aborted) return
      retry = null
      dirty = false
      const id = ['archive','delete','restore','create'].includes(body.action) ? 0 : selected
      if (body.action==='create' || body.action==='restore') archived = false
      if (form) dialog.close()
      const other = id && id!==body.id
      reloadDetail = other && result.items.find(h=>h.id===id)?.version!==item(id)?.version
      if (other) {
        // 写回只带操作对象的明细，另一习惯的旧历史只能与同一版本的摘要配对。
        result.month = reloadDetail ? [] : data.month
        result.history = reloadDetail ? [] : data.history
        result.more = !reloadDetail && data.more
      }
      apply(result,id,other ? offset : 0)
      refreshNotices()
      toast(success[body.action])
    } catch(err) {
      if (signal.aborted) return
      const failed = !err.status || err.status>=500 || err.status===408
      retry = failed ? body : null
      const conflict = [404,409].includes(err.status)
      const text = failed ? '保存结果尚未确认，请重试核对' : conflict ? '习惯已变化，请关闭并刷新后核对' : message(err)
      if (form) {
        form.querySelector('fieldset').disabled = failed
        form.querySelector('.primary').textContent = failed ? '重试保存' : '保存'
        form.querySelector('.primary').disabled = conflict
        report(text)
      } else {
        status.retry = failed ? ()=>write() : refresh
        notify(text,button('retry',failed?'重试保存':'刷新')+(failed?button('verify','重新核对'):''))
      }
    } finally {
      writing = false
      grid.removeAttribute('aria-busy')
      if (form) form.inert = false
    }
    if (reloadDetail && selected) return load(data.date,selected,offset)
  }

  const viewport = window.visualViewport
  function fit() {
    if (!dialog.open) return
    const height = viewport?.height || innerHeight, top = viewport?.offsetTop || 0
    dialog.style.maxHeight = Math.max(96,height-12)+'px'
    dialog.style.top = top+'px'
    dialog.style.bottom = Math.max(0,innerHeight-height-top)+'px'
    if (dialog.contains(document.activeElement)) document.activeElement.scrollIntoView({block:'nearest'})
  }
  viewport?.addEventListener('resize',fit,{signal})
  viewport?.addEventListener('scroll',fit,{signal})
  layer.navMode.addEventListener('change',()=>{
    if (dialog.open) layer.filterOpen(layer.navMode.matches)
  },{signal})

  function edit(action,h) {
    if (dialog.open) return
    const record = action==='entry'
    const title = record ? '记录打卡' : h?'编辑习惯':'新建习惯'
    editing = {record,h}
    dirty = composing = false
    dialog.innerHTML = '<div class="th-line"><h2 id="th-title">'+title+'</h2>'+button('close','关闭','x')+
      '</div><form><fieldset>'+(record?entry(h):definition(h,m.items,data.date))+
      '</fieldset><output role="alert"></output><div class="th-line">'+button('close','取消')+
      '<button type="submit" class="primary">保存</button></div></form>'
    if (!record) syncGoal(dialog.querySelector('form'))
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
    if (event.target.name==='kind') syncGoal(f)
    if (event.target.name==='action' && !editing.amountEdited) {
      const amount = f.elements.amount
      amount.value = event.target.value==='check' ? '1' : amount.defaultValue
    }
  })
  dialog.addEventListener('click',event=>{
    if (writing) return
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
      if (record) return write(f.action.value,h,{amount:+f.amount.value,note:f.note.value.trim()})
      return write(h?'update':'create',h,{habit:readDefinition(e.target)})
    } catch(err) { report(err.message) }
  })
  dialog.addEventListener('cancel',e=>{ if (writing || composing) e.preventDefault() })
  dialog.addEventListener('close',()=>{
    if (dialog.open || signal.aborted) return
    if (writing || ((dirty || retry) && !confirm(retry?'保存结果未知，关闭并刷新核对？':'放弃未保存的修改？'))) {
      dialog.showModal()
      layer.filterOpen(true)
      return fit()
    }
    const stale = retry || find('#th-dialog .primary').disabled
    dirty = false
    editing = retry = null
    layer.filterOpen(false)
    if (stale) refresh()
  })

  host.addEventListener('change',e=>{
    if (e.target.id!=='th-date') return
    if (e.target.value && e.target.validity.valid && !writing && !retry) {
      const date = e.target.value
      e.target.value = data.date
      load(date)
    }
    else e.target.value = data.date
  })
  host.addEventListener('click',e=>{
    const el = e.target.closest('button')
    if (!el || dialog.contains(el) || writing) return
    const action = el.dataset.th
    if (action==='retry') return status.retry?.()
    if (action==='verify') { retry = null; return refresh() }
    if (!data || loading || retry) return
    const h = item(+(el.closest('[data-th-id]')?.dataset.thId || selected))
    if (el.dataset.thDay) return load(el.dataset.thDay,selected,offset)
    switch(action) {
      case 'prev': return load(add(data.date,-1))
      case 'next': return load(add(data.date,1))
      case 'today': return load()
      case 'prev-month': return load(advance('month',data.date,-1))
      case 'next-month': {
        const date = advance('month',data.date,1)
        return load(date>data.today?data.today:date)
      }
      case 'older': return load(data.date,selected,offset+50)
      case 'newer': return load(data.date,selected,Math.max(0,offset-50))
      case 'open': return load(data.date,h.id,0,true)
      case 'back':
        selected = 0
        paint()
        host.scrollTop = 0
        list.querySelector('[data-th-id="'+h.id+'"] [data-th=open]')?.focus()
        return
      case 'archived':
        archived = !archived
        selected = 0
        return paint()
      case 'add': return edit(action)
      case 'edit':
      case 'entry': return edit(action,h)
      case 'task': return openTask(h.taskId)
      case 'check':
        if (lastCheck?.id===h.id && lastCheck.date===data.date && performance.now()-lastCheck.at<550) return
        lastCheck = {id:h.id,date:data.date,at:performance.now()}
        return write(action,h,{amount:1})
      case 'cancel':
        if (confirm('取消 '+data.date+' 的全部打卡及备注？')) return write(action,h)
        return
      case 'delete':
        if (confirm('永久删除「'+h.name+'」及所有打卡记录？此操作无法撤销。')) return write(action,h)
        return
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
    return load(date,id,0,!!id)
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
