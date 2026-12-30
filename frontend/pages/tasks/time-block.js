import { api } from '../../shared/api.js'
import { field } from '../../shared/forms.js'
import { esc, icon } from '../../shared/ui.js'
import { add, diff } from '../../shared/dates.js'
import { requestId } from './drafts.js'
import { clock, firstDay, lastDay, minute, slot } from './calendar-time.js'
import { clockZone } from '../calendar/layout.js'
import { wallOffsets } from '../calendar/editor-rule.js'

function instant(day,time,zone,offset,preferred) {
  const choices = wallOffsets(zone,day,time)
  if (!choices.length) throw Error('该时区没有这个时间，请检查时区或夏令时跳时。')
  const actual = offset ?? (choices.includes(preferred) ? preferred : choices[0])
  if (!choices.includes(actual)) throw Error('时区偏移已变化，请重新选择。')
  return Date.parse(day+'T'+time+'Z')/1000-actual
}

export function blockFromWall({startDate,startTime,endDate,endTime,timezone,startOffset,endOffset}) {
  const startAt = instant(startDate,startTime,timezone,startOffset)
  const endAt = instant(endDate,endTime,timezone,endOffset)
  if (endAt <= startAt) throw Error('执行结束时间必须晚于开始时间。')
  return {startAt,endAt,timezone}
}

function wall(seconds,zone) {
  const clock = clockZone(zone)
  if (!clock) throw Error('请指定时区名称，例如 Asia/Shanghai。')
  const ms = seconds*1000
  const offset = clock.offset(ms)
  const iso = new Date(ms+offset).toISOString()
  return {date:iso.slice(0,10),time:iso.slice(11,16),offset:offset/1000}
}

function displayZone(block,zone) {
  return clockZone(zone) ? zone : clockZone(block.timezone) ? block.timezone : 'UTC'
}

export function blockDay(block,zone) {
  return wall(block.startAt,displayZone(block,zone)).date
}

export function blockText(block,zone) {
  if (!block) return '未安排'
  const tz = displayZone(block,zone)
  const a = wall(block.startAt,tz), b = wall(block.endAt,tz)
  const stamp = p => p.time+(a.offset === b.offset ? '' : ' (UTC'+(p.offset>=0?'+':'')+p.offset/3600+')')
  return a.date+' '+stamp(a)+' – '+(b.date === a.date ? '' : b.date+' ')+stamp(b)+' · '+tz
}

// 旧服务器只返回 timeBlock。指定分段已经消失时不能退回首段。
export function taskBlocks(task) {
  if (task.timeBlocks?.length) return task.timeBlocks
  return task.timeBlock ? [{...task.timeBlock,blockId:task.blockId}] : []
}

export function selectBlock(task,blockId) {
  if (blockId == null) return task
  const timeBlock = taskBlocks(task).find(b=>b.blockId===blockId)
  return timeBlock && {...task,timeBlock,blockId}
}

export function blockCommand(task,add,action,values) {
  const id = task.blockId ?? task.timeBlock?.blockId
  const target = !add && id != null ? {blockId:id} : {}
  if (action === 'clear') return {action,...target}
  return {action:add?'add':'set',...target,timeBlock:blockFromWall(values)}
}

export function changedBlock(result,command) {
  if (command.action === 'clear') return null
  if (command.action === 'add') return taskBlocks(result).at(-1)
  if (command.blockId != null) return selectBlock(result,command.blockId)?.timeBlock
  return taskBlocks(result).find(b=>b.blockId===result.blockId) || result.timeBlock
}

// 待办日历的旧日期排期仍由 calendar-plan.js 处理。此处只计算独立的执行区间。
export function blockDrop(task,{day,at,resize,sourceDay},zone) {
  const old = task.timeBlock
  if (!clockZone(zone)) throw Error('请先指定计划执行时区。')
  const a = old && wall(old.startAt,zone)
  const date = a && sourceDay ? add(a.date,diff(day,sourceDay)) : day
  const time = clock(at ?? 540)
  if (resize) {
    if (!old || at == null) throw Error('请把结束时间拖到时间轴上。')
    const end = slot(day,0,at)
    const endAt = instant(end.endDate,end.endTime,zone,undefined,wall(old.endAt,zone).offset)
    if (endAt <= old.startAt) throw Error('执行结束时间必须晚于开始时间。')
    return {...old,endAt}
  }
  const startAt = instant(date,at == null && a ? a.time : time,zone,undefined,a?.offset)
  const duration = old ? old.endAt-old.startAt : Math.min(task.estimateMinutes || 60,1440)*60
  return {startAt,endAt:startAt+duration,timezone:old?.timezone || zone}
}

