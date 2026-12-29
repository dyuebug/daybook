import { api } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { watchHabitSync } from '../../shared/habit-sync-panel.js'
import { defaultList, general, saveGeneral, saveList } from '../../shared/preferences.js'
import { editNavigation, shell } from '../../app/shell.js'
import { toast } from '../../app/dialog.js'
import { mountSearch } from './catalog.js'
import { example } from './content.js'
import { backupOverview, mountData } from './data.js'
import { mountWechat, mountQQ } from './wechat.js'
import { bindPermission } from '../tasks/notices.js'
import { channels, checkChannels } from './notifications.js'

function overview(load, set) {
  load('assistant/models', ['models'], ({ models, defaultId, enabled }) => {
    if (typeof enabled !== 'boolean' || typeof defaultId !== 'string') throw Error()
    const model = models.find(m => m.id === defaultId)
    set('models', !model ? (models.length ? '未选默认模型' : '未配置') :
      enabled ? '已配置 · 已启用' : '已配置 · 未启用')
  })
  load('assistant?view=connections', ['binding','online'], ({ wechat }) => {
    if (typeof wechat.bound !== 'boolean' || typeof wechat.online !== 'boolean') throw Error()
    set('binding', wechat.bound ? '已绑定' : '未绑定')
    set('online', !wechat.bound ? '未连接' : wechat.online ? '近期轮询成功' : wechat.error ? '接收异常' :
      wechat.status === 'connected' ? '运行中 · 等待确认' : '未确认在线')
  })
  load('settings?view=summary', ['channels'], data => {
    checkChannels(data)
    const configured = Object.keys(channels).filter(k => data.channels[k])
    const active = configured.filter(k => !data.paused?.[k])
    const count = state => active.filter(k => data.channels[k] === state).length
    set('channels', !configured.length ? '未配置' : !active.length ? '全部暂停' :
      `启用 ${active.length} · 最近受理 ${count('sent')} · 失败 ${count('failed')}`)
  })
  load('knowledge/backups', ['policy','backup'], data => {
    const summary = backupOverview(data)
    const { policy } = data
    set('policy', policy.enabled ? '每 ' + policy.hours + ' 小时' : '未开启')
    set('backup', summary)
  })
  load('system/status', ['jobs'], ({ failedJobs }) => {
    if (!Number.isSafeInteger(failedJobs) || failedJobs < 0) throw Error()
    set('jobs', failedJobs === 0 ? '无连续失败' : failedJobs + ' 项异常')
  })
  load('system/version', ['version'], v => {
    if (!v.version) throw Error()
    set('version', v.version)
  })
}

function preferences(root, key, instance, load, signal) {
  const select = root.querySelector('#task-list')
  const zones = root.querySelector('[data-zones]')
  const report = root.querySelector('[data-list-status]')
  const zone = { task:'读取中…', calendar:'读取中…' }
  function update(name, text) {
    zone[name] = text
    zones.textContent = `任务时区 ${zone.task}　·　日历时区 ${zone.calendar}`
  }
  load('tasks?limit=1', [], data => {
    if (data.instance !== instance) throw Error()
    if (key === 'general') {
      if (typeof data.timezone !== 'string' || !data.timezone.trim()) throw Error()
      return update('task', data.timezone)
    }
    const lists = data.lists.filter(l => !l.archivedAt)
    if (!lists.some(l => l.id === 1)) throw Error()
    let saved = defaultList(instance, lists)
    select.replaceChildren(...lists.map(l => new Option(l.name, l.id)))
    select.value = String(saved)
    select.disabled = false
    if (document.activeElement === select.closest('.sc-row')) select.focus({ preventScroll:true })
    select.addEventListener('change', () => {
      try {
        saveList(instance, select.value)
        saved = select.value
        report.textContent = '已保存到此浏览器，仅适用于当前数据目录'
      } catch {
        select.value = String(saved)
        report.textContent = '无法保存，已恢复之前的清单'
      }
    }, { signal })
  }, () => {
    if (zones) return update('task', '暂不可用')
    select.replaceChildren(new Option('暂不可用'))
    report.textContent = '未能读取清单，请刷新重试'
  })
  if (!zones) return
  load('calendar/preferences?instance=' + encodeURIComponent(instance), [], data => {
    if (data.instance !== instance) throw Error()
    if (typeof data.timezone !== 'string' || !data.timezone.trim()) throw Error()
    update('calendar', data.timezone)
  }, () => update('calendar', '暂不可用'))
  function save(patch) {
    const status = root.querySelector('[data-general-status]')
    try {
      saveGeneral(patch)
      status.textContent = '已保存到此浏览器'
      shell()
    } catch {
      status.textContent = '无法保存，已恢复之前的选择'
    }
    for (const field of root.querySelectorAll('[data-general]')) field.value = general[field.dataset.general]
    root.querySelector('[data-example]').textContent = example()
  }
  root.querySelector('[data-example]').textContent = example()
  root.addEventListener('change', ({ target }) => {
    if (target.dataset.general) save({ [target.dataset.general]: target.value })
  }, { signal })
  root.querySelector('[data-sc=general]').addEventListener('click', () => {
    if (confirm('仅恢复本浏览器的启动、操作与日期时间显示偏好？')) save()
  }, { signal })
}

