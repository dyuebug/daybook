import { esc } from '../../shared/ui.js'
import { firstDay, lastDay } from './calendar-time.js'
import { icons, days, shade, button, goalLabel } from './habits-view.js'

const kinds = {daily:'每天完成',weekly:'每周累计',weekdays:'指定星期',quantity:'每日数量'}
const choices = (map,value) => Object.entries(map).map(([k,v])=>
  '<option value="'+k+'"'+(k===value?' selected':'')+'>'+esc(v)+'</option>').join('')
function weekdays(selected,name) {
  return '<div class="th-week">'+days.map((day,i)=>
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

export function definition(h,tasks,date) {
  const g = h?.goal || {kind:'daily',target:1}
  const icon = h?.icon || 'sprout'
  const choicesForIcon = Object.hasOwn(icons,icon) ? icons : {...icons,[icon]:'原图标'}
  return '<label>习惯名称<input name="name" required maxlength="120" autofocus value="'+esc(h?.name)+'"></label>'+
    '<div class="th-pair"><label>图标<select name="icon">'+choices(choicesForIcon,icon)+'</select></label>'+
    '<label>颜色<input type="color" name="color" value="'+shade(h?.color)+'"></label></div>'+
    '<label>开始日期<input type="date" min="'+firstDay+'" max="'+lastDay+'" name="startDate" required value="'+(h?.startDate || date)+'"></label>'+
    '<div class="th-pair"><label>目标类型<select name="kind">'+choices(kinds,g.kind)+'</select></label>'+
    '<label>目标值<input name="target" type="number" min="1" max="999999" value="'+g.target+'" required></label></div>'+
    '<label>数量单位<input name="unit" maxlength="12" placeholder="杯、分钟、公里" value="'+esc(g.kind==='quantity'?g.unit:'')+'"></label>'+
    '<div class="th-schedule">执行星期'+weekdays(g.weekdays?.length?g.weekdays:[1,2,3,4,5],'weekdays')+'</div>'+
    (h?'<small>目标调整保留历史记录。今日已有打卡则明天生效，涉及每周目标时下周一生效。</small>':'')+
    '<label>关联任务<select name="taskId">'+taskOptions(tasks,h?.taskId)+'</select></label>'+
    '<label>说明<textarea name="description" maxlength="60000" rows="2">'+esc(h?.description)+'</textarea></label>'+
    '<div class="th-line">打卡提醒'+button('alarm','添加提醒','plus','','添加提醒')+'</div>'+
    '<div class="th-alarms">'+(h?.reminders || []).map(reminder).join('')+'</div>'
}

export function entry(h) {
  const d = h.day, g = d.goal || h.goal
  const fraction = g.kind==='quantity'
  return '<strong>'+esc(h.name)+'</strong><small>'+d.date+' · '+esc(goalLabel(g))+' · 已记录 '+d.amount+esc(g.unit || '次')+'</small>'+
    '<label>记录方式<select name="action"><option value="set">设置当日总量</option><option value="check">在原有数量上增加</option></select></label>'+
    '<label>数量（'+esc(g.unit || '次')+'）<input type="number" name="amount" min="'+(fraction?'0.001':'1')+
    '" step="'+(fraction?'0.001':'1')+'" max="999999" required autofocus value="'+(d.amount || (fraction?g.target:1))+'"></label>'+
    '<label>打卡备注<textarea name="note" rows="3" maxlength="500">'+esc(d.note)+'</textarea></label>'
}

export function syncGoal(form) {
  const f = form.elements
  const quantity = f.kind.value==='quantity'
  f.target.min = f.target.step = quantity?'0.001':'1'
  f.unit.required = quantity
  f.unit.closest('label').hidden = !quantity
  form.querySelector('.th-schedule').hidden = f.kind.value!=='weekdays'
  form.querySelector('[data-th=alarm]').disabled = form.querySelectorAll('.th-alarm').length>=8
}

function checked(container,name) {
  const values = [...container.querySelectorAll('[name='+name+']:checked')].map(el=>+el.value)
  if (!values.length) throw new Error('请至少选择一个星期')
  return values
}

export function readDefinition(form) {
  const f = form.elements
  const kind = f.kind.value
  const goal = {kind,target:+f.target.value,unit:kind==='quantity'?f.unit.value.trim():'次',
    weekdays:kind==='weekdays'?checked(form,'weekdays'):[]}
  if (!f.name.value.trim()) throw new Error('请填写习惯名称')
  if (!goal.unit) throw new Error('请填写数量单位')
  const reminders = [...form.querySelectorAll('.th-alarm')].map(el=>({
    time:el.querySelector('input[type=time]').value,weekdays:checked(el,'alarmDays'),
  }))
  return {name:f.name.value.trim(),description:f.description.value.trim(),icon:f.icon.value,
    color:f.color.value,startDate:f.startDate.value,taskId:+f.taskId.value,goal,reminders}
}