function pair(side,label,point) {
  const limits = 'required min="'+firstDay+'" max="'+(side==='end' ? add(lastDay,1) : lastDay)+'"'
  return '<div class="tk-block-pair">'+field(side+'Date',label+'日期',point.date,'date',limits)+
    field(side+'Time',label+'时间',point.time,'time','required')+'</div><div data-offset="'+side+'"></div>'
}

function form(task,start,end,zone,device) {
  return `<header><h2 id="tk-block-title">${task.timeBlock?'调整执行时间':'安排执行'}</h2>
    <button type="button" data-tb="close" aria-label="关闭执行安排">${icon('x',18)}</button></header>
    <strong>${esc(task.title)}</strong>
    <small>${task.dueDate ? '截止 '+esc(task.dueDate+' '+task.dueTime)+'。' : ''}仅安排本次执行，保留任务的开始、截止和提醒。</small>
    <form><fieldset>${pair('start','开始',start)}${pair('end','结束',end)}
      ${field('timezone','计划时区',zone,'text','required maxlength="128" placeholder="如 Asia/Shanghai 或 UTC"')}
      ${device ? '<small>无法识别原时区，已按上方时区预填，请核对后保存。</small>' : ''}
    </fieldset><output role="alert"></output>
    <footer>${task.timeBlock ? '<button type="button" data-tb="clear">取消安排</button>':''}
      <button type="submit" class="primary">保存执行时间</button></footer></form>`
}

