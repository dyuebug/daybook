import { esc } from '../../shared/ui.js'
import { openHabitSync, watchHabitSync } from '../../shared/habit-sync-panel.js'
import { openLinkedTask, refreshNotices } from '../tasks/notices.js'
import { savePriority } from '../home/priorities.js'
import { openResult } from '../palette/locate.js'
import { collection } from './collection.js'
import { groupNotifications } from './groups.js'

const modules = { task:'任务', calendar:'日历', habit:'习惯', finance:'财务', countdown:'倒数日',
  system:'系统', backup:'备份', sync:'离线同步', wechat:'微信助手', automation:'自动化', note:'备忘录' }
const states = { pending:'待发送', sending:'发送中', sent:'已发送', failed:'明确失败', expired:'已过期',
  cancelled:'已取消', unknown:'结果未知' }
const channels = { local:'站内', wechat:'微信', wecom:'企业微信', dingtalk:'钉钉', feishu:'飞书', email:'邮箱', qq:'QQ' }
const options = values => Object.entries(values).map(([k,v]) => '<option value="'+k+'">'+v+'</option>').join('')
const stamp = t => t ? new Date(t * 1000).toLocaleString('zh-CN',{hour12:false}) : '时间待核对'
const button = (key, label, style = 'line') => '<button type="button" class="'+style+'" data-notice="'+key+'">'+label+'</button>'

