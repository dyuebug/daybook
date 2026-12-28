import { esc, icon } from '../../shared/ui.js'
import { firstDay, lastDay } from './calendar-time.js'
import { icons, days, shade, button, goalLabel, dayStep } from './habits-view.js'

const kinds = {daily:'每天',weekly:'每周累计',weekdays:'指定星期',quantity:'每日数量'}
const types = {boolean:'完成打卡',quantity:'累计数量',duration:'累计时长',limit:'限制用量',quit:'戒除'}
const palette = ['#288b6f','#3788d5','#df8040','#8970c8','#cd5e81','#248e9f','#bf8a25']
// 预设仅填充新建表单。提醒、日期、任务和健康关联始终由用户决定。
const presets = [
  ['健康','每天喝水','glass-water','quantity',2000,250,'mL'],
  ['运动','运动','dumbbell','duration',30,10,'分钟'],
  ['营养','吃水果','apple'],
  ['学习','学习新知识','brain','duration',20,10,'分钟'],
  ['阅读','每天阅读','book-open','quantity',20,5,'页'],
  ['正念','冥想','flower-2','duration',10,5,'分钟'],
  ['作息','早睡','moon'],
  ['生活','整理房间','sprout'],
  ['自律','早起','sun'],
  ['财务','记录开支','notebook-pen'],
  ['戒除坏习惯','戒烟','heart-pulse','quit',0,1,'支'],
]

export function fillPreset(form) {
  const f = form.elements
  const [category,name,symbol,type='boolean',target=1,step=1,unit='次'] =
    presets[f.preset.value] || ['','','sprout']
  f.name.value=name
  f.category.value=category
  f.icon.value=symbol
  f.recordType.value=type
  f.kind.value='daily'
  f.target.value=target
  f.step.value=step
  f.unit.value=unit
  syncGoal(form,'recordType')
  syncGoal(form,'icon')
}
const limited = type => type==='limit' || type==='quit'
const fractional = (kind,type) => kind!=='weekly' && type!=='boolean' && (kind==='quantity' || !!type)
const choices = (map,value) => Object.entries(map).map(([k,v])=>
  '<option value="'+esc(k)+'"'+(k===value?' selected':'')+'>'+esc(v)+'</option>').join('')
function weekdays(selected,name) {
  return '<div class="th-week" role="group" aria-label="'+(name==='alarmDays'?'提醒星期':'执行星期')+'">'+days.map((day,i)=>
    '<label><input type="checkbox" name="'+name+'" value="'+(i+1)+'"'+(selected.includes(i+1)?' checked':'')+
    ' aria-label="周'+day+'"><span>'+day+'</span></label>').join('')+'</div>'
}
export function reminder({time='',weekdays:week=[1,2,3,4,5,6,7]}={}) {
  return '<div class="th-alarm"><div class="th-line"><input type="time" aria-label="提醒时间" name="time" required value="'+esc(time)+'">'+
    button('remove','移除提醒','minus')+'</div>'+weekdays(week,'alarmDays')+'</div>'
}
function taskOptions(tasks,id) {
  const rows = ['<option value="0">不关联任务</option>']
  for (const t of tasks.values()) {
    if (t.id !== id && (t.deletedAt || t.archivedAt || t.status==='done')) continue
    rows.push('<option value="'+t.id+'"'+(t.id===id?' selected':'')+'>'+esc(t.title)+'</option>')
  }
  if (id && !tasks.has(id)) rows.push('<option value="'+id+'" selected>保留原关联任务</option>')
  return rows.join('')
}

