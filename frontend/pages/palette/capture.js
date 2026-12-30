import { api, knowledgeScope } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { icon } from '../../shared/ui.js'
import { announceHealth } from '../../shared/health-sync.js'
import { writeRecord } from '../../shared/habit-data.js'
import { requestId } from '../tasks/drafts.js'
import { titles, fields, bindFields, operation } from './capture-fields.js'

const saved = {
  task:'待办已创建', event:'日程已创建', note:'备忘录已保存', water:'饮水已记录', health:'健康记录已保存',
  habit:'习惯已创建', expense:'支出已记录', income:'收入已记录', countdown:'倒数日已创建', knowledge:'知识库笔记已保存',
  focus:'专注启动请求已确认',
}
const explain = e => e.message==='PAIR' ? '配对已失效，请先复制内容，再重新配对。'
  : e.name==='TimeoutError' ? '读取超时，请重试。'
  : e instanceof TypeError || e instanceof SyntaxError ? '服务暂时不可用，请检查连接后重试。' : e.message

// 各业务的回执格式不同。标识异常时按未知结果处理，继续使用原请求号。
function confirmed(kind,receipt,body,instance) {
  if (!receipt || (receipt.instance!=null && receipt.instance!==instance)) return false
  if (kind==='focus') return Number.isInteger(receipt.version) && receipt.version>body.version
  if (kind==='event' || kind==='knowledge') return typeof receipt.id==='string' && !!receipt.id.trim()
  return Number.isInteger(receipt.id) && receipt.id>0
}

