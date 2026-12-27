import { esc, icon } from '../../shared/ui.js'
import { message } from './store.js'

const units = {day:'每天', weekday:'工作日', week:'每周', month:'每月', year:'每年'}
const days = '一二三四五六日'
const advance = {0:'到期时',5:'提前 5 分钟',10:'提前 10 分钟',15:'提前 15 分钟',30:'提前 30 分钟',60:'提前 1 小时',1440:'提前 1 天'}
const status = {pending:'待提醒',processing:'处理中',sent:'已提醒',failed:'失败',cancelled:'已暂停'}
const options = (choices,selected) => Object.entries(choices).map(([k,v]) =>
  '<option value="'+k+'"'+(String(selected) === k ? ' selected' : '')+'>'+v+'</option>').join('')
const dateLimits = 'min="1900-01-01" max="9998-12-31"'
const weekdays = r => (r.weekdays || []).map(n => days[n-1]).join('、')
const baseDate = t => t.dueDate || t.startDate

function summary(r) {
  let text = r.interval > 1 ? '每 '+r.interval+' '+units[r.unit].slice(-1) : units[r.unit]
  if (r.unit === 'week' && weekdays(r)) text += ' '+weekdays(r)
  if (r.unit === 'month' && r.monthDay) text += ' '+r.monthDay+' 日'
  if (r.mode === 'completion') text += ' · 完成后'
  if (r.until) text += ' · 至 '+r.until
  if (r.count) text += ' · 共 '+r.count+' 次'
  return text
}

function repeatFields(t,info) {
  const r = info.rule || {}
  const existing = info.rule && info.index ? '<p>第 '+info.index+' 次 · '+esc(summary(r))+'</p>' : ''
  if (info.skipped || t.status === 'done' || !info.current) {
    const remove = info.nextId ? '<button type="button" data-plan="deleteFuture">删除后续未完成实例</button>' : ''
    const note = info.skipped ? '本次已恢复，完成或取消完成不会改变后续任务。' : '历史记录保留。'
    return existing+'<p>'+note+'要修改重复规则，请打开当前未完成的实例。</p>'+remove
  }
  if (!baseDate(t)) return '<p>请先在任务详情设置开始或截止日期。</p>'+(info.active ? stopButton() : '')
  const unit = r.unit || 'day'
  const day = new Date(baseDate(t)+'T12:00:00Z').getUTCDay() || 7
  const checked = r.weekdays?.length ? r.weekdays : [day]
  const week = [...days].map((label,i) => '<label><input type="checkbox" name="weekdays" value="'+(i+1)+'" '+
    (checked.includes(i+1) ? 'checked' : '')+'><span>'+label+'</span></label>').join('')
  const end = r.until ? 'until' : r.count ? 'count' : 'never'
  return existing+
    '<label>重复频率<select name="unit">'+options(units,unit)+'</select></label>'+
    '<label data-when="interval">每隔<input type="number" inputmode="numeric" name="interval" required min="1" max="999" value="'+(r.interval || 1)+'"><span></span></label>'+
    '<div data-when="week" role="group" aria-label="每周重复日">'+week+'</div>'+
    '<label data-when="month">每月日期<input type="number" inputmode="numeric" name="monthDay" required min="1" max="31" value="'+(r.monthDay || +baseDate(t).slice(-2))+'">日</label>'+
    '<p data-when="clamp">若当月无此日期，取月末。后续仍按原定日期。</p>'+
    '<p data-when="weekday">周一至周五，未按节假日调休。</p>'+
    '<label>计算方式<select name="mode">'+options({plan:'按原计划',completion:'按实际完成时间'},r.mode || 'plan')+'</select></label>'+
    '<label>结束条件<select name="end">'+options({never:'永不结束',until:'指定结束日期',count:'指定总次数'},end)+'</select></label>'+
    '<label data-when="until">结束日期<input type="date" name="until" required max="9998-12-31" min="'+esc(baseDate(t))+'" value="'+esc(r.until || baseDate(t))+'"></label>'+
    '<label data-when="count">总次数<input type="number" inputmode="numeric" name="count" required min="1" max="99999" value="'+(r.count || 5)+'">次</label>'+
    '<p>从本次起生效，包含本次。'+(info.active ? '重新保存将以当前任务内容和日期为模板，重新计数。' : '')+'</p>'+
    '<button type="submit" class="primary">保存重复规则</button>'+
    (info.active ? '<div class="ts-actions"><button type="button" data-plan="skip">跳过本次</button>'+
      '<button type="button" data-plan="delete">删除本次</button>'+stopButton()+'</div>' : '')
}

