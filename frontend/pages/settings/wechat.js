import { api } from '../../shared/api.js'
import { paintQR } from '../../shared/images.js'
import { s } from '../../shared/state.js'
import { esc } from '../../shared/ui.js'
import { finishWechatLocation } from './catalog.js'
import { matchesPolicy, policyMarkup, readPolicy, updatePolicy } from './wechat-policy.js'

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
  return `<h3>连接与身份</h3>
    <div class="link-summary">
      <div><small>微信身份</small><strong>${wx.bound ? esc(wx.identity || '已绑定本人私聊') : '未绑定'}</strong></div>
      <div><small>消息接收</small><strong>${status}</strong></div>
      <div><small>指令模型</small>${!modelError && model?.length > 28
        ? `<details data-log="model"><summary>查看完整名称</summary><strong>${esc(model)}</strong></details>`
        : `<strong>${modelError ? '读取失败' : esc(model || '本地指令')}</strong>`}
        ${model && !wx.policy?.grants?.model ? '<small>微信未授权模型</small>' : ''}</div>
      <div><small>业务操作</small><strong>${!wx.bound ? '未授权' : !wx.policy ? '状态未知' : wx.policy.enabled ? '已开启' : '已关闭'}</strong></div>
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
      ${wx.bound ? button('refresh', '刷新状态') : ''}
      ${
        wx.bound
          ? button('disconnect', '解除绑定', 'danger')
          : waiting[wx.status]
            ? button('cancel', '取消连接')
            : button('login', wx.status === 'expired' || wx.error ? '重新扫码连接' : '扫码连接', 'primary')
      }
      ${!wx.bound ? button('refresh', '刷新状态') : ''}
    </div>
    <div data-connection-status></div>
    ${!wx.bound ? '<p>仅接受扫码账号的私聊。请保持日序后端运行。</p>' : ''}
    ${
      wx.bound
        ? `<h3>私聊与任务提醒</h3>
      <p>最近消息 · ${last ? esc(new Date(wx.messageAt * 1000).toLocaleString('zh-CN')) + ' · ' + last : '暂无记录'}</p>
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
    ${policyMarkup(wx)}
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
  const policyAction = action => ['policy', 'revoke', 'end-session'].includes(action)
  const policy = () => body.querySelector('#wechat-policy')
  const dirty = () => !!policy() && !matchesPolicy(readPolicy(policy()), state.wechat.policy)
  const editing = () => dirty() || policy()?.contains(document.activeElement) && document.activeElement.matches('input')
  const changed = () => dirty() || !!body.querySelector('[name=code]')?.value
  function focusTarget() {
    const active = document.activeElement
    if (!body.contains(active)) return
    if (active.dataset.connection) return { action:active.dataset.connection }
    if (active.matches('summary')) return { log:active.closest('details')?.dataset.log }
    if (active.matches('a[href]')) return { href:active.href }
  }
  function restoreFocus(target) {
    if (!target || document.activeElement !== document.body) return
    let el
    if (target.action) {
      el = [...body.querySelectorAll('[data-connection]')].find(b => b.dataset.connection === target.action)
      el ??= body.querySelector('button:enabled')
    } else if (target.log) {
      el = [...body.querySelectorAll('details')].find(d => d.dataset.log === target.log)?.querySelector('summary')
    } else if (target.href) {
      el = [...body.querySelectorAll('a[href]')].find(a => a.href === target.href)
    }
    el?.focus({ preventScroll:true })
  }
  function feedback(text, alert = false, action = '', saved = false) {
    const target = (policyAction(action) && policy()?.querySelector('output')) || output
    for (const el of panel.querySelectorAll('output')) el.textContent = ''
    target.setAttribute('role', alert ? 'alert' : 'status')
    target.toggleAttribute('data-saved', saved)
    target.textContent = text
  }
  function schedule() {
    const polling = wechat && ['wait', 'scaned'].includes(state.wechat.status)
    if (!polling && (wechat ? !state.wechat.bound : state.qq.status !== 'connected')) return
    timer = setTimeout(
      () => {
        if (document.hidden || editing()) return schedule()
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
    // 主动操作在 inert 前记录焦点，后台响应则在重绘前读取，避免抢走搜索框焦点。
    const focus = background ? null : focusTarget()
    const data =
      action === 'refresh'
        ? undefined
        : {
            instance,
            action,
            revision: state.wechat.revision,
            ...(action === 'notify' ? { enabled } : {}),
            ...(action === 'poll' && code ? { code } : {}),
            ...(action === 'policy' ? { policy:readPolicy(policy()) } : {}),
          }
    if (!background) {
      busy = true
      body.inert = true
      panel.setAttribute('aria-busy', 'true')
      feedback(action === 'refresh' ? (state ? '正在刷新状态…' : '正在读取连接状态…') : '正在处理…', false, action)
    }
    try {
      const result = await api(endpoint, data, undefined, signal)
      if (signal.aborted) throw signal.reason
      if (!panel.isConnected) return
      // 请求返回前可能刚改过开关。不能替换表单或悄悄提升待提交的版本。
      if (background && editing()) return schedule()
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
        (policyAction(action) && (!result.wechat.bound || !result.wechat.policy?.grants ||
          result.wechat.identity !== state.wechat.identity || result.wechat.revision === data.revision ||
          result.wechat.pending?.length)) ||
        (action === 'policy' && !matchesPolicy(data.policy, result.wechat.policy)) ||
        (action === 'end-session' && !matchesPolicy(state.wechat.policy, result.wechat.policy)) ||
        (action === 'revoke' && (result.wechat.policy?.enabled !== false || result.wechat.notify ||
          Object.values(result.wechat.policy.grants || {}).some(Boolean))) ||
        (action === 'qq-connect' && result.qq.status !== 'connected') ||
        (action === 'qq-disconnect' && result.qq.status === 'connected')
      )
        throw new TypeError()
      const next = wechat ? wechatMarkup(result) : qqMarkup(result, config)
      state = result
      if (next !== previous || !background) {
        const target = background ? focusTarget() : focus
        const open = [...body.querySelectorAll('details[open]')].map(el => el.dataset.log)
        // 输出节点独立于可替换模板，错误和进度继续由同一个 live region 报告。
        panel.append(output)
        body.innerHTML = next
        if (policy()) {
          policy().elements.mode.value = state.wechat.policy.mode
          updatePolicy(policy(), state.wechat.policy)
        }
        for (const el of body.querySelectorAll('details')) el.open = open.includes(el.dataset.log)
        body.querySelector('[data-connection-status]')?.append(output)
        previous = next
        const canvas = body.querySelector('canvas')
        if (canvas) await paintQR(canvas, state.wechat.qr)
        if (signal.aborted) return
        body.inert = false
        if (wechat) finishWechatLocation(panel)
        restoreFocus(target)
      }
      if (action === 'test') feedback('平台已受理测试消息，请在微信中核对。')
      else if (action === 'notify') feedback(state.wechat.notify ? '微信提醒已开启。' : '微信提醒已关闭。')
      else if (action === 'disconnect') feedback('微信身份已解绑，微信提醒已关闭。')
      else if (action === 'policy') feedback('授权设置已保存。', false, action, true)
      else if (action === 'revoke') feedback('已撤销业务授权并关闭微信提醒。', false, action, true)
      else if (action === 'end-session') feedback('会话已结束，未确认计划已失效。', false, action, true)
      else if (!background || action === 'poll') feedback('')
      if (policyAction(action)) policy().querySelector('output').focus()
      schedule()
    } catch (e) {
      if (signal.aborted && signal.reason !== 'timeout') return
      const message =
        e.status === 400 || e.status === 409
          ? e.message
          : data && action !== 'poll'
            ? '操作结果未确认，请先刷新状态并核对接收端。'
            : '无法确认连接状态，请刷新后重试。'
      feedback(message, true, action)
      // inert 的子元素无法接收焦点，需先结束提交状态。
      body.inert = false
      if (policyAction(action)) policy()?.querySelector('output')?.focus()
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
  body.addEventListener('input', event => {
    const form = policy()
    if (!form?.contains(event.target)) return
    const changed = updatePolicy(form, state.wechat.policy)
    feedback(changed ? '设置尚未保存。' : '', false, 'policy')
  }, { signal:lifetime.signal })
  body.addEventListener(
    'click',
    (event) => {
      if (event.target.closest('[data-review]')) {
        const submit = policy().querySelector('[type=submit]')
        submit.focus({ preventScroll:true })
        submit.scrollIntoView({ block:'center' })
        return
      }
      const action = event.target.closest('[data-connection]')?.dataset.connection
      if (!action || busy) return
      const prompt = {
        disconnect:'解除微信身份绑定？将停止接收消息，关闭微信提醒并使未确认计划失效。',
        revoke:'撤销全部业务授权，关闭微信提醒并结束会话？仍保留扫码绑定。',
        'end-session':'结束会话并使未确认计划失效？已保存的业务数据将保留。',
        'qq-disconnect':'停止 QQ 对话接收？通知渠道配置会保留。',
      }[action] || ''
      const warning = changed() ? (dirty() ? '继续将放弃未保存的授权设置。' : '继续将清除当前填写的配对码。') : ''
      if ((prompt || warning) && !confirm(prompt + warning)) return
      run(action)
    },
    { signal: lifetime.signal },
  )
  body.addEventListener(
    'submit',
    (event) => {
      event.preventDefault()
      event.stopPropagation()
      if (event.target === policy()) {
        if (!dirty() || busy) return
        if (state.wechat.pending?.length && !confirm('保存后未确认计划将失效，是否继续？')) return
        return run('policy')
      }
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
