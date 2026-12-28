import { api } from '../../shared/api.js'
import { add } from '../../shared/dates.js'
import { esc } from '../../shared/ui.js'
import { moodOptions, moodRecord } from '../../shared/mood.js'

// 测量查询沿用任务请求的超时和页面切换取消语义。
export async function healthRequest(path,body,signal) {
  const ctl = new AbortController()
  const abort = () => ctl.abort()
  if (signal.aborted) throw new DOMException('已取消','AbortError')
  signal.addEventListener('abort',abort,{once:true})
  const timer = setTimeout(abort,15000)
  try {
    return await api(path,body,undefined,ctl.signal)
  } finally {
    signal.removeEventListener('abort',abort)
    clearTimeout(timer)
  }
}

const packed = value => esc(JSON.stringify(value))

export async function measurements(data, metric, signal, h = null) {
  const { instance, date } = data
  const link = h && data.home.cards[h.id]?.link
  if (h && (link?.metric !== metric || !h.id || !h.version)) throw Error('习惯关联已变化，请重新加载')
  const source = ['distance', 'kcal'].includes(metric) ? 'sport' : metric
  const items = []
  let page
  do {
    const query = new URLSearchParams({ instance, metric, from: date, to: date, offset: items.length })
    page = await healthRequest('health?' + query, undefined, signal)
    if (page.instance !== instance || (page.more && !page.items.length))
      throw Error('健康记录已变化，请重新加载')
    items.push(...page.items)
  } while (page.more)
  const definition = page.metrics.find(m => m.code === source)
  if (!definition || source === 'med') throw Error('该指标需在健康页面管理')
  const config = {
    metric, definition, mood: metric===page.moodMetric, date, today: page.today, timezone: page.timezone,
    clock: date === page.today ? page.clock || data.home.clock : '',
    habit: h && { id: h.id, version: h.version },
    water: link?.mode === 'sum' ? h.day.step || h.step || 250 : 250,
  }
  return `<div class="th-measure" data-config="${packed(config)}">
    <div class="th-measure-editor">${editor(config)}</div>
    <strong>${esc(date)} · ${items.length ? items.length + ' 条记录' : '暂无记录'}</strong>
    <div class="th-measure-list">${items.map(recordRow).join('')}</div>
  </div>`
}

function recordRow(r) {
  const value = r.secondary == null ? r.amount : r.amount + ' / ' + r.secondary
  const text = [r.time || '时间未知', r.distance && r.distance + ' km', r.kcal && r.kcal + ' kcal', r.title, r.body]
    .filter(Boolean).join(' · ')
  return `<div class="th-measure-row" data-record="${packed(r)}">
    <div><strong>${esc(value)} ${esc(r.unit)}</strong><small>${esc(text)}</small></div>
    <button type="button" data-measure="edit" data-record-id="${r.id}">编辑</button>
    <button type="button" data-measure="delete" data-record-id="${r.id}" class="th-delete">删除</button>
  </div>`
}

function number(name, label, value, required = true, mode = 'decimal') {
  return `<label>${esc(label)}<input type="number" inputmode="${mode}" enterkeyhint="next" name="${name}" value="${esc(value)}"
    min="0" max="${name === 'distance' ? 100000 : 1000000}" step="any" ${required ? 'required' : ''}></label>`
}

function values({ definition: m, metric, water, mood }, record) {
  if (mood) return moodOptions(record?.amount)
  if (m.code === 'sleep') return '<small>睡眠计入醒来当天，时长按实际起止时间计算。</small>'
  if (m.aggregation === 'pair') return `<div class="th-pair">
    ${number('amount', '收缩压 · ' + m.unit, record?.amount)}
    ${number('secondary', '舒张压 · ' + m.unit, record?.secondary)}</div>`
  const amount = record?.amount ?? (m.code === 'water' ? water : '')
  let fields = number('amount', m.name + ' · ' + m.unit, amount, true, m.code === 'steps' ? 'numeric' : 'decimal')
  if (m.code === 'sport') fields += `<div class="th-pair">
    ${number('distance', '距离 · km', record?.distance || '', !record && metric === 'distance')}
    ${number('kcal', '消耗 · kcal', record?.kcal || '', !record && metric === 'kcal')}</div>`
  return fields
}

// Local 指服务端本地时区。先核对醒来时间，避免异地设备按自己的时区改写起点。
export function sleepTimes(record) {
  const { timezone, measuredAt, endAt } = record
  try {
    const format = new Intl.DateTimeFormat('sv-SE', {
      timeZone: timezone === 'Local' ? undefined : timezone, hourCycle: 'h23',
      year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
    })
    const local = instant => {
      const p = Object.fromEntries(format.formatToParts(new Date(instant)).map(v => [v.type, v.value]))
      return [p.year + '-' + p.month + '-' + p.day, p.hour + ':' + p.minute]
    }
    const end = local(endAt)
    if (end[0] === record.date && end[1] === record.time) return { start: local(measuredAt), end }
  } catch { /* 设备可能缺少原时区数据。 */ }
  const utc = instant => new Date(instant).toISOString().slice(0, 16).split('T')
  return { start: utc(measuredAt), end: utc(endAt), locked: true }
}

// 健康历史已取得原件，复用同一表单和写入参数，保留原件版本。
export function measurementFields(data,record) {
  const source = ['distance','kcal'].includes(data.metric) ? 'sport' : data.metric
  const definition = data.metrics.find(m=>m.code===source)
  const config = {metric:data.metric,definition,mood:data.metric===data.moodMetric,date:record?.date||data.today,
    today:data.today,clock:data.clock,timezone:data.timezone,water:250}
  return `<div class="th-measure" data-config="${packed(config)}">
    <div class="th-measure-editor">${editor(config,record,true)}</div>
    ${record?'<span hidden data-editing data-record="'+packed(record)+'"></span>':''}
  </div>`
}

