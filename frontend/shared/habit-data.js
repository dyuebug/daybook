import { api } from './api.js'
import { announceHealth } from './health-sync.js'
import { enqueueRecord, pendingRecords, settleRecord } from './habit-db.js'

let active, offline, timer, delay=5000, running
export const isRecord=(path,action)=>path==='health'
  ? ['drink','create','update','delete','restore'].includes(action)
  : path==='tasks/habits' && ['check','set','confirm','skip','cancel','editEvent','revokeEvent'].includes(action)
const signalChange = instance=>window.dispatchEvent(new CustomEvent('daybook:outbox',{detail:{instance}}))
let channel
try {
  channel=new BroadcastChannel('daybook.habit.outbox')
  channel.onmessage=({data})=>{ if (hasRecordSession(data)) signalChange(data) }
} catch { /* 不支持跨标签通信时，切回页面重新读取。 */ }
const changed = instance=>{ signalChange(instance); channel?.postMessage(instance) }
const temporary = e=>!e.status || e.status>=500 || [408,429].includes(e.status)
const locked = (instance,fn)=>navigator.locks ? navigator.locks.request('daybook-habit:'+instance,fn) : fn()
const refresh = instance=>{
  announceHealth(instance)
  window.dispatchEvent(new CustomEvent('daybook:health-change',{detail:{instance}}))
}

function retryLater(instance) {
  if (active!==instance || !navigator.onLine || timer) return
  timer = setTimeout(()=>{ timer=null; syncRecords() },delay)
  delay = Math.min(60000,delay*2)
}

async function post(row) {
  if (!isRecord(row.path,row.body.action) || !row.body.requestId)
    throw Object.assign(Error('不支持的记录操作'),{status:400})
  const ctl = new AbortController()
  const timeout = setTimeout(()=>ctl.abort(),15000)
  try {
    const receipt=await api(row.path,row.body,undefined,ctl.signal)
    if (receipt?.instance!==row.body.instance || !(receipt.id>0) ||
        (row.body.id && receipt.id!==row.body.id)) throw Error('写入回执不完整')
    return receipt
  } finally { clearTimeout(timeout) }
}

export function connectRecords(info) {
  if (!info.instance || !info.habitHealthVersion) return disconnect()
  active=info.instance
  offline=null
  try { localStorage.setItem('habit.instance',active) } catch {}
}

// 离线页可写本机，不能在校验 /info 之前向服务端发送。
export function openOfflineRecords(instance) {
  offline=instance
}

function disconnect(clearPointer=true) {
  const instance=active || offline
  active=null
  offline=null
  clearTimeout(timer)
  timer=null
  try {
    if (clearPointer && (!instance || localStorage.getItem('habit.instance')===instance)) localStorage.removeItem('habit.instance')
  } catch {}
  if (instance) signalChange(instance)
}
window.addEventListener('daybook:unpair',()=>disconnect())
window.addEventListener('storage',e=>{
  if (e.key===null || (e.key==='habit.instance' && e.newValue!==(active || offline))) disconnect(false)
})
window.addEventListener('online',()=>syncRecords())

export function hasRecordSession(instance) {
  return !!instance && (instance===active || instance===offline)
}

export async function discardRecord(instance,seq) {
  if (instance!==active) return
  const row=(await pendingRecords(instance)).find(r=>r.seq===seq)
  if (row && row.state!=='pending') {
    await settleRecord(row)
    changed(instance)
  }
}

// 后台只处理已认证的当前实例。同一资源的前序冲突会拦住依赖它的后续操作。
export async function syncRecords() {
  const instance=active
  if (!instance || !navigator.onLine || running===instance) return
  running=instance
  let updated=false,modified=false
  try {
    await locked(instance,async()=>{
      const blocked=new Set()
      for (const row of await pendingRecords(instance)) {
        if (active!==instance || !navigator.onLine) break
        if (row.state!=='pending') { blocked.add(row.key); continue }
        if (blocked.has(row.key)) continue
        try {
          await post(row)
          await settleRecord(row)
          updated=true
        } catch(e) {
          if (e.message==='PAIR') return
          if (temporary(e)) { retryLater(instance); break }
          await settleRecord(row,e.status===409?'conflict':'rejected')
          modified=true
          blocked.add(row.key)
        }
      }
    })
  } catch { signalChange(instance) }
  finally {
    if (running===instance) running=null
    if (updated || modified) {
      changed(instance)
      delay=5000
      if (instance===active) refresh(instance)
    }
  }
}

// 先落盘再发送。暂时性失败或刷新丢失响应时，仍由同一个操作 ID 重放。
export async function writeRecord(path,body,label) {
  const {instance}=body
  if (!instance || !body.requestId || !isRecord(path,body.action))
    throw Object.assign(Error('记录标识无效'),{status:400})
  return locked(instance,async()=>{
    if (!hasRecordSession(instance)) throw Error('PAIR')
    let row
    try {
      row=await enqueueRecord(path,body,label)
    } catch {
      throw Object.assign(Error('本机存储不可用，记录未保存。请检查浏览器权限或剩余空间'),{status:507})
    }
    if (!row) throw Object.assign(Error('请先核对并处理同一记录的待同步操作'),{status:422})
    if (navigator.onLine && active===instance) {
      if (!row.waiting && row.state==='pending') {
        try {
          const result=await post(row)
          await settleRecord(row)
          changed(instance)
          return result
        } catch(e) {
          if (e.message==='PAIR') {
            changed(instance)
            return {pendingSync:true,needsPair:true}
          }
          if (!temporary(e)) {
            await settleRecord(row,e.status===409?'conflict':'rejected')
            await settleRecord(row)
            changed(instance)
            throw e
          }
        }
      }
      retryLater(instance)
    }
    changed(instance)
    return {pendingSync:true}
  })
}
