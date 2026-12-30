import { knowledgeScope } from '../../shared/api.js'
import { add } from '../../shared/dates.js'
import { defaultList } from '../../shared/preferences.js'
import { s } from '../../shared/state.js'
import { esc } from '../../shared/ui.js'
import { clock, minute } from '../tasks/calendar-time.js'
import { recordForm, recordBody } from '../health/forms.js'
import { catOptions, itemOptions, select } from '../ledger/api.js'

export const titles = {
  task:'新建待办', event:'新建日程', note:'新建备忘录', water:'记录饮水', health:'新增健康记录',
  habit:'新建习惯', expense:'记支出', income:'记收入', countdown:'新建倒数日', knowledge:'知识库速记', focus:'开始专注',
}

const field = (name,label,value='',type='text',attrs='required') =>
  `<label>${label}<input name="${name}" type="${type}" value="${esc(value)}" ${attrs}></label>`
const title = (text,label='标题') => field('title',label,text,'text','required maxlength="120"')
const day = (value,label='日期',name='date') => field(name,label,value,'date')
const content = text => `<label>正文<textarea name="body" rows="5" required>\n${esc(text)}</textarea></label>`
const pair = (a,b) => '<div class="qc-pair">'+a+b+'</div>'
const options = (key,label,rows,value='') => select(key,label,value,[['','请选择'],...rows],'required')
const numeric = (value,valid) => valid.test(value) ? value : ''

// 仅解析用户明示的数值，不根据描述推测金额、分类或账户。
export function expenseArgs(text) {
  const hit = text.trim().match(/^(\d+(?:\.\d{1,2})?)(?:\s+([\s\S]+))?$/)
  return hit ? { amount:hit[1], title:hit[2] || '' } : { amount:'', title:text }
}

// 偏好仅用于预填。旧服务缺少接口时保留原有录入流程，不能吞掉实例或身份变化。
async function defaults(scope,instance,read) {
  if (!s.local || !instance) return {}
  let data
  try { data = await read('preferences?scope='+scope) }
  catch (e) {
    if (e.status===409 || e.message==='PAIR' || e.name==='AbortError') throw e
    return {}
  }
  if (data?.instance!==instance) throw Error('数据目录已切换，请重新加载。')
  return Object.fromEntries(Object.entries(data.items || {}).filter(([,item]) => item.enabled).map(([k,v])=>[k,v.value]))
}

function ledgerFields(base,kind,text,account) {
  const {amount,title:label} = expenseArgs(text)
  const accounts = itemOptions(base.accounts)
  const categories = catOptions(base,base.categories.filter(c => c.direction === kind))
  if (!accounts.length || !categories.length) throw Error('请先在账本设置可用账户与分类。')
  return pair(field('amount','金额（元）',amount,'text','required inputmode="decimal"'),title(label,'用途')) +
    pair(options('accountId','账户',accounts,accounts.some(([id])=>String(id)===account) ? account : ''),options('categoryId','分类',categories)) +
    pair(day(base.today),field('time','时间',base.clock,'time')) +
    '<small>按账本时区记录，计入统计。'+(kind==='expense'?'此笔支出计入预算。':'')+'</small>'
}

function suggestedEnd(start, duration, limit) {
  if (!start) return ''
  const end = minute(start) + duration
  return end < 1440 && end <= minute(limit) ? clock(end) : ''
}

