import { btn } from '../../shared/ui.js'
import { choose, dialog, field } from '../../shared/forms.js'
import { frame } from './catalog.js'
import { settingsContent } from './content.js'
import { channels } from './notifications.js'
import { s } from '../../shared/state.js'

export function settings(config, tests, key) {
  return frame(key, settingsContent(key, config, tests), s.local)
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
    '<p>在本机填写一次 QQ 开放平台的机器人凭据。以后绑定私聊时，无需再次填写。</p>' +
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
        ? '<canvas class="qq-qr" role="img" aria-label="日序小助手添加二维码"></canvas><small>请用手机 QQ 扫码添加助手。群聊提醒请使用自定义机器人。</small>'
        : '<small>请先在 QQ 添加助手为好友，，群聊提醒请使用自定义机器人。</small>')
    : qqCredentials()
  const target = `<label>接收方式<select name="target">${builtin ? '' : '<option value="group">QQ 群</option>'}<option value="c2c" ${builtin ? 'selected' : ''}>QQ 私聊</option></select></label>`
  const bind =
    '<div class="qq-bind"><button type="button" class="soft">开始绑定</button>' +
    '<small role="status">匹配绑定码后将自动发送一条「日序测试消息」。' +
    (builtin ? '助手仅支持私聊。' : '群聊中的所有成员均可见。') + '</small></div>'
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
