import { appearancePanel } from './appearance.js'
import { s } from '../../shared/state.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { choose, dialog, field } from '../../shared/forms.js'

const channels = { wecom: '企业微信', feishu: '飞书', dingtalk: '钉钉', qq: 'QQ 机器人', email: '邮箱' }
function deliverySummary(state, info) {
  if (!info?.planned) return ''
  const attempts = info.attempts ? ` · 已尝试 ${info.attempts} 次` : ''
  const reason = info.reason || (state === 'failed' ? '旧记录未保存具体原因' : '')
  return `<small>计划时间 ${esc(info.planned)}${esc(attempts)}</small>${
    reason ? `<small class="delivery-reason">${esc(reason)}</small>` : ''
  }`
}
function channelRow(k, name, state, test, assistant, summary) {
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
  return `<div class="channel-row">
    <div class="row">${icon(k === 'email' ? 'mail' : 'send')}<div class="rowbody">${name}<small>${detail}</small>${summary}</div>
      <fieldset class="channel-actions" ${busy ? 'disabled' : ''}>
        ${state ? send : ''}
        ${assistant && !assistant.bound ? btn('qq-setup', assistant.ready ? '助手设置' : '设置日序小助手', 'line') : ''}
        ${btn('connect:' + k, connect, 'line')}
        ${state ? btn('disconnect:' + k, assistant?.bound ? '解绑' : '断开', 'danger') : ''}
      </fieldset>
    </div>${state ? feedback : ''}
  </div>`
}
export function settings(config, tests) {
  if (!s.local)
    return `${appearancePanel()}<section><h2>已连接电脑端</h2><p>通知、订阅和目标请在电脑上管理。</p>${btn('unpair', '断开配对', 'line')}</section>`
  const status = {
    ready: '已配置 · 暂无提醒记录',
    sent: '最近定时提醒 · 平台已受理',
    queued: '最近定时提醒 · 等待发送',
    failed: '最近定时提醒 · 发送失败',
    expired: '最近定时提醒 · 已过期',
  }
  return `${appearancePanel()}<section class="goal-panel"><h2>每日饮水目标</h2><form id="goal">${field('goal', '目标（mL）', s.goal, 'number', 'min="1" max="50000" required')}<button class="primary">保存目标</button></form></section>
 <section id="assistant-models" aria-label="Agent 助手模型服务"></section>
 <section><h2>通知渠道</h2><p>群成员可见待办和倒数日的标题。习惯和用药仅站内提醒，请保持页面打开。<br>点击「发送测试消息」会立即向该渠道发送一条不含个人记录的消息。</p>
 ${Object.entries(channels)
   .map(([k, name]) =>
     channelRow(
       k,
       name,
       status[config.channels[k]],
       tests[k],
       k === 'qq' && config.qqAssistant,
       deliverySummary(config.channels[k], config.deliveries?.[k]),
     ),
   )
   .join('')}</section>
 <section><h2>全局 ICS 日历订阅</h2><p>使用日历客户端的「从网址订阅」功能。订阅不含习惯与健康记录，笔记仅显示类别。默认链接仅限本机，跨设备请替换为可访问的 HTTPS 服务地址。</p>
 <div class="chips">${btn('copy:feed', icon('copy', 16) + '复制订阅链接', 'soft')}${btn('reset:feed', '重置链接', 'line')}</div></section>
 <section><h2>手机配对</h2><p>启用 HTTPS 访问后，在手机浏览器打开服务地址并粘贴配对码。重置会断开其他设备。</p>
 <div class="chips">${btn('copy:pair', icon('smartphone', 16) + '复制配对码', 'soft')}${btn('reset:pair', '重置配对码', 'line')}</div></section>`
}
const qqCredentials = () =>
  field(
    'appId',
    '机器人 AppID',
    '',
    'text',
    'required autocomplete="off" inputmode="numeric" pattern="[0-9]{1,32}"',
  ) + field('secret', 'AppSecret', '', 'password', 'required autocomplete="off" maxlength="512"')

export function assistantSetup(ready) {
  return dialog(
    '设置日序小助手',
    '<p>在本机填写一次 QQ 开放平台的机器人凭据。以后绑定私聊或群聊时，无需再次填写。</p>' +
      qqCredentials() +
      '<label>机器人添加二维码（可选）<input type="file" name="qr" accept="image/png"></label>' +
      '<small>使用官方提供的 PNG 图片，最大 90 KiB，宽高均不超过 1024 像素。</small>' +
      (ready ? '<small>更新时需重新填写凭据。未选择图片将移除原二维码。</small>' : ''),
    'qq-assistant',
    '保存助手',
    ready ? btn('qq-clear', '清除助手', 'danger') : '',
  )
}

function qqConnection(assistant, custom) {
  const builtin = assistant?.ready && !custom
  const intro = builtin
    ? '<input type="hidden" name="ticket">' +
      (assistant.qr
        ? '<canvas class="qq-qr" role="img" aria-label="日序小助手添加二维码"></canvas><small>请用手机 QQ 扫码添加助手。群聊提醒需先邀请助手入群。</small>'
        : '<small>请先在 QQ 添加助手为好友，或邀请助手加入目标群。</small>')
    : qqCredentials()
  const target = `<label>接收方式<select name="target"><option value="group">QQ 群</option><option value="c2c" ${builtin ? 'selected' : ''}>QQ 私聊</option></select></label>`
  const bind =
    '<div class="qq-bind"><button type="button" class="soft">开始绑定</button>' +
    '<small role="status">匹配绑定码后将自动发送一条「日序测试消息」，群成员可见。</small></div>'
  const manual = builtin
    ? ''
    : field(
        'openid',
        '目标 OpenID',
        '',
        'text',
        'required autocomplete="off" maxlength="256" placeholder="绑定后自动填入，也可手动填写"',
      ) +
      '<small>手填时请使用 group_openid 或 user_openid，不能使用群号或 QQ 号。请确认机器人有主动消息权限。凭据保存在本机，保存后不会回显。</small>'
  const toggle = assistant?.ready
    ? btn(
        builtin ? 'qq-mode:custom' : 'qq-mode:assistant',
        builtin ? '使用自定义机器人' : '使用日序小助手',
        'qq-mode',
      )
    : ''
  return dialog(
    builtin ? '绑定日序小助手' : '连接 QQ 机器人',
    intro + target + bind + manual + toggle,
    'connection',
    builtin ? '等待绑定' : '保存配置',
  )
}

export function connection(k, assistant, custom = false) {
  const req = 'required autocomplete="off"'
  if (k === 'qq') return qqConnection(assistant, custom)
  const content =
    k === 'email'
      ? field('host', 'SMTP 服务器', '', 'text', req) +
        choose('port', '端口', 465, [465, 587]) +
        field('username', '用户名', '', 'text', req) +
        field('password', '密码或授权码', '', 'password', req) +
        field('from', '发件人', '', 'email', req) +
        field('to', '收件人', '', 'email', req)
      : field('url', 'Webhook 地址', '', 'password', req) +
        (k === 'wecom' ? '' : field('secret', '签名密钥（可选）', '', 'password', 'autocomplete="off"')) +
        field('keyword', '关键词（可选）')
  return dialog(
    '连接' + channels[k],
    content + '<small>凭据保存在本机数据库中，保存后不会回显。请使用个人专用渠道。</small>',
    'connection',
    '保存配置',
  )
}
