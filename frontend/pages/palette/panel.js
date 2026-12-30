import { s } from '../../shared/state.js'
import { icon, esc } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { openSetting } from '../settings/catalog.js'
import { results } from './results.js'
import { commands, sources, highlight, parseShortcut, remember } from './model.js'
import { openResult } from './locate.js'
import { mountCapture } from './capture.js'
import { linkSources } from '../links/entries.js'

let active, historyOwner, queries = []
window.addEventListener('daybook:unpair',()=>{ queries = []; historyOwner = undefined })
export const paletteOpen = () => !!active
export const paletteDirty = () => active?.dirty()
export const leavePalette = () => !active || active.exit()
const modes = {search:'搜索',commands:'命令',create:'新增'}
const closeButton = `<button type="button" data-dismiss aria-label="关闭">${icon('x',19)}</button>`
const failure = '<div id="palette-error" role="alert"></div>'
const choices = (local) => Object.entries(sources).filter(([k]) => k !== 'finance' || local)
  .map(([key,[name]]) => `<option value="${key}">${name}</option>`).join('')
const ids = list => list.map(item => item.id)
function preferences(instance,available) {
  const key = 'daybook.palette.v1.' + instance
  let data
  try { data = JSON.parse(localStorage.getItem(key)) } catch {}
  function list(name) {
    const values = data?.[name]
    return Array.isArray(values) ? [...new Set(values)].filter(id => available.includes(id)) : []
  }
  const prefs = {pins:list('pins'),recent:list('recent').slice(0,5)}
  return {...prefs,save() {
    try { localStorage.setItem(key,JSON.stringify({pins:this.pins,recent:this.recent})) }
    catch { return false }
    return true
  }}
}
function snapshot(element) {
  if (!element) return () => {}
  const start = element.selectionStart, end = element.selectionEnd, direction = element.selectionDirection
  const selection = window.getSelection()
  const range = element.isContentEditable && selection.rangeCount ? selection.getRangeAt(0).cloneRange() : null
  const scroll = []
  for (let el=element; el; el=el.parentElement) {
    if (el.scrollHeight>el.clientHeight || el.scrollWidth>el.clientWidth) scroll.push([el,el.scrollLeft,el.scrollTop])
  }
  const x = scrollX, y = scrollY
  return () => {
    if (element.isConnected && !element.disabled) {
      element.focus({preventScroll:true})
      if (start != null && element.setSelectionRange) element.setSelectionRange(start,end,direction)
      if (range?.startContainer.isConnected && element.contains(range.startContainer)) {
        selection.removeAllRanges()
        selection.addRange(range)
      }
      for (const [el,left,top] of scroll) el.scrollTo(left,top)
    }
    window.scrollTo(x,y)
  }
}

