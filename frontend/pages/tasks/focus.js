import { esc, icon } from '../../shared/ui.js'
import { requestId } from './drafts.js'
import { message, preference } from './store.js'
import { duration, timerText, progressAt } from './focus-time.js'

const labels = {pomodoro:'番茄专注',countup:'正计时',short:'短休息',long:'长休息'}
const rest = mode => mode==='short' || mode==='long'
const button = (action,label,cls='') => '<button type="button" class="'+cls+'" data-tf="'+action+'">'+label+'</button>'
const field = (name,label,max=1440) => '<label>'+label+'<input name="'+name+'" type="number" step="1" required min="1" max="'+max+'" inputmode="numeric"></label>'
const markup = `<div class="tf-panel">
  <div class="tf-alert" role="status" hidden><span></span>`+button('retry','重试')+`</div>
  <div class="tf-work" hidden>
    <div class="tf-top" role="group" aria-label="计时模式">`+
      Object.entries(labels).map(([key,name])=>'<button type="button" data-tf-mode="'+key+'">'+name+'</button>').join('')+`</div>
    <div class="tf-face">
      <svg viewBox="0 0 200 200" aria-hidden="true"><circle cx="100" cy="100" r="94"/>
        <circle id="tf-ring" cx="100" cy="100" r="94" pathLength="100" stroke-dasharray="100" transform="rotate(-90 100 100)"/></svg>
      <small id="tf-state"></small><strong role="timer" id="tf-clock"></strong><small id="tf-cycle"></small>
    </div>
    <div class="tf-choice">
      <label>`+icon('link-2',16)+`<select id="tf-task" aria-label="关联任务"></select></label>
      <label><input type="number" id="tf-minutes" min="1" max="1440" required step="1" aria-label="本次时长（分钟）" inputmode="numeric">分钟</label>
    </div>
    <div class="tf-caption" hidden>
      <p id="tf-title"></p>
      <button type="button" data-tf="expand" aria-controls="tf-title" aria-expanded="false" hidden>展开</button>
    </div>
    <p id="tf-estimate" hidden></p>
    <div class="tf-buttons">`+
      button('start','开始','primary')+button('pause','暂停','primary')+button('resume','继续','primary')+
      button('end','结束')+button('skip','跳过休息')+button('restart','重新开始')+button('discard','放弃')+`</div>
    <details class="tf-switch" hidden>
      <summary>切换任务</summary>
      <p>保存本次实际用时，立即以相同模式和时长开始新一轮。</p>
      <div class="tf-choice"><label><select id="tf-target" aria-label="切换到任务"></select></label>
      `+button('switch','保存并切换','primary')+`</div>
    </details>
    <div id="tf-interruptions" hidden></div>
    <form class="tf-note" hidden>
      <label for="tf-note"></label><input id="tf-note" maxlength="240" placeholder="简短备注（可选）">
      <div><button type="submit" class="primary" data-tf="save">保存实际时长</button>`+button('cancel','取消')+button('discard','放弃记录')+`</div>
    </form>
    <div class="tf-stats"><div>今日专注 <strong id="tf-total"></strong></div>`+button('settings',icon('settings',16)+'设置')+`</div>
    <form class="tf-settings" hidden>
      <div>`+field('work','专注 · 分钟')+field('rounds','长休间隔 · 轮',100)+field('short','短休 · 分钟')+field('long','长休 · 分钟')+`</div>
      <label><input type="checkbox" name="notify"> 倒计时结束时提醒</label>
      <small>系统通知需在提醒中心开启并保持页面打开。时长从下一次计时起生效。</small>
      <div><button type="submit" class="primary" data-tf="commit">保存设置</button>`+button('cancel','取消')+`</div>
    </form>
  </div>
  <section class="tf-log" aria-label="专注记录" hidden>
    <div class="tf-tabs">`+button('today','今日记录')+button('history','全部记录')+`</div>
    <div class="tf-distribution" hidden>
      <div><input type="date" id="tf-day" min="1900-01-01" aria-label="查看专注日期">`+button('reload','刷新分布')+`</div>
      <details><summary></summary><div id="tf-hours"></div></details>
      <small>分布按实际时段切分，以下记录按结束日列出。</small>
    </div>
    <div id="tf-rows"></div>
    <div class="tf-pages">`+button('prev','上一页')+button('next','下一页')+`</div>
  </section>
</div>`

