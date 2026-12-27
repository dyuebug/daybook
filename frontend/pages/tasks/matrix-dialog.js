import { esc, icon } from '../../shared/ui.js'
import { requestId } from './drafts.js'
import { firstDay, lastDay } from './calendar-time.js'
import { updateDestination } from './views.js'
import { message } from './store.js'
import { quadrant, quadrantNames, suggest, movePatch } from './matrix.js'

const names = ['无','低','中','高']
const levels = [3,2,1,0]
const checked = v => v ? ' checked' : ''
const stamp = (t,key) => [t[key+'Date'],t[key+'Time']].filter(Boolean).join(' ') || '未设置'
const row = (label,control) => '<label class="tm-row">'+label+control+'</label>'

function settingsBody(m,r) {
  const flag = (key,text) => '<label><input type="checkbox" name="'+key+'"'+checked(r[key])+'>'+text+'</label>'
  const select = (key,label,items) => {
    const options = items.map(v => '<option value="'+v.id+'"'+(v.id === r[key] ? ' selected' : '')+'>'+esc(v.name)+'</option>')
    if (r[key] && !items.some(v=>v.id === r[key])) options.push('<option selected disabled value="'+r[key]+'">已失效，请重选</option>')
    return row(label,'<select name="'+key+'"><option value="0">全部'+label+'</option>'+options.join('')+'</select>')
  }
  const priorities = levels.map(p => '<label><input type="checkbox" name="important" value="'+p+'"'+
    checked(r.important.includes(p))+'>'+names[p]+'</label>').join('')
  return '<div role="group" aria-label="重要优先级">哪些优先级属于重要？<div class="tm-checks">'+priorities+'</div></div>'+
    row('紧急天数','<input name="urgentDays" aria-label="紧急天数" type="number" min="1" max="365" required value="'+r.urgentDays+'">')+
    '<small>从今天起计算，1 天代表今天。逾期任务始终紧急。</small>'+
    select('listId','清单',m.lists.filter(l=>!l.archivedAt))+select('tagId','标签',m.tagList)+
    '<div class="tm-checks">'+flag('includeUndated','含无日期任务')+flag('includeDone','含已完成')+'</div>'
}

function taskBody(item,task,locked) {
  const pair = (key,label) => '<div class="tm-pair"><label>'+label+'日期<input type="date" name="'+key+'Date" min="'+firstDay+
    '" max="'+lastDay+'" value="'+esc(item[key+'Date'])+'"></label><label>'+label+'时间<input type="time" name="'+key+
    'Time" value="'+esc(item[key+'Time'])+'"></label></div>'
  const priorities = levels.map(p => '<option value="'+p+'"'+(p === item.priority ? ' selected' : '')+'>'+names[p]+'</option>')
  const title = task ? '<strong>'+esc(task.title)+'</strong>' :
    '<input name="title" required maxlength="120" placeholder="任务标题" aria-label="任务标题" autocomplete="off" autofocus>'
  return title+(task ? '' : row('清单','<select name="listId"></select>'))+
    row('优先级','<select name="priority"'+(locked ? ' disabled' : '')+'>'+priorities.join('')+'</select>')+
    (task?.startDate ? pair('start','开始') : '')+pair('due','截止')+
    '<div class="tm-changes" aria-live="polite"></div>'
}

function changes(task,fields) {
  const messages = []
  const patch = movePatch(task,fields)
  if (task.priority !== fields.priority) messages.push('优先级　'+names[task.priority]+' → '+names[fields.priority])
  for (const [key,label] of [['start','开始'],['due','截止']]) {
    if (stamp(task,key) !== stamp(fields,key)) messages.push(label+'　'+stamp(task,key)+' → '+stamp(fields,key))
  }
  if (task.repeating) messages.push('仅修改本次，后续重复规则不变。')
  if (patch?.remind === false) messages.push('缺少对应时刻，将关闭原渠道提醒。')
  if (task.alertCount && (patch?.dueDate != null || patch?.dueTime != null)) {
    messages.push((fields.dueDate ? '相对提醒将重新计算' : '相对提醒将暂停')+'，固定提醒不变。')
  }
  return messages.join('\n')
}

