import { api } from '../../shared/api.js'
import { writeOnce } from '../../shared/async.js'
import { dialog, field } from '../../shared/forms.js'
import { displayDate, displayTime } from '../../shared/preferences.js'
import { s } from '../../shared/state.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { requestId } from '../tasks/drafts.js'
import { progressAt, timerText } from '../tasks/focus-time.js'

const limit = 6
const key = (instance, day) => 'daybook.home.priorities.v1.' + instance + '.' + day
const positive = n => Number.isSafeInteger(n) && n > 0
const conflict = () => Object.assign(new Error('任务或数据实例已变化，请刷新后核对'), {status:409})
const get = (path, signal) => api(path, null, undefined, signal)
const taskById = (id, instance, signal) => get('tasks/' + id + '?instance=' + encodeURIComponent(instance), signal)

function idsFor(instance, day) {
  const raw = localStorage.getItem(key(instance, day))
  if (!raw) return []
  let ids
  try { ids = JSON.parse(raw) } catch { return [] }
  return Array.isArray(ids) ? [...new Set(ids.filter(positive))].slice(0, limit) : []
}

export async function loadPriorities({day, instance, rows = [], signal, manual = false}) {
  if (!instance) throw conflict()
  let ids
  try { ids = idsFor(instance, day) }
  catch { throw new Error('浏览器存储不可用，无法读取本机重点') }
  // 手动刷新只重查选中原件，避免再次使用首屏旧版本。
  const visible = new Map()
  if (!manual) for (const r of rows) {
    if (r.kind === 'task' && r.date === day && ids.includes(r.id)) visible.set(r.id, r)
  }
  // 其他日期或无排期的重点只按原 ID 补读。不写回本地标题，不复制任务。
  const selected = await Promise.all(ids.map(async id => {
    const row = visible.get(id)
    if (row && positive(row.taskVersion)) {
      return {id, title:row.title, version:row.taskVersion, date:row.date, time:row.time, done:row.done}
    }
    try {
      const t = await taskById(id, instance, signal)
      if (t?.id !== id || !positive(t.version)) throw conflict()
      return {id, title:t.title, version:t.version, date:t.dueDate || t.startDate,
        time:t.dueDate ? t.dueTime : t.startTime, done:t.status === 'done'}
    } catch (err) {
      if (err.status === 404) return {id, missing:true}
      if (err.status === 409 || err.message === 'PAIR' || signal?.aborted) throw err
      return {id, failed:true}
    }
  }))
  return {selected}
}

const action = (op, text, name, style = 'plain') =>
  '<button type="button" class="' + style + '" data-priority="' + op + '" title="' + esc(name) +
  '" aria-label="' + esc(name) + '">' + text + '</button>'

function priorityRow(t) {
  const remove = action('remove', icon('x',16), '移出重点，' + (t.title || '不可用任务'))
  const begin = '<div class="home-priority-task" data-priority-id="' + esc(t.id) + '" data-version="' + esc(t.version) + '">'
  if (t.missing || t.failed) {
    return begin + '<span>' + (t.missing ? '任务已归档或删除' :
      '读取失败 <button type="button" data-home-refresh="priorities">重试</button>') + '</span>' + remove + '</div>'
  }
  const date = [displayDate(t.date), displayTime(t.time)].filter(Boolean).join(' ') || '未排期'
  const check = t.done ? '<span class="home-priority-done" aria-label="已完成">' + icon('circle-check-big',18) + '</span>' :
    action('complete', icon('check',15), '完成任务，' + t.title, 'home-priority-check')
  return begin + check + action('open', '<b>' + esc(t.title) + '</b><small>' +
    (t.done ? '已完成 · ' : '') + esc(date) + '</small>', '打开详情，' + t.title, 'home-priority-title') +
    action('date', icon('calendar-days',17), '修改截止日，' + t.title) +
    (t.done ? '' : action('start', icon('timer',17), '开始专注，' + t.title)) + remove + '</div>'
}

