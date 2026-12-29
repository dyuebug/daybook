import { icon } from './ui.js'
import { mobileLayer, sheetViewport } from './habit-layers.js'
import { openHabitInstall } from './habit-install.js'
import { openHabitSync, watchHabitSync } from './habit-sync-panel.js'
import { prepareHabitShell } from './habit-shell.js'

// 浅色背景上的深色前景、深色背景上的亮色前景。习惯自身的 --hue 独立保存。
const palettes = [
  ['pine','松绿','#12654e','#86d9b6'], ['leaf','青叶','#48691c','#bdde84'],
  ['lake','湖蓝','#086879','#75d9e6'], ['blue','晴空','#195fa7','#8ec6ff'],
  ['iris','鸢尾','#454eac','#afb4ff'], ['lilac','藤紫','#7041a4','#cea7ff'],
  ['berry','莓果','#943b79','#f2a8da'], ['rose','蔷薇','#aa3159','#ff9db8'],
  ['coral','珊瑚','#a53f31','#ffa695'], ['orange','柿橙','#984811','#ffb477'],
  ['amber','琥珀','#805800','#efca70'], ['slate','岩灰','#485c70','#b5cadd'],
]
const modes = {system:'跟随日序',light:'浅色',dark:'深色'}
const key = 'daybook.habits.appearance'
const system = matchMedia('(prefers-color-scheme: dark)')
let owner, prefs, status, sheet

function read() {
  let value
  try { value = JSON.parse(localStorage.getItem(key)) } catch { value = prefs }
  return {
    // 缺省时继承全局，不因单独调整明暗或陪伴角色而固化配色。
    palette:palettes.find(([id])=>id===value?.palette)?.[0],
    mode:Object.hasOwn(modes,value?.mode)?value.mode:'system',
    companion:value?.companion!==false,
  }
}

function paint() {
  const {theme,accent} = document.documentElement.dataset
  const followsDark = theme ? theme==='dark' : system.matches
  const dark = prefs.mode==='system'?followsDark:prefs.mode==='dark'
  const palette = palettes.find(([id])=>id===(prefs.palette || accent)) || palettes[0]
  const body = document.body
  body.dataset.habitMode = dark?'dark':'light'
  body.dataset.habitPalette = palette[0]
  body.toggleAttribute('data-hide-companion',!prefs.companion)
  const fallback = palette[dark?3:2]
  document.documentElement.style.setProperty('--habit-accent',
    prefs.palette ? fallback : `var(--accent-${dark?'night':'day'},${fallback})`)
  document.querySelector('meta[data-habit-theme]').content = dark?'#141c1b':'#f5f7f3'
  if (!sheet) return
  sheet.querySelector('[data-follow-accent]').setAttribute('aria-pressed',String(!prefs.palette))
  for (const el of sheet.querySelectorAll('[data-choice]')) {
    el.setAttribute('aria-pressed',String(prefs[el.dataset.choice]===el.value))
  }
  sheet.querySelector('[role=switch]').setAttribute('aria-checked',String(prefs.companion))
}

export function habitAppearance(enabled) {
  owner?.abort()
  document.body.classList.toggle('habit-shell',enabled)
  if (!enabled) {
    document.querySelectorAll('head [data-habit-theme]').forEach(el=>el.remove())
    for (const name of ['data-habit-mode','data-habit-palette','data-hide-companion']) document.body.removeAttribute(name)
    document.documentElement.style.removeProperty('--habit-accent')
    return
  }
  if (!document.querySelector('link[data-habit-theme]')) {
    document.head.insertAdjacentHTML('beforeend','<link rel="manifest" data-habit-theme href="/habit.webmanifest">')
    document.querySelector('meta[name="theme-color"]').insertAdjacentHTML('beforebegin',
      '<meta name="theme-color" content="#f5f7f3" data-habit-theme>')
  }
  owner = new AbortController()
  const {signal} = owner
  prefs = read()
  paint()
  window.addEventListener('daybook:appearance',paint,{signal})
  if (!document.documentElement.dataset.theme) system.addEventListener('change',paint,{signal})
  window.addEventListener('storage',e=>{
    if (e.key===key || e.key===null) { prefs=read(); paint() }
  },{signal})
  prepareHabitShell()
}

const paletteIcon = `<svg width="21" height="21" viewBox="0 0 24 24" aria-hidden="true">
  <path d="M12 2.5a9.5 9.5 0 1 0 0 19c2.7 0 2.8-2 2-3.5s.4-3.5 2.2-3.5h1.7c2.5 0 3.6-1.7 3.6-4C21.5 6 17 2.5 12 2.5Z"/>
  <path stroke-width="3" stroke-linecap="round" d="M6.4 12.8h.01M8.6 8h.01M14 6.8h.01M17.7 10h.01"/></svg>`

