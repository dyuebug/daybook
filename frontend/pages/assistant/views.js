import { esc, icon } from '../../shared/ui.js'
import { s } from '../../shared/state.js'

export const workspaceTab = ['智能工作区', 'sparkle', '本机会话 · 写入前确认']

export const tabs = {
  connect: ['消息渠道', 'link-2', '微信与 QQ 对话连接'],
  agent: ['Agent 助手', 'brain', '日程管理与学习问答'],
  sessions: ['对话存储', 'clipboard-list', '查看已保存的对话'],
  docs: ['文档管理', 'book-open', '导入学习资料与链接'],
  tasks: ['任务提醒', 'alarm-clock', '与日序待办同步'],
  logs: ['消息记录', 'clock-3', '按内容查找消息'],
  help: ['使用帮助', 'circle-help', '快速上手与指令速查'],
}

const statusText = {
  disconnected: '未连接',
  wait: '等待扫码',
  scaned: '等待微信确认',
  need_verifycode: '等待配对码',
  connected: '已连接',
  expired: '已过期',
  error: '连接异常',
}

const chatIcon = `<svg width="17" height="17" viewBox="0 0 24 24" aria-hidden="true" class="wx-logo">
  <path d="M12.5 14a6.8 6.8 0 1 0-7 1L4 18l4-1.5h2"/>
  <path d="M21 19a5.8 5.8 0 1 0-3 2l4 1z"/>
</svg>`
const send = (label) => `<button class="wx-primary" type="submit">${label}</button>`
const action = (key, text, cls = '', id = '') =>
  `<button type="button" class="wx-button ${cls}" data-wx="${key}" data-id="${esc(id)}">${text}</button>`
const stamp = (at) =>
  new Date(at * 1000).toLocaleString('zh-CN', { dateStyle: 'short', timeStyle: 'short' })
const empty = (text) => `<p class="wx-empty">${text}</p>`
const heading = (name, text) => `<h2>${icon(name, 16)}${text}</h2>`

function connectionLabel(channel) {
  if (channel?.status === 'connected' && channel.online === false)
    return channel.error ? '连接异常' : '等待平台确认'
  return statusText[channel?.status] || '未连接'
}

export function sidebar(tab, wechat, qq) {
  const wechatActive = wechat?.status === 'connected' && wechat.online !== false
  const qqActive = qq?.status === 'connected' && qq.online !== false
  const active = wechatActive || qqActive
  const state =
    wechatActive && qqActive
      ? '微信与 QQ 已连接'
      : wechatActive
        ? '微信已连接'
        : qqActive
          ? 'QQ 已连接'
          : wechat
            ? connectionLabel(qq?.status === 'connected' ? qq : wechat)
            : '读取中'
  const available = active ? '对话助手可用' : '本机对话可用'
  return `<div class="wx-brand">${chatIcon}日序助手<span>Beta</span></div>
    <button type="button" class="wx-start" data-tab="workspace" ${tab === 'workspace' ? 'aria-current="page"' : ''}>${icon(workspaceTab[1], 16)}${workspaceTab[0]}</button>
    <nav aria-label="日序助手导航">${Object.entries(tabs)
      .map(
        ([id, [label, name]]) =>
          `<button type="button" data-tab="${id}" ${tab === id ? 'aria-current="page"' : ''}>${icon(name, 16)}${label}</button>`,
      )
      .join('')}</nav>
    <a href="#home">${icon('arrow-left', 16)}返回日序</a>
    <button type="button" data-wx="connect" class="wx-state ${active ? 'wx-live' : ''}">${chatIcon}
    <span>${state}<small>${available}</small></span>${icon('chevron-right', 15)}</button>`
}

function help({ welcome, commands }) {
  const steps = [
    ['connect', '扫码连接', '在「消息渠道」扫码，再到微信助手设置授权'],
    ['agent', '选择 Agent', '在「Agent 助手」页选择日程或学习'],
    ['chat', '发送消息', '在微信向 Bot 发消息，或在本机对话'],
    ['docs', '导入文件', '导入文本、链接或用视觉模型识别图片'],
  ]
  return `${heading('sparkle', '快速开始')}
    <div class="wx-steps">${steps
      .map(
        ([key, title, hint], i) =>
          `<button type="button" data-wx="${key}"><b>${i + 1}</b><span><strong>${title}</strong>${hint}</span></button>`,
      )
      .join('')}</div>
    <h3>Bot 首条自动回复</h3>
    <div class="wx-welcome">${esc(welcome) || '尚未设置欢迎语'}</div>
    <p>${welcome ? '首条自动回复适用于 QQ 私聊。微信还需启用助手并关闭回复脱敏。' : '可以在「Agent 助手」中设置首条自动回复。'}</p>
    <h2 class="wx-lookup">微信私聊</h2>
    <p>先在<a class="wx-settings-link" href="#settings/wechat">微信助手设置</a>开启所需权限。可以试试“明天有什么安排？”或“喝水300毫升”。多笔记账请先核对计划再确认。</p>
    <h2 class="wx-lookup">本机对话指令速查</h2>
    <p>以下指令适用于本机对话。微信的 /note 写入备忘录，私聊可发送“帮助”查看用法。</p>
    <table class="wx-commands"><thead><tr><th scope="col">指令</th><th scope="col">说明</th></tr></thead>
    <tbody>${(commands || []).map((c) => `<tr><td><code>${esc(c.command)}</code></td><td>${esc(c.description)}</td></tr>`).join('')}</tbody></table>`
}