function editor(config, record, single=false) {
  const { date, today, clock, definition, habit, timezone } = config
  const sleep = definition.code === 'sleep'
  const times = sleep && record && sleepTimes(record)
  function when(label, day, time, end = false) {
    const fixed = times?.locked || !record && habit && (!sleep || end)
    return `<div class="th-pair th-dates">
      <label>${label}日期<input type="date" name="${end ? 'endDate' : 'date'}" value="${esc(day)}"
        max="${esc(today)}" ${fixed ? 'readonly' : ''} required></label>
      <label>${label}时间<input type="time" name="${end ? 'endTime' : 'time'}" value="${esc(time)}"
        ${times?.locked ? 'readonly' : ''} ${!record || sleep || record.time ? 'required' : ''}></label></div>`
  }
  const timestamps = sleep
    ? when('入睡', ...(times?.start || [add(date, -1), ''])) +
      when('醒来', ...(times?.end || [date, '']), true)
    : when('测量', date, record ? record.time : clock)
  const zoneName = zone => zone === 'Local' ? '服务器本地时区' : zone
  const zone = times?.locked ? '原时区不可用，时间以 UTC 只读显示' : record?.timezone && record.timezone !== timezone
    ? `原时区 ${zoneName(record.timezone)}，修改时间后使用 ${zoneName(timezone)}` : zoneName(timezone)
  return `<div class="th-line"><strong>${single?'测量时区':record ? '编辑记录' : '新增记录'}</strong>
    ${record && !single ? '<button type="button" data-measure="cancel">取消编辑</button>' : ''}
    <small>${esc(zone)}</small></div>
    ${definition.code==='sport' ? '<label>运动项目<input name="title" maxlength="120" placeholder="例如，跑步" value="'+esc(record?.title)+'"></label>':''}
    ${values(config, record)}${timestamps}
    <label>备注（选填）<textarea name="body" rows="2">\n${esc(record?.body)}</textarea></label>`
}

export function measurementDirty(root) {
  return [...root.querySelectorAll('input,textarea')].some(e =>
    e.type==='radio' ? e.checked!==e.defaultChecked : e.value!==e.defaultValue)
}

export function measurementAction(f, el) {
  const form = f.elements ? f : f.body.form
  const root = form.querySelector('.th-measure')
  const action = el.dataset.measure
  const row = el.closest('.th-measure-row')
  const record = row && JSON.parse(row.dataset.record)
  if (action === 'delete') return { action, id: record.id, version: record.version }
  const fields = root.querySelector('.th-measure-editor')
  if (measurementDirty(fields) &&
      !confirm('放弃未保存的测量修改？')) return null
  root.querySelector('[data-editing]')?.removeAttribute('data-editing')
  if (action === 'edit') row.setAttribute('data-editing', '')
  fields.innerHTML = editor(JSON.parse(root.dataset.config), record)
  const focus = fields.querySelector(':checked') || fields.querySelector('input')
  focus.focus({ preventScroll: true })
  fields.scrollIntoView({ block: 'start' })
  return null
}

export function measurementBody(f) {
  const fields = f.elements || f
  const root = fields.body.form.querySelector('.th-measure')
  const { definition: m, habit, mood, today } = JSON.parse(root.dataset.config)
  const row = root.querySelector('[data-editing]')
  const old = row && JSON.parse(row.dataset.record)
  const body = { action: old ? 'update' : 'create', metric: m.code, body: fields.body.value }
  if (old) {
    Object.assign(body, { id: old.id, version: old.version, title: old.title, tag: old.tag })
    if (fields.body.value === fields.body.defaultValue) body.body = old.body
  } else if (habit) {
    Object.assign(body, { habitId: habit.id, habitVersion: habit.version })
  }
  if (fields.title) body.title = fields.title.value.trim()
  // 仅改数值或备注时，让服务端保留原时区、秒值和旧记录的未知时分。
  const times = m.code === 'sleep' ? ['date', 'time', 'endDate', 'endTime'] : ['date', 'time']
  if (!old || times.some(key => fields[key].value !== fields[key].defaultValue)) {
    for (const key of times) {
      if (!fields[key].value) throw Error('请填写完整的日期与时间')
      body[key] = fields[key].value
    }
  }
  for (const key of ['amount', 'secondary', 'distance', 'kcal']) {
    const input = fields[key]
    if (!input) continue
    const value = Number(input.value)
    if (mood && key==='amount') {
      if (!Number.isInteger(value) || value<1 || value>5) throw Error('请选择心情')
      body.amount = value
      continue
    }
    if (!input.validity.valid || !Number.isFinite(value)) throw Error('请检查测量数值')
    if (!value && input.required && (m.aggregation !== 'sum' || ['sport', 'water'].includes(m.code)))
      throw Error('测量值必须大于零')
    if (m.code === 'steps' && !Number.isInteger(value)) throw Error('步数应为整数')
    body[key] = value
  }
  // 快选按秒落盘。同一分钟内从表单继续记录，也按实际提交先后排列。
  if (mood && !old && body.date===today && fields.date.value===fields.date.defaultValue &&
      fields.time.value===fields.time.defaultValue) {
    delete body.time
    Object.assign(body,moodRecord(m.code,body.amount))
  }
  return body
}
