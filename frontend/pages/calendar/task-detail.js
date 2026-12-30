import { api } from '../../shared/api.js'
import { esc, icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { requestId } from '../tasks/drafts.js'
import { openLinkedTask, refreshNotices } from '../tasks/notices.js'
import { blockText, selectBlock, taskBlocks } from '../tasks/time-block.js'
import { priorityNames, deadline } from './task-panel.js'
import { action as sourceAction } from './source-dialog.js'
import { editableTasks } from './range.js'

const action = (key,label,cls='line') => '<button type="button" class="'+cls+'" data-ct="'+key+'">'+label+'</button>'
const state = {done:'已完成',todo:'待办',doing:'进行中'}

// 使用日历当前快照的版本和实例。重试保留整份请求，禁止重读后覆盖其他窗口的修改。
export function taskBatch(sources,m,changed) {
  const tasks=editableTasks(m.byDay.get(m.day))
  if (!tasks.length) return
  const rows=tasks.map(t=>`<label><input type="checkbox" data-ct-pick value="${+t.sourceId}">
    <span>${esc(t.title)}<small>#${+t.sourceId} · ${priorityNames[t.priority]}${t.recurring?' · 重复任务':''}</small></span></label>`)
  const priorities=priorityNames.map((text,i)=>`<option value="${i}">${text}</option>`)
  const d=sources.open('多选任务 · '+m.day,`<p>仅列出当日可编辑的未完成任务。同一任务只处理一次，执行时段保持原样。</p>
    <div class="ct-picks">${rows.join('')}</div>
    <label>截止日 · 任务时区<input data-ct-date type="date" required></label>
    ${sourceAction('date','修改所选截止日')}
    <label>优先级<select data-ct-priority>${priorities.join('')}</select></label>
    ${sourceAction('priority','修改所选优先级')}`,{date:()=>apply('date'),priority:()=>apply('priority')})
  if (!d) return
  let needsSelection=false
  d.find('.ct-picks').addEventListener('change',()=>{
    if (needsSelection) d.message('')
    needsSelection=false
  },{signal:d.signal})
  function apply(action) {
    const picks=new Set(Array.from(d.find('.ct-picks').querySelectorAll(':checked'),el=>+el.value))
    const items=tasks.filter(t=>picks.has(+t.sourceId)).map(t=>({id:+t.sourceId,version:t.version}))
    if (!items.length) {
      needsSelection=true
      d.message('请先选择任务。')
      d.find('[data-ct-pick]').focus()
      return
    }
    const dueDate=d.find('[data-ct-date]')
    if (action==='date' && !dueDate.reportValidity()) return
    const priority=+d.find('[data-ct-priority]').value
    const update=action==='date' ? {dueDate:dueDate.value} : {priority}
    const target=action==='date' ? '截止日改为 '+dueDate.value : '优先级改为“'+priorityNames[priority]+'”'
    if (!confirm('将所选 '+items.length+' 项任务的'+target+'？')) return
    submit({action,items,...update})
  }
  function submit(payload) {
    const body={...payload,instance:m.instance,requestId:requestId()}
    d.write(async signal=>{
      const result=await api('tasks/batch',body,undefined,signal)
      if (!d.current()) return
      const message=payload.action==='undo'?'已撤销批量操作':'已更新 '+payload.items.length+' 项任务'
      const undo=payload.action!=='undo' && result.undoToken
      d.render('<p>'+message+'</p><div class="ct-actions">'+(undo?sourceAction('undo','撤销本次修改'):'')+
        sourceAction('close','返回日历','primary')+'</div>',{undo:()=>submit({action:'undo',undoToken:undo})})
      d.find('.ct-actions [data-source-action=close]').focus()
      refreshNotices()
      changed()
    })
  }
}

function executionPlan(task,zone,currentId) {
  const blocks=taskBlocks(task)
  const editable=task.status!=='done'
  if (!blocks.length) return '<b>计划执行</b><span>未安排执行时间</span>'+
    (editable?action('plan','安排执行','soft'):'')
  const minutes=blocks.reduce((sum,b)=>sum+b.endAt-b.startAt,0)/60
  const rows=blocks.map(b=>{
    const selected=currentId && currentId===b.blockId
    const time=esc(blockText(b,zone))
    const adjust=editable ? `<button type="button" class="soft" data-ct="plan" aria-label="调整或取消安排 · ${time}"
      data-ct-block="${+b.blockId||''}">调整或取消安排</button>` : ''
    return `<div class="ct-period"${selected?' aria-current="true"':''}>
      <span>${selected?'当前时段 · ':''}${time}</span>${adjust}</div>`
  })
  return '<b>计划执行 · '+blocks.length+' 段 · '+Math.round(minutes)+' 分钟</b>'+rows.join('')+
    (editable?action('add-block','新增执行时段'):'')
}

function details(t,children,repeat,zone,currentId) {
  const done=t.status==='done'
  const start=t.startDate ? '开始 '+t.startDate+' '+t.startTime : ''
  const schedule=[start,deadline(t)].filter(Boolean).map(esc).join(' · ')
  const rule=repeat ? '<small>重复任务 · 第 '+repeat.index+' 次'+
    (repeat.skipped?' · 已跳过':repeat.current?' · 当前实例':' · 历史实例')+'</small>' : ''
  const childRows=children.map(c=>`<button data-ct-child="${c.id}">
    ${icon(c.status==='done'?'circle-check-big':'chevron-right',16)}<span>${esc(c.title)}</span>
    <small>${state[c.status]}</small></button>`).join('')
  return `<h3>${esc(t.title)}</h3>
    <div>${state[t.status]} · ${priorityNames[t.priority]}${t.estimateMinutes?' · 预计 '+t.estimateMinutes+' 分钟':''}</div>
    ${rule}<p>${schedule}<br><small>任务日期 · 个人时区</small></p>
    <div class="ct-plan">${executionPlan(t,zone,currentId)}</div>
    ${t.body?'<p class="ct-body">'+esc(t.body)+'</p>':''}
    ${children.length?'<h4>子任务 · '+t.childDone+' / '+children.length+'</h4><div class="ct-kids">'+childRows+'</div>':''}
    <div class="ct-actions">
      ${t.parentId?action('parent','查看父任务'):''}
      ${action('edit',icon('pencil-line',15)+'在待办中编辑')}
      ${done?'':action('focus',icon('timer',16)+'开始专注')}
      ${action('toggle',done?'取消完成':'完成任务','primary')}
    </div>`
}

// 详情按真实 ID 读。预览只有当前系列头项可定位，绝不把虚拟序号送入写接口。
export function taskDetail(root,m,{signal,valid,plan,changed}) {
  const dialog=document.createElement('dialog')
  dialog.id='cw-task'
  dialog.setAttribute('aria-labelledby','ct-heading')
  root.append(dialog)
  const find=q=>dialog.querySelector(q)
  let task, controller, sending=false, pending, undo, undoTimer, currentBlock
  // 没有日期的待安排任务完成后会退出列表，保留原服务签发的短时撤销入口。
  const last=document.createElement('button')
  last.className='line ct-last'
  last.hidden=true
  root.querySelector('.cw-queue-rows').before(last)
  last.addEventListener('click',()=>{
    if (valid() && undo && !dialog.open && !sending) show(undo.id)
  },{signal})
  function close() {
    controller?.abort()
    controller=null
    dialog.close()
    dialog.replaceChildren()
    task=pending=null
  }
  function leave() {
    if (!dialog.open) return true
    if (sending || pending && !confirm('操作结果尚未确认。关闭后请先重新读取，仍要关闭吗？')) return false
    close()
    return true
  }
  function shell(title,body) {
    dialog.innerHTML=`<div class="section-title"><h2 id="ct-heading">${title}</h2>
      <button data-ct="close" class="plain" aria-label="关闭任务详情">${icon('x')}</button></div>
      <fieldset>${body}</fieldset><output role="alert"></output>`
    if (!dialog.open) dialog.showModal()
    else find('[data-ct=close]').focus({preventScroll:true})
    dialog.scrollTop=0
  }
  function current(c) { return valid() && dialog.open && c===controller }
  async function get(path,c) {
    const result=await api('tasks/'+path+'?instance='+encodeURIComponent(m.instance),undefined,undefined,c.signal)
    if (result.instance && result.instance!==m.instance) throw Error('数据已切换，请刷新')
    return result
  }
  async function show(id,preview,blockId) {
    if (!valid() || sending || pending) return
    currentBlock=blockId
    controller?.abort()
    controller=null
    task=null
    if (preview) {
      shell('重复任务预览','<h3>'+esc(preview.title)+'</h3><p>第 '+preview.ordinal+' 次 · '+
        esc(preview.startDate+' '+preview.clock)+'</p><p>这是预计日期，尚未生成真实任务。</p>'+
        '<button class="primary" data-ct-child="'+id+'">查看当前任务</button>')
      return
    }
    const c=controller=new AbortController()
    shell('任务详情','正在读取…')
    const timer=setTimeout(()=>c.abort(),15000)
    try {
      const t=await get(id,c)
      if (!current(c)) return
      if (t.deletedAt || t.archivedAt) throw Error('任务已移除')
      const [children,repeat]=await Promise.all([
        t.childCount ? get(id+'/children',c) : {items:[]},
        t.seriesId ? get(id+'/repeat',c) : null,
      ])
      if (!current(c)) return
      if (repeat && repeat.version!==t.version) throw Error('任务已变化，请重新读取')
      shell('任务详情',details(t,children.items,repeat,m.zone,blockId))
      task=t
      if (blockId) {
        const selected=find('.ct-period[aria-current]')
        if (selected) {
          selected.scrollIntoView({block:'nearest'})
          selected.querySelector('button')?.focus({preventScroll:true})
        }
        else find('output').textContent='该执行时段已移除，已显示最新任务。'
      }
      if (undo?.id===id && undo.version===t.version) find('fieldset').insertAdjacentHTML('beforeend',action('undo','撤销上次操作'))
    } catch(e) {
      if (current(c)) shell('任务详情','<p>'+esc(c.signal.aborted?'请求超时':e.message)+'</p>'+
        '<button class="line" data-ct-reload="'+id+'">重新读取</button>')
    } finally {clearTimeout(timer)}
  }
  function remember(t) {
    clearTimeout(undoTimer)
    undo=t.undoToken ? {id:t.id,version:t.version,token:t.undoToken} : null
    last.hidden=!undo
    last.textContent=undo?'查看或撤销 · '+t.title:''
    if (undo) undoTimer=setTimeout(()=>{
      undo=null
      last.hidden=true
      last.textContent=''
      find('[data-ct=undo]')?.remove()
    },30000)
  }
  async function send(key) {
    const t=task
    const c=controller=new AbortController()
    const timer=setTimeout(()=>c.abort(),15000)
    sending=true
    find('fieldset').disabled=true
    const output=find('output')
    output.textContent='正在处理…'
    try {
      if (!pending) {
        const common={instance:m.instance,requestId:requestId()}
        if (key==='focus') {
          const f=await get('focus',c)
          if (!current(c)) return
          if (f.active) {
            output.innerHTML='已有专注或休息进行中。'+action('active','查看专注')
            return
          }
          pending={path:'focus',body:{...common,action:'start',mode:'pomodoro',taskId:t.id,version:f.version}}
        } else if (key==='undo' && undo?.id===t.id && undo.version===t.version) {
          pending={path:'batch',body:{...common,action:'undo',undoToken:undo.token}}
        } else if (key==='toggle') {
          pending={path:t.id,body:{...common,version:t.version,status:t.status==='done'?'todo':'done'}}
        } else return
      }
      const {path,body}=pending
      const result=await api('tasks/'+path,body,undefined,c.signal)
      if (!current(c)) return
      pending=null
      if (path==='focus') {
        if (result.instance!==m.instance || result.active?.taskId!==t.id)
          throw Error('专注状态已改变，请在专注页核对')
        close()
        location.hash='focus/'+t.id
        return
      }
      remember(result)
      close()
      refreshNotices()
      toast(path==='batch'?'已撤销':result.status==='done'?'已完成任务':'已取消完成')
      changed()
    } catch(e) {
      if (!current(c)) return
      if (pending && (!e.status || e.status>=500 || e.status===408)) {
        output.innerHTML='尚未确认操作结果。'+action('retry','重试原请求')
      } else {
        pending=null
        output.innerHTML=esc(c.signal.aborted?'读取超时，请重试':e.message)+
          '<button class="line" data-ct-reload="'+t.id+'">重新读取</button>'
      }
    } finally {
      clearTimeout(timer)
      sending=false
      if (current(c)) find('fieldset').disabled=!!pending
    }
  }
  dialog.addEventListener('click',e=>{
    e.stopPropagation()
    const button=e.target.closest('button')
    if (!button || sending || !valid()) return
    const {ct,ctChild,ctReload}=button.dataset
    if (ct==='close') return leave()
    if (ctReload) return show(+ctReload,null,currentBlock)
    if (ctChild) return show(+ctChild)
    if (!task) return
    if (ct==='parent') return show(task.parentId)
    if (ct==='active') {close();location.hash='focus';return}
    if (ct==='edit' || ct==='plan' || ct==='add-block') {
      const t=selectBlock(task,+button.dataset.ctBlock || undefined)
      if (!t) return void (find('output').textContent='执行时段已变化，请重新读取任务')
      close()
      return ct==='edit' ? openLinkedTask(t.id,m.instance) : plan(t,{add:ct==='add-block'})
    }
    if (['retry','focus','undo','toggle'].includes(ct)) send(ct)
  },{signal})
  dialog.addEventListener('cancel',e=>{e.preventDefault();leave()},{signal})
  signal.addEventListener('abort',()=>{clearTimeout(undoTimer);close();dialog.remove()},{once:true})
  return {show,close,leave,busy:()=>dialog.open}
}
