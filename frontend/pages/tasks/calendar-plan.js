import { add, diff } from '../../shared/dates.js'
import { esc, icon } from '../../shared/ui.js'
import { requestId } from './drafts.js'
import { message } from './store.js'
import { updateDestination } from './views.js'
import { firstDay, lastDay, minute, slot } from './calendar-time.js'

const limits = 'min="'+firstDay+'" max="'+lastDay+'"'
const inRange = day => day.length === 10 && day >= firstDay && day <= lastDay
const rangeError = '排期超出可用日期范围，请选择 '+firstDay+' 至 '+lastDay+' 之间的日期'
const blank = {startDate:'',startTime:'',dueDate:'',dueTime:'',allDay:false}

// 日期只用自然日运算。仅拖动日期时保留单端点、跨天跨度和原时钟。
export function proposal({task:t,date,time,endDate,endTime,allDay},today) {
  const origin = t?.startDate || t?.dueDate
  const day = date || origin || today
  if (time && endTime === undefined && endDate === undefined) {
    const end = slot(day,minute(time),60)
    if (!inRange(end.endDate)) return
    return {startDate:day,startTime:time,dueDate:end.endDate,dueTime:end.endTime,allDay:false}
  }
  const offset = origin ? diff(day,origin) : 0
  const shift = value => value ? add(value,offset) : ''
  const explicit = endDate !== undefined || endTime !== undefined || time !== undefined
  const startDate = explicit ? date ?? day : origin ? shift(t.startDate) : day
  const dueDate = explicit ? endDate ?? day : origin ? shift(t.dueDate) : day
  // 先检查再写入日期控件。超出四位数年份时浏览器会把值悄悄清空。
  if ((startDate && !inRange(startDate)) || (dueDate && !inRange(dueDate))) return
  const startTime = time ?? t?.startTime ?? ''
  const dueTime = endTime ?? t?.dueTime ?? ''
  return {startDate,startTime,dueDate,dueTime,allDay:allDay ?? !(startTime || dueTime)}
}

function endpoint(key,label) {
  return '<div class="tcp-pair"><label>'+label+'日期<input type="date" name="'+key+'Date" '+limits+'></label>'+
    '<label>'+label+'时间<input type="time" name="'+key+'Time"></label></div>'
}

function panel({task,tagId},model) {
  const title = task ? '<strong>'+esc(task.title)+'</strong>' :
    '<input name="title" placeholder="任务标题" aria-label="任务标题" maxlength="120" required autocomplete="off" autofocus>'
  const list = task ? '' : '<label class="tcp-row">清单<select name="listId"></select></label>'+
    (tagId ? '<small>同时添加标签 #'+esc(model.tags.get(+tagId))+'</small>' : '')
  const scope = task?.repeating ? '<label class="tcp-row">修改范围<select name="repeatScope">'+
    '<option value="one">仅本次</option><option value="future">本次及后续</option></select></label>' : ''
  const clear = task?.startDate || task?.dueDate ? '<button type="button" data-cal-clear>清除起止</button>' : ''
  return '<header><h2 id="tcp-title">'+(task ? '调整开始和截止' : '新建任务')+'</h2>'+
    '<button class="tk-icon" type="button" data-close aria-label="关闭排期">'+icon('x')+'</button></header>'+
    '<form><fieldset>'+title+'<label class="tcp-row">全天<input type="checkbox" name="allDay"></label>'+
    endpoint('start','开始')+endpoint('due','截止')+list+scope+
    '<small data-hint></small></fieldset><output role="alert"></output>'+
    '<footer>'+clear+'<button class="primary" type="submit">'+(task ? '保存排期' : '创建任务')+'</button></footer></form>'
}

