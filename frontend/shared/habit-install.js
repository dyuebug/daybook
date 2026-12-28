import { icon } from './ui.js'
import { mobileLayer, sheetViewport } from './habit-layers.js'
import { prepareHabitShell } from './habit-shell.js'

let promptEvent, installed=false, initialized=false, update
let result=''

// 只接管习惯模块的安装邀请。提示只能在用户点击后使用一次。
export function initHabitInstall() {
  if (initialized) return
  initialized=true
  window.addEventListener('beforeinstallprompt',event=>{
    if (!document.querySelector('link[rel="manifest"][data-habit-theme]') || !event.prompt) return
    event.preventDefault()
    promptEvent=event
    result=''
    update?.()
  })
  window.addEventListener('appinstalled',()=>{
    installed=true
    promptEvent=null
    update?.()
  })
}

export function openHabitInstall() {
  if (document.getElementById('habit-install')) return
  const dialog=document.createElement('dialog')
  dialog.id='habit-install'
  dialog.setAttribute('aria-labelledby','habit-install-title')
  dialog.innerHTML=`<header>
    <img src="/habit-192.png" width="48" height="48" alt="">
    <div><h2 id="habit-install-title">添加到桌面</h2><small>日序 · 习惯与健康</small></div>
    <button type="button" aria-label="关闭安装引导" autofocus>${icon('x',21)}</button>
  </header>
  <p role="status"></p>
  <button type="button" class="primary" hidden>${icon('download',18)}安装日序习惯</button>
  <small aria-live="polite">正在检查离线资源…</small>`
  const owner=new AbortController()
  const {signal}=owner
  const layer=mobileLayer('habitInstall',()=>dialog.close(),signal)
  const fit=sheetViewport(dialog,signal)
  const status=dialog.querySelector('p')
  const install=dialog.querySelector('.primary')
  const standalone=matchMedia('(display-mode: standalone)')
  function render() {
    const launched=standalone.matches || navigator.standalone
    install.hidden=!promptEvent || installed || launched || !isSecureContext || !navigator.onLine
    if (launched) status.textContent='日序习惯已在独立窗口中运行。'
    else if (installed) status.textContent='已安装。下次点桌面上的「日序习惯」即可开始打卡。'
    else if (!isSecureContext) status.textContent='请通过受信任的 HTTPS 地址打开此页，再添加到桌面。'
    else if (!navigator.onLine) status.textContent='请联网后再添加到桌面。'
    else if (!install.hidden) status.textContent='安装后，点桌面图标就能在独立窗口打开今天的习惯。'
    else status.textContent=result || '打开浏览器右上角菜单，选择「安装应用」或「添加到主屏幕」。如果没有该选项，请使用支持安装的浏览器。'
  }
  update=render
  for (const name of ['online','offline']) window.addEventListener(name,render,{signal})
  standalone.addEventListener('change',render,{signal})
  install.addEventListener('click',async()=>{
    const invitation=promptEvent
    if (!invitation || install.hidden) return
    promptEvent=null
    result='请在系统提示中确认安装。'
    render()
    try {
      const choice=await invitation.prompt() || await invitation.userChoice
      result=choice?.outcome==='accepted' ? '已提交安装请求，请等待系统完成安装。' :
        '本次未安装。以后可以从浏览器菜单添加到主屏幕。'
    } catch {
      result='无法唤起安装，请在浏览器菜单里选择「添加到主屏幕」。'
    }
    update?.()
  },{signal})
  dialog.querySelector('header button').onclick=()=>dialog.close()
  dialog.addEventListener('click',event=>{
    if (event.target!==dialog) return
    const box=dialog.getBoundingClientRect()
    if (event.clientX<box.left || event.clientX>box.right ||
        event.clientY<box.top || event.clientY>box.bottom) dialog.close()
  })
  dialog.addEventListener('close',()=>{
    layer(false)
    owner.abort()
    update=null
    dialog.remove()
  },{once:true})
  document.body.append(dialog)
  render()
  dialog.showModal()
  fit()
  layer(true)
  prepareHabitShell().then(ready=>{
    if (signal.aborted) return
    dialog.lastElementChild.textContent=ready ?
      '离线资源已就绪。断网可用已保存的快捷打卡，联网后自动同步。' :
      '离线资源尚未就绪，断网时请保留本页。'
  })
}
