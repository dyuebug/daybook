import { api } from '../../shared/api.js'
import { openRelated } from '../links/entries.js'
import { add, diff } from '../../shared/dates.js'
import { check, field } from '../../shared/forms.js'
import { esc, icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { firstDay, lastDay, minute, slot } from '../tasks/calendar-time.js'
import { requestId } from '../tasks/drafts.js'
import { describeRule, displayDay, readRule, ruleFields, scopedEvent, showRule, wallOffsets } from './editor-rule.js'

const button = (action, text, cls = 'line', glyph = '') =>
  `<button type="button" class="${cls}" data-editor="${action}">${glyph ? icon(glyph, 16) : ''}${text}</button>`
const description = '<label>说明<textarea name="description" rows="3"></textarea></label>'
const identity = ({ id, version }) => id ? { id, version } : {}
const dateLimits = `required min="${firstDay}" max="${lastDay}"`
const dot = color => /^#[0-9a-f]{6}$/i.test(color) ? `<i style="background:${color}"></i>` : ''
const lastDate = event => event.allDay ? add(event.endDate, -1) : event.endDate
const auditTime = seconds => new Date(seconds * 1000).toLocaleString('zh-CN')
const scopes = { one: '仅本次', following: '本次及后续', series: '整个系列' }

async function request(path, body, controller) {
  const timeout = setTimeout(() => controller.abort(), 20000)
  try {
    return await api('calendar/' + path, body, undefined, controller.signal)
  } catch (error) {
    if (controller.signal.aborted) throw new Error('请求超时，请重试。')
    throw error
  } finally {
    clearTimeout(timeout)
  }
}

function overlapNotice({ conflicts, checkedUntil, limited, zone, preservedExceptions, reminderTimes }) {
  const rows = conflicts.map(({ title, start, end }) => {
    const span = end.length === 10 ? start + ' 至 ' + add(end, -1) + ' · 全天' : start + ' 至 ' + end
    return '<li>' + esc(title) + '<br><small>' + esc(span) + '</small></li>'
  })
  return '<strong>' + (rows.length ? '以下日程有时间冲突' : limited ? '时间冲突检查范围有限' : '请确认日程提醒') + '</strong>' +
    (reminderTimes?.length ? '<p>提案首个有效实例的提醒时间（含时差）<br>' + reminderTimes.map(esc).join('<br>') +
      '<br>改期后的未来触发点可能再次提醒。</p>' : '') +
    (rows.length ? '<p>显示时区 · ' + esc(zone === 'Local' ? '服务器本地时间' : zone) + '</p><ul>' + rows.join('') + '</ul>' : '') +
    (limited ? '<p>检查至 ' + esc(checkedUntil) + '，最多展示 20 项。其他时间仍可能冲突。</p>' : '') +
    (preservedExceptions ? '<p>保留 ' + esc(preservedExceptions) + ' 个已有例外。</p>' : '') +
    '<div class="actions">' + button('revise', '返回编辑') + button('proceed', '仍然保存', 'primary') + '</div>'
}

function when(event) {
  const end = lastDate(event)
  if (event.allDay) return event.startDate + (end === event.startDate ? '' : ' 至 ' + end) + ' · 全天'
  return `${event.startDate} ${event.startTime} 至 ${end === event.startDate ? '' : end + ' '}${event.endTime} · ${event.timezone}`
}

function eventFields(model, event, deviceZone) {
  const { prefs, calendars, zone } = model
  const { startDate, allDay, calendarId } = event
  const options = calendars.filter(c => !c.archived).map(c =>
    `<option value="${esc(c.id)}"${c.id === calendarId ? ' selected' : ''}>${esc(c.name)}</option>`)
  const end = slot(startDate, minute(prefs.workStart), prefs.defaultMinutes)
  const zoneName = event.timezone || (zone === 'Local' ? '' : zone)
  return field('title', '标题', event.title, 'text', 'autofocus required maxlength="240" placeholder="添加日程标题"') +
    `<label>日历<select name="calendarId" required>${options.join('')}</select></label>` +
    check('allDay', '全天', allDay) +
    '<div class="cwe-pair">' + field('startDate', '开始日期', startDate, 'date', dateLimits) +
    field('startTime', '开始时间', event.startTime || prefs.workStart, 'time', 'required') + '</div>' +
    '<div class="cwe-pair">' + field('endDate', '结束日期', lastDate(event), 'date', dateLimits) +
    field('endTime', '结束时间', event.endTime || end.endTime, 'time', 'required') + '</div>' +
    '<small data-hint></small><div data-fold="start"></div><div data-fold="end"></div>' +
    (event.occurrenceId && event.scope === 'one' ? '' : ruleFields(event)) +
    '<details' + (event.id || (!zoneName && !allDay) ? ' open' : '') + '><summary>更多选项</summary>' +
    '<div data-timezone>' + field('timezone', '日程时区', zoneName, 'text', 'required placeholder="如 Asia/Shanghai 或 UTC"') +
    (!zoneName && deviceZone ? button('deviceZone', '使用设备时区 · ' + esc(deviceZone), 'soft') : '') + '</div>' +
    field('location', '地点', event.location, 'text', 'maxlength="500"') + description +
    check('busy', '标记为忙碌', event.busy) +
    check('custom', '单独设置颜色', !!event.color) +
    field('color', '日程颜色', event.color || calendars.find(c => c.id === calendarId)?.color, 'color') + '</details>'
}

function eventBody(fields, event) {
  const value = name => fields[name].value
  const input = {
    calendarId: value('calendarId'), title: value('title'), location: value('location'),
    description: value('description'), color: fields.custom.checked ? value('color') : '',
    busy: fields.busy.checked, allDay: fields.allDay.checked,
    startDate: value('startDate'), endDate: value('endDate'), rule: readRule(fields),
  }
  if (event.id) Object.assign(input, identity(event), { scope: event.scope, occurrenceId: event.occurrenceId })
  if (input.allDay) input.endDate = add(input.endDate, 1)
  else {
    input.timezone = value('timezone').trim()
    for (const side of ['start', 'end']) {
      const time = side + 'Time', day = side + 'Date', offset = side + 'Offset'
      input[time] = value(time)
      // 回拨时同一钟面时间可对应两个瞬间，只有未改动的端点可沿用原偏移。
      if (fields[offset]) input[offset] = +fields[offset].value
      else if (input.timezone === event.timezone && input[time] === event[time] && input[day] === event[day])
        input[offset] = event[offset]
    }
  }
  return input
}

export function calendarEditor(root, { saved, focus, relations, reminders }) {
  const dialog = document.createElement('dialog')
  dialog.id = 'cw-editor'
  dialog.setAttribute('aria-labelledby', 'cwe-title')
  root.append(dialog)
  const find = selector => dialog.querySelector(selector)
  const lifecycle = new AbortController()
  const { signal } = lifecycle
  const viewport = window.visualViewport
  let session, read, actions, submit, fields, pending, preview, sending, composing, dirty, expired, previousStart, sourceEvent
  const expiredText = '配对已失效，请先复制输入内容再重新配对。'

  function fit() {
    if (!dialog.open) return
    const height = viewport?.height || innerHeight
    const top = viewport?.offsetTop || 0
    dialog.style.maxHeight = Math.max(72, height - 20) + 'px'
    dialog.style.top = top + 'px'
    dialog.style.bottom = Math.max(0, innerHeight - height - top) + 'px'
    if (dialog.contains(document.activeElement)) document.activeElement.scrollIntoView({ block: 'nearest' })
  }

  function close() {
    read?.abort()
    dialog.close()
    dialog.replaceChildren()
    session = fields = actions = submit = pending = preview = read = sourceEvent = null
    dirty = composing = sending = false
  }
  function allowDiscard() {
    if (sending) return false
    if (pending) return confirm('保存结果还未确认。关闭后请先刷新核对，以免重复创建。仍要关闭吗？')
    return !dirty || confirm('放弃尚未保存的修改吗？')
  }
  function leave() {
    if (!dialog.open) return true
    if (!allowDiscard()) return false
    close()
    return true
  }
  function message(text) {
    const output = find('output')
    output.textContent = text
    output.scrollIntoView({ block: 'nearest' })
  }
  function render(title, body, commands = {}, save = null) {
    dirty = composing = false
    submit = save
    actions = commands
    dialog.innerHTML = `<div class="section-title"><h2 id="cwe-title">${title}</h2>
      <button type="button" class="plain" data-editor="close" aria-label="关闭">${icon('x')}</button></div>
      <form><fieldset>${body}${save ? `<div class="actions">
        ${button('close', '取消')}<button class="primary" type="submit">保存</button></div>` : ''}</fieldset>
      <output role="alert"></output><div class="cwe-preview" hidden role="alert"></div>
      <button type="button" hidden class="primary" data-editor="retry">重试原请求</button></form>`
    fields = find('form').elements
    if (!dialog.open) dialog.showModal()
    dialog.scrollTop = 0
    const initial = find('[autofocus]') || find('[data-editor="close"]')
    initial.focus()
    fit()
  }

  async function load(title, path, display) {
    read?.abort()
    const controller = read = new AbortController()
    render(title, '<small>正在读取…</small>')
    try {
      const data = await request(path + '&instance=' + encodeURIComponent(session.instance), undefined, controller)
      if (controller === read && !expired) display(data)
    } catch (error) {
      if (controller !== read || expired) return
      render(title, button('reload', '重新读取'), { reload: () => load(title, path, display) })
      message(error.message === 'PAIR' ? '请重新配对后再试' : error.message)
    }
  }

  function write(path, data) {
    if (sending || pending || preview || expired) return
    const command = { path, body: { ...data, instance: session.instance, requestId: requestId() } }
    if (path === 'events/create' || path === 'events/update') return checkConflicts(command)
    pending = command
    send()
  }
  function reject(error) {
    find('fieldset').disabled = false
    message(error.message === 'PAIR' ? expiredText :
      error.message + (error.status === 409 ? '。请保留输入，重新读取后再操作。' : ''))
  }
  async function checkConflicts(command) {
    preview = command
    const controller = read = new AbortController()
    find('fieldset').disabled = true
    message('正在检查时间冲突…')
    try {
      const visibleCalendarIds = session.calendars.filter(c => !session.hidden.includes(c.id)).map(c => c.id)
      const data = await request('preview', { operation: command.path, command: command.body, visibleCalendarIds }, controller)
      if (preview !== command || expired) return
      if (data.instance !== command.body.instance || !Array.isArray(data.conflicts))
        throw new Error('无法核对冲突，请重新读取。')
      if (!data.conflicts.length && !data.limited && !data.reminderTimes?.length) return resolvePreview(true)
      const notice = find('.cwe-preview')
      notice.innerHTML = overlapNotice(data)
      notice.hidden = false
      message('')
      find('[data-editor="revise"]').focus()
    } catch (error) {
      if (preview !== command || expired) return
      preview = null
      reject(error)
    }
  }
  function resolvePreview(proceed) {
    const command = preview
    preview = null
    const notice = find('.cwe-preview')
    notice.hidden = true
    notice.replaceChildren()
    if (proceed) {
      pending = command
      return send()
    }
    find('fieldset').disabled = false
    session.dropDay = null
    fields.startDate.focus()
  }
  async function send() {
    if (sending || !pending || expired) return
    sending = true
    const { path, body } = pending
    const day = session.dropDay || (body.startDate && body.scope !== 'series' ? displayDay(body, session.zone) : session.day)
    const retry = find('[data-editor="retry"]')
    retry.hidden = true
    find('fieldset').disabled = true
    message('正在保存…')
    let receipt
    try {
      receipt = await request(path, body, read = new AbortController())
      if (!receipt?.id || receipt.instance !== body.instance) throw new Error('无效的保存回执')
    } catch (error) {
      if (signal.aborted) return
      sending = false
      if (expired) return message(expiredText + ' 请重新核对保存结果。')
      if (error.message !== 'PAIR' && (!error.status || error.status >= 500 || error.status === 408)) {
        // 提交可能已成功。禁止修改命令或换号重发，保留原请求等待手动核对。
        retry.hidden = false
        message('未能确认保存结果，请重试原请求。')
        retry.focus()
        return
      }
      pending = null
      return reject(error)
    }
    if (signal.aborted) return
    if (expired) {
      sending = dirty = false
      pending = null
      return message('已保存，配对已失效，请重新配对。')
    }
    const calendarId = path === 'preferences' ? body.defaultCalendarId :
      path.startsWith('calendars/') && !path.endsWith('/archive') ? receipt.id : body.calendarId
    close()
    toast(receipt.refreshRequired ? '请求已处理，将读取最新状态' : path === 'events/delete' ? '已删除日程' : '已保存')
    try { await saved({ day, calendarId }) } catch { toast('已保存，刷新失败，请重新读取') }
  }

  function showFolds() {
    const zone = fields.timezone.value.trim()
    for (const side of ['start', 'end']) {
      const day = side + 'Date', time = side + 'Time', offset = side + 'Offset'
      const block = find('[data-fold="' + side + '"]')
      const key = fields.allDay.checked ? '' : [zone, fields[day].value, fields[time].value].join('|')
      if (block.dataset.key === key) continue
      block.dataset.key = key
      block.replaceChildren()
      if (!key) continue
      const offsets = wallOffsets(zone, fields[day].value, fields[time].value)
      if (offsets.length < 2) continue
      const original = zone === sourceEvent.timezone && fields[day].value === sourceEvent[day] &&
        fields[time].value === sourceEvent[time] && sourceEvent[offset]
      block.innerHTML = '<label>' + (side === 'start' ? '开始' : '结束') + '时间遇到回拨' +
        '<select name="' + offset + '">' + offsets.map((seconds, i) =>
          `<option value="${seconds}"${original === seconds ? ' selected' : ''}>第 ${i + 1} 次（UTC${seconds >= 0 ? '+' : ''}${seconds / 3600}）</option>`
        ).join('') + '</select></label>'
    }
  }
  function showTimes() {
    const allDay = fields.allDay.checked
    for (const input of [fields.startTime, fields.endTime])
      input.parentElement.hidden = input.disabled = allDay
    find('[data-timezone]').hidden = fields.timezone.disabled = allDay
    fields.endDate.max = allDay ? lastDay : add(lastDay, 1)
    fields.color.parentElement.hidden = !fields.custom.checked
    find('[data-hint]').textContent = allDay ? '全天日程包含结束日' :
      '日程时区 · ' + (fields.timezone.value || '请在更多选项中填写时区')
    showFolds()
  }
  function changePeriod(input) {
    const { startDate, endDate, startTime, endTime, allDay } = fields
    if (!startDate.value || !startDate.validity.valid || !endDate.value) return
    if (input === startDate) {
      const span = Math.max(0, diff(endDate.value, previousStart))
      const remaining = diff(endDate.max, startDate.value)
      endDate.value = add(startDate.value, Math.min(span, remaining))
      showRule(fields, previousStart)
      previousStart = startDate.value
    }
    // 恰好在午夜结束时，最后一个有内容的自然日为前一天。
    if (input !== allDay) return
    if (!allDay.checked && !fields.timezone.value) find('details').open = true
    if (allDay.checked && endTime.value === '00:00' && endDate.value > startDate.value)
      endDate.value = add(endDate.value, -1)
    else if (!allDay.checked && (endTime.value === '00:00' ||
      (startDate.value === endDate.value && minute(endTime.value) <= minute(startTime.value))))
      endDate.value = add(endDate.value, 1)
  }
  function editEvent(event, copy = false, dropped = false) {
    if (!session.calendars.some(c => c.id === event.calendarId && !c.archived))
      return message('所属日历已变化，请刷新后再试。')
    const deviceZone = Intl.DateTimeFormat().resolvedOptions().timeZone
    const title = copy ? '复制日程' : event.id ? '编辑日程' : '新建日程'
    render(title + (event.occurrenceId ? ' · ' + scopes[event.scope] : ''), eventFields(session, event, deviceZone), {
      deviceZone: () => {
        fields.timezone.value = deviceZone
        dirty = true
        showTimes()
      },
    }, () => write(event.id ? 'events/update' : 'events/create', eventBody(fields, event)))
    previousStart = event.startDate
    sourceEvent = event
    fields.description.value = event.description || ''
    showRule(fields)
    showTimes()
    if (dropped) {
      dirty = true
      find('form').requestSubmit()
    }
  }
  function chooseScope(event, item, remove, change) {
    const selected = event.occurrence || event
    const apply = scope => {
      if (remove) {
        const target = { ...identity(event), scope }
        if (item.recurring) target.occurrenceId = item.occurrenceId
        const suffix = item.recurring ? '（' + scopes[scope] + '）' : ''
        if (confirm('删除日程「' + selected.title + '」' + suffix + '吗？')) write('events/delete', target)
        return
      }
      try {
        const next = scopedEvent(event, item.occurrenceId, scope, change)
        editEvent(next, false, !!change)
        if (!change && event.hasReminders) message('已设提醒将随改期重算，未来触发点可能再次提醒。')
      } catch (error) {
        message(error.message)
      }
    }
    if (!item.recurring) return apply('one')
    render(remove ? '删除重复日程' : '修改重复日程',
      '<div class="cwe-detail"><strong>' + esc(selected.title) + '</strong><span>' + esc(when(selected)) +
      '</span><small>按原始日期 ' + esc(item.occurrenceId) + ' 确定范围。' +
      (remove ? '删除后无法在这里撤销。' :
        (change ? '选择范围后将检查冲突并保存。' : '') + '修改整个系列以首次日程为准，保留单次例外。') +
      '</small></div><div class="cwe-scopes">' +
      Object.entries(scopes).map(([key, name]) => button(key, name)).join('') + '</div>', {
        one: () => apply('one'), following: () => apply('following'), series: () => apply('series'),
      })
  }
  function detail(event, item, change) {
    const selected = event.occurrence || event
    const calendar = session.calendars.find(c => c.id === selected.calendarId)
    const restricted = event.hasReminders && !session.prefs.canManage
    const canEdit = !restricted && item.capabilities?.edit
    const canDelete = !restricted && item.capabilities?.delete
    const stale = event.version !== item.version
    if (change && !stale && canEdit && (item.capabilities.move || item.capabilities.resize))
      return chooseScope(event, item, false, change)
    render('日程详情', `<div class="cwe-detail"><strong>${esc(selected.title)}</strong>
      <div>${dot(selected.color || calendar?.color)}${esc(calendar?.name || '日历已变化')} · ${selected.busy ? '忙碌' : '空闲'}</div>
      <div>${esc(when(selected))}</div>
      ${item.recurring ? '<small>' + esc(describeRule(event.rule)) + ' · 复制仅取本次</small>' : ''}
      ${selected.location ? '<div>地点 · ' + esc(selected.location) + '</div>' : ''}
      ${selected.description ? '<p>' + esc(selected.description) + '</p>' : ''}
      <small>创建于 ${auditTime(event.createdAt)}<br>修改于 ${auditTime(event.updatedAt)} · 版本 ${event.version}</small></div>
      <div class="cw-day-actions">${item.capabilities?.focus ? button('focus','开始专注','soft','timer') : ''}
        ${session.prefs.canManage ? button('reminders',event.hasReminders?'管理提醒':'设置提醒') : ''}
        ${restricted?'<small>已设外发提醒，仅可在本机修改或删除日程。</small>':''}
        ${button('relations','关联内容','line','link-2')}
        ${button('links','项目与标签','line','tag')}</div>
      <div class="actions">${canDelete ? button('remove', '删除', 'danger', 'trash-2') : ''}
      ${button('copy', '复制', 'line', 'copy')}${canEdit ? button('edit', '编辑', 'primary', 'pencil-line') : ''}</div>`, {
      reminders: () => { close(); reminders({id:item.sourceId,occurrenceId:item.occurrenceId,version:event.version}) },
      links: el => openRelated(el,{kind:'event',instance:session.instance,id:String(item.sourceId),
        occurrenceId:item.occurrenceId,version:event.version},()=>dialog.open && !expired),
      relations: () => {
        const day=session.day
        close()
        relations({id:item.sourceId,occurrenceId:item.occurrenceId,version:event.version},day,selected.title)
      },
      focus: () => {close();focus({id:item.sourceId,occurrenceId:item.occurrenceId,version:event.version})},
      edit: () => canEdit && chooseScope(event, item, false),
      copy: () => editEvent({ ...selected, id: undefined, rule: { frequency: 'none' } }, true),
      remove: () => canDelete && chooseScope(event, item, true),
    })
    if (change && stale) message('日程已变更，本次拖动未保存。请核对最新详情后再操作。')
  }

  function manage() {
    load('管理日历', 'calendars?includeArchived=1', ({ calendars, defaultCalendarId }) => {
      const list = calendars.map(c => `<button type="button" data-editor="calendar" data-id="${esc(c.id)}">
        ${dot(c.color)}<span>${esc(c.name)}</span><small>${c.archived ? '已归档' : c.id === defaultCalendarId ? '默认' : ''}</small>
        ${icon('chevron-right', 16)}</button>`).join('')
      render('管理日历', '<div class="cwe-list">' + list + '</div><div class="cwe-tools">' +
        button('zone', '显示时区') + button('work', '工作时间') + button('create', '新建日历', 'primary', 'plus') + '</div>', {
        zone: editZone, work: editWork,
        create: () => editCalendar({}),
        calendar: el => editCalendar(calendars.find(c => c.id === el.dataset.id), defaultCalendarId),
      })
    })
  }
  function savePreferences(changes) {
    const { version, timezone, workWeek, workStart, workEnd, defaultMinutes, defaultCalendarId } = session.prefs
    write('preferences', { version, timezone, workWeek, workStart, workEnd, defaultMinutes, defaultCalendarId, ...changes })
  }
  function editWork() {
    const p = session.prefs
    render('工作时间', '<small>按日历显示时区计算工作日空档。默认时长用于新建定时日程。</small>' +
      '<div class="cw-weekdays">' + [...'一二三四五六日'].map((label,i) =>
        check('weekday'+i,'周'+label,Boolean(p.workWeek & (1<<i)))).join('') + '</div>' +
      field('workStart','上班',p.workStart,'time','required') +
      field('workEnd','下班',p.workEnd,'time','required') +
      field('defaultMinutes','默认时长（分钟）',p.defaultMinutes,'number','required min="1" max="1440"'), {}, () => {
      let workWeek = 0
      for (let i=0;i<7;i++) if (fields['weekday'+i].checked) workWeek |= 1<<i
      const workStart = fields.workStart.value, workEnd = fields.workEnd.value
      if (!workWeek || workEnd<=workStart) return message('请至少选一个工作日，下班时间须晚于上班时间。')
      savePreferences({workWeek,workStart,workEnd,defaultMinutes:Number(fields.defaultMinutes.value)})
    })
  }
  function editZone() {
    const deviceZone = Intl.DateTimeFormat().resolvedOptions().timeZone
    render('日历显示时区', field('timezone', '时区名称', session.prefs.timezone, 'text',
      'required autofocus maxlength="128" placeholder="如 Asia/Shanghai 或 UTC"') +
      '<small>将应用于所有入口，已有日程的时刻不变。Local 跟随服务器，选择明确时区可启用定时日程拖动。</small>' +
      '<div class="cwe-tools">' + button('back', '返回列表', 'plain') +
      (deviceZone ? button('deviceZone', '使用设备时区 · ' + esc(deviceZone), 'soft') : '') + '</div>', {
      back: () => allowDiscard() && manage(),
      deviceZone: () => {
        fields.timezone.value = deviceZone
        dirty = true
      },
    }, () => savePreferences({ timezone: fields.timezone.value.trim() }))
  }
  function editCalendar(calendar, defaultId = session.prefs.defaultCalendarId) {
    const { name, id, color, sortOrder, eventCount, archived } = calendar
    const target = identity(calendar)
    const back = button('back', '返回列表', 'plain')
    const canArchive = id && id !== defaultId
    const summary = id ? `<small>${eventCount} 条日程 · 系列按一条计算${id === defaultId ? ' · 默认日历' : ''}</small>` : ''
    if (archived) return render('已归档日历', `<strong>${esc(name)}</strong><br>${summary}
      <div class="actions">${back}${button('restore', '恢复日历', 'primary')}</div>`, {
      back: manage, restore: () => write('calendars/restore', target),
    })
    render(id ? '编辑日历' : '新建日历',
      summary + field('name', '名称', name, 'text', 'required autofocus maxlength="80"') +
      '<div class="cwe-pair">' + field('color', '颜色', color || '#236aa8', 'color') +
      field('sortOrder', '排序', sortOrder ?? 0, 'number', 'required min="0" max="1000000"') +
      '</div>' + description + '<div class="cwe-tools">' + back + (canArchive ?
        button('default', '设为默认', 'soft') + button('archive', '归档', 'danger') : '') + '</div>', {
      back: () => allowDiscard() && manage(),
      archive: () => canArchive && allowDiscard() &&
        confirm(`归档「${name}」将隐藏 ${eventCount} 条日程（系列按一条计算），也会隐藏从其他日历移入的单次例外。可通过管理日历恢复。继续吗？`) &&
        write('calendars/archive', { ...target, eventCount }),
      default: () => {
        if (!canArchive || !allowDiscard()) return
        savePreferences({ defaultCalendarId: id })
      },
    }, () => write('calendars/' + (id ? 'update' : 'create'), {
      ...target, name: fields.namedItem('name').value, color: fields.color.value,
      sortOrder: +fields.sortOrder.value, description: fields.description.value,
    }))
    fields.description.value = calendar.description || ''
  }

  function open(model, options = {}) {
    if (signal.aborted || dialog.open) return
    if (expired) return toast('配对已失效，请重新配对')
    // 工作区后续刷新不得改变已打开表单绑定的实例和偏好版本。
    session = { ...model, prefs: { ...model.prefs } }
    const { item, day = model.day, time, calendar, change } = options
    session.day = day
    if (change) session.dropDay = day
    if (options.manage || calendar) {
      if (!model.prefs.canManage) return toast('请在本机管理日历')
      return calendar ? editCalendar(calendar) : manage()
    }
    if (item) {
      if (item.source !== 'event' || !item.capabilities?.view) return
      const query = new URLSearchParams({ id: item.sourceId, occurrenceId: item.occurrenceId })
      return load('日程详情', 'events/detail?' + query, event => detail(event, item, change))
    }
    const calendarId = model.prefs.defaultCalendarId
    if (!model.calendars.some(c => c.id === calendarId && !c.archived)) return toast('请刷新默认日历后再试')
    const end = time && slot(day, minute(time), model.prefs.defaultMinutes)
    editEvent({ calendarId, startDate: day, allDay: !time, startTime: time,
      endDate: options.endDate || (time ? end.endDate : add(day, 1)), endTime: options.endTime || end?.endTime, busy: true })
  }

  dialog.addEventListener('cancel', e => { e.preventDefault(); leave() }, { signal })
  dialog.addEventListener('click', e => {
    e.stopPropagation()
    const el = e.target.closest('[data-editor]')
    if (!el || sending) return
    const key = el.dataset.editor
    if (key === 'close') leave()
    else if (expired) message(expiredText)
    else if (preview && (key === 'proceed' || key === 'revise')) resolvePreview(key === 'proceed')
    else if (key === 'retry') send()
    else if (!pending && !preview) actions[key]?.(el)
  }, { signal })
  dialog.addEventListener('input', e => {
    e.stopPropagation()
    dirty = true
    if (fields.allDay) showTimes()
  }, { signal })
  dialog.addEventListener('change', e => {
    e.stopPropagation()
    if (fields.allDay) {
      changePeriod(e.target)
      showRule(fields)
      showFolds()
    }
  }, { signal })
  dialog.addEventListener('invalid', e => {
    const details = e.target.closest('details')
    if (details) details.open = true
  }, { capture: true, signal })
  dialog.addEventListener('keydown', e => {
    e.stopPropagation()
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') e.preventDefault()
    if (e.key !== 'Enter' || composing || e.isComposing) return
    if ((e.ctrlKey || e.metaKey) && submit && !pending && !preview && !expired) {
      e.preventDefault()
      find('form').requestSubmit()
    }
  }, { signal })
  window.addEventListener('daybook:unpair', () => {
    expired = true
    if (!dialog.open) return
    read?.abort()
    if (!dirty && !pending) return close()
    find('fieldset').disabled = false
    for (const el of dialog.querySelectorAll('button:not([data-editor="close"])')) el.disabled = true
    message(expiredText + (pending ? ' 请重新核对保存结果。' : ''))
  }, { signal })
  dialog.addEventListener('compositionstart', () => { composing = true }, { signal })
  dialog.addEventListener('compositionend', () => { composing = false }, { signal })
  dialog.addEventListener('submit', e => {
    e.preventDefault()
    e.stopPropagation()
    if (!composing && !pending && !preview) submit?.()
  }, { signal })
  window.addEventListener('beforeunload', e => {
    if (!dirty && !pending) return
    e.preventDefault()
    e.returnValue = true
  }, { signal })
  viewport?.addEventListener('resize', fit, { signal })
  viewport?.addEventListener('scroll', fit, { signal })
  return {
    open, leave, busy: () => dialog.open,
    destroy() { lifecycle.abort(); close(); dialog.remove() },
  }
}
