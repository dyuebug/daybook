// 下载内容只从明确选择的字段构建，不透传 API 元数据。
function pick(row,keys) {
  return Object.fromEntries(keys.filter(key=>Object.hasOwn(row,key)).map(key=>[key,row[key]]))
}

const rates=['planned','done','rate','completion']
function score(row) {
  return {...pick(row,rates),settled:pick(row.settled,[...rates,'inProgress','transition'])}
}

export function exportData(out,{events,metric,notes}) {
  const result={
    ...pick(out,['range','from','to','timezone','completionDelta']),
    summary:score(out.summary),
    items:out.items.map(h=>({...pick(h,['id','name','category','unit','archived']),...score(h)})),
    categories:out.categories.map(c=>({name:c.name,...score(c)})),
    days:out.days.map(d=>pick(d,['date','state','recorded',...rates])),
    weekdays:out.weekdays.map((d,i)=>({weekday:i+1,...pick(d,rates)})),
  }
  if (out.previous) {
    result.previous={...pick(out.previous,['from','to']),summary:score(out.previous.summary)}
  }
  const keys=['date','time','at','end','timezone','name','action','amount','unit','secondary','habitId']
  if (notes) keys.push('note')
  if (events) result.events=(out.export.events||[]).map(e=>pick(e,keys))
  if (metric) {
    result.metric=metric
    result.measurements=(out.export.measurements||[]).filter(e=>e.action===metric).map(e=>pick(e,keys))
  }
  return result
}

function cell(value) {
  let text=String(value??'')
  if (typeof value==='string' && /^[\s\u0000-\u001f]*[=+\-@＝＋－＠\t\r\n]/u.test(text)) text="'"+text
  return '"'+text.replaceAll('"','""')+'"'
}

export function exportCSV(data) {
  const {from,to,timezone,previous,completionDelta}=data
  const rows=[['类型','开始日','结束日','时区','名称','习惯ID','分类','计划','达标','达标率(%)','完成度(%)','较上期(百分点)',
    '状态','操作或指标','值','单位','第二值','时分','发生时间(Unix秒)','结束时间(Unix秒)','备注']]
  const add=(type,d,name='',start=from,end=to,delta=null)=>rows.push([type,start,end,timezone,name,d.id,d.category,
    d.planned,d.done,d.rate,d.completion,delta,d.state])
  add('本期',data.summary,'',from,to,completionDelta)
  add('已结算',data.summary.settled)
  if (previous) add('上期',previous.summary,'',previous.from,previous.to)
  for (const h of data.items) add('习惯',h,h.name)
  for (const c of data.categories) add('分类',c,c.name)
  for (const d of data.days) add('每日',d,'',d.date,d.date)
  for (const d of data.weekdays) add('星期',d,'周'+'一二三四五六日'[d.weekday-1])
  for (const [label,entries] of [['手动事件',data.events],['健康测量',data.measurements]]) {
    for (const e of entries||[]) rows.push([label,e.date,e.date,e.timezone,e.name,e.habitId,'','','','','','','',
      e.action,e.amount,e.unit,e.secondary,e.time,e.at,e.end,e.note])
  }
  return rows.map(row=>row.map(cell).join(',')).join('\r\n')+'\r\n'
}