function eventFields(prefs,calendars,info,text,{work,meeting}) {
  const zone = prefs.timezone==='Local' ? '' : prefs.timezone
  const date = zone ? new Intl.DateTimeFormat('sv-SE',{ timeZone:zone }).format(new Date()) : info.today
  const available = calendars.filter(c => !c.archived)
  if (!available.length) throw Error('找不到可用的日历，请先在日历页检查。')
  const [start,limit] = work ? work.split('-') : meeting ? [prefs.workStart,prefs.workEnd] : ['','']
  const duration = Number(meeting || prefs.defaultMinutes)
  const end = suggestedEnd(start,duration,limit)
  return '<div class="qc-event-name">'+title(text)+select('calendarId','日历',prefs.defaultCalendarId,itemOptions(available),'required')+'</div>' +
    pair(day(date,'开始日期','startDate'),day(date,'结束日期（含）','endDate')) +
    '<label class="qc-checkbox"><input type="checkbox" name="allDay" checked>全天日程</label>' +
    '<fieldset data-timed hidden disabled>' +
    pair(field('startTime','开始时间',start,'time'),field('endTime','结束时间',end,'time')) +
    (start ? `<small data-duration="${duration}" data-limit="${esc(limit)}" ${end ? 'hidden' : ''}>默认时长超出工作时间，请手动填写结束时间和日期。</small>` : '') +
    field('timezone','日程时区',zone,'text','required placeholder="如 Asia/Shanghai 或 UTC"') +
    '</fieldset>'
}