export function createTimeBlock(root,{signal,saved,layer}) {
  const dialog = document.createElement('dialog')
  dialog.id = 'task-time-block'
  dialog.setAttribute('aria-labelledby','tk-block-title')
  root.append(dialog)
  const find = q => dialog.querySelector(q)
  let task, instance, fields, dirty, sending, pending, composing, initial, controller, adding, expired = false
  const show = text => { find('output').textContent = text }
  function leave() {
    if (!dialog.open) return true
    if (sending || composing) return false
    if ((dirty || pending) && !confirm(pending ? '保存结果未知，仍要退出并稍后重新核对？' : '放弃未保存的执行时间修改？')) return false
    dirty = false
    pending = null
    dialog.close()
    layer?.filterOpen(false)
    return true
  }
  function clear() {
    controller?.abort()
    dialog.close()
    dialog.remove()
  }
  signal.addEventListener('abort',clear,{once:true})
  window.addEventListener('daybook:unpair',()=>{
    expired = true
    if (!dialog.open) return
    controller?.abort()
    if (!dirty && !pending) return leave()
    find('fieldset').disabled = false
    for (const b of dialog.querySelectorAll('form button')) b.disabled = true
    show('配对已失效，请保留输入并重新连接。'+(pending?'请核对保存结果。':''))
  },{signal})
  function fold(side) {
    const day = fields[side+'Date'].value, time = fields[side+'Time'].value
    const zone = fields.timezone.value.trim(), holder = find('[data-offset="'+side+'"]')
    const key = [day,time,zone].join('/')
    if (holder.dataset.key === key) return
    holder.dataset.key = key
    holder.replaceChildren()
    if (!day || !time) return
    const offsets = wallOffsets(zone,day,time)
    if (offsets.length < 2) return
    const p = initial[side]
    const original = day===p.date && time===p.time && zone===initial.zone && p.offset
    const rows = offsets.map((o,i)=>`<option value="${o}"${o===original?' selected':''}>第 ${i+1} 次（UTC${o>=0?'+':''}${o/3600}）</option>`)
    holder.innerHTML = `<label>${side==='start'?'开始':'结束'}时钟回拨<select name="${side}Offset">${rows.join('')}</select></label>`
  }
  function open(t,options={}) {
    if (expired || signal.aborted || dialog.open || sending || !t?.id || t.preview || t.deletedAt || t.archivedAt || t.status==='done') return false
    adding = !!options.add
    task = adding ? {...t,timeBlock:null,blockId:undefined} : t
    instance = options.instance
    const block = options.timeBlock || task.timeBlock
    const preferredZone = block?.timezone || options.zone
    const known = clockZone(preferredZone)
    const zone = known ? preferredZone : Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
    let start, end
    if (block) {
      start = wall(block.startAt,zone)
      end = wall(block.endAt,zone)
    } else {
      const time = options.time || '09:00'
      const slotEnd = slot(options.day,minute(time),Math.min(t.estimateMinutes || 60,1440))
      start = {date:options.day,time}
      end = {date:slotEnd.endDate,time:slotEnd.endTime}
    }
    initial = {start,end,zone}
    pending = null
    dirty = !!(options.timeBlock || options.time)
    composing = false
    dialog.innerHTML = form(task,start,end,zone,options.device || !known)
    if (adding) find('h2').textContent = '新增执行时段'
    fields = find('form').elements
    fold('start')
    fold('end')
    dialog.showModal()
    layer?.filterOpen(true)
    if (options.auto && options.timeBlock && known && !options.device) find('form').requestSubmit()
    return true
  }
  function command(action) {
    const values = Object.fromEntries(new FormData(find('form')))
    values.timezone = values.timezone.trim()
    for (const key of ['startOffset','endOffset']) if (key in values) values[key] = +values[key]
    return {instance,version:task.version,requestId:requestId(),...blockCommand(task,adding,action,values)}
  }
  async function send(action) {
    if (!dialog.open || sending || composing || signal.aborted || expired) return
    try { pending ||= command(action) } catch (err) { show(err.message); return }
    const body = pending, id = task.id
    sending = true
    controller = new AbortController()
    const timer = setTimeout(()=>controller.abort(),15000)
    const submit = find('[type=submit]'), remove = find('[data-tb=clear]')
    submit.disabled = find('fieldset').disabled = true
    if (remove) remove.disabled = true
    show('正在保存…')
    let result
    try {
      result = await api('tasks/'+id+'/time-block',body,undefined,controller.signal)
      if (result?.id !== id || !(result.version > body.version)) throw Error('无效的执行安排回执')
    } catch (err) {
      if (signal.aborted || expired) return
      if (err.message === 'PAIR' || (err.status && err.status < 500 && err.status !== 408)) {
        pending = null
        find('fieldset').disabled = false
        if (remove) remove.disabled = false
        submit.textContent = '保存执行时间'
        show(err.message === 'PAIR' ? '配对已失效，请重新连接。' :
          err.status === 409 ? '任务已变化。请保留输入并重新读取任务，核对执行安排。' : err.message)
      } else {
        submit.textContent = '重试原请求'
        show('保存结果尚未确认，请重试原请求。')
      }
      return
    } finally {
      clearTimeout(timer)
      sending = false
      submit.disabled = expired
    }
    if (signal.aborted || expired || !dialog.open) return
    pending = null
    dirty = false
    dialog.close()
    layer?.filterOpen(false)
    saved(result,changedBlock(result,body))
  }
  dialog.addEventListener('cancel',e=>{ e.preventDefault(); leave() })
  dialog.addEventListener('input',()=>{
    dirty = true
    if (expired) return
    fold('start')
    fold('end')
    show('')
  })
  dialog.addEventListener('compositionstart',()=>{ composing=true })
  dialog.addEventListener('compositionend',()=>{ composing=false })
  dialog.addEventListener('keydown',e=>{
    if (e.key!=='Enter') return
    if (e.isComposing || composing || e.repeat || e.keyCode===229) e.preventDefault()
    else if (e.ctrlKey || e.metaKey) { e.preventDefault(); find('form').requestSubmit() }
  })
  dialog.addEventListener('submit',e=>{
    e.preventDefault()
    e.stopPropagation()
    send('set')
  })
  dialog.addEventListener('click',e=>{
    e.stopPropagation()
    const action = e.target.closest('[data-tb]')?.dataset.tb
    if (action==='close') leave()
    if (action==='clear' && confirm('取消本次执行安排？任务、截止和提醒会保留。')) send('clear')
  })
  return {open,busy:()=>dialog.open,leave,pending:()=>sending || (dialog.open && (dirty || !!pending))}
}
