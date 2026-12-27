// 断网、超时或代理错误都不能证明服务器没有提交。
export const rejected = e => e.message === 'PAIR' || (e.status >= 400 && e.status < 500 && e.status !== 408)

// AI 弹窗按需加载，路由离开时也要经过弹窗内部的确认与写入保护。
export const canLeaveAI = root =>
  root.querySelector('#task-ai[open]')?.dispatchEvent(new Event('ai-leave',{cancelable:true})) !== false

// 只暂存已确认的应用请求，按标签页和库隔离。读取时绝不自动重放。
const adviceKey = instance => 'daybook.taskAdvice.' + instance
export function pendingAdvice(instance) {
  try {
    const data = JSON.parse(sessionStorage.getItem(adviceKey(instance)))
    if (data?.action === 'apply' && data.confirm === true && data.requestId && data.snapshot &&
        Array.isArray(data.items) && data.items.length && data.items.every(item => item && typeof item === 'object')) return data
  } catch { /* 禁用存储时依靠当前弹窗和离开提示 */ }
}

export function rememberAdvice(instance, data) {
  try {
    if (data) sessionStorage.setItem(adviceKey(instance),JSON.stringify(data))
    else sessionStorage.removeItem(adviceKey(instance))
  } catch { /* 存储不可用时仍保留内存中的原请求 */ }
}
