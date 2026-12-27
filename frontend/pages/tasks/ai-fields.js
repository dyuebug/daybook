import { esc } from '../../shared/ui.js'

export const operations = {parse:'智能识别',classify:'整理任务',plan:'智能排期',split:'拆解任务',describe:'优化描述',estimate:'估算耗时',review:'效率复盘'}
export const periods = {today:'今日总结',yesterday:'昨日复盘',week:'本周复盘',month:'本月复盘'}
export const horizons = {today:'规划今天',tomorrow:'规划明天',week:'规划本周',overdue:'整理逾期任务',unscheduled:'安排未排期任务',replan:'重排未完成任务'}
export const options = (values,value)=>Object.entries(values).map(([id,label])=>
  `<option value="${esc(id)}" ${String(value)===id?'selected':''}>${esc(label)}</option>`).join('')
const check = value=>value?'checked':''
const field = (key,label,value,type='text',attrs='')=>`<label>${label}<input data-key="${key}" type="${type}" value="${esc(value??'')}" ${attrs}></label>`
const priority = {0:'普通',1:'低',2:'中',3:'高'}
const repeat = {'':'不重复',daily:'每天',weekdays:'工作日',weekly:'每周',monthly:'每月',yearly:'每年'}
const slot = t=>[t?.startDate,t?.startTime,t?.dueDate,t?.dueTime].filter(Boolean).join(' ') || '未排期'

export function preferences({plan:p,enabled},local) {
  return `<details class="ta-prefs"><summary>模型开关与排期设置</summary>
    ${local?'':'<small>配对设备仅使用本地规则</small>'}
    <label class="ta-inline"><input type="checkbox" name="enabled" ${check(enabled)} ${local?'':'disabled'}>允许在本机手动调用助手默认模型</label>
    <div class="ta-grid">
    ${field('start','工作开始',p.start,'time')}${field('end','工作结束',p.end,'time')}
    ${field('lunchStart','午休开始',p.lunchStart,'time')}${field('lunchEnd','午休结束',p.lunchEnd,'time')}
    ${field('maxMinutes','每日上限 · 分',p.maxMinutes,'number','min="1" max="1440"')}
    ${field('defaultMinutes','默认耗时 · 分',p.defaultMinutes,'number','min="1" max="1440"')}
    ${field('buffer','任务间隔 · 分',p.buffer,'number','min="0" max="180"')}
    ${field('focusLimit','每日高优先级上限',p.focusLimit,'number','min="1" max="100"')}</div>
    ${field('blocked','禁排时段 · 逗号分隔',(p.blocked||[]).join(', '),'text','placeholder="16:00-17:00"')}
    <div class="ta-actions">${[1,2,3,4,5,6,0].map(i=>`<label class="ta-inline"><input type="checkbox" name="weekday" value="${i}" ${check(p.weekdays.includes(i))}>${'日一二三四五六'[i]}</label>`).join('')}</div>
    <button data-do="settings" class="soft">保存设置</button></details>`
}

export function settingsFrom(el,old,locked) {
  const plan = {...old.plan,locked:[...locked]}
  for (const f of el.querySelectorAll('[data-key]')) {
    plan[f.dataset.key] = f.type==='number'?Number(f.value):f.value
  }
  plan.blocked = plan.blocked.split(/[,，]/).map(s=>s.trim()).filter(Boolean)
  plan.weekdays = [...el.querySelectorAll('[name=weekday]:checked')].map(f=>+f.value)
  return {...old,enabled:el.querySelector('[name=enabled]').checked,plan}
}

