import { bindQQ } from '../../shared/api.js'
import { base64, paintQR } from '../../shared/images.js'

export async function assistantConfig({ appId, secret, qr }) {
  const config = { appId, secret }
  if (!qr.name) return config
  if (qr.type !== 'image/png' || !qr.size || qr.size > 90 * 1024) {
    throw new Error('请选择不超过 90 KiB 的 PNG 二维码图片')
  }
  const bytes = new Uint8Array(await qr.arrayBuffer())
  const header = new DataView(bytes.buffer)
  if (bytes.length < 24 || header.getUint32(0) !== 0x89504e47 || header.getUint32(4) !== 0x0d0a1a0a) {
    throw new Error('请检查二维码图片是否为 PNG 格式')
  }
  if (header.getUint32(16) > 1024 || header.getUint32(20) > 1024) {
    throw new Error('二维码图片宽高均不能超过 1024 像素')
  }
  return { ...config, qr: base64(bytes) }
}

export function setupQQBinding(form, qr, instance) {
  const { appId, secret, target, openid, ticket } = form.elements
  const button = form.querySelector('.qq-bind button')
  const mode = form.querySelector('.qq-mode')
  const status = form.querySelector('.qq-bind small')
  const save = form.querySelector('.primary')
  const hint = status.textContent
  const caption = save.textContent
  if (ticket && qr) {
    const canvas = form.querySelector('canvas')
    paintQR(canvas, qr).catch(() => {
      if (!canvas.isConnected) return
      canvas.nextElementSibling.textContent = '二维码显示失败，请直接在 QQ 添加助手为好友。'
      canvas.remove()
    })
  }
  let controller
  function busy(value) {
    for (const input of [appId, secret, target, openid, mode]) {
      if (input) input.disabled = value
    }
    save.disabled = value || (!!ticket && !ticket.value)
    button.textContent = value ? '停止绑定' : ticket?.value ? '重新绑定' : '开始绑定'
    form.dataset.binding = value ? 'pending' : ''
  }
  function reset() {
    controller?.abort()
    controller = null
    if (ticket) ticket.value = ''
    busy(false)
    save.textContent = caption
    status.className = ''
    status.textContent = hint
    form.querySelector('output')?.remove()
  }
  reset()
  form.addEventListener('input', (event) => {
    if (openid && status.className === 'success' && event.target !== openid) openid.value = ''
    reset()
  })
  button.onclick = async () => {
    if (controller) return reset()
    if (!ticket && (save.disabled || !appId.reportValidity() || !secret.reportValidity())) return
    reset()
    const credentials = ticket
      ? { assistant: true, target: target.value }
      : { appID: appId.value, secret: secret.value, target: target.value }
    if (openid) openid.value = ''
    controller = new AbortController()
    const { signal } = controller
    busy(true)
    status.textContent = '正在连接 QQ 机器人…'
    try {
      const result = await bindQQ({ ...credentials, instance }, signal, (code) => {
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
      if (ticket) ticket.value = result
      else openid.value = result
      status.className = 'success'
      status.textContent = ticket
        ? '请核对目标聊天中的「日序测试消息」，在 5 分钟内确认保存。'
        : '已获取 OpenID。请确认目标聊天收到「日序测试消息」后再保存。'
      save.textContent = '确认收到并保存'
    } catch (e) {
      if (signal.aborted) return
      status.className = 'failure'
      status.textContent =
        e instanceof TypeError || e instanceof SyntaxError ? '连接异常，请检查接收端后重试。' : e.message
      if (ticket && status.textContent.includes('手动填写 OpenID')) {
        status.textContent = status.textContent.replace('手动填写 OpenID', '切换到自定义机器人后手动填写 OpenID')
      }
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
