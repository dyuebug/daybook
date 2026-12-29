import { api, calendarURL, unpair } from '../../shared/api.js'
import { $ } from '../../shared/ui.js'
import { check } from '../../shared/forms.js'
import { s } from '../../shared/state.js'
import { modal, show, toast } from '../../app/dialog.js'
import { assistantSetup, connection, settings } from './settings.js'
import { assistantConfig, setupQQBinding } from './qq-binding.js'

export const tests = {}
let config = {}, channel, owner
const opened = new WeakMap()
function guard(kind) {
  const key = ['feed', 'pair'].includes(kind) ? kind : 'channel.' + kind
  return { instance: owner, revision: config.revisions?.[key] }
}

// 后台重绘可能替换默认值，编辑中的表单仍须按用户看到的原值检查并发修改。
document.addEventListener('input', ({ target }) => {
  if (!target.matches?.('#goal input')) return
  const form = target.form
  if (target.value === target.defaultValue) opened.delete(form)
  else if (!opened.has(form)) opened.set(form, { instance: owner, expectedGoal: +target.defaultValue })
})

function clearChannelState() {
  for (const key of Object.keys(tests)) delete tests[key]
  config = {}
  owner = undefined
}

window.addEventListener('daybook:unpair', clearChannelState)

export function releaseSettings() { config = {} }

export function renderSettings(data, ...args) {
  if (!s.local || s.instance !== owner) clearChannelState()
  owner = s.instance
  config = data
  for (const key of Object.keys(tests)) {
    if (data.channels && (!data.channels[key] || tests[key].revision !== guard(key).revision)) delete tests[key]
  }
  return settings(config, tests, ...args)
}

function displayTest(kind, result) {
  tests[kind] = result
  const group = $('#view [data-act="test:' + kind + '"]')?.closest('.channel-row')
  if (!group) return
  const busy = result.state === 'pending'
  group.querySelector('fieldset').disabled = busy
  group.querySelector('.soft span').textContent = busy ? '发送中…' : '发送测试消息'
  let out = group.querySelector('.test-result')
  if (!out) {
    out = document.createElement('small')
    out.setAttribute('role', 'status')
    group.append(out)
  }
  out.className = 'test-result ' + result.state
  out.textContent = result.text
}
async function testChannel(kind) {
  if (tests[kind]?.state === 'pending') return
  const pending = { revision: guard(kind).revision, state: 'pending', text: '等待平台响应，最多约 15 秒…' }
  displayTest(kind, pending)
  let result
  try {
    const response = await api('settings', { action: 'test', kind, ...guard(kind) })
    if (response?.ok !== true) throw new Error('没有收到有效回执，请检查接收端')
    result = {
      state: 'success',
      text:
        kind === 'email'
          ? '测试邮件已获服务器受理，请查看收件箱或垃圾邮件。'
          : '测试消息已获平台受理，请在接收端确认。',
    }
  } catch (e) {
    result = {
      state: 'failure',
      text: e instanceof TypeError || e instanceof SyntaxError
        ? '连接中断或回执异常，测试结果未知，请先检查接收端。'
        : e.message,
    }
  }
  if (tests[kind] !== pending) return
  result.revision = pending.revision
  result.text = new Date().toLocaleTimeString('zh-CN', { hour12: false }) + ' · ' + result.text
  displayTest(kind, result)
}

