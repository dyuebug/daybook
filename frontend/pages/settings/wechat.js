import { api } from '../../shared/api.js'
import { paintQR } from '../../shared/images.js'
import { s } from '../../shared/state.js'
import { esc } from '../../shared/ui.js'

const button = (action, label, cls = 'line') =>
  `<button type="button" data-connection="${action}" class="${cls}">${label}</button>`

const waiting = {
  wait: '请使用自己的微信扫码，不要转发二维码。',
  scaned: '已扫码，请在微信中确认。',
  need_verifycode: '请填写微信提示的配对码。',
}

function wechatMarkup({ wechat: wx, model, modelError }) {
  const status = wx.bound
    ? wx.online
      ? '已连接'
      : wx.error
        ? '接收中断'
        : '等待轮询确认'
    : wx.status === 'expired'
      ? '已过期'
      : waiting[wx.status]
        ? '等待授权'
        : '未连接'
  const verify = wx.status === 'need_verifycode'
  const last = { running: '处理中', ok: '已处理并回复', failed: '处理或回复失败' }[wx.messageState]
  return `<h2>微信助手</h2>
    <div class="link-summary">
      <div><small>微信身份</small><strong>${wx.bound ? '已绑定本人私聊' : '未绑定'}</strong></div>
      <div><small>消息接收</small><strong>${status}</strong></div>
      <div><small>当前模型</small><strong>${modelError ? '读取失败' : esc(model || '本地指令')}</strong></div>
    </div>
    ${wx.error ? `<p role="alert">${esc(wx.error)}</p>` : ''}
    ${
      waiting[wx.status]
        ? `<p role="status">${waiting[wx.status]}</p>
      ${
        verify
          ? `<form autocomplete="off"><label>配对码<input type="text" inputmode="numeric" name="code" required pattern="[0-9]{1,12}" maxlength="12"></label>
        <button type="submit" class="primary">确认配对</button></form>`
          : '<canvas role="img" aria-label="微信登录二维码"></canvas>'
      }`
        : ''
    }
    <div class="chips">
      ${
        wx.bound
          ? button('disconnect', '解除绑定', 'danger')
          : waiting[wx.status]
            ? button('cancel', '取消连接')
            : button('login', wx.status === 'expired' || wx.error ? '重新扫码连接' : '扫码连接', 'primary')
      }
      ${button('refresh', '刷新状态')}
    </div>
    <p>扫码确认后，仅接受该微信身份的私聊。后端会在临时中断后自动重连。更换账号请先解除绑定，再重新扫码。</p>
    ${
      wx.bound
        ? `<h3>私聊与任务提醒</h3>
      <p>本次连接最近消息 · ${last ? esc(new Date(wx.messageAt * 1000).toLocaleString('zh-CN')) + ' · ' + last : '暂无记录'}</p>
      <p>${
        wx.canNotify
          ? '测试仅向已绑定的微信私聊发送一条固定文本，不含业务记录。'
          : '请先向微信助手发送一条私聊消息，收到后可测试发送和开启提醒。'
      }</p>
      <div class="chips">
        ${wx.canNotify || wx.notify ? button('notify', wx.notify ? '关闭微信提醒' : '开启微信提醒') : ''}
        ${wx.canNotify ? button('test', '发送测试消息', 'soft') : ''}
      </div>`
        : ''
    }
    <h3>支持的操作</h3>
    <p>可查询日程、操作待办、记账及查询收支、检索助手文档。启用模型后，助手可将对话和相关资料发给配置的服务。图片识别需要支持视觉输入的模型。</p>
    <div class="chips"><a href="#assistant">进入助手工作区</a><a href="#settings/ai">管理模型</a></div>`
}

function qqMarkup({ qq }, config) {
  const running = qq.status === 'connected'
  const status = qq.online ? '已连接' : qq.error ? '连接异常' : running ? '等待网关确认' : '未连接'
  const available = config?.bound && config.target === 'c2c'
  return `<h2>QQ 助手对话</h2>
    <p>消息接收 · ${status}</p>
    ${qq.error ? `<p role="alert">${esc(qq.error)}</p>` : ''}
    <p>${
      available
        ? '仅接收绑定私聊的文本。停止对话不影响 QQ 通知。'
        : '请先在 QQ 渠道绑定日序小助手私聊。群聊和自定义机器人仅用于通知。'
    }</p>
    <div class="chips">${
      running ? button('qq-disconnect', '停止 QQ 对话') : available ? button('qq-connect', '连接 QQ 助手', 'soft') : ''
    }${button('refresh', '刷新状态')}</div>`
}