function scheduleError({startDate,startTime,dueDate,dueTime}) {
  if (startTime && !startDate || dueTime && !dueDate) return '请为时间选择对应日期'
  if (startDate && dueDate && (startDate > dueDate || startDate === dueDate && dueTime && startTime > dueTime)) {
    return '截止时间早于开始时间，请核对起止安排'
  }
}

// 创建接口的 400 表示校验失败。重放返回 404/409 时，原任务可能已被删除或修改。
export function creationFailure(status,retrying) {
  if (status === 400) return 'edit'
  if (retrying && (status === 404 || status === 409)) return 'verify'
  return retrying || !status || status >= 500 || status === 408 ? 'retry' : 'edit'
}

export function createMatrixDialog(root,{store,signal,layer,toast}) {
  const m = store.model
  const dialog = document.createElement('dialog')
  dialog.id = 'task-matrix-dialog'
  dialog.className = 'tb-dialog'
  dialog.setAttribute('aria-labelledby','tm-heading')
  root.append(dialog)
  let current, fields, previous, attempt, dirty, composing, busy = false
  const find = q => dialog.querySelector(q)
  const viewport = window.visualViewport
  function fit() {
    if (!dialog.open) return
    const height = viewport?.height || innerHeight, top = viewport?.offsetTop || 0
    dialog.style.setProperty('--tm-max',Math.max(72,height-12)+'px')
    dialog.style.top = top+'px'
    dialog.style.bottom = Math.max(0,innerHeight-height-top)+'px'
    if (dialog.contains(document.activeElement)) document.activeElement.scrollIntoView({block:'nearest'})
  }
  viewport?.addEventListener('resize',fit,{signal})
  viewport?.addEventListener('scroll',fit,{signal})
  layer.navMode.addEventListener('change',() => {
    if (dialog.open) layer.filterOpen(layer.navMode.matches)
  },{signal})
  function report(text) {
    const output = find('output')
    output.textContent = text
    if (text) output.scrollIntoView({block:'nearest'})
  }
  function open(context,title,body,submit) {
    if (dialog.open || signal.aborted || busy || !m.drafts) return false
    current = {...context,instance:m.instance}
    previous = document.activeElement
    attempt = null
    dirty = composing = false
    dialog.innerHTML = '<header><h2 id="tm-heading">'+esc(title)+'</h2><button class="tk-icon" type="button" data-close aria-label="关闭">'+
      icon('x')+'</button></header><form><fieldset>'+body+'</fieldset><output role="alert"></output><footer>'+
      '<button type="button" data-cancel>取消</button><button type="submit" class="primary">'+submit+'</button></footer></form>'
    fields = find('form').elements
    dialog.showModal()
    layer.filterOpen(true)
    fit()
    return true
  }
  function settings(rules,save) {
    open({rules,save,settings:true},'四象限规则',settingsBody(m,rules),'保存规则')
  }
  function taskFields() {
    const values = {priority:+fields.priority.value,dueDate:fields.dueDate.value,dueTime:fields.dueTime.value}
    if (fields.startDate) Object.assign(values,{startDate:fields.startDate.value,startTime:fields.startTime.value})
    return values
  }
  function preview() {
    if (current.settings) return
    const {task,defaults} = current
    const values = taskFields()
    find('.tm-changes').textContent = task ? changes(task,values) :
      (defaults.tagIds || []).map(id=>'#'+(m.tags.get(id) || '已失效')).join('  ')
    find('output').textContent = scheduleError(values) || ''
  }
  function taskDialog(context,title) {
    const {task,defaults,target,rules,mode} = context
    const base = task || defaults
    const proposal = target ? suggest(base,target,rules,m.today) : {}
    if (!proposal) return toast('当前规则下该象限没有可用优先级，请先调整四象限规则')
    if (proposal.dueDate > lastDay) return toast('建议日期超出可用范围，请调整紧急天数')
    const body = taskBody({...base,...proposal},task,mode === 'priority')
    if (!open(context,title,body,task ? '确认移动' : '添加任务')) return
    if (!task) {
      updateDestination(fields.listId,m.lists,defaults.listId)
      fields.listId.disabled = defaults.sectionId != null || mode === 'section' || !!rules?.listId
    }
    preview()
  }
  function add({label,defaults={},mode,target,rules},save) {
    const listId = rules?.listId || defaults.listId || 1
    const tagIds = [...new Set([...(defaults.tagIds || []),rules?.tagId].filter(Boolean))]
    taskDialog({defaults:{priority:0,...defaults,tagIds,listId},mode,target,rules,save},'添加到'+label)
  }
  function move(task,target,rules,save) {
    const source = quadrant(task,rules,m.today)
    if (!source) return toast('任务已离开当前象限，请刷新')
    taskDialog({task,target,rules,save},quadrantNames[source]+' → '+quadrantNames[target])
  }

  function payload() {
    const {settings,task,target,rules,defaults} = current
    if (settings) {
      if (fields.listId.selectedOptions[0].disabled || fields.tagId.selectedOptions[0].disabled) return report('请重新选择失效的清单或标签')
      const important = [...dialog.querySelectorAll('[name=important]:checked')].map(el=>+el.value).sort()
      return {important,urgentDays:+fields.urgentDays.value,listId:+fields.listId.value,tagId:+fields.tagId.value,
        includeDone:fields.includeDone.checked,includeUndated:fields.includeUndated.checked}
    }
    const values = taskFields()
    const error = scheduleError(values)
    if (error) return report(error)
    if (!task) {
      const listId = +fields.listId.value
      if (!fields.title.value.trim()) return report('请输入任务标题')
      if (!m.lists.some(l=>l.id === listId && !l.archivedAt)) return report('清单已失效，请重新选择')
      if (defaults.tagIds.some(id=>!m.tags.has(id))) return report('标签已失效，请重新选择')
      Object.assign(values,{listId,title:fields.title.value.trim()})
    }
    const item = {...(task || defaults),...values}
    if (target && quadrant(item,rules,m.today) !== target) {
      return report('当前属性不符合「'+quadrantNames[target]+'」，请核对优先级与截止日期')
    }
    if (!task) return {...item,requestId:requestId()}
    return movePatch(task,values) || report('任务属性未变化')
  }

  dialog.addEventListener('input',()=>{
    dirty = true
    report('')
    preview()
  })
  dialog.addEventListener('compositionstart',()=>{ composing = true })
  dialog.addEventListener('compositionend',()=>{ composing = false })
  dialog.addEventListener('keydown',e=>{
    if (e.key === 'Enter' && (e.isComposing || composing || e.repeat || e.keyCode === 229)) e.preventDefault()
  })
  dialog.addEventListener('submit',async e=>{
    e.preventDefault()
    e.stopPropagation()
    if (busy || composing || !dialog.open || find('.primary').disabled) return
    if (m.instance !== current.instance) return report('数据目录已切换，请重新加载')
    const data = attempt || payload()
    if (!data) return
    busy = true
    find('form').inert = true
    report('正在保存…')
    try {
      await current.save(data)
      attempt = null
      dirty = false
      dialog.close()
    } catch (err) {
      if (signal.aborted) return
      // 新建请求结果未知时只允许原样重放，防止变更请求号重复创建。
      const action = data.requestId ? creationFailure(err.status,!!attempt) : 'edit'
      if (action === 'edit') {
        if (attempt) {
          attempt = null
          find('fieldset').disabled = false
          find('.primary').textContent = '添加任务'
        }
        report(message(err))
      } else {
        attempt = data
        find('fieldset').disabled = true
        const conflict = action === 'verify'
        find('.primary').disabled = conflict
        find('.primary').textContent = conflict ? '请核对任务' : '重试保存'
        report(conflict ? '任务可能已创建后又被修改，请关闭并刷新核对' : '保存结果尚未确认，请重试核对')
      }
    } finally {
      busy = false
      find('form').inert = false
    }
  })
  dialog.addEventListener('click',e=>{
    if (!busy && e.target.closest('[data-cancel],[data-close]')) dialog.close()
  })
  dialog.addEventListener('cancel',e=>{ if (busy || composing) e.preventDefault() })
  dialog.addEventListener('close',()=>{
    if (dialog.open || signal.aborted) return
    if (busy || ((dirty || attempt) && !confirm(attempt ? '保存结果尚未确认，仍要关闭？' : '放弃尚未保存的修改？'))) {
      dialog.showModal()
      layer.filterOpen(true)
      return fit()
    }
    layer.filterOpen(false)
    if (previous?.isConnected) previous.focus({preventScroll:true})
  })
  signal.addEventListener('abort',()=>dialog.close())
  return {add,move,settings,busy:()=>busy,pending:()=>busy || (dialog.open && !!(dirty || attempt))}
}
