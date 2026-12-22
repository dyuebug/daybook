import { bindQQ } from './api.js'

export function setupQQBinding(form) {
  const { appId, secret, target, openid } = form.elements
  const button = form.querySelector('.qq-bind button')
  const status = form.querySelector('.qq-bind small')
  const save = form.querySelector('.primary')
  const hint = status.textContent
  let controller
  function busy(value) {
    for (const input of [appId, secret, target, openid, save]) input.disabled = value
    button.textContent = value ? '停止绑定' : '开始绑定'
    form.dataset.binding = value ? 'pending' : ''
  }
  function reset() {
    controller?.abort()
    controller = null
    busy(false)
    save.textContent = '保存配置'
    status.className = ''
    status.textContent = hint
  }
  form.addEventListener('input', (event) => {
    if (status.className === 'success' && event.target !== openid) openid.value = ''
    reset()
  })
  button.onclick = async () => {
    if (controller) return reset()
    if (save.disabled) return
    if (!appId.reportValidity() || !secret.reportValidity()) return
    reset()
    form.querySelector('output')?.remove()
    const credentials = { appID: appId.value, secret: secret.value, target: target.value }
    openid.value = ''
    controller = new AbortController()
    const { signal } = controller
    busy(true)
    status.textContent = '正在连接 QQ 机器人…'
    try {
      const id = await bindQQ(credentials, signal, (code) => {
        if (signal.aborted) return
        const group = credentials.target === 'group'
        status.textContent = group
          ? '请在 2 分钟内到目标群 @机器人 并发送绑定码'
          : '请在 2 分钟内私聊机器人，发送绑定码'
        const digits = document.createElement('strong')
        digits.textContent = code
        status.append(digits)
      })
      if (signal.aborted) return
      openid.value = id
      status.className = 'success'
      status.textContent = '已获取 OpenID。请确认目标聊天收到「日序测试消息」后再保存。'
      save.textContent = '确认收到并保存'
    } catch (e) {
      if (signal.aborted) return
      status.className = 'failure'
      status.textContent =
        e instanceof TypeError || e instanceof SyntaxError
          ? '连接异常，请检查接收端后重试，或手动填写 OpenID。'
          : e.message
    } finally {
      if (!signal.aborted) {
        controller = null
        busy(false)
      }
    }
  }
  return () => {
    reset()
    form.reset()
  }
}