export function mountInbox(root, instance, select, position = {}) {
  root.innerHTML = `<div class="nc-actions nc-filter">
    <select aria-label="通知范围" name="scope">${options({all:'全部通知', unread:'未读通知', pending:'待处理', later:'已延后'})}</select>
    <select aria-label="通知模块" name="module"><option value="">全部模块</option>${options(modules)}</select>
    <select aria-label="投递状态" name="state"><option value="">全部状态</option>${options(states)}</select>
    ${button('refresh','刷新')}${button('readAll','全部已读')}</div>
    <p role="status"></p><div class="nc-sync"></div><div class="nc-list"></div>`
  const list = root.querySelector('.nc-list'), sync = root.querySelector('.nc-sync')
  const [scope, group, state] = root.querySelectorAll('select')
  const filters = [scope, group, state]
  for (const field of filters) if (position[field.name]) field.value = position[field.name]
  let items = [], device, locked = false, expanded, timer, more = position.more || 50, loaded = false
  const later = item => item.until * 1000 > Date.now()
  function row(item) {
    const canOpen = item.taskId || item.countdownId || item.noteId || item.route
    const info = [modules[item.module] || item.module, channels[item.channel] || item.channel, stamp(item.at)].filter(Boolean)
    return `<article data-id="${esc(item.id)}" data-read="${item.read}">
      <div class="nc-row"><div><small>${esc(info.join(' · '))}</small>
        <h3>${item.read ? '' : '<span class="nc-dot">未读</span>'}${esc(item.title)}</h3></div>
        <span class="nc-tag" data-state="${esc(item.state)}">${esc(states[item.state] || item.state)}</span></div>
      ${later(item) ? '<p>延后至 '+stamp(item.until)+'</p>' : ''}
      <details ${expanded === item.id ? 'open' : ''}><summary>查看详情</summary>
        <p>${esc(item.detail || '暂无补充说明')}</p>
        ${item.attempts ? '<p>已尝试 '+item.attempts+' 次'+(item.retryAt ? ' · 最早重试 '+stamp(item.retryAt) : '')+'</p>' : ''}
        ${item.state === 'sent' && item.channel !== 'local' ? '<p>渠道已受理，请在接收端核实。</p>' : ''}
        ${item.state === 'unknown' ? '<p class="nc-error">请先核实接收端，系统不会自动重发。</p>' : ''}
        <div class="nc-actions">${button('snooze','站内延后 15 分钟')}${button('delete','删除通知','line nc-danger')}</div></details>
      <div class="nc-actions">${item.taskVersion > 0 && !item.archived ? button('done','完成任务','primary') : ''}
        ${canOpen ? button('open',item.taskId || item.countdownId || item.eventId || item.habitId ? '查看原件' : '前往查看') : ''}
        ${button(item.read ? 'unread' : 'read',item.read ? '标为未读' : '标为已读')}</div>
      <div class="nc-original"></div></article>`
  }
  function showSync() {
    const issue = device && !['synced','syncing'].includes(device.status)
    sync.innerHTML = device && (group.value === 'sync' || (!group.value && issue)) && !state.value &&
      (scope.value === 'all' || (scope.value === 'pending' && issue))
      ? '<div class="nc-row">此设备 · '+esc(device.label)+button('sync','查看同步队列')+'</div>' : ''
    const empty = list.querySelector('.nc-empty')
    if (empty) empty.hidden = !!sync.childElementCount
  }
  function merged(group) {
    if (group.length === 1) return row(group[0])
    const first = group[0]
    const unread = group.filter(i => !i.read).length
    const problems = group.filter(i => ['unknown','failed'].includes(i.state)).length
    const open = group.some(i => i.id === expanded)
    return `<details class="nc-group" ${open ? 'open' : ''}><summary>${esc(first.title)} · ${stamp(first.at)}
      · ${group.length} 条提醒 · ${unread} 条未读
      ${problems ? '<span class="nc-error">'+problems+' 条需核对</span>' : ''}</summary>
      ${group.map(row).join('')}</details>`
  }
  function paint() {
    if (!loaded) return
    const filtered = items.filter(item => (scope.value === 'later' ? later(item) : !later(item)) &&
      (scope.value !== 'unread' || !item.read) && (scope.value !== 'pending' || item.pending) &&
      (!group.value || item.module === group.value) && (!state.value || item.state === state.value))
    const groups = groupNotifications(filtered)
    const active = document.activeElement
    const focused = list.contains(active) && active.closest('article')
    const index = focused ? Array.from(list.querySelectorAll('article')).indexOf(focused) : -1
    const empty = !items.length && !group.value && !state.value && scope.value === 'all'
      ? '暂无通知。任务、日历提醒和自动化结果会显示在这里。' : '没有符合条件的通知'
    list.innerHTML = (groups.slice(0,more).map(merged).join('') ||
      '<p class="nc-empty">'+empty+'</p>') + (groups.length > more ? button('more','显示更多') : '')
    showSync()
    if (focused) {
      const rows = Array.from(list.querySelectorAll('article'))
      const same = rows.find(node => node.dataset.id === focused.dataset.id)
      const next = same || rows[Math.min(index,rows.length-1)]
      const action = active.dataset.notice
      const selector = ['read','unread'].includes(action) ? '[data-notice=read],[data-notice=unread]' : '[data-notice='+action+']'
      const target = same?.querySelector(selector)
      const fallback = next?.closest('.nc-group:not([open])') || next
      const control = target?.getClientRects().length ? target : fallback?.querySelector('summary') || scope
      control.focus({preventScroll:!!same})
    }
    const unread = items.filter(i => !later(i) && !i.read).length
    scope.querySelector('[value=unread]').textContent = '未读通知 · '+unread
    root.querySelector('[data-notice=readAll]').disabled = !unread
  }
  const store = collection(root,'notifications',instance,(data,body) => {
    loaded = true
    items = data.items || []
    paint()
    if (body) {
      refreshNotices()
      store.status(body.action === 'snooze' ? '已延后，仅在通知中心再次显示。' : '通知已更新')
    }
    clearTimeout(timer)
    const next = items.filter(later).reduce((t,x) => Math.min(t,x.until),Infinity)
    if (Number.isFinite(next)) timer = setTimeout(refresh,next*1000-Date.now()+100)
  })
  function refresh() {
    clearTimeout(timer)
    if (locked || store.busy()) timer = setTimeout(refresh,1000)
    else return store.run()
  }
  watchHabitSync(status => { device = status; showSync() },store.signal)
  root.querySelector('[data-notice=readAll]').disabled = true
  root.onchange = () => {
    for (const field of filters) position[field.name] = field.value
    position.more = more = 50
    paint()
  }
  list.addEventListener('toggle', e => {
    const id = e.target.closest('[data-id]')?.dataset.id
    if (!id) return
    if (e.target.open) expanded = id
    else if (expanded === id) expanded = undefined
  }, {capture:true, signal:store.signal})
  root.onclick = async e => {
    const action = e.target.closest('[data-notice]')?.dataset.notice
    if (!action || locked || store.busy()) return
    if (action === 'sync') return openHabitSync()
    if (action === 'refresh') return refresh()
    if (action === 'more') {
      const start = more
      more += 50
      position.more = more
      paint()
      list.children[start]?.querySelector('summary')?.focus()
      return
    }
    if (action === 'readAll') {
      if (confirm('将所有模块的当前通知标为已读？不含延后中的通知。')) await store.run({action})
      return
    }
    const article = e.target.closest('article')
    const item = items.find(x => x.id === article?.dataset.id)
    if (!item) return
    locked = true
    try {
      if (action === 'open') {
        if (item.taskId) return openLinkedTask(item.taskId,instance,item.archived)
        if (item.route === 'notifications/rules') { locked = false; return select('rules') }
        if (item.countdownId || item.noteId) return await openResult({source:item.noteId?'note':'countdown',sourceId:String(item.countdownId || item.noteId),instance},
          {signal:store.signal,close() {},showDetail(html) { article.querySelector('.nc-original').innerHTML = html }})
        location.hash = item.route
      } else if (action === 'done') {
        store.status('正在完成任务…')
        await savePriority('tasks/'+item.taskId,{instance, version:item.taskVersion, status:'done'})
        refreshNotices()
        const ok = await store.run()
        store.status(ok ? '任务已完成' : '任务已完成，通知刷新失败，请刷新核对。',!ok)
      } else {
        if (action === 'delete' && !confirm('从通知中心删除此记录？原件和发送队列均保留。')) return
        await store.run({action,id:item.id,revision:item.revision,minutes:action === 'snooze' ? 15 : undefined})
      }
    } catch (err) { store.status(err.message,true) }
    finally { locked = false }
  }
  return { ready:refresh(), refresh, changed: () => locked || store.busy(), close() { clearTimeout(timer); store.close() } }
}
