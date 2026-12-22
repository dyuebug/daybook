import { s, btn, icon, esc, kinds, label, badge } from './ui.js'
const channels = { wecom: '企业微信', feishu: '飞书', dingtalk: '钉钉', qq: 'QQ 机器人', email: '邮箱' }
export const templates = ['阅读 30 分钟', '早睡', '冥想 10 分钟']
const field = (name, title, val = '', type = 'text', attrs = '') =>
  `<label>${title}<input type="${type}" name="${name}" value="${esc(val)}" ${attrs}></label>`
const check = (name, title, value) =>
  `<label class="toggle"><input type="checkbox" name="${name}" ${value ? 'checked' : ''}>${title}</label>`
const choose = (name, title, val, opts) =>
  `<label>${title}<select name="${name}">${opts.map((o) => `<option ${o == val ? 'selected' : ''}>${o}</option>`).join('')}</select></label>`
export const dialog = (
  title,
  content,
  form = '',
  submit = '保存',
  remove = '',
) => `<div class="section-title"><h2>${title}</h2>${btn('close', icon('x'), 'plain', '关闭')}</div>
 ${form ? `<form id="${form}">${content}<div class="actions">${remove}${btn('close', '取消', 'line')}<button class="primary">${submit}</button></div></form>` : content}`
export const chooser = () =>
  dialog(
    '新建记录',
    `<div class="chooser">${kinds.map((k) => btn('new:' + k, badge(k) + label(k))).join('')}</div>`,
  )
export function editor(k, r = {}) {
  const when = r.date || s.day,
    at = r.time ?? (['med', 'water', 'sport', 'weight'].includes(k) ? s.clock : '')
  let contents = ''
  if (!['weight', 'water'].includes(k)) {
    const prompts = {
      task: '要做什么？',
      habit: '习惯名称',
      med: '药品名称',
      count: '纪念日或事件',
      sport: '运动项目',
    }
    contents = field(
      'title',
      prompts[k],
      r.title,
      'text',
      `required maxlength="120" autofocus ${k === 'sport' ? 'list="sports"' : ''}`,
    )
    if (k === 'sport')
      contents +=
        '<datalist id="sports">' +
        ['跑步', '骑行', '游泳', '力量训练', '步行', '瑜伽', '羽毛球', '跳绳', '徒步']
          .map((x) => `<option>${x}</option>`)
          .join('') +
        '</datalist>'
  }
  if (k === 'task') contents += choose('tag', '优先级', r.tag, ['普通', '重要', '低优先级'])
  if (k === 'med')
    contents +=
      field('tag', '剂量（按实际填写）', r.tag, 'text', 'maxlength="50"') +
      check('done', '已服用', r.done ?? true)
  if (['sport', 'water', 'weight'].includes(k))
    contents += field(
      'amount',
      { sport: '时长（分钟）', water: '饮水量（mL）', weight: '体重（kg）' }[k],
      r.amount ?? (k === 'water' ? 250 : ''),
      'number',
      'min="0.01" step="0.01" required',
    )
  if (k === 'sport')
    contents += `<div class="pair">${field('distance', '距离（km）', r.distance, 'number', 'min="0" step="0.01"')}${field('kcal', '消耗（kcal）', r.kcal, 'number', 'min="0" step="0.01"')}</div>`
  contents += `<div class="pair">${field('date', k === 'habit' ? '开始日期 · 每日重复' : '日期', when, 'date', 'required min="1900-01-01" max="9998-12-31"')}${field('time', '时间', at, 'time')}</div>`
  contents += `<label>备注<textarea rows="2" name="body" maxlength="18000">${esc(r.body)}</textarea></label>`
  if (['task', 'habit', 'count', 'med'].includes(k))
    contents +=
      check('remind', '到时发送通知', r.remind) +
      '<small>需在设置中连接渠道。已完成或已打卡的项目不再提醒。</small>'
  return dialog(
    (r.id ? '编辑' : '新增') + label(k),
    contents,
    'editor',
    '保存',
    r.id ? btn('remove:' + r.id, icon('trash-2', 16) + '删除', 'danger') : '',
  )
}
export const search = () =>
  dialog(
    '搜索全部记录',
    field('q', '标题、备注或标签', s.q, 'search', 'required autofocus maxlength="100"'),
    'find',
    '搜索',
  )