function interruptionsHTML(info) {
  if (!info) return ''
  const gaps = info.gaps.map(g=>'<p>'+esc(g.start)+' 至 '+esc(g.end)+' · '+duration(g.seconds)+'</p>').join('')
  const extra = info.count>info.gaps.length ? '<small>仅列出前 '+info.gaps.length+' 次</small>' : ''
  return '<details class="tf-gaps"><summary>暂停中断 '+info.count+' 次 · '+duration(info.seconds)+'</summary>'+gaps+extra+'</details>'
}

function estimateText(stats,live=0) {
  if (!stats) return ''
  const actual = stats.savedSeconds+live, estimated = stats.estimateMinutes*60
  if (!estimated) return '任务未估时 · 累计 '+duration(actual)
  return '任务估时 '+duration(estimated)+' · 累计 '+duration(actual)+' · '+
    (estimated>actual ? '剩余 '+duration(estimated-actual) : actual>estimated ? '超出 '+duration(actual-estimated) : '已达估时')
}

function historyHTML(data,m) {
  return data.records.map(s=>{
    const task = m.items.get(s.taskId)
    const title = (s.eventId?'日程 · ':'')+esc(task?.title || s.title || '自由专注')
    const totals = data.taskTotals?.[s.taskId]
    const available = task && !task.deletedAt && !task.archivedAt
    return '<article data-tf-id="'+s.id+'"><div><div><small>'+s.day+' · '+s.clock+' · '+labels[s.mode]+'</small>'+
      '<strong>'+duration(s.elapsed)+'</strong></div>'+
      '<button type="button" data-tf="edit" aria-label="编辑备注">'+icon('pencil-line',16)+'</button>'+
      '<button type="button" data-tf="delete" aria-label="删除记录">'+icon('trash-2',16)+'</button></div>'+
      '<div>'+(available ? button('task',title+icon('arrow-up-right',14)) : '<span>'+title+'</span>')+'</div>'+
      (totals ? '<p>'+estimateText(totals)+'（已保存）</p>' : '')+
      interruptionsHTML(data.interruptions?.[s.id])+(s.note ? '<p>'+esc(s.note)+'</p>' : '')+'</article>'
  }).join('') || '<p>暂无专注记录</p>'
}

