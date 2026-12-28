import { esc } from '../../shared/ui.js'
import { add, date } from '../../shared/dates.js'
import { lastDay } from './calendar-time.js'
import { healthRequest } from './habit-measurements.js'

const modes = {sum:'按当日总量累计',exists:'有测量即打卡'}
const later = (a,b) => a>b?a:b
const earlier = (a,b) => a<b?a:b
const limited = goal => ['limit','quit'].includes(goal.recordType)

function goalAt(data,h,day) {
  const versions = data.goalVersions || []
  return versions.filter(v=>v.effective<=day).at(-1)?.goal || h.goal
}

function bounds(data,h,current) {
  const min = current ? later(data.today,current.validFrom) : later(h.startDate,data.links?.at(-1)?.validUntil || '')
  const max = current ? lastDay : h.endDate || lastDay
  let start = later(add(data.today,1),min)
  if (goalAt(data,h,start).kind==='weekly' && start!==h.startDate) {
    start = add(start,(8-date(start).getUTCDay())%7)
  }
  return {min,max,start:earlier(start,max)}
}

function history(data,metrics) {
  if (!data.links?.length) return ''
  return '<div class="hl-history"><strong>关联记录</strong>'+data.links.map(l=>{
    const name = metrics.find(m=>m.code===l.metric)?.name || l.metric
    const state = l.validFrom>data.today?'待生效':!l.validUntil?'生效中':l.validUntil>data.today?'待解除':'已结束'
    const end = l.validUntil ? ' 至 '+add(l.validUntil,-1) : ' 起'
    return `<div><strong>${esc(name)} · ${modes[l.mode]}</strong><span>${state}</span>
      <small>${l.validFrom}${end}</small></div>`
  }).join('')+'</div>'
}

export async function prepareLinks(data,h,signal) {
  const page = await healthRequest('health?'+new URLSearchParams({instance:data.instance,from:data.date,to:data.date}),undefined,signal)
  if (page.instance!==data.instance || page.today!==data.today)
    throw Object.assign(new Error('数据或日期已变化，请重新读取习惯'),{status:409})
  const metrics = page.metrics.filter(m=>m.aggregation!=='med')
  const current = data.links?.find(l=>!l.validUntil)
  const {min,max,start} = bounds(data,h,current)
  const choices = metrics.map(m=>`<option value="${esc(m.code)}">${esc(m.name)} · ${esc(m.unit)}${m.hidden?'（已隐藏）':''}</option>`).join('')
  const selects = current?'':`<label>健康指标<select name="metric" required>
      <option value="">选择健康指标</option>${choices}</select></label>
    <label>联动方式<select name="mode" required>
      <option value="sum">${modes.sum}</option><option value="exists">${modes.exists}</option>
      <option value="" disabled hidden>暂无可用方式</option>
    </select></label>`
  const label = current?'解除日期':'生效日期'
  const fields = `<div class="hl-config"><div><strong>${esc(h.name)}</strong>
    <small class="hl-goal"></small></div>
    ${selects}
    <label>${label}<input type="date" name="validFrom" value="${start}" min="${min}" max="${max}" required></label>
    <small class="hl-preview" aria-live="polite"></small>
    ${history(data,metrics)}</div>`
  return {fields,metrics,current,min,max}
}

// 预览只解释关联规则。提交时由服务端按生效区间核对所有目标版本与手动事件。
export function previewLinks(form,data,h,config,changed) {
  const {current,metrics,min,max} = config
  const {validFrom,metric,mode} = form.elements
  const day = validFrom.value
  let error = ''
  if (max<min) error='关联记录已覆盖习惯周期。请先检查习惯起止日期。'
  else if (!day || day<min || day>max) error='请选择有效日期，最早可选 '+min
  const g = goalAt(data,h,day)
  const period = g.kind==='weekly'?'每周':'计划日'
  form.querySelector('.hl-goal').textContent = period+'目标 · '+g.target+(g.unit || '次')
  if (!error && g.kind==='weekly' && day!==h.startDate && date(day).getUTCDay()!==1)
    error='每周目标请从周一切换关联。'
  let text
  if (current) {
    text = day===current.validFrom ? '取消本次关联，保留原始健康记录。' :
      '从 '+day+' 起恢复手动打卡。此前关联和所有健康记录均保留。'
    if (day===data.date && h.day.recorded) error='所选日已有打卡，请选择更晚的日期解除。'
  } else {
    const m = metrics.find(item=>item.code===metric.value)
    const sum = m && ['sum','sleep'].includes(m.aggregation) && g.kind!=='weekly' && g.recordType!=='boolean' &&
      m.unit.toLowerCase()===(g.unit||'').toLowerCase()
    const exists = g.kind==='weekly' || g.target===1
    mode.options[0].disabled = !sum
    mode.options[1].disabled = !exists
    mode.options[2].textContent = m?'暂无可用方式':'请先选择健康指标'
    if (changed==='metric' || mode.selectedOptions[0]?.disabled || !mode.value) mode.value = sum?'sum':exists?'exists':''
    mode.disabled = !m
    if (!error && limited(g)) error='限制和戒除目标需要本人确认，请使用手动打卡。'
    if (!error && m && !sum && !exists)
      error='该指标与当前目标不匹配。累计时请使用相同单位，测量打卡请设置每日一次。'
    if (!error && data.events?.length && data.date>=day)
      error='所选范围包含 '+data.date+' 的手动记录，请选择更晚的生效日期。'
    const rule = !m?'累计按同单位计算。称重或测压可选择有测量即打卡。':
      mode.value==='sum'?'当日按测量总量累计，两个入口共用同一笔记录。':'每天只计一次，保留每笔测量。'
    text = rule+'\n'+day+' 起'+(day<=data.today?'纳入已有测量，':'')+'关联期间不再手动打卡。'
  }
  const preview = form.querySelector('.hl-preview')
  preview.textContent = error || text
  preview.classList.toggle('hl-warning',!!error)
  const submit = form.querySelector('.primary')
  submit.textContent = current?'解除关联':'关联指标'
  submit.disabled = !!error || (!current && !metric.value)
}

export function linkRequest(form,config) {
  const {validFrom,metric,mode} = form.elements
  if (config.current) {
    if (!confirm('确认从 '+validFrom.value+' 起解除关联？此前生效的日期和原始健康记录将保留。')) return
    return {action:'unlink',values:{validFrom:validFrom.value}}
  }
  return {action:'link',values:{validFrom:validFrom.value,metric:metric.value,mode:mode.value}}
}