function showStatus(root) {
  const sync = root.querySelector('[data-habit-sync]')
  const label = status?.label || '读取中'
  const state = status?.status || 'pending'
  root.dataset.syncState = state
  root.querySelector('[data-habit-look]')?.setAttribute('aria-label','外观、同步与安装，'+label)
  sync.setAttribute('aria-label','同步中心，'+label)
  sync.title = '同步中心 · '+label
  sync.querySelector('span').textContent = label
  sync.querySelector('use').setAttribute('href','/icons.svg#'+(state==='synced'?'circle-check':'refresh-cw'))
}

function openAppearance() {
  if (sheet) return
  const dialog = sheet = document.createElement('dialog')
  dialog.id = 'habit-look'
  dialog.setAttribute('aria-labelledby','habit-look-title')
  dialog.innerHTML = `<div class="ha-head"><h2 id="habit-look-title">习惯与健康设置</h2>
    <button type="button" data-close aria-label="关闭设置">${icon('x',20)}</button></div>
    <div class="ha-body">
      <div class="ha-modes" role="group" aria-label="显示模式">${Object.entries(modes).map(([id,name])=>
        `<button type="button" data-choice="mode" value="${id}">${id==='system'?'':icon(id==='dark'?'moon':'sun',16)}${name}</button>`).join('')}</div>
      <div class="ha-palette-heading"><h3>主题配色</h3>
        <button type="button" data-follow-accent>跟随日序强调色</button></div>
      <div class="ha-colors" role="group" aria-label="主题配色">${palettes.map(([id,name,light,dark])=>
        `<button type="button" data-choice="palette" value="${id}" style="--day:${light};--night:${dark}">
          <i>${icon('check',16)}</i>${name}</button>`).join('')}</div>
      <button type="button" role="switch" class="ha-row">${icon('sprout')}显示陪伴角色「芽芽」<i></i></button>
      <button type="button" class="ha-row" data-habit-sync>${icon('refresh-cw')}同步中心<span></span>${icon('chevron-right',16)}</button>
      <button type="button" class="ha-row" data-install>${icon('download')}添加到桌面${icon('chevron-right',16)}</button>
      <p role="status">外观仅保存在此浏览器，习惯卡片保留各自的颜色。</p>
    </div>`
  document.body.append(dialog)
  const ctl = new AbortController()
  const {signal} = ctl
  const layer = mobileLayer('habitAppearance',()=>dialog.close(),signal)
  const fit = sheetViewport(dialog,signal)
  const cleanup = ()=>{
    ctl.abort()
    dialog.remove()
    sheet = null
  }
  owner.signal.addEventListener('abort',cleanup,{once:true,signal})
  dialog.addEventListener('close',()=>{ layer(false); cleanup() },{once:true,signal})
  dialog.addEventListener('click',e=>{
    const button = e.target.closest('button')
    if (!button) {
      if (e.target===dialog) {
        const r=dialog.getBoundingClientRect()
        if (e.clientX<r.left || e.clientX>r.right || e.clientY<r.top || e.clientY>r.bottom) dialog.close()
      }
      return
    }
    if (button.hasAttribute('data-close')) return dialog.close()
    if (button.hasAttribute('data-install')) return openHabitInstall()
    if (button.hasAttribute('data-habit-sync')) return openHabitSync()
    if (button.hasAttribute('data-follow-accent')) prefs.palette = undefined
    else if (button.dataset.choice) prefs[button.dataset.choice] = button.value
    else if (button.matches('[role=switch]')) prefs.companion = !prefs.companion
    paint()
    try { localStorage.setItem(key,JSON.stringify(prefs)) }
    catch { dialog.querySelector('p').textContent='浏览器无法保存设置，本次选择仅在当前页面有效。' }
  },{signal})
  paint()
  showStatus(dialog)
  dialog.showModal()
  layer(true)
  fit()
}

export function mountHabitTools(container,before=null) {
  const tools = document.createElement('div')
  tools.className = 'ha-tools'
  tools.innerHTML = `<button type="button" data-habit-sync>${icon('refresh-cw',18)}<span></span></button>
    <button type="button" data-habit-look title="外观、同步与安装" aria-label="外观、同步与安装">${paletteIcon}</button>`
  container.insertBefore(tools,before)
  const {signal} = owner
  tools.querySelector('[data-habit-sync]').addEventListener('click',openHabitSync,{signal})
  tools.querySelector('[data-habit-look]').addEventListener('click',openAppearance,{signal})
  status = null
  showStatus(tools)
  watchHabitSync(value=>{
    if (signal.aborted) return
    status = value
    showStatus(tools)
    if (sheet) showStatus(sheet)
  },signal)
}

export function mountOfflineTools(root,signal) {
  habitAppearance(true)
  const current = owner
  signal.addEventListener('abort',()=>{ if (owner===current) habitAppearance(false) },{once:true})
  mountHabitTools(root,root.firstElementChild)
}