export function renderPriorities({selected}) {
  const pick = action('pick', icon('plus',16) + '选择任务', '选择重点任务', 'soft')
  const header = selected.length ? '已完成 ' + selected.filter(t => t.done).length + ' / ' + selected.length : '从已有待办中选出重点'
  return '<div class="home-priority-line"><span>' + header + '</span>' + pick + '</div>' + selected.map(priorityRow).join('')
}

const modes = {pomodoro:'番茄专注', countup:'正计时', short:'短休息', long:'长休息'}
export async function loadFocus({instance, signal}) {
  if (!instance) throw conflict()
  const data = await get('tasks/focus?peek=1&instance=' + encodeURIComponent(instance), signal)
  const a = data?.active
  if (data?.instance !== instance) throw conflict()
  if (!Number.isSafeInteger(data.version) || data.version < 0 || !positive(data.now) || !positive(data.settings?.work) ||
    (a !== null && (!positive(a?.id) || !Object.hasOwn(modes, a.mode) || !['paused','running'].includes(a.state) ||
      ![a.elapsed,a.resumedAt,a.planned,a.targetAt].every(n => Number.isSafeInteger(n) && n >= 0)))) {
    throw new Error('专注状态不完整，请重试')
  }
  return data
}

export function renderFocus({active, settings, version, now}) {
  if (!active) return '<div class="home-priority-line" data-focus-version="' + version + '"><span>番茄专注 · ' + settings.work +
    ' 分钟</span>' + action('start', icon('timer',16) + '开始专注', '开始专注', 'soft') + '</div>'
  const {state, planned, elapsed, resumedAt, targetAt, title, mode} = active
  const snapshot = {state, planned, elapsed, resumedAt, targetAt, offset:now * 1000 - Date.now()}
  const clock = progressAt(active, now)
  return '<div class="home-priority-line"><strong data-home-clock="' + esc(JSON.stringify(snapshot)) + '">' +
    (clock.due ? '等待结算' : timerText(clock.seconds)) + '</strong>' +
    '<span>' + modes[mode] + (state === 'paused' ? ' · 已暂停' : '') + '</span>' +
    btn('go:focus', '查看计时', 'soft') + '</div>' + (title ? '<div class="home-priority-context">' + esc(title) + '</div>' : '')
}

// 请求号跟随原实例、原版本和原操作。重发必须使用相同载荷，版本变化后不再复用。
const uncertain = new Map()
const pending = new Set()
export async function savePriority(path, payload) {
  const fingerprint = JSON.stringify([path, payload])
  const token = uncertain.get(fingerprint) || requestId()
  try {
    const out = await writeOnce(() => api(path, {...payload, requestId:token}))
    const valid = path === 'tasks/focus'
      ? out?.instance === payload.instance && out.active?.taskId === payload.taskId && out.active?.mode === payload.mode
      : out?.id === Number(path.split('/')[1]) && (payload.status ? out.status === payload.status : out.dueDate === payload.dueDate)
    if (!valid || !Number.isSafeInteger(out.version) || out.version <= payload.version) {
      throw Object.assign(new Error('回执与操作不一致，请刷新核对结果'), {code:'WRITE_UNKNOWN'})
    }
    uncertain.delete(fingerprint)
    return out
  } catch (err) {
    if (err.code === 'WRITE_UNKNOWN') {
      uncertain.set(fingerprint, token)
      if (uncertain.size > 32) uncertain.delete(uncertain.keys().next().value)
    } else uncertain.delete(fingerprint)
    throw err
  }
}

