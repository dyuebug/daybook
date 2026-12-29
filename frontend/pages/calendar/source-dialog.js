import { esc, icon } from '../../shared/ui.js'

export const action = (key,label,cls='line') =>
  `<button type="button" class="${cls}" data-source-action="${esc(key)}">${esc(label)}</button>`

// 各投影的详情共用一个生命周期。写入未确认时只能重试原命令或显式离开。
export function sourceDialog(root,{signal,valid}) {
  const dialog=document.createElement('dialog')
  dialog.id='cw-source'
  dialog.setAttribute('aria-labelledby','cw-source-title')
  root.append(dialog)
  let session
  function close() {
    session?.controller.abort()
    session=null
    dialog.close()
    dialog.replaceChildren()
  }
  function leave() {
    if (session?.writing || (session?.uncertain && !confirm('保存结果未确认。离开后请先核对原记录，仍要关闭吗？'))) return false
    if (session?.dirty?.() && !confirm('会议记录标题还未保存，确定放弃更改？')) return false
    close()
    return true
  }
  function open(title,body,actions={}) {
    if (!valid() || !leave()) return
    const controller=new AbortController()
    const current=()=>valid() && session?.controller===controller
    const find=selector=>dialog.querySelector(selector)
    function render(html,next) {
      if (!current()) return
      session.actions=next
      dialog.innerHTML=`<div class="section-title"><h2 id="cw-source-title">${esc(title)}</h2>
        <button class="plain" data-source-action="close" aria-label="关闭详情">${icon('x')}</button></div>
        <fieldset>${html}</fieldset><output role="alert"></output>`
      dialog.scrollTop=0
    }
    function message(text) {
      if (current()) find('output').textContent=text
    }
    const state=session={controller,actions}
    render(body,actions)
    dialog.showModal()
    async function write(fn) {
      if (!current() || state.writing) return
      state.writing=true
      find('fieldset').disabled=true
      message('正在处理…')
      const request=new AbortController()
      const timer=setTimeout(()=>request.abort(),20000)
      try {
        await fn(request.signal)
        state.uncertain=false
      } catch(e) {
        if (!current()) return
        state.uncertain=!e.status || e.status>=500 || e.status===408
        message(state.uncertain?'操作结果未确认，请重试原请求。':e.message)
        if (state.uncertain) {
          state.actions.retry=()=>write(fn)
          find('output').insertAdjacentHTML('beforeend',action('retry','重试原请求'))
        }
      } finally {
        clearTimeout(timer)
        state.writing=false
        if (current()) find('fieldset').disabled=state.uncertain
      }
    }
    return {find,current,render,message,write,protect:fn=>{state.dirty=fn},close:()=>{if(current()) close()},signal:controller.signal}
  }
  window.addEventListener('beforeunload',e=>{
    if (!session?.writing && !session?.uncertain && !session?.dirty?.()) return
    e.preventDefault()
    e.returnValue=true
  },{signal})
  dialog.addEventListener('click',e=>{
    e.stopPropagation()
    const key=e.target.closest('[data-source-action]')?.dataset.sourceAction
    if (!key || !valid() || session?.writing) return
    if (key==='close') return leave()
    if (Object.hasOwn(session.actions,key)) session.actions[key]()
  },{signal})
  dialog.addEventListener('cancel',e=>{e.preventDefault();leave()},{signal})
  signal.addEventListener('abort',()=>{close();dialog.remove()},{once:true})
  return {open,close,leave,busy:()=>dialog.open}
}