function connection({ wechat: w, qq }) {
  const active = w.status === 'connected'
  const waiting = ['wait', 'scaned', 'need_verifycode'].includes(w.status)
  const verify = w.status === 'need_verifycode'
  return `${heading('smartphone', '微信助手')}
    <p>仅接收扫码账号的私聊。新绑定默认关闭业务操作。</p>
    ${active ? `<p role="status">微信接收 · ${connectionLabel(w)}</p>` : ''}
    ${w.error ? `<p role="alert">${esc(w.error)}</p>` : ''}
    ${waiting && w.qr ? '<canvas class="wx-qr" role="img" aria-label="微信登录二维码"></canvas>' : ''}
    ${waiting ? `<p role="status">${verify ? '请输入微信提示的配对码' : w.status === 'scaned' ? '已扫码，请在微信中确认连接。' : '请用微信扫描二维码，请勿转发或截图分享。'}</p>` : ''}
    ${verify ? `<form id="wx-verify"><label>配对码<input name="code" required autocomplete="off" inputmode="numeric" pattern="[0-9]{1,12}" maxlength="12"></label>${send('确认配对')}</form>` : ''}
    <div class="wx-actions">${active ? action('disconnect', '断开微信', 'wx-danger') : waiting ? action('cancel', '取消连接') : action('login', '获取登录二维码', 'wx-primary')}
      <a class="wx-settings-link" href="#settings/wechat">管理微信授权、会话与执行历史</a>
    </div>
    ${
      active
        ? `<h3>微信任务提醒</h3><p>${w.canNotify ? '开启后，日序将通过微信发送已开启提醒的事项。' : '请先给微信助手发一条私聊消息，再刷新连接状态。'}</p>
      ${w.canNotify || w.notify ? action('notify', w.notify ? '关闭微信提醒' : '开启微信提醒') : ''}`
        : ''
    }
    <hr><h2>QQ 助手</h2><p>${qq?.target ? `已绑定${qq.target === 'group' ? 'QQ群' : 'QQ私聊'}。` : '请先在「设置 → QQ」配置日序机器人并绑定私聊。群聊绑定仍可用于通知提醒。'}</p>
    ${qq?.error ? `<p role="alert">${esc(qq.error)}</p>` : ''}
    <p role="status">连接状态：${connectionLabel(qq)}</p>
    <div class="wx-actions">${action(qq?.status === 'connected' ? 'qq-disconnect' : 'qq-connect', qq?.status === 'connected' ? '停止 QQ 对话' : '连接 QQ 助手', qq?.status === 'connected' ? 'wx-danger' : 'wx-primary')}</div>
    <p>QQ 助手当前仅支持已绑定私聊的文本消息。为保护个人日程，暂不开放群聊对话。附件暂不处理。停止对话不会关闭 QQ 提醒。</p>`
}

export function messages(items) {
  return (items || [])
    .map(
      (m) => `<div class="wx-message">
    <small>${m.role === 'user' ? '我' : '助手'} · ${m.source === 'wechat' ? '微信' : m.source === 'qq' ? 'QQ' : '本机'} · ${stamp(m.at)}</small><div>${esc(m.text)}</div></div>`,
    )
    .join('')
}