export function createFocus(host,{store,signal,toast,openTask}) {
  const m = store.model
  host.innerHTML = markup
  const find = selector=>host.querySelector(selector)
  const work = find('.tf-work'), log = find('.tf-log'), notice = find('.tf-alert')
  const task = find('#tf-task'), minutes = find('#tf-minutes'), title = find('#tf-title')
  const note = find('.tf-note'), settings = find('.tf-settings'), memo = find('#tf-note')
  const clock = find('#tf-clock'), ring = find('#tf-ring'), total = find('#tf-total')
  const estimate = find('#tf-estimate'), gaps = find('#tf-interruptions'), switcher = find('.tf-switch')
  const target = find('#tf-target'), date = find('#tf-day'), distribution = find('.tf-distribution')
  const expand = find('[data-tf=expand]')
  let day = ''
  let visible = false, writing = false, reading, tickTimer, data, anchor, proposed, editor, retry, requestedTask
  let mode = 'pomodoro', linked = 0, history = false, offset = 0, nextCheck = 0, dirty = false
  let ending, syncVersion = 0
  const stamp = ()=>'focusVersion.'+m.instance
  const status = (text='',again=false)=>{
    notice.hidden = !text
    notice.firstElementChild.textContent = text
    notice.lastElementChild.hidden = !again
  }
  const choices = (select,exclude=0)=>{
    const tasks = [...m.items.values()].filter(t=>!t.archivedAt && !t.deletedAt && t.id!==exclude)
    const recent = tasks.filter(t=>data.recent.includes(t.id)).sort((a,b)=>data.recent.indexOf(a.id)-data.recent.indexOf(b.id))
    const group = (name,list)=>list.length ? '<optgroup label="'+name+'">'+list.map(t=>'<option value="'+t.id+'">'+esc(t.title)+'</option>').join('')+'</optgroup>' : ''
    const placeholder = select===task ? '不关联任务' : tasks.length ? '选择下一项任务' : '暂无其他任务'
    const html = '<option value="0">'+placeholder+'</option>'+group('最近专注',recent)+group('任务',tasks.filter(t=>!recent.includes(t)))
    if (select._html!==html) select.innerHTML = select._html = html
    if (select===target) return
    if (linked && !tasks.some(t=>t.id===linked)) {
      task.add(new Option('任务已失效，请重选',linked))
      task.lastChild.disabled = true
      task._html = null
    }
    task.value = linked
  }
  function drawDay() {
    const d = data.distribution
    distribution.hidden = history || !d
    if (distribution.hidden) return
    date.max = d.today
    date.value = d.date
    const peak = Math.max(...d.hours,1)
    distribution.querySelector('summary').textContent = '当日分布 · '+duration(d.seconds)+'（刷新时）'
    find('#tf-hours').innerHTML = d.hours.map((n,i)=>n ?
      '<div><span>'+String(i).padStart(2,'0')+' 时</span><meter aria-hidden="true" max="'+peak+'" value="'+n+'"></meter><span>'+duration(n)+'</span></div>' : ''
    ).join('') || '<p>这天还没有专注时段</p>'
  }
  function foldTitle(open) {
    title.classList.toggle('tf-folded',!open)
    expand.setAttribute('aria-expanded',String(open))
    expand.textContent = open ? '收起' : '展开'
  }
  function measureTitle() {
    if (title.parentElement.hidden || !title.classList.contains('tf-folded')) return
    expand.hidden = true
    expand.hidden = title.scrollHeight<=title.clientHeight+1
  }
  function tick() {
    if (!visible || !data || document.hidden) return
    const now = data.now+Math.floor((Date.now()-anchor)/1000)
    const sample = data.active || {planned:mode==='countup' ? 0 : Math.max(0,Math.min(1440,+minutes.value))*60}
    const t = progressAt(sample,now,data.dayStart,data.dayEnd)
    const text = timerText(Math.floor(t.seconds))
    if (clock.textContent!==text) {
      clock.textContent = text
      clock.classList.toggle('tf-hours',text.length>5)
    }
    ring.style.strokeDashoffset = 100*(1-t.fraction)
    total.textContent = duration(data.todaySeconds+t.today)
    if (!estimate.hidden) {
      const live = sample.planned ? sample.planned-t.seconds : t.seconds
      estimate.textContent = estimateText(data.taskTotals[sample.taskId],live)
    }
    if ((t.due || now>=data.dayEnd) && !writing && !reading && Date.now()>=nextCheck) {
      nextCheck = Date.now()+5000
      refresh()
    }
  }
  function paint() {
    const a = data.active, curr = a?.mode || mode, paused = a?.state==='paused', pause = rest(curr)
    work.hidden = log.hidden = false
    for (const b of host.querySelectorAll('[data-tf-mode]')) {
      b.disabled = !!a || !!editor
      b.setAttribute('aria-pressed',String(curr===b.dataset.tfMode))
    }
    work.classList.toggle('tf-rest',pause)
    find('#tf-state').textContent = !a ? '准备开始' : paused ? '已暂停' : pause ? '休息中' : '专注中'
    find('#tf-cycle').textContent = curr==='countup' ? '每小时一圈' : pause ? labels[curr] : '第 '+(data.cycle+1)+' / '+data.settings.rounds+' 轮'
    find('.tf-choice').hidden = !!a || !!editor
    task.parentElement.hidden = pause
    minutes.parentElement.hidden = curr==='countup'
    title.parentElement.hidden = !a || pause
    const caption = (a?.eventId?'日程 · ':a?.taskId?'任务 · ':'')+(m.items.get(a?.taskId)?.title || a?.title || '自由专注')
    if (title.textContent!==caption) {
      title.textContent = caption
      foldTitle(false)
    }
    measureTitle()
    estimate.hidden = !data.taskTotals?.[a?.taskId]
    const info = data.interruptions?.[a?.id]
    gaps.hidden = !info
    if (info) gaps.innerHTML = interruptionsHTML(info)
    switcher.hidden = !a || pause || !!editor || !data.distribution
    if (switcher.hidden || switcher.dataset.session!==String(a?.id)) {
      switcher.open = false
      target.value = '0'
    }
    switcher.dataset.session = String(a?.id)
    if (!switcher.hidden) {
      choices(target,a.taskId)
      find('[data-tf=switch]').disabled = !(+target.value>0)
    }
    if (!a) {
      choices(task)
      minutes.value = proposed ?? data.settings[curr==='pomodoro' ? 'work' : curr] ?? 0
    }
    const allowed = !a ? ['start'] : [paused ? 'resume':'pause',pause ? 'skip':'end','restart',pause ? '' : 'discard']
    for (const b of find('.tf-buttons').children) b.hidden = !allowed.includes(b.dataset.tf)
    find('.tf-buttons').hidden = !!editor
    find('[data-tf=settings]').disabled = !!editor
    find('[data-tf=today]').setAttribute('aria-pressed',String(!history && !day))
    find('[data-tf=history]').setAttribute('aria-pressed',String(history))
    find('[data-tf=next]').hidden = !data.more
    find('[data-tf=prev]').hidden = !offset
    drawDay()
    const rows = find('#tf-rows'), html = historyHTML(data,m)
    if (rows._html!==html) rows.innerHTML = rows._html = html
    log.inert = !!editor
    tick()
  }
  // 版本覆盖整个专注模块。仅在编辑目标本身未变化时沿用新版，避免无关操作锁死备注。
  function snapshot(kind,id) {
    if (kind==='settings') return JSON.stringify(data.settings)
    if (kind==='note') return data.records.find(row=>row.id===id)?.note
    const a = data.active
    return a?.id===id && a.state==='paused' ? a.pausedAt : undefined
  }
  function checkEditor() {
    if (!editor) return
    const changed = editor.base!==snapshot(editor.kind,editor.id)
    settings.querySelector('[type=submit]').disabled = changed
    note.querySelector('[type=submit]').disabled = changed
    note.querySelector('[data-tf=discard]').disabled = changed
    if (!changed) editor.version = data.version
    else status('其他页面已修改当前内容。请复制要保留的输入，再取消并核对最新记录。')
  }
  function accept(result) {
    if (result.instance!==m.instance) throw Object.assign(new Error('数据目录已变化，请重新加载'),{status:409})
    if (data && result.version<data.version) return
    data = result
    anchor = Date.now()
    status()
    paint()
    if (requestedTask && data.active && data.active.taskId!==requestedTask) toast('已有计时进行中，已保留原关联任务')
    requestedTask = undefined
    checkEditor()
  }
  function path(write) {
    const q = new URLSearchParams({history:history?'1':'0',offset})
    if (day && !history) q.set('day',day)
    if (!write) q.set('instance',m.instance)
    return '/focus?'+q
  }
  async function refresh() {
    // 写入结果不明时保留重放入口，页面重新激活不能清空提示或解锁表单。
    if (!visible || writing || retry || signal.aborted || !m.instance) return
    if (reading) return
    const ctl = reading = new AbortController()
    try {
      const result = await store.request(path(false),undefined,ctl.signal)
      if (reading===ctl && visible) accept(result)
    } catch(err) {
      if (reading===ctl && visible) {
        if (data?.distribution) date.value = data.distribution.date
        status(message(err),true)
      }
    } finally { if (reading===ctl) reading = null }
  }
  function cancelRead() {
    reading?.abort()
    reading = null
  }
  function closeEditor() {
    editor = null
    note.hidden = settings.hidden = true
    dirty = false
    memo.value = ''
  }
  function restoreFocus(previous) {
    if (!previous || !visible || signal.aborted || editor) return
    const origin = previous.kind==='note' ? find('[data-tf-id="'+previous.id+'"] [data-tf=edit]') :
      previous.kind==='settings' ? find('[data-tf=settings]') : find('[data-tf=end]:not([hidden])')
    const control = origin || find('.tf-buttons button:not([hidden])')
    control?.focus({preventScroll:true})
    control?.scrollIntoView({block:'nearest'})
  }
  async function write(input,replay=false) {
    if (writing || !data) return
    cancelRead()
    const previous = editor
    const body = replay ? input : {version:editor?.version ?? data.version,instance:m.instance,requestId:requestId(),...input}
    writing = work.inert = log.inert = true
    status('保存中…')
    try {
      const result = await store.request(path(true),body)
      if (signal.aborted) return
      retry = null
      closeEditor()
      if (body.action==='settings' || body.action==='start') proposed = undefined
      if (body.action==='start' && rest(body.mode)) mode = 'pomodoro'
      if (body.action==='switch' && result.active?.taskId===body.taskId) linked = body.taskId
      accept(result)
      // 提前结束的暂停响应丢失后，重放成功仍须回到原会话的结算表单。
      if (ending && ending===data.active?.id && data.active.state==='paused') {
        work.inert = false
        edit('finish',data.active)
      }
      ending = null
      preference(stamp(),result.version)
      if (body.action==='settings') toast('已保存设置')
      if (body.action==='switch') toast(result.active?.taskId===body.taskId ? '已保存上一段并切换任务' : '已保存上一段，当前计时已变化')
      if (['finish','delete','note'].includes(body.action)) toast(body.action==='delete'?'已删除记录':'已保存专注记录')
      return true
    } catch(err) {
      if (signal.aborted) return
      retry = !err.status || err.status>=500 || err.status===408 ? body : null
      if (!retry) ending = null
      status(message(err)+(retry ? '，请重试确认结果' : ''),!!retry)
      notice.scrollIntoView({block:'nearest'})
      if (err.status===409) {
        toast(message(err))
        queueMicrotask(refresh)
      }
    } finally {
      writing = false
      work.inert = !!retry
      log.inert = !!editor || !!retry
      restoreFocus(previous)
      if (syncVersion>data.version) refresh()
    }
  }
  function edit(kind,record) {
    editor = {kind,id:record?.id,version:data.version,base:snapshot(kind,record?.id)}
    checkEditor()
    if (kind==='settings') {
      for (const [key,value] of Object.entries(data.settings)) {
        const input = settings.elements[key]
        if (key==='notify') input.checked = value
        else input.value = value
      }
      settings.hidden = false
    } else {
      note.querySelector('label').textContent = (kind==='finish'?'已暂停 · ':'编辑备注 · ')+duration(record.elapsed)
      note.querySelector('[data-tf=save]').textContent = kind==='finish'?'保存实际时长':'保存备注'
      note.querySelector('[data-tf=discard]').hidden = kind!=='finish'
      memo.value = record.note
      note.hidden = false
    }
    paint()
    const field = kind==='settings' ? settings.elements.work : memo
    field.focus({preventScroll:true})
    field.form.scrollIntoView({block:'nearest'})
  }
  async function action(key,record) {
    const a = data?.active
    if (key==='retry') return retry ? write(retry,true) : refresh()
    if (!data || writing || retry) return
    if (key==='expand') return foldTitle(expand.getAttribute('aria-expanded')!=='true')
    if (key==='reload') return refresh()
    if (['today','history','next','prev','day'].includes(key)) {
      if (key==='next' || key==='prev') offset = Math.max(0,offset+(key==='next'?40:-40))
      else {
        offset = 0
        history = key==='history'
        day = key==='day' && date.value!==date.max ? date.value : ''
      }
      cancelRead()
      return refresh()
    }
    if (key==='cancel') {
      if (dirty && !confirm('放弃尚未保存的修改？')) return
      const previous = editor
      closeEditor()
      status()
      paint()
      return restoreFocus(previous)
    }
    if (key==='task') return openTask(record.taskId)
    if (key==='edit') return edit('note',record)
    if (key==='delete' && confirm('删除这条记录并从累计专注时长中扣除？')) return write({action:'delete',id:record.id})
    if (key==='settings') return edit(key)
    if (key==='start' && !a) {
      if (mode!=='countup' && !minutes.reportValidity()) return
      if (!rest(mode) && task.selectedOptions[0]?.disabled) return status('请重新选择关联任务')
      return write({action:key,mode,minutes:mode==='countup'?0:+minutes.value,taskId:rest(mode)?0:linked})
    }
    if (!a) return
    if (key==='switch' && +target.value>0) return write({action:'switch',id:a.id,taskId:+target.value})
    if (key==='end') {
      if (a.state==='running') {
        ending = a.id
        return write({action:'pause',id:a.id})
      }
      return edit('finish',data.active)
    }
    if (key==='restart' && !confirm('放弃本次进度并重新开始？')) return
    if (key==='discard' && !confirm('放弃本次专注？已计时长不会保存为专注记录。')) return
    if (['pause','resume','restart','discard','skip'].includes(key)) return write({action:key,id:a.id})
  }
  host.addEventListener('click',e=>{
    const btn = e.target.closest('button')
    if (!btn || writing) return
    if (btn.dataset.tfMode && !data.active) {
      mode = btn.dataset.tfMode
      proposed = undefined
      return paint()
    }
    if (btn.type==='submit') return
    const id = +btn.closest('[data-tf-id]')?.dataset.tfId
    action(btn.dataset.tf,data?.records.find(t=>t.id===id)).catch(err=>status(message(err)))
  },{signal})
  host.addEventListener('submit',e=>{
    e.preventDefault()
    e.stopPropagation()
    if (!editor || editor.version!==data.version || writing || retry) return
    if (e.target===settings) {
      const config = {notify:settings.elements.notify.checked}
      for (const k of ['work','short','long','rounds']) config[k] = +settings.elements[k].value
      return write({action:'settings',settings:config})
    }
    write({action:editor.kind,id:editor.id,note:memo.value.trim()})
  },{signal})
  host.addEventListener('input',e=>{
    if (editor) dirty = true
    if (e.target===minutes) { proposed = minutes.value; tick() }
    if (e.target===task) linked = +task.value
    if (e.target===target) find('[data-tf=switch]').disabled = !(+target.value>0)
  },{signal})
  date.addEventListener('change',()=>{
    if (date.value && date.reportValidity()) action('day')
    else date.value = data.distribution.date
  },{signal})
  host.addEventListener('keydown',e=>{
    if (e.key==='Enter' && (e.isComposing || e.keyCode===229 || e.repeat)) e.preventDefault()
    if (e.key==='Escape' && editor && !e.isComposing && !writing && !retry) {
      e.stopPropagation()
      action('cancel')
    }
  },{signal})
  const wake = ()=>{ if (!document.hidden && visible) { tick(); refresh() } }
  window.addEventListener('resize',measureTitle,{signal})
  switcher.addEventListener('toggle',()=>{
    if (switcher.open) switcher.scrollIntoView({block:'nearest'})
  },{signal})
  document.addEventListener('visibilitychange',wake,{signal})
  window.addEventListener('pageshow',wake,{signal})
  window.addEventListener('online',wake,{signal})
  window.addEventListener('storage',e=>{
    if (visible && e.key==='tasks.'+stamp() && +e.newValue>(data?.version??-1)) {
      syncVersion = +e.newValue
      cancelRead()
      refresh()
    }
  },{signal})
  function show(taskId) {
    visible = true
    if (taskId>0) { requestedTask = linked = +taskId; if (rest(mode)) mode='pomodoro' }
    if (!data) status('正在读取专注记录…')
    clearInterval(tickTimer)
    tickTimer = setInterval(tick,1000)
    return refresh()
  }
  function hide() {
    visible = false
    clearInterval(tickTimer)
    cancelRead()
    if (!dirty && !retry && !writing) closeEditor()
  }
  signal.addEventListener('abort',hide,{once:true})
  return {show,hide,refresh,openSettings:()=>data && edit('settings'),pending:()=>dirty || !!retry,busy:()=>writing}
}
