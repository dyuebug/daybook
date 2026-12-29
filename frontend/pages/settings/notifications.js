import { btn, esc, icon } from '../../shared/ui.js'

export const channels = { wecom: '企业微信', feishu: '飞书', dingtalk: '钉钉', qq: 'QQ 机器人', email: '邮箱' }
export function checkChannels(config) {
  const record = value => value && typeof value === 'object' && !Array.isArray(value)
  if (!record(config?.channels) || Object.values(config.channels).some(v => typeof v !== 'string' || !v) ||
      (config.paused !== undefined && (!record(config.paused) || Object.values(config.paused).some(v => typeof v !== 'boolean'))))
    throw new Error('通知渠道状态不完整，请重新读取设置')
  return config
}

function deliverySummary(state, info) {
  if (!info?.planned) return ''
  const attempts = info.attempts ? ` · 已尝试 ${info.attempts} 次` : ''
  const reason = info.reason || (state === 'failed' ? '旧记录未保存具体原因' : '')
  return `<small>计划时间 ${esc(info.planned)}${esc(attempts)}</small>${
    reason ? `<small class="delivery-reason">${esc(reason)}</small>` : ''
  }`
}
function channelRow(k, name, state, test, assistant, summary, paused) {
  const busy = test?.state === 'pending'
  let connect = state ? '重新配置' : '配置'
  let detail = state || '未配置'
  if (assistant) {
    if (assistant.ready) connect = assistant.bound ? '重新绑定' : '绑定助手'
    else if (!state) connect = '自定义机器人'
    if (assistant.bound) name = assistant.target === 'group' ? '日序小助手 · QQ 群' : '日序小助手 · QQ 私聊'
    else if (state) name = 'QQ 机器人 · 自定义'
    else if (assistant.ready) detail = '助手已设置 · 未绑定'
  }
  const send = btn(
    'test:' + k,
    icon('send', 15) + '<span>' + (busy ? '发送中…' : '发送测试消息') + '</span>',
    'soft',
  )
  const feedback = test
    ? `<small role="status" class="test-result ${test.state}">${esc(test.text)}</small>`
    : ''
  return `<div class="channel-row" id="channel-${k}">
    <div class="row">${icon(k === 'email' ? 'mail' : 'send')}<div class="rowbody">${name}<small>${paused ? '定时投递已暂停 · ' : ''}${detail}</small>${summary}</div>
      <fieldset class="channel-actions" ${busy ? 'disabled' : ''}>
        ${state ? send : ''}
        ${state ? btn((paused ? 'channel-resume:' : 'channel-pause:') + k, paused ? '恢复投递' : '暂停投递', 'line') : ''}
        ${assistant && !assistant.bound ? btn('qq-setup', assistant.ready ? '助手设置' : '设置日序小助手', 'line') : ''}
        ${btn('connect:' + k, connect, 'line')}
        ${state ? btn('disconnect:' + k, assistant?.bound ? '解绑' : '断开', 'danger') : ''}
      </fieldset>
    </div>${state ? feedback : ''}
  </div>`
}
export function notifications(config, tests) {
  const status = {
    ready: '已配置 · 暂无普通提醒记录',
    sent: '最近定时提醒 · 平台已受理',
    queued: '最近定时提醒 · 等待发送',
    failed: '最近定时提醒 · 发送失败',
    expired: '最近定时提醒 · 已过期',
  }
  return `<section id="settings-alerts">
 <h2>站内提醒</h2><div><button id="browser-notify" class="line" type="button">浏览器通知</button> <small role="status"></small></div>
 <p>在待办、习惯、用药或倒数日中设置提醒时间。习惯和用药只在站内提醒，请保持页面打开。</p>
 <div class="chips">${btn('alerts', '今日提醒', 'line')}${btn('go:habit-notices', '习惯提醒', 'line')}</div>
 </section>
 <section id="settings-channels"><h2>通知渠道</h2>
 <p>群成员可见提醒标题。发送测试消息会立即联系该渠道，消息不含个人记录。平台受理后，请在接收端确认。</p>
 <p>下方显示普通提醒与里程碑的最近投递。日程投递历史请在日历中打开对应日程的「日程提醒」。</p>
 <p>暂停仅停止定时投递，保留配置。手动测试和已发出的请求不受影响。恢复后，系统可能补发最近 10 分钟的提醒或重试 30 分钟内的排队项。</p>
 ${Object.entries(channels)
   .map(([k, name]) =>
     channelRow(
       k,
       name,
       config.channels[k] && (Object.hasOwn(status, config.channels[k]) ? status[config.channels[k]] : '已配置 · 投递状态未知'),
       tests[k],
       k === 'qq' && config.qqAssistant,
       deliverySummary(config.channels[k], config.deliveries?.[k]),
       config.paused?.[k],
     ),
   )
   .join('')}</section>`
}