export function definition(h,tasks,date,items=[]) {
  const g = h?.goal || {kind:'daily',recordType:'boolean',target:1}
  const symbol = h?.icon || 'sprout'
  const choicesForIcon = Object.hasOwn(icons,symbol) ? icons : {...icons,[symbol]:'原图标'}
  const categories = [...new Set(items.map(item=>item.category).filter(Boolean))].sort()
  const used = new Set(items.map(item=>item.color?.toLowerCase()))
  const color = shade(h?.color || palette.find(c=>!used.has(c)) || palette[items.length%palette.length])
  // 旧习惯缺少 recordType，保留旧频次、计量单位和超额打卡规则。
  const availableTypes = g.recordType ? types : {'':g.kind==='quantity'?'数量（原有）':'计次（原有）',...types}
  const preset = h ? '' : '<label>习惯模板<select name="preset"><option value="">自定义</option>'+
    presets.map(([category,name],i)=>'<option value="'+i+'">'+category+' · '+name+'</option>').join('')+'</select></label>'
  return preset+'<div class="th-name"><span class="th-symbol"></span>'+
    '<label>习惯名称<input name="name" required maxlength="120" autofocus enterkeyhint="next" placeholder="例如，每天读书" value="'+esc(h?.name)+'"></label></div>'+
    '<div class="th-appearance"><label>图标<select name="icon">'+choices(choicesForIcon,symbol)+'</select></label>'+
    '<label>颜色<input type="color" name="color" value="'+color+'"></label>'+
    '<label>分类<input name="category" list="th-categories" maxlength="40" placeholder="未分类" value="'+esc(h?.category)+'"></label></div>'+
    '<datalist id="th-categories">'+categories.map(c=>'<option value="'+esc(c)+'"></option>').join('')+'</datalist>'+
    '<div class="th-pair"><label>记录方式<select name="recordType">'+choices(availableTypes,g.recordType || '')+'</select></label>'+
    '<label>执行频率<select name="kind">'+choices(kinds,g.kind)+'</select></label></div>'+
    '<div class="th-schedule">执行星期'+weekdays(g.weekdays?.length?g.weekdays:[1,2,3,4,5],'weekdays')+'</div>'+
    '<div class="th-amounts"><label><span>目标值</span><input name="target" type="number" enterkeyhint="next" max="999999" required value="'+g.target+'"></label>'+
    '<label>单次增加<input type="number" name="step" enterkeyhint="next" max="999999" required value="'+(h?.step || 1)+'"></label>'+
    '<label>单位<input name="unit" maxlength="12" required placeholder="页、分钟" value="'+esc(g.unit || '次')+'"></label></div>'+
    '<small class="th-limit-help" hidden>不超过上限即达标。当天为 0 时也请确认。</small>'+
    '<input type="hidden" name="direction" value="'+esc(g.direction || 'build')+'">'+
    '<div class="th-pair th-dates"><label>开始日期<input type="date" min="'+firstDay+'" max="'+lastDay+'" name="startDate" required value="'+(h?.startDate || date)+'"></label>'+
    '<label>结束日期（可选）<input type="date" name="endDate" max="'+lastDay+'" value="'+(h?.endDate || '')+'"></label></div>'+
    (h?'<small>目标调整保留历史记录。今日已有打卡则明天生效，涉及每周目标时下周一生效。</small>':'')+
    '<div class="th-options"><label>关联任务<select name="taskId">'+taskOptions(tasks,h?.taskId)+'</select></label>'+
    '<label class="th-pin"><input type="checkbox" name="pinned"'+(h?.pinned?' checked':'')+'>置顶</label></div>'+
    '<label>说明<textarea name="description" maxlength="60000" rows="2" placeholder="可选">'+esc(h?.description)+'</textarea></label>'+
    '<div class="th-line">打卡提醒'+button('alarm','添加提醒','plus','','添加提醒')+'</div>'+
    '<div class="th-alarms">'+(h?.reminders || []).map(reminder).join('')+'</div>'
}

export function entry(h) {
  const d = h.day, g = d.goal || h.goal
  const fraction = fractional(g.kind,g.recordType)
  const boolean = g.recordType==='boolean'
  const zero = limited(g.recordType) && d.amount===0
  const step = fraction?'0.001':'1'
  return '<strong>'+esc(h.name)+'</strong><small>'+d.date+' · '+esc(goalLabel(g))+' · 已记录 '+d.amount+esc(g.unit || '次')+'</small>'+
    (boolean ? '<input type="hidden" name="action" value="set"><input type="hidden" name="amount" value="1"><small>保存后记为已完成。</small>' :
      '<label>记录方式<select name="action"><option value="set">设置当日总量</option><option value="check">在原有数量上增加</option></select></label>'+
      '<label>数量（'+esc(g.unit || '次')+'）<input type="number" name="amount" min="'+(zero?'0':step)+
      '" step="'+step+'" inputmode="'+(fraction?'decimal':'numeric')+'" enterkeyhint="next" max="999999" required autofocus value="'+(d.recorded?d.amount:dayStep(h))+'"></label>')+
    '<label>打卡备注<textarea name="note" rows="3" maxlength="500">'+esc(d.note)+'</textarea></label>'
}