function fields(x,op,m) {
  if (op==='plan') return `<small>原计划 · ${esc(slot(m.items.get(x.id)))}</small>${x.warning?'':`
    ${field('startDate','建议日期',x.startDate,'date')}
    <div class="ta-grid">${field('startTime','开始',x.startTime,'time')}${field('dueTime','结束',x.dueTime,'time')}</div>
    <small data-duration>${x.estimateMinutes} 分钟</small>`}`
  const edit = ['parse','split','review'].includes(op)
  const catalog = ['parse','classify'].includes(op)
  const t = m.items.get(x.id)
  let html = edit ? field('title','标题',x.title,'text','maxlength="120"'):''
  if (x.needsSplit) html+='<small>建议从详情面板继续拆解</small>'
  if (x.similarId) html+='<small>相似任务 · '+esc(m.items.get(x.similarId)?.title)+'</small>'
  if (op==='review') return html
  if (op==='describe') html+=`<details><summary>查看原描述</summary><p>${esc(t?.body||'无')}</p></details>`
  if (edit || op==='describe') html+=`<label>${op==='describe'?'新描述 · 确认后替换原描述':'描述'}<textarea data-key="body" rows="${op==='describe'?5:2}">${esc(x.body)}</textarea></label>`
  if (op==='describe') return html
  if (op==='classify') html+=`<small>原分类 · ${esc(m.names.get(t?.listId))} · ${priority[t?.priority]} · ${t?.estimateMinutes||0} 分钟。移动清单将包含子任务，仅更改当前实例。</small>`
  html+=`<div class="ta-grid">${field('estimateMinutes','预计分钟',x.estimateMinutes,'number','min="0" max="525600"')}
    ${op==='estimate'?'':`<label>优先级<select data-key="priority">${options(priority,x.priority)}</select></label>`}</div>`
  if (edit) html+=`<div class="ta-grid">${field('startDate','开始日期',x.startDate,'date')}${field('startTime','开始时刻',x.startTime,'time')}
    ${field('dueDate','截止日期',x.dueDate,'date')}${field('dueTime','截止时刻',x.dueTime,'time')}</div>`
  if (op==='parse') html+=`<div class="ta-grid"><label>重复<select data-key="repeat">${options(repeat,x.repeat)}</select></label>
    ${field('reminder','截止前提醒 · 分',x.reminder,'number','min="0" max="525600" placeholder="不提醒"')}</div>`
  if (catalog) html+=`<label>清单<select data-key="listId">${options(Object.fromEntries(m.lists.filter(l=>!l.archivedAt).map(l=>[l.id,l.name])),x.listId||1)}</select></label>
    ${m.tagList.length?`<details><summary>标签 · ${esc((x.tagIds||[]).map(id=>m.tags.get(id)).join('、')||'无')}</summary><div class="ta-actions">${m.tagList.map(t=>`<label class="ta-inline"><input type="checkbox" name="tag" value="${t.id}" ${check(x.tagIds?.includes(t.id))}>${esc(t.name)}</label>`).join('')}</div></details>`:''}`
  return html
}

export function renderItems(items,op,m) {
  return items.map((x,i)=>{
    const blocked = op==='plan' && x.warning
    return `<article data-index="${i}"><div class="ta-actions">
      <label class="ta-inline"><input type="checkbox" name="accept" ${blocked?'disabled':op==='review'?'':'checked'}>${esc(x.id?x.title:'建议 '+(i+1))}</label>
      ${op==='split'?'<button data-do="up">上移</button><button data-do="down">下移</button>':''}
      <button data-do="remove">移除</button></div>
      ${x.reason?'<p>'+esc(x.reason)+'</p>':''}${x.warning?'<strong>'+esc(x.warning)+'</strong>':''}
      ${fields(x,op,m)}</article>`
  }).join('')
}

export function readItem(row,items) {
  const x = {...items[+row.dataset.index]}
  for (const el of row.querySelectorAll('[data-key]')) {
    const k = el.dataset.key
    x[k] = k==='reminder'&&!el.value ? null :
      ['listId','priority','estimateMinutes','reminder'].includes(k) ? Number(el.value) : el.value
  }
  if (row.querySelector('[name=tag]')) x.tagIds = [...row.querySelectorAll('[name=tag]:checked')].map(t=>+t.value)
  if (row.querySelector('[data-duration]')) {
    x.dueDate = x.startDate
    const mins = v=>+v.slice(0,2)*60 + +v.slice(3)
    x.estimateMinutes = Math.max(0,mins(x.dueTime)-mins(x.startTime))
  }
  return x
}