function mountConnection(panel, wechat, config) {
  const endpoint = 'assistant?view=' + (wechat ? 'wechat' : 'connections')
  const instance = s.instance
  const lifetime = new AbortController()
  let state, timer, request, busy, previous
  panel.innerHTML = '<div class="link-body"></div><output role="status">正在读取连接状态…</output>'
  const body = panel.firstElementChild
  const output = panel.lastElementChild
  function feedback(text, alert = false) {
    output.setAttribute('role', alert ? 'alert' : 'status')
    output.textContent = text
  }
  function schedule() {
    const polling = wechat && ['wait', 'scaned'].includes(state.wechat.status)
    if (!polling && (wechat ? !state.wechat.bound : state.qq.status !== 'connected')) return
    timer = setTimeout(
      () => {
        if (document.hidden) return schedule()
        run(polling ? 'poll' : 'refresh', true)
      },
      polling ? 1200 : 10000,
    )
  }
  async function run(action, background = false) {
    if (busy || lifetime.signal.aborted) return
    clearTimeout(timer)
    request?.abort()
    const controller = new AbortController()
    request = controller
    const { signal } = controller
    const timeout = setTimeout(() => controller.abort('timeout'), action === 'poll' ? 95000 : 30000)
    const enabled = !state?.wechat.notify
    const code = body.querySelector('[name=code]')?.value
    const data =
      action === 'refresh'
        ? undefined
        : {
            instance,
            action,
            revision: state.wechat.revision,
            ...(action === 'notify' ? { enabled } : {}),
            ...(action === 'poll' && code ? { code } : {}),
          }
    if (!background) {
      busy = true
      body.inert = true
      panel.setAttribute('aria-busy', 'true')
      feedback(action === 'refresh' ? '正在刷新状态…' : '正在处理…')
    }
    try {
      const result = await api(endpoint, data, undefined, signal)
      if (signal.aborted) throw signal.reason
      if (!panel.isConnected) return
      if (
        !result?.wechat?.revision ||
        !result?.qq ||
        result.action !== (data?.action || '') ||
        result.instance !== instance ||
        s.instance !== instance
      )
        throw new TypeError()
      if (
        (action === 'notify' && result.wechat.notify !== enabled) ||
        (action === 'disconnect' && result.wechat.bound) ||
        (action === 'qq-connect' && result.qq.status !== 'connected') ||
        (action === 'qq-disconnect' && result.qq.status === 'connected')
      )
        throw new TypeError()
      state = result
      const next = wechat ? wechatMarkup(state) : qqMarkup(state, config)
      if (next !== previous || !background) {
        const focus = body.contains(document.activeElement) && document.activeElement.dataset.connection
        body.innerHTML = next
        previous = next
        const canvas = body.querySelector('canvas')
        if (canvas) await paintQR(canvas, state.wechat.qr)
        if (signal.aborted) return
        body.inert = false
        if (focus)
          (body.querySelector(`[data-connection="${focus}"]`) || body.querySelector('button'))?.focus({
            preventScroll: true,
          })
      }
      if (action === 'test') feedback('平台已受理测试消息，请在微信中核对。')
      else if (action === 'notify') feedback(state.wechat.notify ? '微信提醒已开启。' : '微信提醒已关闭。')
      else if (action === 'disconnect') feedback('微信身份已解绑，微信提醒已关闭。')
      else if (!background || action === 'poll') feedback('')
      schedule()
    } catch (e) {
      if (signal.aborted && signal.reason !== 'timeout') return
      const message =
        e.status === 400 || e.status === 409
          ? e.message
          : data && action !== 'poll'
            ? '操作结果未确认，请先刷新状态并核对接收端。'
            : '无法确认连接状态，请刷新后重试。'
      feedback(message, true)
      if (!state) body.innerHTML = button('refresh', '重新读取')
    } finally {
      clearTimeout(timeout)
      if (request.signal === signal) {
        busy = false
        body.inert = false
        panel.removeAttribute('aria-busy')
      }
    }
  }
  const changed = () => !!body.querySelector('[name=code]')?.value
  body.addEventListener(
    'click',
    (event) => {
      const action = event.target.closest('[data-connection]')?.dataset.connection
      if (!action || busy) return
      if (
        action === 'disconnect' &&
        !confirm('解除微信身份绑定？将停止接收消息，关闭微信提醒，并使尚未发送的微信提醒失效。')
      )
        return
      if (action === 'qq-disconnect' && !confirm('停止 QQ 对话接收？通知渠道配置会保留。')) return
      if (changed() && !confirm('继续将清除当前填写的配对码，是否继续？')) return
      run(action)
    },
    { signal: lifetime.signal },
  )
  body.addEventListener(
    'submit',
    (event) => {
      event.preventDefault()
      event.stopPropagation()
      run('poll')
    },
    { signal: lifetime.signal },
  )
  function close() {
    lifetime.abort()
    request?.abort()
    clearTimeout(timer)
    panel.replaceChildren()
  }
  window.addEventListener('daybook:unpair', close, { signal: lifetime.signal })
  run('refresh')
  return { close, changed, panel }
}

export const mountWechat = (panel) => mountConnection(panel, true)
export const mountQQ = (panel, config) => mountConnection(panel, false, config)