export function syncGoal(form,changed='') {
  const f = form.elements
  if (!changed || changed==='icon' || changed==='color') {
    const preview = form.querySelector('.th-name .th-symbol')
    preview.style.setProperty('--th-color',shade(f.color.value))
    preview.innerHTML = icon(Object.hasOwn(icons,f.icon.value)?f.icon.value:'sprout',24)
  }
  if (changed==='kind' && f.kind.value==='quantity') {
    f.recordType.value = 'quantity'
    changed = 'recordType'
  }
  const type = f.recordType.value, reverse = limited(type), boolean = type==='boolean'
  if (changed==='recordType') {
    if ((reverse && f.kind.value==='weekly') || (type!=='quantity' && f.kind.value==='quantity')) f.kind.value='daily'
    f.direction.value = reverse ? 'quit' : 'build'
    if (type==='quit') f.target.value='0'
    else if (!reverse && +f.target.value<=0) f.target.value='1'
    if (boolean) f.unit.value='次'
    else if (type==='duration' && f.unit.value==='次') f.unit.value='分钟'
  }
  f.kind.querySelector('[value=weekly]').disabled = reverse
  const weekly = f.kind.value==='weekly', fraction = fractional(f.kind.value,type)
  const amounts = form.querySelector('.th-amounts')
  amounts.hidden = boolean && !weekly
  amounts.querySelector('span').textContent = reverse?'每日上限':weekly?'每周目标':'目标值'
  if (boolean) {
    if (!weekly) f.target.value='1'
    f.step.value='1'
  }
  f.step.closest('label').hidden = f.unit.closest('label').hidden = boolean
  f.target.max = boolean?'7':'999999'
  f.target.step = f.step.step = f.step.min = fraction?'0.001':'1'
  f.target.min = reverse?'0':f.target.step
  f.target.inputMode = f.step.inputMode = fraction?'decimal':'numeric'
  form.querySelector('.th-limit-help').hidden = !reverse
  f.endDate.min = f.startDate.value || firstDay
  form.querySelector('.th-schedule').hidden = f.kind.value!=='weekdays'
  form.querySelector('[data-th=alarm]').disabled = form.querySelectorAll('.th-alarm').length>=8
}

function invalid(input,message) {
  input.focus()
  input.scrollIntoView({block:'nearest'})
  throw new Error(message)
}

function checked(container,name) {
  const values = [...container.querySelectorAll('[name='+name+']:checked')].map(el=>+el.value)
  if (!values.length) invalid(container.querySelector('[name='+name+']'),'请至少选择一个星期')
  return values
}

export function readDefinition(form) {
  const f = form.elements
  const kind = f.kind.value
  const goal = {kind,target:+f.target.value,unit:f.unit.value.trim(),direction:f.direction.value,recordType:f.recordType.value,
    weekdays:kind==='weekdays'?checked(form,'weekdays'):[]}
  if (!f.name.value.trim()) invalid(f.name,'请填写习惯名称')
  if (!goal.unit) invalid(f.unit,'请填写数量单位')
  const reminders = [...form.querySelectorAll('.th-alarm')].map(el=>({
    time:el.querySelector('input[type=time]').value,weekdays:checked(el,'alarmDays'),
  }))
  return {name:f.name.value.trim(),description:f.description.value,icon:f.icon.value,
    category:f.category.value.trim(),pinned:f.pinned.checked,step:+f.step.value,endDate:f.endDate.value,
    color:f.color.value,startDate:f.startDate.value,taskId:+f.taskId.value,goal,reminders}
}