function picker(ui, {instance, signal, day}, commit) {
  const initial = idsFor(instance, day)
  const chosen = new Set(initial)
  const body = field('query', '按标题筛选未完成任务', '', 'search', 'autocomplete="off"') +
    '<div class="hp-list">正在读取待办…</div><output role="status"></output>'
  ui.show(dialog('选择重点任务', body, 'hp-picker'), () => {
    const form = ui.modal.querySelector('#hp-picker')
    const list = form.querySelector('.hp-list')
    const status = form.querySelector('output')
    const ctl = new AbortController()
    let tasks = [], visible = 50
    const update = () => { status.textContent = '本机 · ' + day + ' 已选 ' + chosen.size + ' / ' + limit }
    function draw() {
      const q = form.elements.query.value.trim().toLowerCase()
      const results = q ? tasks.filter(t => t.title.toLowerCase().includes(q)) : tasks
      list.innerHTML = results.slice(0,visible).map(t => '<label><input type="checkbox" value="' + t.id + '"' +
        (chosen.has(t.id) ? ' checked' : '') + '><span>' + esc(t.title) + (t.status === 'done' ? ' · 已完成' : '') +
        '</span></label>').join('') || '<p>' + (q ? '没有匹配的任务' : '暂无未完成任务') + '</p>'
      if (results.length > visible) {
        const more = document.createElement('button')
        more.type = 'button'
        more.className = 'line'
        more.textContent = '显示更多'
        more.onclick = () => {
          const pos = visible
          visible += 50
          draw()
          list.querySelectorAll('input')[pos]?.focus()
        }
        list.append(more)
      }
      update()
    }
    const save = form.querySelector('[type=submit]')
    save.disabled = true
    get('tasks/links',ctl.signal).then(data => {
      if (ctl.signal.aborted || signal.aborted) return
      if (data?.instance !== instance || !Array.isArray(data.items)) throw conflict()
      tasks = data.items.filter(t => positive(t.id) && (t.status !== 'done' || chosen.has(t.id)))
      tasks.sort((a,b) => Number(chosen.has(b.id)) - Number(chosen.has(a.id)))
      draw()
      save.disabled = false
      form.elements.query.oninput = () => { visible = 50; draw() }
    }).catch(() => {
      if (!ctl.signal.aborted) list.textContent = '无法读取任务，请检查连接和数据实例后重新打开'
    })
    list.onchange = event => {
      const id = +event.target.value
      if (event.target.checked && chosen.size >= limit) {
        event.target.checked = false
        status.textContent = '最多选择 ' + limit + ' 项，请先移除其他重点'
        return
      }
      if (event.target.checked) chosen.add(id)
      else chosen.delete(id)
      update()
    }
    form.onsubmit = e => {
      e.preventDefault()
      e.stopPropagation()
      if (!save.disabled) commit(initial, [...chosen], form)
    }
    return () => ctl.abort()
  })
}