export const pairing = () =>
  dialog(
    '连接日序',
    field('code', '电脑端「设置」中的配对码', '', 'password', 'required autofocus') +
      '<small>配对码会保存在此浏览器，请只在自己的设备上使用。</small>',
    'pairing',
    '连接',
  )
function channelRow(k, name, state, test) {
  const busy = test?.state === 'pending'
  const send = btn(
    'test:' + k,
    icon('send', 15) + '<span>' + (busy ? '发送中…' : '发送测试消息') + '</span>',
    'soft',
  )
  const feedback = test
    ? `<small role="status" class="test-result ${test.state}">${esc(test.text)}</small>`
    : ''
  return `<div class="channel-row">
    <div class="row">${icon(k === 'email' ? 'mail' : 'send')}<div class="rowbody">${name}<small>${state || '未配置'}</small></div>
      <fieldset class="channel-actions" ${busy ? 'disabled' : ''}>
        ${state ? send : ''}
        ${btn('connect:' + k, state ? '重新配置' : '配置', 'line')}
        ${state ? btn('disconnect:' + k, '断开', 'danger') : ''}
      </fieldset>
    </div>${state ? feedback : ''}
  </div>`
}
export function settings(config, tests) {
  if (!s.local)
    return `<section><h2>已连接电脑端</h2><p>通知、订阅和目标请在电脑上管理。</p>${btn('unpair', '断开配对', 'line')}</section>`
  const status = {
    ready: '已配置 · 暂无提醒记录',
    sent: '最近提醒 · 平台已受理',
    queued: '最近提醒 · 等待发送',
    failed: '最近提醒 · 发送失败',
    expired: '最近提醒 · 已过期',
  }
  return `<section><h2>每日饮水目标</h2><form id="goal">${field('goal', '目标（mL）', s.goal, 'number', 'min="1" max="50000" required')}<button class="primary">保存目标</button></form></section>
 <section><h2>通知渠道</h2><p>提醒会发送到所有已配置的渠道。群成员可见待办、习惯和倒数日的标题，用药仅显示类别。<br>点击「发送测试消息」会立即向该渠道发送一条不含个人记录的消息。</p>
 ${Object.entries(channels)
   .map(([k, name]) => channelRow(k, name, status[config.channels[k]], tests[k]))
   .join('')}</section>
 <section><h2>全局 ICS 日历订阅</h2><p>使用日历客户端的「从网址订阅」功能。链接持有人可读取全部日程，健康和笔记仅显示类别。默认链接仅限本机，跨设备请替换为可访问的 HTTPS 服务地址。</p>
 <div class="chips">${btn('copy:feed', icon('copy', 16) + '复制订阅链接', 'soft')}${btn('reset:feed', '重置链接', 'line')}</div></section>
 <section><h2>手机配对</h2><p>启用 HTTPS 访问后，在手机浏览器打开服务地址并粘贴配对码。重置会断开其他设备。</p>
 <div class="chips">${btn('copy:pair', icon('smartphone', 16) + '复制配对码', 'soft')}${btn('reset:pair', '重置配对码', 'line')}</div></section>`
}
export function connection(k) {
  const req = 'required autocomplete="off"'
  if (k === 'qq') {
    const content =
      field('appId', '机器人 AppID', '', 'text', req + ' inputmode="numeric" pattern="[0-9]{1,32}"') +
      field('secret', 'AppSecret', '', 'password', req + ' maxlength="512"') +
      '<label>接收方式<select name="target"><option value="group">QQ 群</option><option value="c2c">QQ 私聊</option></select></label>' +
      '<div class="qq-bind"><button type="button" class="soft">开始绑定</button>' +
      '<small role="status">用绑定码获取 OpenID。匹配后将自动发送一条「日序测试消息」，群成员可见。</small></div>' +
      field('openid', '目标 OpenID', '', 'text', req + ' maxlength="256" placeholder="绑定后自动填入，也可手动填写"') +
      '<small>手填时请使用 group_openid 或 user_openid，不能使用群号或 QQ 号。请确认机器人有主动消息权限。凭据保存在本机，保存后不会回显。</small>'
    return dialog('连接 QQ 机器人', content, 'connection', '保存配置')
  }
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
