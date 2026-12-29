import { api } from '../../shared/api.js'
import { esc, icon } from '../../shared/ui.js'

export const priorityNames = ['无优先级','低优先级','中优先级','高优先级']
export const deadline = t => t.dueDate ? '截止 '+t.dueDate+(t.dueTime?' '+t.dueTime:'') : '无截止日期'

// 面板保持挂载，换日期或刷新主网格时不替换搜索输入框。
export function taskPanel(root,m,{signal,valid,show,plan,timeline}) {
  const left = root.querySelector('#cw-layers')
  const layers = left.querySelector('.cw-filters')
  const panel = left.querySelector('.cw-queue')
  const find = q=>panel.querySelector(q)
  panel.innerHTML = `<div class="cw-heading">
    <button type="button" data-queue="back">${icon('chevron-left',16)}图层</button>
    <b>待安排</b><button class="plain" data-queue="refresh" aria-label="刷新待安排任务">${icon('refresh-cw',15)}</button>
    <button class="plain cw-mobile-head" data-cw="dismiss" aria-label="收起任务面板">${icon('x',16)}</button></div>
    <input type="search" aria-label="搜索待安排任务" placeholder="搜索待安排任务" maxlength="240">
    <div class="cw-facets"><select aria-label="按清单筛选" name="listId"><option value="">全部清单</option></select>
    <select aria-label="按优先级筛选" name="priority"><option value="">全部优先级</option>
    ${[3,2,1,0].map(n=>'<option value="'+n+'">'+priorityNames[n]+'</option>').join('')}</select></div>
    <div class="cw-queue-hint"></div>
    <div class="cw-queue-rows"></div>
    <small role="status"></small>
    <button class="line" data-queue="more" hidden>加载更多</button>`
  const search=find('input'),list=find('[name=listId]'),priority=find('[name=priority]')
  const rows=find('.cw-queue-rows'), status=find('[role=status]'),more=find('[data-queue=more]')
  let owner, timer, cursor, composing=false
  function cancel() {
    clearTimeout(timer)
    owner?.abort()
  }
  function hint() {
    const time = ['day','week','3day','4day'].includes(m.mode)
    find('.cw-queue-hint').innerHTML = '<small>只列未完成且没有执行安排的任务。'+
      (time ? '点按安排，或用鼠标拖入时间轴。' : '</small><button class="soft" data-queue="timeline">切换到日时间轴</button><small>')+'</small>'
  }
  function reset() {
    cancel()
    m.queueItems.clear()
    rows.replaceChildren()
    more.hidden=true
    status.textContent='正在读取…'
  }
  const active = ()=>valid() && !panel.hidden
  async function refresh(append=false) {
    if (!active()) return
    if (!append) reset()
    else cancel()
    const controller=owner=new AbortController()
    const filter=new URLSearchParams({instance:m.instance,limit:'30'})
    for (const [key,value] of Object.entries({q:search.value.trim(),priority:priority.value,
      listId:list.value,cursor:append?cursor:''})) if (value) filter.set(key,value)
    more.disabled=true
    const timeout=setTimeout(()=>controller.abort('timeout'),15000)
    try {
      const data=await api('tasks/unscheduled?'+filter,undefined,undefined,controller.signal)
      if (!active() || controller.signal.aborted) return
      if (data.instance!==m.instance) throw Error('数据已切换，请刷新页面')
      const selected=list.value
      list.innerHTML='<option value="">全部清单</option>'+data.lists.map(l=>
        '<option value="'+l.id+'">'+esc(l.name)+'</option>').join('')
      if (selected && ![...list.options].some(o=>o.value===selected)) return refresh()
      list.value=selected
      for (const t of data.items) {
        if (m.queueItems.has(t.id)) continue
        m.queueItems.set(t.id,t)
        const info=priorityNames[t.priority]+(t.estimateMinutes?' · '+t.estimateMinutes+' 分钟':'')
        rows.insertAdjacentHTML('beforeend',`<div class="cw-pick">
          <button data-cw-queue-id="${t.id}" title="${esc(t.title)}">
            <strong>${esc(t.title)}</strong><small>${esc(info)}</small><small>${esc(deadline(t))}</small>
          </button>
          <button class="soft" aria-label="安排 ${esc(t.title)}" data-queue-plan="${t.id}">安排</button></div>`)
      }
      cursor=data.nextCursor
      more.hidden=!cursor
      status.textContent=m.queueItems.size?'':'没有符合条件的待安排任务'
    } catch(e) {
      if (!active() || owner!==controller || controller.signal.aborted && controller.signal.reason!=='timeout') return
      status.textContent=(e.message==='PAIR'?'配对已失效':controller.signal.aborted?'读取超时':e.message)+'，请刷新重试'
    } finally {
      clearTimeout(timeout)
      if (owner===controller) more.disabled=false
    }
  }
  function toggle(on) {
    layers.hidden=on
    panel.hidden=!on
    left.scrollTop=0
    if (on) {
      hint()
      refresh()
      search.focus({preventScroll:true})
    } else {
      reset()
      layers.querySelector('[data-cw=queue]')?.focus()
    }
  }
  function changed() {
    reset()
    if (!composing) timer=setTimeout(refresh,200)
  }
  search.addEventListener('compositionstart',()=>{composing=true;cancel()},{signal})
  search.addEventListener('compositionend',()=>{composing=false;changed()},{signal})
  search.addEventListener('input',changed,{signal})
  panel.addEventListener('change',e=>{if(e.target.tagName==='SELECT') refresh()},{signal})
  panel.addEventListener('click',e=>{
    const button=e.target.closest('button')
    if (!button || !active() || e.defaultPrevented) return
    const {queue,cwQueueId,queuePlan}=button.dataset
    if (queue==='back') return toggle(false)
    if (queue==='more' || queue==='refresh') return refresh(queue==='more')
    if (queue==='timeline') return timeline()
    const t=m.queueItems.get(+(cwQueueId||queuePlan))
    if (t) queuePlan ? plan(t) : show(t.id)
  },{signal})
  signal.addEventListener('abort',cancel,{once:true})
  return {toggle,hint,refresh,reset}
}