export function bindPriorities(root, {day, instance, signal, refresh}) {
  const valid = () => !signal.aborted && root.isConnected && s.page === 'home' && s.instance === instance && s.day === day
  if (root.querySelector('[data-home-card="focus"]')) {
    let clock, session
    const timer = setInterval(() => {
      if (!valid() || document.hidden) return
      const el = root.querySelector('[data-home-clock]')
      if (!el) return
      if (el !== clock) { clock = el; session = JSON.parse(el.dataset.homeClock) }
      const current = progressAt(session, Math.floor((Date.now()+session.offset)/1000))
      const text = current.due ? '等待结算' : timerText(current.seconds)
      if (text !== el.textContent) el.textContent = text
    },1000)
    signal.addEventListener('abort', () => clearInterval(timer), {once:true})
  }

  async function handle(button, op, taskId, version, lock) {
    const [ui, {openLinkedTask, refreshNotices}] = await Promise.all([
      import('../../app/dialog.js'), import('../tasks/notices.js'),
    ])
    if (!valid() || ui.modal.open) return
    const report = err => {
      if (!valid()) return
      const feedback = ui.feedback(err)
      ui.toast(err.message === 'PAIR' ? '配对已失效，请重新连接' : feedback.message, feedback.kind)
    }
    async function reload(text) {
      if (!valid()) return
      ui.toast(text, 'success')
      try { await refresh() }
      catch { ui.toast(text + '，首页刷新失败，请手动刷新', 'warning') }
      if (s.page !== 'home' || s.day !== day || s.instance !== instance || ui.modal.open ||
        document.activeElement !== document.body) return
      const selector = taskId ? '[data-priority-id="' + taskId + '"] ' : ''
      const target = root.querySelector(selector + '[data-priority="' + op + '"]') ||
        root.querySelector(selector + '[data-priority="open"]') || root.querySelector('[data-priority=pick]')
      target?.focus({preventScroll:true})
    }
    function commit(initial, ids, form) {
      if (!valid()) return
      const error = message => {
        if (form) form.querySelector('output').textContent = message
        else ui.toast(message, 'error')
      }
      try {
        if (JSON.stringify(initial) !== JSON.stringify(idsFor(instance,day))) return error('重点已在其他窗口更新，请刷新后重新选择')
        if (ids.length) localStorage.setItem(key(instance,day), JSON.stringify(ids))
        else localStorage.removeItem(key(instance,day))
      } catch { return error('无法保存，请检查浏览器存储权限和空间') }
      if (form) ui.modal.close()
      return reload('本机重点已更新')
    }
    async function write(path, data, message, form) {
      const saved = await savePriority(path, {instance, ...data})
      if (path === 'tasks/focus') {
        try { localStorage.setItem('tasks.focusVersion.' + instance, String(saved.version)) } catch {}
      } else refreshNotices()
      if (form && form.isConnected && ui.modal.open) ui.modal.close()
      await reload(message)
    }
    try {
      if (op === 'pick') {
        ui.rememberTrigger(button)
        return picker(ui, {instance,day,signal}, commit)
      }
      if (op === 'remove') {
        const ids = idsFor(instance,day)
        return commit(ids,ids.filter(id => id !== taskId))
      }
      if (op === 'open') return openLinkedTask(taskId, instance)
      if (op === 'start') {
        const idle = root.querySelector('[data-focus-version]')
        const focus = idle ? {version:+idle.dataset.focusVersion} : await loadFocus({instance,signal})
        if (!valid()) return
        if (focus.active) return ui.toast('已有专注或休息进行中，请先在专注页处理', 'warning')
        await write('tasks/focus', {taskId, action:'start', mode:'pomodoro', version:focus.version}, '已开始专注')
        return
      }
      const t = await taskById(taskId, instance, signal)
      if (!valid() || ui.modal.open) return
      if (t.id !== taskId || t.version !== version) throw conflict()
      if (op === 'complete') {
        if (t.childCount > t.childDone && !confirm('保留未完成子任务，仅完成此任务？')) return
        await write('tasks/' + taskId, {version,status:'done'}, '任务已完成')
      } else if (op === 'date') {
        ui.rememberTrigger(button)
        const date = field('date', '截止日期', t.dueDate || day, 'date', 'required min="1900-01-01" max="9998-12-31"')
        ui.show(dialog('修改截止日', date + '<output role="status"></output>', 'hp-date'), () => {
          const form = ui.modal.querySelector('#hp-date')
          form.onsubmit = async e => {
            e.preventDefault()
            e.stopPropagation()
            if (!valid() || form.inert || pending.has(lock)) return
            const dueDate = form.elements.date.value
            if (dueDate === t.dueDate) return ui.modal.close()
            pending.add(lock)
            form.inert = true
            try { await write('tasks/' + taskId, {version, dueDate}, '截止日已更新', form) }
            catch (err) {
              if (!form.isConnected || !ui.modal.open) return report(err)
              const feedback = ui.feedback(err)
              const output = form.querySelector('output')
              output.dataset.kind = feedback.kind
              output.textContent = err.message === 'PAIR' ? '配对已失效，请重新连接' : feedback.message
            } finally {
              pending.delete(lock)
              form.inert = false
              if (form.isConnected && ui.modal.open && document.activeElement === document.body) {
                form.elements.date.focus()
              }
            }
          }
        })
      }
    } catch (err) { report(err) }
  }
  root.addEventListener('click', event => {
    const button = event.target.closest('[data-priority]')
    if (!button || !valid()) return
    const row = button.closest('[data-priority-id]')
    const op = button.dataset.priority, id = +(row?.dataset.priorityId || 0)
    const lock = instance + ':' + (op === 'start' ? 'focus' : id)
    if (pending.has(lock)) return
    pending.add(lock)
    handle(button, op, id, +row?.dataset.version, lock).finally(() => pending.delete(lock))
  }, {signal})
  signal.addEventListener('abort', () => {
    document.querySelector('#hp-picker, #hp-date')?.closest('dialog')?.close()
  }, {once:true})
}