export function openPalette({mode='search',trigger,go,legacy,committed}) {
  if (active || !s.instance) return
  const nested = !!document.querySelector('dialog[open]')
  const {instance,local} = s
  const all = commands(local)
  const prefs = preferences(instance,ids(all))
  if (historyOwner !== instance) queries = []
  historyOwner = instance
  const restore = snapshot(trigger || document.activeElement)
  const modal = document.createElement('dialog')
  modal.id = 'palette'
  modal.setAttribute('aria-label','搜索、命令与快速新增')
  document.body.append(modal)
  const life = new AbortController()
  const {signal} = life
  let query = '', source = '', from = '', to = '', timer, round, selecting, capture, api, selected, composing = false
  let input, list, hint, resultsBox, errorBox, details = false, version = 0
  const current = () => !signal.aborted && s.instance === instance && s.local === local
  const find = selector => modal.querySelector(selector)
  const focus = () => input?.focus({preventScroll:true})
  function cancel() {
    version++
    clearTimeout(timer)
    round?.abort()
    selecting?.abort()
    selecting = api = selected = null
  }
  function close(message,kind) {
    if (signal.aborted) return
    cancel()
    life.abort()
    active = null
    modal.close()
    modal.remove()
    restore()
    if (message && s.instance === instance) {
      toast(message,message.includes('暂存')?'pending':'success')
      if (kind) committed?.(kind)
    }
  }
  function exit() {
    if (capture && !capture.canLeave()) return false
    close()
    return true
  }
  active = {exit,dirty:()=>capture?.dirty?.()}
  function rememberQuery() {
    const q = query.trim()
    if (mode==='search' && q && !['finance','document','annotation'].includes(source) && !parseShortcut(q) && [...q].length<=200)
      queries = remember(queries,q)
  }
  function showError(message) {
    if (errorBox?.isConnected) errorBox.textContent = message
  }
  function choose(button,scroll=true) {
    selected?.removeAttribute('data-current')
    selected = button
    if (!selected) return input?.removeAttribute('aria-activedescendant')
    if (!selected.id) selected.id = 'pl-result-'+(++rowID)
    selected.setAttribute('data-current','')
    input.setAttribute('aria-activedescendant',selected.id)
    if (scroll) selected.scrollIntoView({block:'nearest'})
  }
  let rowID = 0
  function updated() {
    if (!details && !selected?.isConnected) choose(null)
  }
  function commandRows(items) {
    return items.map(({id,title,glyph,hint}) => {
      const pinned = prefs.pins.includes(id)
      const create = id.startsWith('create:')?'data-create="'+id.slice(7)+'"':''
      return `<div class="pl-row">
        <button type="button" class="pl-option" data-command="${esc(id)}" ${create}>${icon(glyph,18)}
        <span>${highlight(title,query)}</span>${hint?'<kbd>'+hint+'</kbd>':''}</button>
        <button type="button" data-pin="${esc(id)}" aria-pressed="${pinned}"
          aria-label="${pinned?'取消收藏':'收藏'}${esc(title)}" title="${pinned?'取消收藏':'收藏'}">${icon('pin',16)}</button></div>`
    }).join('')
  }
  function suggestions() {
    const q = query.trim().toLowerCase()
    const seen = new Set()
    function group(name,items) {
      const filtered = items.filter(c=> c && !seen.has(c.id) &&
        (mode!=='create' || c.id.startsWith('create:')) &&
        (c.title+' '+c.id+' '+(c.hint || '')).toLowerCase().includes(q))
      if (!filtered.length) return ''
      filtered.forEach(c=>seen.add(c.id))
      return '<section class="pl-group"><h3>'+name+'</h3>'+commandRows(filtered)+'</section>'
    }
    const byId = id => all.find(c=>c.id===id)
    let html = ''
    if (mode==='search' && queries.length && source !== 'finance') {
      html = `<section class="pl-group"><h3>最近搜索<button type="button" data-clear>清除历史</button></h3>
        <div class="pl-history">${queries.map((q,i)=>`<button type="button" data-history="${i}">${esc(q)}</button>`).join('')}</div></section>`
    }
    html += group('已收藏 · 最近使用',prefs.recent.filter(id=>prefs.pins.includes(id)).map(byId))
    html += group('已收藏',prefs.pins.map(byId)) + group('最近使用',prefs.recent.map(byId))
    if (mode==='search') html += group('常用操作',['create:task','create:event','create:note','recent','legacy'].map(byId))
    else {
      html += group('快速新增',all.filter(c=>c.id.startsWith('create:')))
      html += group('操作',all.filter(c=>!c.id.startsWith('go:')))
      html += group('前往页面',all)
    }
    resultsBox.innerHTML = html || '<p class="pl-status">没有匹配命令</p>'
  }
  function schedule(immediate=false) {
    cancel()
    choose(null)
    showError('')
    list.scrollTop = 0
    query = input.value
    source = find('#palette-source').value
    from = find('[name=from]').value
    to = find('[name=to]').value
    const q = query.trim()
    const shortcut = parseShortcut(q)
    hint.textContent = mode==='create' ? '输入类型或 /t、/n、/w、/e、/f，确认后保存' :
      mode==='commands' ? '按名称查找命令，使用图钉收藏' :
      mode==='recent' ? '当前知识库 · 最近访问的文档' :
      source==='finance' ? '仅本机可查 · 遵循账本隐私 · 不记录搜索词' :
      source==='settings' ? '设置项不按日期筛选' :
      Object.hasOwn(linkSources,source) ? '按起止日期筛选，无起止日期时使用创建日 · 不含归档内容' :
      !source || source==='event' ? '日程默认查过去 30 天至未来 335 天，最多 366 天'+(!source?' · 财务需单选':'') :
      source==='document'||source==='annotation'?'按知识库更新时间筛选':'可按日期范围筛选'
    if (mode!=='recent' && q==='/') {
      resultsBox.innerHTML = commandRows(all.filter(c=>c.hint))
      return
    }
    if (mode!=='recent' && shortcut) {
      hint.textContent = '回车打开表单，检查后再保存'
      resultsBox.innerHTML = commandRows(all.filter(c=>c.id==='create:'+shortcut.kind))
      return
    }
    if (mode!=='recent' && (mode!=='search' || !q)) return suggestions()
    resultsBox.replaceChildren()
    if ([...q].length>200) return showError('关键词最多 200 个字符，请缩短后再试')
    const dated = mode==='search' && source!=='settings'
    if (dated && from && to && from>to) return showError('开始日期不能晚于结束日期')
    const token = version
    resultsBox.innerHTML = '<div class="pl-status" role="status">正在搜索…</div>'
    const run = () => {
      if (!current() || token!==version) return
      round = new AbortController()
      api = results(resultsBox,{instance,local,q,source,from:dated?from:'',to:dated?to:'',mode},round.signal,updated)
    }
    if (immediate || mode==='recent') run()
    else timer = setTimeout(run,220)
  }
  function shell() {
    cancel()
    details = false
    capture = null
    modal.innerHTML = `<div class="pl-bar">
      ${Object.entries(nested?{create:modes.create}:modes).map(([id,title])=>`<button type="button" data-mode="${id}" aria-pressed="${mode===id}">${title}</button>`).join('')}
      ${closeButton}</div>
      <label class="pl-input" ${mode==='recent'?'hidden':''}>${icon(mode==='create'?'plus':'search',21)}
      <input id="palette-query" type="text" autocomplete="off" spellcheck="false" aria-controls="pl-list" aria-label="${modes[mode] || '最近文档'}"
        placeholder="${mode==='search'?'搜索日序，或输入 / 快速记录':mode==='create'?'筛选类型，或输入 /t 内容':'查找命令或页面'}"></label>
      <div class="pl-filters" ${mode==='search'?'':'hidden'}>
        <select id="palette-source" aria-label="搜索来源"><option value="">全部来源</option>${choices(local)}</select>
        <input type="date" name="from" aria-label="开始日期"><span>至</span><input type="date" name="to" aria-label="结束日期">
      </div>
      <div class="pl-hint"></div>${failure}<div id="pl-list"><div data-groups></div></div>
      <div class="pl-foot"><span>↑ ↓ 选择</span><span>Enter 打开</span><span>Esc 关闭</span></div>`
    input = find('#palette-query')
    input.value = query
    list = find('#pl-list')
    resultsBox = find('[data-groups]')
    errorBox = find('#palette-error')
    hint = find('.pl-hint')
    find('#palette-source').value = source
    find('[name=from]').value = from
    find('[name=to]').value = to
    syncDates()
    schedule(true)
    if (mode==='recent') find('[data-mode=search]').focus()
    else focus()
  }
  function syncDates() {
    for (const el of modal.querySelectorAll('.pl-filters input')) el.disabled = find('#palette-source').value==='settings'
  }
  // 每种模式独立保留本次面板输入，关闭时一并释放，不写入设备存储。
  const drafts = new Map()
  function switchMode(next) {
    if (mode === next) return focus()
    drafts.set(mode,{query:input.value,source,from,to})
    mode = next
    const draft = drafts.get(mode)
    query = draft?.query || ''
    source = draft?.source || ''
    from = draft?.from || ''
    to = draft?.to || ''
    shell()
  }
  function showDetail(html) {
    // 暂存结果树，返回时保持各来源分页、键盘选择和滚动位置。
    const saved = document.createDocumentFragment()
    const restoreList = snapshot(document.activeElement)
    saved.append(...modal.childNodes)
    details = () => {
      modal.replaceChildren(saved)
      details = false
      updated()
      restoreList()
      if (!modal.contains(document.activeElement)) focus()
    }
    modal.innerHTML = `<div class="pl-bar"><button type="button" data-return>${icon('arrow-left',17)}返回</button>${closeButton}</div>
      <div class="pl-detail" tabindex="-1">${html}</div>`
    const root = find('.pl-detail')
    root.focus()
    return root
  }
  async function open(button) {
    if (!current()) return
    if (selecting && button.hasAttribute('data-result')) return
    const {command,result,pin,history,page,mode:next,source:key} = button.dataset
    if (button.hasAttribute('data-dismiss')) return exit()
    if (button.hasAttribute('data-return')) return details()
    if (next) return switchMode(next)
    if (button.hasAttribute('data-clear')) { queries = []; focus(); return suggestions() }
    if (history!=null) { input.value = queries[history]; focus(); return schedule(true) }
    if (page) {
      selecting?.abort()
      selecting = null
      return api?.page(key,page)
    }
    if (pin) {
      prefs.pins = prefs.pins.includes(pin) ? prefs.pins.filter(k=>k!==pin) : [pin,...prefs.pins]
      if (!prefs.save()) showError('浏览器存储不可用，收藏仅在本次面板内有效')
      const shortcut = parseShortcut(query)
      if (query.trim()==='/') resultsBox.innerHTML = commandRows(all.filter(c=>c.hint))
      else if (shortcut) resultsBox.innerHTML = commandRows(all.filter(c=>c.id==='create:'+shortcut.kind))
      else suggestions()
      find('[data-pin="'+CSS.escape(pin)+'"]')?.focus()
      return
    }
    if (command) {
      prefs.recent = remember(prefs.recent,command,5)
      prefs.save()
      if (command.startsWith('create:')) {
        const kind = command.slice(7)
        const text = parseShortcut(query)?.text || ''
        if (Object.hasOwn(linkSources,kind)) {
          if (button.disabled) return
          button.disabled = true
          try {
            const { quickLink } = await import('../links/page.js')
            if (current() && button.isConnected && await quickLink(kind,text)) close()
          } finally {
            button.disabled = false
            if (current() && button.isConnected) button.focus({preventScroll:true})
          }
          return
        }
        cancel()
        modal.innerHTML = '<div data-capture></div>'
        round = new AbortController()
        modal.tabIndex = -1
        modal.focus()
        capture = mountCapture(find('[data-capture]'),{kind,text,signal:round.signal,close:(message,kind)=>{ if (message) close(message,kind); else exit() },
          back:shell})
        return
      }
      if (command==='search' || command==='recent') return switchMode(command)
      close()
      if (command==='legacy') return legacy()
      if (command.startsWith('go:')) return go(command.slice(3))
      const theme = window.daybookAppearance
      theme.set({mode:command==='system'?'system':document.documentElement.dataset.theme==='dark'?'light':'dark'})
      return toast(theme.persisted?'主题已切换':'主题仅在本次会话生效',theme.persisted?'success':'warning')
    }
    const item = api?.item(key,result)
    if (!item) return
    rememberQuery()
    if (key==='settings') {
      close()
      return openSetting(item.key,item.id)
    }
    showError('')
    const op = selecting = new AbortController()
    button.setAttribute('aria-busy','true')
    try {
      await openResult(item,{signal:op.signal,close,showDetail})
    } catch(e) {
      if (!op.signal.aborted && current()) {
        if (e.invalidate) {
          cancel()
          resultsBox.replaceChildren()
        }
        showError(e.message==='PAIR'?'配对已失效，请重新连接':e.message)
      } else if (!e.invalidate && signal.aborted && e.name!=='AbortError') toast(e.message,'warning')
    } finally {
      if (op===selecting) selecting = null
      button.removeAttribute('aria-busy')
    }
  }
  modal.addEventListener('click',e=>{
    e.stopPropagation()
    if (capture) return
    const b = e.target.closest('button')
    if (b && !b.disabled) {
      if (b.hasAttribute('data-dismiss')) return exit()
      open(b).catch(e=>current()?showError(e.message):toast(e.message,'warning'))
    }
  })
  modal.addEventListener('submit',e=>{e.stopPropagation();e.preventDefault()})
  modal.addEventListener('compositionstart',()=>{ composing=true; if (!capture) cancel() })
  modal.addEventListener('compositionend',e=>{ composing=false; if (e.target===input) schedule() })
  modal.addEventListener('input',e=>{
    if (e.target===input && !composing && !e.isComposing) schedule()
  })
  modal.addEventListener('change',e=>{
    if (e.target.closest('.pl-filters')) { syncDates(); schedule(true) }
  })
  modal.addEventListener('keydown',e=>{
    e.stopPropagation()
    if (e.isComposing || composing || e.keyCode===229 || e.defaultPrevented || capture) return
    if (e.key==='Escape' && details) { e.preventDefault(); return details() }
    if (details || mode!=='recent' && e.target!==input && !e.target.closest('.pl-option')) return
    const choices = Array.from(modal.querySelectorAll('.pl-option'))
    if (e.key==='ArrowDown' || e.key==='ArrowUp') {
      e.preventDefault()
      if (!choices.length) return
      const i = choices.indexOf(e.target===input ? selected : e.target)
      choose(choices[e.key==='ArrowDown'?(i+1)%choices.length:i<=0?choices.length-1:i-1])
      if (mode==='recent') selected.focus({preventScroll:true})
      else focus()
    } else if (e.key==='Enter' && e.target===input) {
      e.preventDefault()
      if (e.repeat) return
      rememberQuery()
      if (selected?.isConnected) selected.click()
      else if (mode==='search' && query.trim() && query.trim()!=='/' && !parseShortcut(query)) {
        if (!api) schedule(true)
        else if (choices.length) choices[0].click()
      } else choices[0]?.click()
    }
  })
  modal.addEventListener('cancel',e=>{ e.preventDefault(); if (!composing) exit() })
  window.addEventListener('daybook:unpair',()=>{
    if (!capture) { close(); toast('配对已失效，请重新连接','warning') }
  },{signal})
  window.addEventListener('daybook:knowledge-invalid',()=>{
    // 401 会同步清除知识库身份并触发 unpair，优先给出配对提示。
    queueMicrotask(()=>{
      if (!capture && !signal.aborted) { close(); toast('知识库身份已变化，请重新打开搜索','warning') }
    })
  },{signal})
  modal.showModal()
  if (nested) modal.dataset.nested='true'
  shell()
}