function agent({ agent, agents, model, welcome, current }) {
  return `<form id="wx-config">
    <div class="wx-fields"><label>处理 Agent<select name="agent">${agents.map(({ name }) => `<option ${name === agent ? 'selected' : ''}>${esc(name)}</option>`).join('')}</select></label>
    <p>模型服务在「设置 → Agent 助手模型服务」中配置${model ? `，当前模型为 ${esc(model)}` : '。未配置时仍可使用本地指令和资料检索'}。</p></div>
    <details><summary>Bot 首条自动回复</summary><label>欢迎语<textarea name="welcome" rows="2" maxlength="500" placeholder="留空关闭首条自动回复">${esc(welcome)}</textarea></label></details>
    <div class="wx-actions">${send('保存设置')}<small>图片识别需要支持视觉输入的模型。</small></div></form>
    <div class="wx-actions wx-bar">${heading('send', '本机对话')}${action('new', '保存并新建')}${action('clear', '清空上下文')}</div>
    <p>${model ? '可直接说「帮我添加待办，明天复习英语」或「记一下：今天的学习心得……」。每条消息处理一项创建操作，成功后会显示保存结果。' : '自然语言创建待办和记录笔记需要先在设置中配置模型服务，当前可使用 /task、/note 等本地指令。'}</p>
    <p>发「咖啡 18」「微信打车32元」或「收到稿费500元」可预览分类和账户。单笔、多笔均须回复「确认记账」才会入账。可问「本月餐饮花了多少」，或发 /ledger 查看本月收支。</p>
    <div id="wx-current" role="log">${messages(current) || empty('试试「今日待办」或「/docs 关键词」。')}</div>
    <form id="wx-chat"><textarea name="text" aria-label="发送消息" rows="3" required placeholder="输入问题或指令，发送 /help 查看用法"></textarea>
    <div class="wx-actions"><small>Ctrl + Enter 发送</small>${send('发送消息')}</div></form>`
}

function sessions({ sessions, messages: items }) {
  if (items) return `${action('sessions', '返回已保存的对话')}${messages(items) || empty('对话为空')}`
  return `${heading('clipboard-list', '已保存的对话')}<p>在对话中发送 /new 或点击「保存并新建」归档当前对话。</p>
    ${(sessions || []).map((v) => action('session', `<span>${esc(v.title)}<small>${stamp(v.at)} · ${Number(v.count)} 条消息</small></span>${icon('chevron-right', 16)}`, 'wx-row', v.id)).join('') || empty('暂时没有已保存的对话。')}`
}

function docs({ docs, document: doc }) {
  if (doc)
    return `${action('docs', '返回文档列表')}<h3>${esc(doc.title)}</h3><div class="wx-body">${esc(doc.body)}</div>`
  return `${heading('book-open', '导入学习资料')}
    <form id="wx-import">
      <label>标题（可选）<input name="name" maxlength="120" placeholder="例如：线性代数复习"></label>
      <label>文本或链接<textarea name="text" rows="3" placeholder="粘贴内容，链接仅作为网址收藏"></textarea></label>
      <label>或选择本机文件<input type="file" name="file" accept=".md,.txt,.png,.jpg,.jpeg"></label>
      <small>支持 UTF-8 文本或 Markdown（60 KB 内）。PNG、JPEG 图片（2 MiB 内）需本机视觉模型识别。导入结果同步到日序备忘录。</small>
      <div class="wx-actions">${send('导入文档')}</div></form>
    <h3>最近的助手文档</h3>${(docs || []).map((v) => action('document', `<span>${esc(v.title)}<small>${esc(v.body)}</small></span>${icon('chevron-right', 16)}`, 'wx-row', v.id)).join('') || empty('导入后可以在这里查看资料。')}`
}

function tasks({ tasks }) {
  return `${heading('calendar-plus', '新建待办')}
    <form id="wx-task">
      <label>任务名称<input name="title" required maxlength="120" placeholder="例如：复习英语单词"></label>
      <div class="wx-fields"><label>任务日期<input type="date" name="date" required min="1900-01-01" max="9998-12-31" value="${s.today}"></label>
      <label>提醒时间（可选）<input type="time" name="time"></label></div>
      <div class="wx-actions">${send('添加任务')}<small>选择时间后将通过已启用的通知渠道发送提醒。</small></div></form>
    <h3>日序待办 · 最多 50 项</h3>${
      (tasks || [])
        .map((t) =>
          action(
            'done',
            `${icon(t.done ? 'circle-check' : 'circle', 18)}<span>${esc(t.title)}<small>${esc(t.date)} ${esc(t.time)}${t.remind ? ' · 已设提醒' : ''}</small></span>${t.done ? '撤销完成' : '完成'}`,
            'wx-row ' + (t.done ? 'wx-done' : ''),
            t.id,
          ),
        )
        .join('') || empty('还没有待办任务。')
    }`
}

export const pages = {
  help,
  connect: connection,
  agent,
  sessions,
  docs,
  tasks,
  logs: () =>
    '<input id="wx-search" type="search" aria-label="搜索消息记录" placeholder="搜索消息内容"><div id="wx-logs"></div>',
}