function stopButton() {
  return '<button type="button" data-plan="stop">停止重复</button>'
}

function readRule(form) {
  const fields = form.elements
  const unit = fields.unit.value
  const selected = [...form.querySelectorAll('[name=weekdays]:checked')].map(el => +el.value)
  if (unit === 'week' && !selected.length) return null
  return {
    unit, mode:fields.mode.value, interval:unit === 'weekday' ? 1 : +fields.interval.value,
    weekdays:unit === 'week' ? selected : [], monthDay:unit === 'month' ? +fields.monthDay.value : 0,
    until:fields.end.value === 'until' ? fields.until.value : '', count:fields.end.value === 'count' ? +fields.count.value : 0,
  }
}

function describe(item) {
  if (item.snoozed && item.state === 'pending') return '延后至 '+item.date+' '+item.time
  if (item.kind === 'relative') return advance[item.minutes] || '提前 '+item.minutes+' 分钟'
  return item.date+' '+item.time
}

function alertLine(item) {
  const date = item.kind === 'relative' && !item.snoozed && item.date ? item.date+' '+item.time+' · ' : ''
  const state = item.dismissed ? '已关闭' : status[item.state]
  const later = !item.dismissed && ['sent','failed'].includes(item.state) ?
    '<button type="button" data-plan="snooze">延后 10 分钟</button>' : ''
  return '<div class="ts-alert" data-alert="'+item.id+'"><div><strong>'+esc(describe(item))+'</strong>'+
    '<p>'+esc(date+state+(item.reason ? ' · '+item.reason : ''))+'</p></div>'+later+
    '<button type="button" data-plan="cancel" aria-label="取消提醒 '+esc(describe(item))+'">取消</button></div>'
}

function alertFields(t,info,today) {
  if (t.status === 'done') return '<p>已完成，待触发的提醒已暂停。</p>'
  const choices = t.dueDate ? {...advance,fixed:'自定义时间'} : {fixed:'自定义时间'}
  const items = info.items || []
  const choice = Object.keys(choices).find(k => !items.some(i => i.kind === 'relative' && i.minutes === +k))
  const hint = t.dueDate ? '相对提醒随截止时间调整，全天任务按 23:59 计算。' : '设置截止日期后可添加相对提醒。'
  const current = items.map(alertLine).join('')
  return '<p>'+esc(hint)+(t.repeating ? '相对提醒也用于后续实例。' : '')+'固定提醒保留原时间点，仅用于本次任务。</p>'+
    '<label>提醒时间<select name="minutes">'+options(choices,choice)+'</select></label>'+
    '<div data-when="fixed"><label>日期<input name="date" type="date" required '+dateLimits+' value="'+esc(t.dueDate || today)+'"></label>'+
    '<label>时间<input name="time" type="time" required value="'+esc(t.dueTime || '09:00')+'"></label>'+
    '<p>按个人时区 '+esc(info.timezone || 'Local')+' 设置。</p></div>'+
    '<button type="submit" class="primary">添加提醒</button>'+
    (current ? '<h3>已设置 · '+items.length+'</h3>'+current : '')
}

function updateFields(form) {
  const fields = form.elements
  const unit = fields.unit?.value
  const show = new Set([unit,fields.end?.value,fields.minutes?.value])
  if (unit && unit !== 'weekday') {
    show.add('interval')
    form.querySelector('[data-when=interval] span').textContent = {day:'天',week:'周',month:'月',year:'年'}[unit]
  }
  if (unit === 'month' || unit === 'year') show.add('clamp')
  for (const el of form.querySelectorAll('[data-when]')) {
    el.hidden = !show.has(el.dataset.when)
    for (const input of el.querySelectorAll('input')) input.disabled = el.hidden
  }
}

const prompts = {
  stop:'停止后续重复？本次和已完成的历史记录都会保留。',
  skip:'将本次归档并按规则生成下一次？本次不会记为完成。',
  delete:'将本次移入回收站并按规则生成下一次？',
  deleteFuture:'停止后续重复，并将后续未完成实例移入回收站？其已保存的修改会随任务移入回收站，历史完成记录保留。',
}
const notices = {set:'已保存重复规则',skip:'已跳过本次',stop:'已停止重复',delete:'本次已移入回收站',
  deleteFuture:'已删除后续未完成实例',add:'已添加提醒',cancel:'已取消提醒',snooze:'提醒已延后 10 分钟'}