export async function fields(kind,text,instance,read) {
  switch (kind) {
    case 'task': {
      const hit = text.match(/^#(\S{1,24})\s+(\S[\s\S]*)$/u)
      const [data,prefs] = await Promise.all([read('tasks?limit=1'),hit ? defaults('task',instance,read) : {}])
      const project = hit && prefs['project:'+hit[1]]
      if (project && project.length+hit[2].length+3<=120) text = '['+project+'] '+hit[2]
      const lists = data.lists.filter(l=>!l.archivedAt)
      return { html:title(text) + pair(select('listId','清单',defaultList(instance,lists),itemOptions(lists),'required'),
        field('dueDate','截止日期（可选）',data.today,'date','')) }
    }
    case 'expense':
    case 'income': {
      const [base,prefs] = await Promise.all([read('finance/choices'),defaults('ledger',instance,read)])
      return { html:ledgerFields(base,kind,text,prefs.account) }
    }
    case 'knowledge': {
      const scope = await read('knowledge/scope')
      if (!knowledgeScope() || scope.userId!==knowledgeScope().userId || scope.instanceId!==knowledgeScope().instanceId)
        throw Error('知识库身份已改变，请重新打开。')
      return { html:content(text), scope:knowledgeScope() }
    }
    case 'focus': {
      const focus = await read('tasks/focus?peek=1&instance='+encodeURIComponent(instance))
      if (focus.active) throw Error('已有专注或休息，请先在专注页核对当前会话。')
      const minutes = text ? numeric(text,/^\d+$/) : focus.settings.work
      return { html:field('minutes','本次时长（分钟）',minutes,'number','required min="1" max="1440" step="1"')+
        '<small>只用于这次番茄专注，不改变默认时长。</small>', version:focus.version }
    }
    case 'event': {
      const [prefs,list,info,memory] = await Promise.all([read('calendar/preferences'),read('calendar/calendars'),read('info'),defaults('event',instance,read)])
      return { html:eventFields(prefs,list.calendars,info,text,memory) }
    }
    case 'health': {
      const data = await read('health?instance='+encodeURIComponent(instance)+'&metric=weight')
      const metrics = data.metrics.filter(m => !m.hidden && !['distance','kcal','water'].includes(m.code))
      if (!metrics.length) throw Error('请先在健康页启用一项指标。')
      data.metric = metrics.find(m=>m.code==='weight')?.code || metrics[0].code
      return { data, html:select('metric','健康指标',data.metric,metrics.map(m=>[m.code,m.name]))+
        '<div data-measurement>'+recordForm(data)+'</div>' }
    }
    case 'water': {
      const [info,prefs] = await Promise.all([read('info'),text ? {} : defaults('water',instance,read)])
      return { html:field('amount','饮水量（mL）',numeric(text || prefs.drink || '',/^\d+$/),'number','required min="1" max="1000000" step="1"')+
        field('date','记录日期',info.habitToday,'date','required max="'+esc(info.habitToday)+'"') }
    }
    case 'habit': return { html:title(text,'习惯名称') + day((await read('info')).habitToday,'开始日期')+
      '<small>每天完成 1 次。可在习惯页调整目标、频率和图标。</small>' }
    case 'countdown': return { html:title(text) + day('','目标日期') }
    case 'note': return { html:content(text)+day((await read('info')).today) }
    default: throw Error('当前不支持此操作。')
  }
}

export function bindFields(form,kind,{data}) {
  if (kind==='event') {
    const f = form.elements
    f.allDay.onchange = () => {
      const timed = form.querySelector('[data-timed]')
      timed.hidden = timed.disabled = f.allDay.checked
    }
    let start = f.startDate.value
    f.startDate.onchange = () => {
      if (!f.startDate.value) return
      if (f.endDate.value<f.startDate.value || f.endDate.value===start) f.endDate.value = f.startDate.value
      start = f.startDate.value
    }
    const hint = form.querySelector('[data-duration]')
    if (!hint) return
    // 仅联动自动预填项。手动调整结束日期或时刻后，保留用户的选择。
    const manual = () => {
      f.startTime.oninput = null
      hint.hidden = true
    }
    f.endDate.oninput = f.endTime.oninput = manual
    f.startTime.oninput = () => {
      const from = f.startTime.value
      f.endTime.value = suggestedEnd(from,Number(hint.dataset.duration),hint.dataset.limit)
      hint.hidden = !from || !!f.endTime.value
    }
  }
  if (kind==='health') {
    const select = form.elements.metric
    const slot = form.querySelector('[data-measurement]')
    let touched = false
    slot.oninput = () => { touched=true }
    select.onchange = () => {
      if (touched && !confirm('切换指标将清空正在填写的测量值，继续吗？')) {
        select.value = data.metric
        return
      }
      data.metric = select.value
      slot.innerHTML = recordForm(data)
      touched = false
    }
  }
}

export function operation(form,kind,config,instance,requestId) {
  const v = Object.fromEntries(new FormData(form))
  const key = {instance,requestId}
  if (v.title!=null && !v.title.trim()) throw Error('请填写名称或标题。')
  if (['note','knowledge'].includes(kind) && !v.body?.trim()) throw Error('请填写正文。')
  switch (kind) {
    case 'task': return ['tasks',{...key,...v,listId:Number(v.listId)}]
    case 'event': {
      if (v.endDate<v.startDate || (!v.allDay && v.startDate===v.endDate && v.endTime<=v.startTime))
        throw Error('结束时间必须晚于开始时间。')
      if (v.allDay) v.endDate = add(v.endDate,1)
      return ['calendar/events/create',{...key,...v,busy:true,allDay:!!v.allDay}]
    }
    case 'note': return ['save',{...v,kind:'note',requestId}]
    case 'knowledge': return ['knowledge/notes/save',{...config.scope,body:v.body,requestId}]
    case 'water': return ['health',{...key,action:'drink',amount:Number(v.amount),date:v.date}]
    case 'health': return ['health',{...key,...recordBody(form,config.data)}]
    case 'habit': return ['tasks/habits',{...key,action:'create',habit:{name:v.title.trim(),startDate:v.date,
      icon:'sprout',color:'#278166',step:1,goal:{kind:'daily',target:1,recordType:'boolean'}}}]
    case 'countdown': return ['countdowns/save',v]
    case 'expense':
    case 'income':
      if (!/^\d+(?:\.\d{1,2})?$/.test(v.amount) || Number(v.amount)<=0) throw Error('请输入大于零的金额，最多两位小数。')
      return ['finance/save',{...v,type:kind,accountId:Number(v.accountId),categoryId:Number(v.categoryId),
        requestId,includeInStats:true,includeInBudget:kind==='expense'}]
    case 'focus': return ['tasks/focus',{...key,action:'start',mode:'pomodoro',minutes:Number(v.minutes),version:config.version}]
    default: throw Error('当前不支持此操作。')
  }
}