export function createCalendarPlan(root,{store,signal,layer,toast,checkConflict,committed}) {
  const model = store.model
  const dialog = document.createElement('dialog')
  dialog.id = 'task-calendar-plan'
  dialog.setAttribute('aria-labelledby','tcp-title')
  root.append(dialog)
  const find = q => dialog.querySelector(q)
  let task, tagId, instance, fields, previous, daySpan, attempt, overlap, composing, dirty, busy = false
  const viewport = window.visualViewport
  function fit() {
    if (!dialog.open) return
    const height = viewport?.height || innerHeight
    const top = viewport?.offsetTop || 0
    dialog.style.setProperty('--tcp-max',Math.max(72,height-12)+'px')
    dialog.style.top = top+'px'
    dialog.style.bottom = Math.max(0,innerHeight-height-top)+'px'
    if (dialog.contains(document.activeElement)) document.activeElement.scrollIntoView({block:'nearest'})
  }
  viewport?.addEventListener('resize',fit,{signal})
  viewport?.addEventListener('scroll',fit,{signal})
  layer.navMode.addEventListener('change',() => {
    if (dialog.open) layer.filterOpen(layer.navMode.matches)
  },{signal})

  function show(text) {
    const output = find('output')
    output.textContent = text
    if (text) output.scrollIntoView({block:'nearest'})
  }
  function updateClock() {
    const day = fields.allDay.checked
    for (const input of [fields.startTime,fields.dueTime]) input.parentElement.hidden = input.disabled = day
    find('[data-hint]').textContent = day ? '全天安排包含结束日。'+(task?.remind ? '保存后将关闭原渠道提醒。' : '') :
      '按'+(model.zone === 'Local' ? '服务端本地' : ' '+model.zone+' ')+'时区安排，结束时间须晚于开始时间。'
  }
  function open(options = {}) {
    if (signal.aborted || busy || dialog.open || !model.drafts) return
    task = options.task
    if (task && (!task.id || task.preview || task.deletedAt || task.archivedAt)) return toast('请选择当前有效的任务')
    if (task && (store.locked(task.id) || model.drafts.state(task.id).status !== 'saved')) {
      return toast('请先保存任务详情，再调整排期')
    }
    const schedule = proposal(options,model.today)
    if (!schedule) return toast(rangeError)
    tagId = +options.tagId || 0
    instance = model.instance
    previous = document.activeElement
    dirty = composing = false
    attempt = overlap = null
    dialog.innerHTML = panel({...options,tagId},model)
    fields = find('form').elements
    if (!task) updateDestination(fields.listId,model.lists,+options.listId || 1)
    for (const k of ['startDate','startTime','dueDate','dueTime']) fields[k].value = schedule[k]
    fields.allDay.checked = schedule.allDay
    daySpan = schedule.startDate && schedule.dueDate ? diff(schedule.dueDate,schedule.startDate) : undefined
    updateClock()
    dialog.showModal()
    layer.filterOpen(true)
    fit()
  }

  dialog.addEventListener('input',() => {
    dirty = true
    overlap = null
    show('')
    find('.primary').textContent = task ? '保存排期' : '创建任务'
  })
  dialog.addEventListener('change',e => {
    const {startDate,startTime,dueDate,dueTime,allDay} = fields
    // 自动保持初始跨度，用户手动选择结束日后不再覆盖。
    if (e.target === dueDate) {
      daySpan = null
      dueDate.setCustomValidity('')
    }
    if (e.target === startDate && daySpan != null) {
      const shifted = startDate.value && startDate.validity.valid ? add(startDate.value,daySpan) : ''
      dueDate.setCustomValidity(shifted && !inRange(shifted) ? rangeError : '')
      if (inRange(shifted)) dueDate.value = shifted
    }
    if (e.target !== allDay) return
    if (!allDay.checked && !startTime.value && !dueTime.value) {
      startDate.value ||= dueDate.value || model.today
      if (daySpan === undefined) daySpan = 0
      dueDate.value ||= startDate.value
      startTime.value = '09:00'
      dueTime.value = '10:00'
    }
    updateClock()
  })

  function schedule() {
    const allDay = fields.allDay.checked
    const startDate = fields.startDate.value, dueDate = fields.dueDate.value
    const startTime = allDay ? '' : fields.startTime.value
    const dueTime = allDay ? '' : fields.dueTime.value
    if (!startDate && !dueDate) return show('请选择开始或结束日期')
    if ((startTime && !startDate) || (dueTime && !dueDate)) return show('请为时间选择对应日期')
    if (!allDay && !startTime && !dueTime) return show('请填写时间或勾选全天')
    if (startDate && dueDate && (dueDate < startDate ||
        (startDate === dueDate && startTime && dueTime && dueTime <= startTime))) {
      return show('结束时间必须晚于开始时间')
    }
    return {startDate,startTime,dueDate,dueTime,allDay}
  }

  function payload(plan) {
    if (!task) {
      const title = fields.title.value.trim(), listId = +fields.listId.value
      if (!title) return show('请输入任务标题')
      if (!model.lists.some(l => l.id === listId && !l.archivedAt)) {
        updateDestination(fields.listId,model.lists,listId)
        return show('原清单不可用，请重新选择')
      }
      if (tagId && !model.tags.has(tagId)) return show('标签已删除，请重新选择筛选条件')
      return {...plan,title,listId,tagIds:tagId ? [tagId] : []}
    }
    // 不把之前仅本次改动的字段一起带到后续模板。
    const patch = Object.fromEntries(Object.entries(plan).filter(([key,v]) => task[key] !== v))
    if (!Object.keys(patch).length) return show('排期未改变')
    if (task.remind && !(plan.dueDate ? plan.dueTime : plan.startTime)) patch.remind = false
    if (task.repeating) patch.repeatScope = plan === blank ? 'one' : fields.repeatScope.value
    return {...patch,version:task.version}
  }

  async function save(clear) {
    if (busy || composing || !dialog.open || find('.primary').disabled) return
    const retrying = !!attempt
    if (attempt) clear = attempt.clear
    const plan = clear || attempt ? blank : schedule()
    if (!attempt && !plan) return
    const body = attempt?.body || payload(plan)
    if (!body) return
    const button = find('.primary')
    busy = true
    find('form').inert = true
    try {
      show('正在检查排期…')
      if (!attempt && !plan.allDay && !clear) {
        const conflict = await checkConflict(plan,task)
        if (signal.aborted) return
        if (conflict && conflict !== overlap) {
          overlap = conflict
          button.textContent = '仍然安排'
          return show(conflict.replace(/。$/,'')+'。允许重叠，请再次确认或修改时间。')
        }
      }
      if (instance !== model.instance) return show('任务数据已切换，请重新加载页面')
      if (task && (store.locked(task.id) || model.drafts.state(task.id).status !== 'saved')) {
        return show('该任务还有未保存的更改，请先在详情中处理')
      }
      attempt ||= {clear,body:{...body,instance,requestId:requestId()}}
      show('正在保存…')
      const saved = await store.request(task ? '/'+task.id : '',attempt.body)
      if (signal.aborted) return
      dirty = false
      attempt = null
      try {
        await committed(saved)
        toast(clear ? '排期已清除' : task ? '已更新排期' : '任务已创建')
      } catch { toast('已保存，刷新失败，请重新加载') }
      dialog.close()
    } catch (err) {
      if (signal.aborted) return
      if (!attempt) return show('无法检查排期。'+message(err))
      // 丢失响应后重试若遇版本变化，原提交可能已经生效。禁止换请求号再次新建。
      if (retrying && !task && (err.status === 409 || err.status === 404)) {
        button.disabled = true
        button.textContent = '请核对任务'
        return show('原任务可能已创建后又被修改或删除。请保留输入，关闭后刷新核对。')
      }
      // 首次请求结果未知时，即使重试被拒绝，也不能更换新建请求号。
      if ((!retrying || task) && (err.message === 'PAIR' || err.status && err.status < 500 && err.status !== 408)) attempt = null
      find('fieldset').disabled = !!attempt
      const remove = find('[data-cal-clear]')
      if (remove) remove.disabled = !!attempt
      if (attempt) {
        // 响应丢失时服务器可能已提交。重试必须原样重放同一个请求。
        button.textContent = '重试保存'
        show('保存结果尚未确认，请重试核对')
      } else {
        button.textContent = task ? '保存排期' : '创建任务'
        show(err.status === 409 ? '任务已在其他页面修改，未覆盖原数据。请关闭后刷新任务。' : message(err))
      }
    } finally {
      busy = false
      find('form').inert = false
      if (dialog.open) button.focus({preventScroll:true})
    }
  }

  dialog.addEventListener('compositionstart',() => { composing = true })
  dialog.addEventListener('compositionend',() => { composing = false })
  dialog.addEventListener('keydown',e => {
    if (e.key === 'Enter' && (e.repeat || e.isComposing || composing || e.keyCode === 229)) e.preventDefault()
  })
  dialog.addEventListener('submit',e => {
    e.preventDefault()
    e.stopPropagation()
    save(false)
  })
  dialog.addEventListener('click',e => {
    const button = e.target.closest('button')
    if (!button || busy) return
    if (button.hasAttribute('data-close')) dialog.close()
    if (button.hasAttribute('data-cal-clear') && confirm('清除'+(task.repeating ? '本次' : '')+'排期？相对提醒将暂停，固定提醒仍保留。')) save(true)
  })
  dialog.addEventListener('cancel',e => { if (busy || composing) e.preventDefault() })
  dialog.addEventListener('close',() => {
    if (dialog.open || signal.aborted) return
    if (busy || (attempt || dirty) && !confirm(attempt ? '保存结果尚未确认，仍要关闭排期？' : '放弃尚未保存的排期修改？')) {
      dialog.showModal()
      layer.filterOpen(true)
      fit()
      return
    }
    layer.filterOpen(false)
    if (previous?.isConnected) previous.focus({preventScroll:true})
  })
  signal.addEventListener('abort',() => dialog.close())
  return {open,busy:() => busy,pending:() => busy || (dialog.open && !!(dirty || attempt))}
}