export function createSchedule(panel,{ selected, signal, store, layer, toast }) {
  const dialog = document.createElement('dialog')
  dialog.id = 'task-schedule-dialog'
  dialog.setAttribute('aria-labelledby','ts-title')
  panel.closest('#tasks').append(dialog)
  const find = selector => dialog.querySelector(selector)
  let key, owner, previous, busy = false, current, loading, editingScope = 'one'
  const requests = new Map()
  function fit() {
    if (!dialog.open) return
    const vv = window.visualViewport
    const height = vv?.height || innerHeight
    dialog.style.maxHeight = Math.max(72,height-12)+'px'
    dialog.style.top = (vv?.offsetTop || 0)+'px'
    dialog.style.bottom = Math.max(0,innerHeight-height-(vv?.offsetTop || 0))+'px'
    if (dialog.contains(document.activeElement)) document.activeElement.scrollIntoView({block:'nearest'})
  }
  window.visualViewport?.addEventListener('resize',fit,{signal})
  window.visualViewport?.addEventListener('scroll',fit,{signal})
  // 从宽屏切换成抽屉布局时，先由 layers 建好详情层，再为已打开的设置补上返回记录。
  layer.navMode.addEventListener('change', () => {
    if (dialog.open) layer.filterOpen(layer.navMode.matches)
  },{signal})

  // 同一任务版本只保留正在进行的读取。打开时重新读取，防止调度器更新状态后仍展示旧提醒。
  function read(t,kind) {
    const token = [store.model.instance,t.id,t.version,kind].join(':')
    if (!requests.has(token)) {
      const req = store.request('/'+t.id+'/'+kind).finally(() => requests.delete(token))
      requests.set(token,req)
    }
    return requests.get(token)
  }

  function paint(t,reset = false) {
    const scope = panel.querySelector('#task-scope-line')
    scope.hidden = !t.repeating || t.status === 'done'
    if (owner !== t.id || reset || !t.repeating) editingScope = scope.querySelector('select').value = 'one'
    const next = [store.model.instance,t.id,t.version,t.alertCount,t.seriesId,t.status,t.repeating].join(':')
    if (key === next && !reset) return
    key = next
    owner = t.id
    for (const kind of ['repeat','alerts']) {
      const repeat = kind === 'repeat'
      const button = panel.querySelector('#task-'+kind)
      const label = button.querySelector('span')
      const exists = repeat ? t.seriesId : t.alertCount
      button.disabled = t.status === 'done' && (!repeat || !t.seriesId)
      label.textContent = repeat ? (exists ? '系列任务' : '不重复') :
        (t.status === 'done' ? '已暂停' : exists ? t.alertCount+' 个提醒' : '添加提醒')
      if (!exists || button.disabled) continue
      read(t,kind).then(result => {
        if (key !== next || !button.isConnected || result.version !== t.version ||
            result.instance !== store.model.instance) return
        if (repeat && result.rule) {
          label.textContent = (result.active ? '' : result.skipped ? '已恢复 · ' : result.current ? '已结束 · ' : '历史 · ')+summary(result.rule)
        } else if (!repeat && result.items?.length) {
          const items = result.items.filter(item => !item.dismissed && item.state !== 'cancelled')
          if (items.length) label.textContent = describe(items[0])+(items.length>1 ? ' 等 '+items.length+' 个' : '')
        }
      }).catch(() => { if (key === next) label.textContent = '读取失败，点击重试' })
    }
  }

  function error(text) {
    const output = find('output')
    output.textContent = text
    output.scrollIntoView({block:'nearest'})
  }

  async function load(t,kind) {
    const token = loading = {}
    const form = find('form')
    form.innerHTML = '<p role="status">正在读取…</p>'
    try {
      await store.model.drafts.flush(t.id)
      if (signal.aborted || token !== loading || selected()?.id !== t.id || !dialog.open) return
      const task = selected()
      const data = await read(task,kind)
      if (signal.aborted || token !== loading || !dialog.open) return
      if (task.id !== selected()?.id || data.version !== selected()?.version ||
          data.instance !== store.model.instance) {
        throw Object.assign(new Error('任务已更新，请关闭面板并刷新后重试'),{status:409})
      }
      current = {id:task.id, kind, data}
      form.innerHTML = kind === 'repeat' ? repeatFields(task,data) : alertFields(task,data,store.model.today)
      updateFields(form)
      fit()
    } catch (err) {
      if (!dialog.open || token !== loading || signal.aborted) return
      error(message(err))
      form.innerHTML = '<button type="button" data-retry>重试</button>'
      find('[data-retry]').onclick = () => { find('output').textContent = ''; load(t,kind) }
    }
  }

  function open(button,kind) {
    const t = selected()
    if (dialog.open || busy || !t) return
    previous = button
    current = null
    dialog.innerHTML = '<div class="ts-head"><h2 id="ts-title">'+(kind === 'repeat' ? '重复规则' : '站内提醒')+
      '</h2><button type="button" class="tk-icon" data-close aria-label="关闭设置">'+icon('x')+'</button></div>'+
      '<form></form><output role="alert"></output>'
    dialog.showModal()
    layer.filterOpen(true)
    fit()
    load(t,kind)
  }

  async function save(action,fields = {}) {
    if (!current || busy) return
    const {id,kind,data} = current
    if (prompts[action] && !confirm(prompts[action])) return
    busy = true
    dialog.querySelector('form').inert = true
    find('output').textContent = '正在保存…'
    try {
      await store.schedule(id,kind,{action,version:data.version,...fields})
      if (signal.aborted) return
      if (action === 'snooze' && selected()?.id === id && panel.querySelector('#task-repeat')) {
        key = null
        paint(selected())
      }
      dialog.close()
      toast(store.model.error ? notices[action]+'，刷新失败，请重新加载' : notices[action])
    } catch (err) {
      if (!signal.aborted) error(message(err))
    } finally {
      busy = false
      dialog.querySelector('form').inert = false
    }
  }

  // 默认只改当前实例，切换范围之前先排空旧草稿，避免一次自动保存混合两个范围。
  panel.addEventListener('change', async e => {
    const input = e.target
    if (input.id !== 'task-repeat-scope') return
    const id = owner, next = input.value
    input.value = editingScope
    input.disabled = true
    try {
      await store.model.drafts.flush(id)
      if (input.isConnected && selected()?.id === id && selected().repeating &&
          store.model.drafts.state(id).status === 'saved') editingScope = input.value = next
    } catch (err) {
      if (!signal.aborted) toast(message(err))
    } finally { input.disabled = false }
  },{signal})
  panel.addEventListener('click', e => {
    const button = e.target.closest('#task-repeat,#task-alerts')
    if (button) open(button,button.id === 'task-repeat' ? 'repeat' : 'alerts')
  }, {signal})
  dialog.addEventListener('change', () => updateFields(find('form')))
  dialog.addEventListener('submit', e => {
    e.preventDefault()
    if (!current || busy) return
    const form = e.target
    if (current.kind === 'repeat') {
      if (!form.elements.unit) return
      const rule = readRule(form)
      if (!rule) return error('请至少选择一个星期几')
      return save('set',{rule})
    }
    const fields = form.elements
    if (!fields.minutes) return
    return save('add',fields.minutes.value === 'fixed'
      ? {kind:'fixed',date:fields.date.value,time:fields.time.value}
      : {kind:'relative',minutes:+fields.minutes.value})
  })
  dialog.addEventListener('click',e => {
    if (busy) return
    const button = e.target.closest('button')
    if (button?.hasAttribute('data-close')) return dialog.close()
    const action = button?.dataset.plan
    if (!action || !current) return
    const {data} = current
    if (action === 'deleteFuture') return save(action,{nextId:data.nextId,nextVersion:data.nextVersion})
    const row = button.closest('[data-alert]')
    if (!row) return save(action)
    const item = data.items.find(x => x.id === +row.dataset.alert)
    if (item) save(action,{alertId:item.id,revision:item.revision,...(action === 'snooze' ? {minutes:10} : {})})
  })
  dialog.addEventListener('cancel', e => { if (busy) e.preventDefault() })
  dialog.addEventListener('close', () => {
    // close 事件异步派发，快速重开后不能清空新面板的请求、焦点和历史项。
    if (dialog.open) return
    if (busy && !signal.aborted && location.hash === '#task') {
      dialog.showModal()
      layer.filterOpen(true)
      fit()
      return
    }
    current = loading = null
    layer.filterOpen(false)
    if (previous?.isConnected) previous.focus({preventScroll:true})
  })
  signal.addEventListener('abort',() => dialog.close())
  return {
    paint,
    scope:id => id === owner && selected()?.id === id && selected()?.repeating ? editingScope : 'one',
  }
}
