import { api, calendarURL, unpair } from '../../shared/api.js'
import { $ } from '../../shared/ui.js'
import { modal, show, toast } from '../../app/dialog.js'
import { assistantSetup, connection, settings } from './settings.js'
import { assistantConfig, setupQQBinding } from './qq-binding.js'
import { s } from '../../shared/state.js'

export const tests = {}
let config = {}, channel

function showModelChoices(models, selected = '') {
  const select = $('#model-choice')
  if (!select) return
  select.replaceChildren(new Option('请选择模型', ''))
  for (const name of models) select.add(new Option(name, name))
  select.value = models.includes(selected) ? selected : ''
}

async function fetchModelChoices(form) {
  const values = Object.fromEntries(new FormData(form))
  return api('assistant', {
    action: 'model-list',
    provider: values.provider,
    baseUrl: values.baseUrl,
    model: values.model,
    apiKey: values.apiKey,
  })
}

export async function autoFetchModelChoices(form) {
  const status = $('#model-list-status')
  if (!form?.isConnected || !form.elements.baseUrl.value.trim()) return
  const snapshot = ['provider', 'baseUrl', 'apiKey'].map((name) => form.elements[name].value)
  if (status) status.textContent = '正在获取模型列表…'
  try {
    const response = await fetchModelChoices(form)
    const current = ['provider', 'baseUrl', 'apiKey'].map((name) => form.elements[name].value)
    if (!form.isConnected || snapshot.some((value, i) => value !== current[i])) return
    s.modelChoices = response.models || []
    showModelChoices(s.modelChoices, form.elements.model.value)
    if (status) status.textContent = `已获取 ${s.modelChoices.length} 个模型`
  } catch (error) {
    if (form.isConnected && status) status.textContent = error.message === 'PAIR' ? '配对已失效，请重新连接' : `自动获取失败：${error.message}`
  }
}

export function renderSettings(data, modelService, models = []) {
  config = data
  return settings(config, tests, modelService, models)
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
  const pending = { state: 'pending', text: '等待平台响应，最多约 15 秒…' }
  displayTest(kind, pending)
  let result
  try {
    const response = await api('settings', { action: 'test', kind })
    if (!response.ok) throw new Error('没有收到有效回执，请检查接收端')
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
      text: e instanceof TypeError ? '连接中断，测试结果未知，请先检查接收端。' : e.message,
    }
  }
  if (tests[kind] !== pending) return
  result.text = new Date().toLocaleTimeString('zh-CN', { hour12: false }) + ' · ' + result.text
  displayTest(kind, result)
}

export async function settingsAction(cmd, arg, update) {
  switch (cmd) {
    case 'copy':
      await navigator.clipboard.writeText(arg === 'feed' ? calendarURL(config.feed) : config.pair)
      toast('已复制，请妥善保管')
      break
    case 'reset':
      if (confirm('重置后旧' + (arg === 'pair' ? '配对码' : '订阅链接') + '将立即失效，继续？'))
        return update('settings', { action: arg }, '已重置')
      break
    case 'unpair':
      unpair()
      location.reload()
      break
    case 'qq-setup': {
      return show(assistantSetup(config.qqAssistant.ready), () => {
        const form = $('#qq-assistant')
        return () => form.reset()
      })
    }
    case 'qq-clear':
      if (confirm('确定清除本机保存的助手凭据和二维码？下次绑定需要重新设置。'))
        return update('qq/assistant', { clear: true }, '已清除助手设置')
      break
    case 'qq-mode':
    case 'connect':
      channel = cmd === 'qq-mode' ? 'qq' : arg
      return show(connection(channel, config.qqAssistant, arg === 'custom'), () =>
        channel === 'qq' ? setupQQBinding($('#connection'), config.qqAssistant?.qr) : undefined,
      )
    case 'test':
      return testChannel(arg)
    case 'model-test':
      return update('assistant', { action: 'model-test' }, '模型服务连接成功')
    case 'model-list': {
      const form = $('#model-service')
      const response = await fetchModelChoices(form)
      s.modelChoices = response.models || []
      showModelChoices(s.modelChoices, form.elements.model.value)
      $('#model-list-status').textContent = `已获取 ${s.modelChoices.length} 个模型`
      toast(`已获取 ${s.modelChoices.length} 个模型`)
      break
    }
    case 'model-clear':
      if (confirm('确定清除模型服务设置和已保存的 API Key？'))
        return update('assistant', { action: 'model-service-clear' }, '模型服务设置已清除')
      break
    case 'disconnect': {
      const assistant = arg === 'qq' && config.qqAssistant?.bound
      if (
        confirm(
          assistant
            ? '确定解除当前 QQ 绑定？本机将保留助手设置，方便下次绑定。'
            : '确定断开并删除该渠道的配置？',
        )
      )
        return update('settings', { action: 'disconnect', kind: arg }, '通知渠道已断开')
      break
    }
  }
}

export async function saveSettings(form, v, update) {
  switch (form.id) {
    case 'qq-assistant': {
      const body = await assistantConfig(v)
      if (modal.open && form.isConnected)
        return update('qq/assistant', body, '助手已保存，请点击「绑定助手」')
      return
    }
    case 'connection':
      if (form.dataset.binding) return
      if (channel === 'qq' && form.elements.ticket) {
        if (!v.ticket) throw new Error('请先完成绑定')
        return update('settings', { action: 'connect', kind: 'qq', ticket: v.ticket }, '日序小助手已绑定')
      }
      if (v.port) v.port = Number(v.port)
      return update(
        'settings',
        { action: 'connect', kind: channel, config: v },
        form.querySelector('.qq-bind .success') ? 'QQ 机器人已绑定' : '已保存，可点击「发送测试消息」验证',
      )
    case 'goal':
      return update('settings', { action: 'goal', goal: +v.goal }, '饮水目标已更新')
    case 'model-service':
      return update('assistant', {
        action: 'model-service',
        provider: v.provider,
        baseUrl: v.baseUrl,
        model: v.model,
        apiKey: v.apiKey,
        clearAPIKey: Boolean(v.clearAPIKey),
      }, 'Agent 模型服务已保存')
  }
}
