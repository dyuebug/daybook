// 仅向同源页面发送数据已变更的信号，不保存或传递测量值、记录 ID、备注。
let channel
try {
  if (typeof window !== 'undefined' && window.BroadcastChannel) {
    channel = new BroadcastChannel('daybook.health')
    channel.onmessage = ({data})=>{
      if (typeof data==='string' && data)
        window.dispatchEvent(new CustomEvent('daybook:health-change',{detail:{instance:data}}))
    }
  }
} catch { /* 受限环境沿用页面激活和定时刷新。 */ }

export function announceHealth(instance) {
  if (instance) channel?.postMessage(instance)
}
