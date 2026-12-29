import { esc,icon } from '../../shared/ui.js'
import { requestId } from './drafts.js'
import { message } from './store.js'
import { refreshNotices } from './notices.js'
import { pendingAdvice, rememberAdvice, rejected } from './pending.js'
import { operations,periods,horizons,options,preferences,settingsFrom,renderItems,readItem } from './ai-fields.js'

export function openAI(root,{store,signal,layer,toast,op,id,quick,refresh,preferencesOpen=false}) {
  if (signal.aborted || root.querySelector('#task-ai')) return
  const m = store.model
  const dialog = document.createElement('dialog')
  dialog.id = 'task-ai'
  dialog.setAttribute('aria-label','待办智能建议')
  const find = q=>dialog.querySelector(q)
  const all = q=>[...dialog.querySelectorAll(q)]
  const original = quick?.value || ''
  const inputs = new Map()
  const review = op==='review'
  const historyKey = 'daybook.review.'+m.instance
  const choices = review?['review']:id?['split','describe','estimate','classify','plan']:['parse','classify','plan']
  const selectedMode = review?'today':({late:'overdue',undated:'unscheduled',tomorrow:'tomorrow',week:'week'})[m.view]||'today'
  dialog.innerHTML = `<div class="ta-head"><strong>${review?'AI 效率复盘':'智能建议'}</strong><button data-do="close" aria-label="关闭建议">${icon('x')}</button></div>
    <div class="ta-body"><fieldset><div class="ta-grid">
      <label ${review?'hidden':''}>操作<select name="op">${options(Object.fromEntries(choices.map(k=>[k,operations[k]])),op)}</select></label>
      <label data-mode>${review?'复盘周期':'排期范围'}<select name="mode">${options(review?periods:horizons,selectedMode)}</select></label>
    </div>
    <div class="ta-source" hidden>
      <div class="ta-actions"><strong>选择任务</strong><span data-count></span><button data-do="pick">选前 30 项</button><button data-do="none">清空</button></div>
      <input type="search" aria-label="筛选候选任务" placeholder="搜索未完成任务">
      <div class="ta-candidates"></div>
      <small>仅处理勾选项，每批最多 30 项。锁定后不会改动排期，请保存设置。</small>
    </div>
    <label data-input ${review?'hidden':''}><span></span><textarea name="input" rows="3" maxlength="4000"></textarea></label>
    <label class="ta-inline" data-body hidden><input type="checkbox" name="description">本次允许发送所选任务描述</label>
    <div data-settings></div><small data-model></small>
    <div class="ta-actions" data-tools hidden>
      <button data-do="local" class="soft"></button><button data-do="plain">原文转普通任务</button>
      <button data-do="prepare" class="soft">AI 分析</button>
    </div>
    <section data-consent hidden></section><section data-preview hidden></section>
    <details data-history hidden><summary>本机复盘历史</summary><div></div><button data-do="clear">清除本机历史</button></details>
    </fieldset></div>
    <div class="ta-foot"><span role="status" aria-live="polite"></span><button data-do="retry" hidden>重试</button><button data-do="cancel" hidden>取消分析</button>
    <button data-do="apply" class="primary" hidden>确认应用</button></div>`
  root.append(dialog)
  const text = find('[name=input]'), source = find('.ta-source'), mode = find('[name=mode]')
  const notice = value=>{ find('[role=status]').textContent=value }
  const button = key=>find('[data-do="'+key+'"]')
  const panel = find('[data-preview]'), consent = find('[data-consent]')
  const archived = new Set(m.lists.filter(l=>l.archivedAt).map(l=>l.id))
  const candidates = [...m.items.values()].filter(t=>!t.deletedAt&&!t.archivedAt&&!t.parentId&&t.status!=='done'&&
    !archived.has(t.listId)&&(!id||t.id===id))
  let limit=80
  const picked = new Set(id?[id]:[])
  let locked = new Set(), info, ctl, writing, preview, prepared, attempt, dirty=false, settingsDirty=false
  let edited=false, stale=false
  const scope = new AbortController()
  const stop = ()=>{ scope.abort(); ctl?.abort(); dialog.remove(); layer.filterOpen(false) }
  signal.addEventListener('abort',stop,{once:true,signal:scope.signal})
  dialog.addEventListener('close',stop,{once:true})
  const fit = ()=>{
    const v = window.visualViewport
    dialog.style.setProperty('--ta-height',(v?.height||innerHeight)+'px')
    dialog.style.setProperty('--ta-top',(v?.offsetTop||0)+'px')
    if (dialog.contains(document.activeElement)) document.activeElement.scrollIntoView({block:'nearest'})
  }
  window.visualViewport?.addEventListener('resize',fit,{signal:scope.signal})
  window.addEventListener('beforeunload',e=>{
    if (writing||dirty||settingsDirty||attempt) { e.preventDefault(); e.returnValue='' }
  },{signal:scope.signal})
  dialog.addEventListener('cancel',e=>{
    e.preventDefault()
    if (ctl&&!writing) ctl.abort()
    else close()
  })
  function canLeave() {
    if (writing) return false
    if (attempt) return confirm('建议可能已经应用。放弃本次核对并自行检查任务列表？')
    return !(dirty||settingsDirty)||confirm('放弃未应用的修改并关闭？')
  }
  function close() {
    if (!canLeave()) return
    if (attempt) rememberAdvice(m.instance,null)
    dialog.close()
  }
  dialog.addEventListener('ai-leave',e=>{
    if (!canLeave()) e.preventDefault()
    else if (attempt) rememberAdvice(m.instance,null)
  })
  dialog.addEventListener('ai-back',()=>{
    close()
    if (dialog.open) layer.filterOpen(true)
  })
  function matching() {
    const q = source.querySelector('input').value.trim().toLowerCase()
    return candidates.filter(t=>t.title.toLowerCase().includes(q)&&
      (id || op!=='plan' || (mode.value==='overdue'?store.tick(t).overdue:mode.value!=='unscheduled'||(!t.startTime&&!t.dueTime))))
  }
  function showCount(total) {
    find('[data-count]').textContent='共选 '+picked.size+' 项 · 匹配 '+total+' 项'
  }
  function showCandidates() {
    if (source.hidden) return
    const list = matching()
    showCount(list.length)
    find('.ta-candidates').innerHTML=list.slice(0,limit).map(t=>`<div><label class="ta-inline"><input type="checkbox" data-ai-pick="${t.id}" ${picked.has(t.id)?'checked':''}>
      ${esc(t.title)}<small>${esc(m.names.get(t.listId))} ${esc(t.dueDate)}</small></label>
      ${op==='plan'?`<label class="ta-inline"><input type="checkbox" data-lock="${t.id}" ${locked.has(t.id)?'checked':''}>锁定</label>`:''}</div>`).join('')||'<small>没有匹配的未完成主任务</small>'
    if (list.length>limit) find('.ta-candidates').insertAdjacentHTML('beforeend','<button data-do="more">显示更多任务</button>')
  }
  function reset() {
    prepared=preview=null
    edited=stale=false
    consent.hidden=panel.hidden=button('apply').hidden=true
    consent.replaceChildren()
    panel.replaceChildren()
    button('prepare').textContent='AI 分析'
    notice('')
  }
  function dismiss() {
    prepared=null
    consent.hidden=true
    consent.replaceChildren()
    panel.hidden=!preview
    count()
  }
  function invalidate() {
    if (!edited) return reset()
    stale=true
    dismiss()
    find('[data-stale]').hidden=false
    notice('输入已变化，请重新生成。原建议保留供核对。')
  }
  const replaceOK = ()=>!edited||confirm('这将替换已编辑的建议，是否继续？')
  function sync() {
    source.hidden=review||op==='parse'
    find('[data-mode]').hidden=!review&&op!=='plan'
    find('[data-body]').hidden=source.hidden
    find('[data-input] span').textContent=op==='parse'?'任务原文 · 每行一项，可用 @清单 和 #标签':'补充要求（可选）'
    text.placeholder=op==='parse'?'明天下午3点开会，提前半小时提醒我':'例如，按可独立执行的步骤拆解'
    button('local').hidden=!['plan','review','parse'].includes(op)
    button('local').textContent=review?'查看本地统计':op==='plan'?'本地排期':'本地识别'
    button('plain').hidden=op!=='parse'
    showCandidates()
    reset()
  }
  function configure(result) {
    info=result
    settingsDirty=false
    locked=new Set(info.settings.plan.locked)
    find('[data-settings]').innerHTML=preferences(info.settings,info.local)
    if (preferencesOpen) {
      find('.ta-prefs').open = true
      find('.ta-prefs summary').scrollIntoView({block:'nearest'})
    }
    find('[data-model]').textContent=[info.notice||info.model,!info.settings.enabled?'待办 AI 已关闭，可展开设置启用':'发送前将显示具体内容'].filter(Boolean).join(' · ')
    find('[data-tools]').hidden=false
    find('[data-tools]').inert=false
    button('prepare').disabled=!info.settings.enabled||!info.model
    sync()
  }
  function input() {
    return {op,mode:review||op==='plan'?mode.value:'',text:review?'':text.value,
      ids:source.hidden?[]:[...picked],description:!source.hidden&&find('[name=description]').checked}
  }
  function render(data,params) {
    dismiss()
    // 原文转任务沿用快速添加的选择。这些字段只参与本地预览与确认写入。
    if (params.mode==='plain'&&quick?.form) {
      const {dueDate,priority,listId}=quick.form.elements
      if (!listId.value||listId.selectedOptions[0]?.disabled) return notice('原清单不可用，请重新选择所属清单')
      Object.assign(data.items[0],{dueDate:dueDate.value,priority:+priority.value,listId:+listId.value})
    }
    if (data.items.some(x=>(x.id&&x.version!==m.items.get(x.id)?.version)||
      (x.listId&&!m.lists.some(l=>l.id===x.listId&&!l.archivedAt))||x.tagIds?.some(tag=>!m.tags.has(tag)))) {
      invalidate()
      notice('任务或分类已变化，请关闭面板并刷新后再试')
      return
    }
    if (!replaceOK()) return notice('已保留原建议')
    reset()
    preview={...data,params}
    panel.hidden=false
    panel.innerHTML=`<h3>${review?'复盘事实':'核对建议'} · ${data.items.length} 条建议</h3>
      <strong data-stale hidden>输入已变化，以下为旧建议，重新生成后才能应用。</strong>
      ${review?`<p>${esc(data.facts)}</p><div class="ta-actions"><button data-do="copy">复制复盘</button><button data-do="save">保存到本浏览器</button></div>`:''}
      <small>${({review:'勾选建议可转为收集箱任务',split:'只添加勾选的子任务，按当前顺序追加',plan:'确认后将替换所选任务的起止时间及预计时长'})[op]||'请核对内容，仅应用勾选项'}</small>
      ${renderItems(data.items,op,m)}`
    button('prepare').textContent='AI 重新生成'
    panel.scrollIntoView({block:'start'})
    count()
  }
  function count() {
    const n = all('[name=accept]:checked').length
    button('apply').hidden=!n||!preview||stale||!!prepared
    button('apply').textContent=(review?'转为待办':op==='split'?'确认添加':'确认应用')+' · '+n
  }
  function reviewText() {
    return [preview.facts,...all('article').map(row=>{const x=readItem(row,preview.items);return x.title+' · '+x.reason})].join('\n')
  }
  function history() {
    try {
      const saved=JSON.parse(localStorage.getItem(historyKey)||'[]')
      return Array.isArray(saved)?saved.filter(s=>typeof s==='string').slice(0,20):[]
    } catch {return []}
  }
  function showHistory() {
    const h = history()
    find('[data-history]').hidden=!h.length
    find('[data-history] div').innerHTML=h.map(v=>'<p>'+esc(v)+'</p>').join('')
  }
  function retryPrompt(conflict=false) {
    find('fieldset').disabled=true
    button('apply').hidden=false
    button('apply').textContent='重试保存'
    notice(conflict?'请先核对任务列表，原批次可能已经应用。':'保存结果尚未确认，请原样重试核对。')
  }
  async function run(action) {
    if (ctl || (attempt && action!=='apply')) return
    if (action==='apply'&&!attempt&&(!preview||stale||prepared||settingsDirty)) return
    const retrying=!!attempt
    if (action==='settings'&&!replaceOK()) return
    const current = ctl = new AbortController()
    writing=['apply','settings'].includes(action)
    const call = data=>store.request('/ai',{...data,instance:m.instance},current.signal)
    button('cancel').hidden=writing
    button('retry').hidden=true
    button('apply').disabled=true
    button('close').disabled=!!writing
    find('fieldset').disabled=true
    notice(writing?'正在保存…':action==='generate'?'正在分析…':'正在读取…')
    try {
      if (action==='info'||action==='settings') {
        const settings=action==='settings'?settingsFrom(find('.ta-prefs'),info.settings,locked):undefined
        const res=await call({action,settings})
        if (current.signal.aborted) return
        configure(res)
        if (settings) notice('设置已保存')
        return
      }
      if (action==='apply') {
        if (!attempt) {
          const items = all('article').filter(r=>r.querySelector('[name=accept]').checked).map(r=>readItem(r,preview.items))
          attempt = {...preview.params,stamp:preview.stamp,snapshot:preview.snapshot,action,confirm:true,items,requestId:requestId()}
          rememberAdvice(m.instance,attempt)
        }
        const saved=await call(attempt)
        if (signal.aborted) return
        const applied=attempt
        attempt=null
        rememberAdvice(m.instance,null)
        dirty=false
        dialog.close()
        const title=quick||root.querySelector('#task-quick [name=title]')
        if (applied.op==='parse'&&applied.text&&title?.value===applied.text&&!title.readOnly) {
          title.value=''
          title.dispatchEvent(new Event('input',{bubbles:true}))
        }
        toast('已应用 '+saved.applied+' 项建议')
        refreshNotices()
        await refresh()
        return
      }
      const params=action==='generate'?prepared.params:input()
      if (action==='plain') params.mode='plain'
      const data=await call({...params,action:action==='plain'?'local':action,
        ...(action==='generate'?{confirm:true,stamp:prepared.stamp,consent:prepared.consent}:{})})
      if (current.signal.aborted) return
      if (action==='prepare') {
        prepared={...data,params}
        panel.hidden=button('apply').hidden=true
        consent.innerHTML=`<strong>发送给 ${esc(data.model)}</strong>
          <p>以下为本次全部业务数据，另附固定操作规则。确认后仅生成建议，不写入任务。</p>
          <pre>${esc(JSON.stringify(JSON.parse(data.data),null,2))}</pre>
          <div class="ta-actions"><button class="primary" data-do="generate">确认发送并分析</button><button data-do="dismiss">取消发送</button></div>`
        consent.hidden=false
        consent.scrollIntoView({block:'start'})
        notice('请核对发送内容')
      } else render(data,params)
    } catch(e) {
      if (signal.aborted) return
      if (attempt) {
        if (retrying || !rejected(e)) return retryPrompt(rejected(e))
        attempt=null
        rememberAdvice(m.instance,null)
      }
      if (action==='generate') dismiss()
      notice(current.signal.aborted?'已取消分析':e.name==='AbortError'?'请求超时，请重试':message(e))
      button('retry').hidden=!!info
    } finally {
      ctl=null
      writing=false
      button('cancel').hidden=true
      button('apply').disabled=button('close').disabled=false
      find('fieldset').disabled=!!attempt
    }
  }
  dialog.addEventListener('input',e=>{
    if (attempt) return
    const f=e.target,row=f.closest('article')
    if (row) {
      edited=dirty=true
      count()
      const duration=row.querySelector('[data-duration]')
      if (duration) duration.textContent=readItem(row,preview.items).estimateMinutes+' 分钟'
      if (f.name==='tag') row.querySelector('summary').textContent='标签 · '+(readItem(row,preview.items).tagIds.map(id=>m.tags.get(id)).join('、')||'无')
      return
    }
    if (f.type==='search') { limit=80; return showCandidates() }
    if (f.closest('.ta-prefs')||f.hasAttribute('data-lock')) {
      settingsDirty=true
      if (f.dataset.lock) f.checked?locked.add(+f.dataset.lock):locked.delete(+f.dataset.lock)
      invalidate()
      find('[data-tools]').inert=true
      find('.ta-prefs').open=true
      notice('请先保存设置')
      return
    }
    if (f.dataset.aiPick) {
      if (f.checked&&picked.size>=30){f.checked=false;return notice('每批最多 30 项')}
      f.checked?picked.add(+f.dataset.aiPick):picked.delete(+f.dataset.aiPick)
      showCount(matching().length)
    }
    if (f===text) dirty=true
    if (f.name==='op'||f===mode) {
      if (!replaceOK()) {
        f.value=f===mode?preview.params.mode:op
        return
      }
      inputs.set(op,text.value)
      op=find('[name=op]').value
      text.value=inputs.get(op)||''
      find('[name=description]').checked=false
      if (!id) picked.clear()
      return sync()
    }
    invalidate()
  })
  dialog.addEventListener('click',async e=>{
    const btn=e.target.closest('[data-do]')
    if (!btn) return
    const action=btn.dataset.do
    if (action==='close') return close()
    if (attempt && action!=='apply') return
    if (action==='cancel') return ctl?.abort()
    if (action==='retry') return run('info')
    if (action==='more') { limit+=80; return showCandidates() }
    if (action==='dismiss') { dismiss(); return notice('已取消发送') }
    if (action==='pick'||action==='none') {
      picked.clear()
      if (action==='pick') matching().slice(0,30).forEach(t=>picked.add(t.id))
      showCandidates()
      return invalidate()
    }
    const row=btn.closest('article')
    if (row) {
      if (action==='remove') row.remove()
      if (action==='up'&&row.previousElementSibling?.matches('article')) row.previousElementSibling.before(row)
      if (action==='down'&&row.nextElementSibling) row.nextElementSibling.after(row)
      edited=dirty=true
      return count()
    }
    if (['save','copy','clear'].includes(action)) {
      try {
        if (action==='copy') { await navigator.clipboard.writeText(reviewText()); return notice('已复制') }
        if (action==='clear') {
          if (!confirm('清除本浏览器保存的全部复盘？')) return
          localStorage.removeItem(historyKey)
        } else localStorage.setItem(historyKey,JSON.stringify([reviewText(),...history()].slice(0,20)))
        showHistory()
        notice(action==='save'?'已保存在本浏览器，最多保留 20 份':'历史已清除')
      } catch {notice('浏览器未允许此操作，请手动复制')}
      return
    }
    return run(action)
  })
  if (review) showHistory()
  text.value=original
  sync()
  dialog.showModal()
  layer.filterOpen(true)
  fit()
  attempt=pendingAdvice(m.instance)
  if (attempt) {
    // 刷新后仅显示已确认的原批次，由用户决定是否按原请求号重试。
    const summary=document.createElement('section')
    const heading=document.createElement('strong')
    heading.textContent='上次提交的建议 · '+attempt.items.length+' 项'
    summary.append(heading)
    for (const item of attempt.items) {
      const line=document.createElement('p')
      line.textContent=item.title || m.items.get(item.id)?.title || '任务 '+item.id
      summary.append(line)
    }
    const details=document.createElement('details')
    details.innerHTML='<summary>查看原始提交内容</summary><pre></pre>'
    details.querySelector('pre').textContent=JSON.stringify(attempt.items,null,2)
    summary.append(details)
    find('fieldset').replaceChildren(summary)
    return retryPrompt()
  }
  run('info')
}