export async function settingsAction(cmd, arg, update) {
  switch (cmd) {
    case 'copy': {
      const value = arg === 'feed' ? config.feed : config.pair
      if (!s.local || owner !== s.instance || !value) throw new Error('凭据不可用，请刷新设备设置')
      await navigator.clipboard.writeText(arg === 'feed' ? calendarURL(value) : value)
      toast('已复制，请妥善保管')
      break
    }
    case 'reset':
      if (confirm('重置后旧' + (arg === 'pair' ? '配对码' : '订阅链接') + '将立即失效，继续？')) {
        // 结果未知时也不要再复制可能已经失效的旧凭据。
        delete config[arg]
        return update('settings', { action: arg, ...guard(arg) }, '已重置')
      }
      break
    case 'unpair':
      unpair()
      location.reload()
      break
    case 'qq-setup': {
      return show(assistantSetup(config.qqAssistant.ready), () => {
        const form = $('#qq-assistant')
        opened.set(form, guard('qq'))
        return () => form.reset()
      })
    }
    case 'qq-clear':
      if (confirm('确定清除本机保存的助手凭据和二维码？下次绑定需要重新设置。'))
        return update('qq/assistant', { clear: true, ...opened.get($('#qq-assistant')) }, '已清除助手设置')
      break
    case 'qq-mode':
    case 'connect':
      channel = cmd === 'qq-mode' ? 'qq' : arg
      return show(connection(channel, config.qqAssistant, arg === 'custom'), () => {
        const form = $('#connection')
        opened.set(form, guard(channel))
        if (config.channels?.[channel]) {
          form.querySelector('.actions').insertAdjacentHTML(
            'beforebegin', '<small>重新保存该渠道会停用关联的日程提醒，请在日历中重新设置。</small>',
          )
        }
        if (channel === 'qq') return setupQQBinding(form, config.qqAssistant?.qr, owner)
        if (config.signed?.[channel]) {
          form.querySelector('.actions').insertAdjacentHTML(
            'beforebegin',
            '<small>原地址的签名密钥留空即保留。更换地址时，请重新填写或明确移除原签名。</small>' +
              check('clearSignature', '移除已保存的签名密钥', false),
          )
        }
        return () => form.reset()
      })
    case 'channel-pause':
    case 'channel-resume': {
      const pause = cmd === 'channel-pause'
      return update('settings', { ...guard(arg), action: pause ? 'pause' : 'resume', kind: arg }, pause ? '定时投递已暂停' : '定时投递已恢复')
    }
    case 'test':
      return testChannel(arg)
    case 'disconnect': {
      const assistant = arg === 'qq' && config.qqAssistant?.bound
      if (
        confirm(
          assistant
            ? '确定解除当前 QQ 绑定？关联的日程提醒将停用。本机保留助手设置。'
            : '确定断开并删除该渠道的配置？关联的日程提醒将停用。',
        )
      )
        return update('settings', { ...guard(arg), action: 'disconnect', kind: arg }, '通知渠道已断开')
      break
    }
  }
}

export async function saveSettings(form, v, update) {
  switch (form.id) {
    case 'qq-assistant': {
      const body = await assistantConfig(v)
      if (modal.open && form.isConnected)
        return update('qq/assistant', { ...body, ...opened.get(form) }, '助手已保存，请点击「绑定助手」')
      return
    }
    case 'connection':
      if (form.dataset.binding) return
      if (channel === 'qq' && form.elements.ticket) {
        if (!v.ticket) throw new Error('请先完成绑定')
        return update('settings', { ...opened.get(form), action: 'connect', kind: 'qq', ticket: v.ticket }, '日序小助手已绑定')
      }
      if (v.clearSignature) {
        if (v.secret) throw new Error('请在填写新签名和移除签名之间选择一项')
        if (!confirm('移除签名密钥后，后续通知将不再签名。确定继续？')) return
        delete v.clearSignature
        return update('settings', { ...opened.get(form), action: 'connect', kind: channel, config: v, clearSignature: true }, '已保存并移除签名')
      }
      if (v.port) v.port = Number(v.port)
      return update(
        'settings',
        { ...opened.get(form), action: 'connect', kind: channel, config: v },
        form.querySelector('.qq-bind .success') ? 'QQ 机器人已绑定' : '已保存，可点击「发送测试消息」验证',
      )
    case 'goal': {
      const expected = opened.get(form) || { instance: owner, expectedGoal: +form.elements.goal.defaultValue }
      await update('settings', { ...expected, action: 'goal', goal: +v.goal }, '饮水目标已更新')
      opened.set(form, { instance: expected.instance, expectedGoal: +v.goal })
      return
    }
  }
}