export function mountCenter(root, key, config, refresh) {
  const { local, instance } = s
  const ctl = new AbortController(), { signal } = ctl
  const current = () => root.isConnected && !signal.aborted && s.instance === instance && s.local === local
  const set = (name, text) => { root.querySelector('[data-status="' + name + '"]').textContent = text }
  async function load(path, names, show, fail) {
    const request = new AbortController()
    const cancel = () => request.abort()
    signal.addEventListener('abort', cancel, { once:true })
    const timer = setTimeout(cancel, 15000)
    try {
      const value = await api(path, null, undefined, request.signal)
      if (!current()) return
      if (value.instance && value.instance !== instance) throw Error()
      show(value)
    } catch {
      if (!current()) return
      for (const name of names) set(name, '暂不可用')
      fail?.()
    } finally {
      clearTimeout(timer)
      signal.removeEventListener('abort', cancel)
    }
  }
  window.addEventListener('daybook:unpair', () => ctl.abort(), { signal })
  let child
  const permission = root.querySelector('#browser-notify')
  if (permission) {
    const sync = bindPermission(permission, () => s.instance, signal)
    sync()
    window.addEventListener('focus', sync, { signal })
  }
  if (local && key === 'overview') overview(load, set)
  if (local && key === 'wechat') child = mountWechat(root.querySelector('#settings-wechat'))
  if (local && key === 'notifications') child = mountQQ(root.querySelector('#settings-qq-chat'), config.qqAssistant)
  if (key === 'data' || (local && key === 'system')) child = mountData(root.querySelector('#settings-' + key), key)
  if (['preferences','general'].includes(key)) preferences(root, key, instance, load, signal)
  if (root.querySelector('[data-status=queue]')) watchHabitSync(({ label }) => {
    if (current()) set('queue', label)
  }, signal)
  if (local && key === 'devices') {
    const info = root.querySelector('[data-sharing]')
    load('system/status', [], ({ sharing }) => {
      if (typeof sharing.enabled !== 'boolean') throw Error()
      info.textContent = !sharing.enabled ? '未启用共享监听。启动时使用 -share、-cert 和 -key 开启 HTTPS。' :
        `共享监听已开启 · HTTPS 端口 ${sharing.port}。` + (sharing.web ?
          `手机访问 https://证书对应的主机名:${sharing.port}/` :
          '独立后端仅共享 API 与 ICS，请使用另行配置的 HTTPS 站点，不可转发本机管理端口。')
    }, () => { info.textContent = '共享状态暂不可用，请刷新重试。' })
  }
  root.addEventListener('click', event => {
    const button = event.target.closest('[data-sc]')
    if (!button || !current()) return
    switch (button.dataset.sc) {
      case 'nav': return editNavigation(button)
      case 'refresh': return refresh()
      case 'history':
        if (!confirm('仅清除此浏览器中当前数据目录的任务复盘历史？无法撤销。')) return
        try {
          localStorage.removeItem('daybook.review.' + instance)
          toast('已清除本地复盘历史', 'success')
        } catch { toast('浏览器拒绝清除，请检查存储权限', 'warning') }
        return
      case 'appearance':
        if (!confirm('仅恢复本浏览器的全局外观？导航布局和独立工作区主题保持不变。')) return
        window.daybookAppearance.set({ mode:'system', accent:'pine', density:'comfortable', font:'normal', reduce:false })
        if (window.daybookAppearance.persisted) toast('已恢复默认外观', 'success')
    }
  }, { signal })
  mountSearch(root, local, signal)
  return {
    changed: () => child?.changed?.(),
    close() { ctl.abort(); child?.close() },
  }
}