// 保持原工作区挂载，不复用会覆盖当前编辑器的全局 modal。
export function mountCapture(root,{kind,text='',signal,close,back}) {
  const instance = s.instance
  let busy = false, changed = false, pending, config, composing = false, locked = false
  const active = () => !locked && !signal.aborted && root.isConnected
  // 返回面板能恢复原语法，但 Esc、关闭或刷新会丢弃它。表单内的编辑始终要保护。
  const dirty = (returning=false) => busy || changed || !!pending || (!returning && !!text)
  const canLeave = (returning=false) => !busy && (!dirty(returning) || confirm(pending
    ? '写入结果未知。离开后请先在原页面核对，避免重复提交。仍要离开吗？'
    : '放弃本次快速新增的输入？'))
  root.innerHTML = `<form class="qc-form" autocomplete="off">
    <div class="qc-head"><button type="button" class="plain" data-qc-back aria-label="返回面板">${icon('arrow-left',18)}</button>
    <h3>${Object.hasOwn(titles,kind) ? titles[kind] : '快速新增'}</h3></div>
    <div class="qc-scroll"><fieldset data-qc-fields disabled></fieldset></div>
    <output role="status" aria-live="polite"></output>
    <div class="qc-actions"><button type="button" class="line" data-qc-cancel>取消</button>
      <button type="button" class="line" data-qc-retry hidden>重新读取</button>
      <button type="submit" class="primary" disabled>${kind==='focus'?'开始专注':'保存'}</button></div></form>`
  const form = root.querySelector('form')
  const box = form.querySelector('[data-qc-fields]')
  const submit = form.querySelector('[type=submit]')
  const retry = form.querySelector('[data-qc-retry]')
  const cancel = form.querySelector('[data-qc-cancel]')
  const previous = form.querySelector('[data-qc-back]')
  const output = form.querySelector('output')
  const status = (msg,error=false) => {
    output.textContent = msg
    output.classList.toggle('qc-warning',error)
    if (error || busy) output.scrollIntoView({block:'nearest'})
  }
  cancel.onclick = () => close()
  previous.onclick = () => { if (canLeave(true)) back() }
  window.addEventListener('daybook:unpair',() => {
    locked = true
    previous.disabled = retry.disabled = submit.disabled = true
    box.disabled = false
    for (const el of box.querySelectorAll('input,textarea,select')) {
      if (el.matches('select,[type=checkbox],[type=radio]')) el.disabled = true
      else el.readOnly = true
    }
    status('配对已失效，请先复制输入内容，再关闭并重新连接。'+(pending?'请先核对已提交的记录。':''),true)
  },{signal,once:true})
  form.oninput = () => { changed = true }
  form.addEventListener('compositionstart',() => { composing = true },{signal})
  form.addEventListener('compositionend',() => { composing = false },{signal})

  function checkOwner() {
    if (!instance || instance!==s.instance) throw Error('服务实例已切换，请核对后重新打开。')
    if (kind==='knowledge' && config && config.scope!==knowledgeScope()) throw Error('知识库身份已改变，请先复制内容，再重新打开。')
  }
  async function read(path) {
    checkOwner()
    const ctl = new AbortController()
    const cancel = () => ctl.abort()
    const timer = setTimeout(cancel,12000)
    signal.addEventListener('abort',cancel,{once:true})
    try {
      const data = await api(path,null,undefined,ctl.signal,undefined,instance)
      if (data.instance && data.instance!==instance) throw Object.assign(Error('数据目录已切换，请重新加载。'), {status:409})
      return data
    } catch(e) {
      if (ctl.signal.aborted) throw Error('读取超时，请重试。')
      throw e
    } finally {
      clearTimeout(timer)
      signal.removeEventListener('abort',cancel)
    }
  }
  async function load() {
    retry.hidden = true
    status('正在读取…')
    try {
      config = await fields(kind,text,instance,read)
      if (!active()) return
      checkOwner()
      box.innerHTML = config.html
      bindFields(form,kind,config)
      box.disabled = submit.disabled = false
      status('')
      const input = box.querySelector('input,textarea,select')
      input?.focus()
      if (text && input?.value && input.type==='text') input.setSelectionRange(input.value.length,input.value.length)
    } catch(e) {
      if (!active()) return
      status(explain(e),true)
      retry.hidden = false
      retry.focus()
    }
  }
  retry.onclick = load

  async function send([path,body]) {
    if (path==='health') {
      const receipt = await writeRecord(path,body,titles[kind])
      if (receipt.pendingSync) return receipt.needsPair ? '已暂存，请重新配对后同步' : '已暂存，等待同步'
      announceHealth(instance)
    } else {
      const receipt = await api(path,body,undefined,AbortSignal.timeout(20000),undefined,instance)
      if (!confirmed(kind,receipt,body,instance)) throw Error('写入回执不完整')
    }
    return saved[kind]
  }

  form.onsubmit = async event => {
    event.preventDefault()
    if (busy || !active() || submit.disabled || composing) return
    try {
      checkOwner()
      pending ??= operation(form,kind,config,instance,requestId())
    } catch(e) {
      status(explain(e),true)
      return
    }
    busy = box.disabled = submit.disabled = previous.disabled = cancel.disabled = true
    status('正在提交…')
    let message
    try {
      message = await send(pending)
    } catch(e) {
      if (locked && e.message==='PAIR') pending = null
      if (!active()) return
      // 已收到明确拒绝可编辑后重提。回执丢失时固定原包，倒数日旧接口不支持幂等重放。
      const unknown = e.message!=='PAIR' && (!e.status || e.status===408 || e.status>=500 && e.status!==507)
      if (!unknown) {
        pending = null
        box.disabled = submit.disabled = false
        submit.textContent = kind==='focus'?'开始专注':'保存'
        status(explain(e),true)
      } else if (kind==='countdown') {
        status('倒数日写入结果未知，请先核对倒数日列表。为防重复，已停止再次提交。',true)
      } else {
        status('写入结果未知，可使用原请求重试。',true)
        submit.disabled = false
        submit.textContent = '重试保存'
        submit.focus()
      }
      return
    } finally {
      busy = cancel.disabled = false
      previous.disabled = locked
    }
    if (locked) {
      pending = null
      changed = false
      text = ''
      status(message+'。配对已失效，请关闭并重新连接。',true)
      return
    }
    if (!active()) return
    pending = null
    changed = false
    close(message,kind)
  }
  load()
  return { dirty, canLeave }
}
