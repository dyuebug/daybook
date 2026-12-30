import { esc, icon } from '../../shared/ui.js'
import { requestId } from './drafts.js'
import { listsHTML } from './views.js'
import { message } from './store.js'

const status = {todo:'待处理', doing:'进行中', done:'已完成', unavailable:'已归档或删除'}
const success = {add:'已添加依赖', remove:'已解除依赖', copyTree:'已复制任务及子任务', saveTask:'已保存任务模板', saveList:'已保存清单模板', apply:'已套用模板', delete:'已删除模板'}
const date = (label,day) => `<label>${label}<input name="baseDate" type="date" required min="1900-01-01" max="9998-12-31" value="${esc(day)}"></label>`
const name = (label,text) => `<label>${label}<input name="name" required maxlength="120" value="${esc(text)}"></label>`

function relationsHTML(t,data,model) {
  const linked = new Set(data.items.map(p => p.id))
  const candidates = [...model.items.values()].filter(x=>x.id!==t.id && !linked.has(x.id) && !x.deletedAt && !x.archivedAt)
  const peers = (direction,label) => {
    const items = data.items.filter(x=>x.direction===direction)
    return `<h3>${label} · ${items.length}</h3>`+items.map(p=>`<div class="tr-peer">
      <span>#${p.id} ${esc(p.title)} · ${status[p.status]}</span>
      <button data-remove="${p.id}" aria-label="解除与任务 ${p.id} 的依赖">解除</button></div>`).join('')
  }
  return `<p>${esc(t.title)} · ${data.waiting ? data.waiting+' 项前置未完成或不可用' : '无未完成前置'}</p>
    ${peers('before','前置任务')}${peers('after','后置任务')}
    ${candidates.length ? `<form data-kind="add">
      <label>关联方向<select name="direction"><option value="before">本任务等待对方完成</option><option value="after">对方等待本任务完成</option></select></label>
      <label>关联任务<select name="peerId" required><option value="">请选择任务</option>
        ${candidates.map(x=>`<option value="${x.id}">#${x.id} ${esc(x.title)} · ${status[x.status]}</option>`).join('')}</select></label>
      <button class="primary">添加依赖</button></form>` : '<p>没有其他可关联的任务。</p>'}
    <p>阻塞仅作提示。前置完成后自动解除阻塞，归档或删除的前置可手动解除。</p>`
}

const templateLabel = item => '#'+item.id+' · '+item.name

function templatesHTML(t,data,model) {
  const list = listsHTML(model.lists)
  const entries = data.items.map(x=>`<option value="${x.id}">${x.kind==='list'?'清单':'任务'} · ${esc(templateLabel(x))}（${x.count} 项）</option>`)
  return `${t ? `<form data-kind="saveTask">
    ${name('任务模板名称',t.title)}${date('原基准日',t.startDate || t.dueDate || model.today)}
    <button class="primary">保存任务及子任务为模板</button>
    <button type="button" data-copy>直接复制结构到原清单</button></form>` : ''}
    <details><summary>保存清单模板</summary>
      <form data-kind="saveList"><label>来源清单<select name="sourceId">${list}</select></label>
      ${name('清单模板名称','')}${date('原基准日',model.today)}
      <p>包含分区和清单内可见任务，含已完成项，最多 500 项。</p>
      <button class="primary">保存清单模板</button></form></details>
    ${entries.length ? `<form data-kind="apply">
      <label>已保存模板<select name="templateId" aria-describedby="tr-reference">${entries.join('')}</select></label>
      <p data-reference id="tr-reference"></p>
      <label>目标清单<select name="listId">${list}${t && !t.parentId?'<option value="child">作为当前任务的子任务</option>':''}</select></label>
      ${name('新清单名称','')}${date('新基准日',model.today)}
      <button class="primary">套用模板</button>
      <button type="button" data-delete>删除所选模板</button></form>` : '<p>尚无模板。可在任务详情保存任务及子任务，也可以在这里保存清单。</p>'}
    <p>套用时按新旧基准日之差平移日期，保留描述、标签、优先级和估时。均创建为待处理，不复制提醒、重复、依赖、执行和专注记录。</p>`
}

export function createRelations(panel,{selected,signal,store,layer,toast}) {
  const root = panel.closest('#tasks')
  const dialog = document.createElement('dialog')
  dialog.id = 'task-structure'
  dialog.setAttribute('aria-labelledby','task-structure-title')
  root.append(dialog)
  const model = store.model
  const find = q=>dialog.querySelector(q)
  const output = (text,kind='error')=>{
    const el = find('output')
    el.dataset.kind = kind
    el.textContent = text
  }
  const read = path=>store.request(path+'?instance='+encodeURIComponent(model.instance))
  let paintKey, owner, data, path, busy = false, dirty = false, pending, generation = 0
  function paint(t,reset) {
    const button = panel.querySelector('#task-relations')
    const key = [model.instance,t.id,t.version,store.revision()].join('/')
    if (!reset && key===paintKey) return
    paintKey = key
    read('/'+t.id+'/relations').then(result=>{
      if (signal.aborted || key!==paintKey || !button.isConnected || result.instance!==model.instance) return
      button.dataset.blocked = String(result.blocked)
      button.querySelector('span').textContent = result.waiting ?
        (result.blocked ? '阻塞 · ' : '')+result.waiting+' 项前置未完成' : result.items.length ? '已关联 '+result.items.length+' 项' : '添加前置或后置'
    }).catch(()=>{
      if (key===paintKey && button.isConnected) button.querySelector('span').textContent = '读取失败，点击重试'
    })
  }
  function adjustTemplate() {
    const form = find('[data-kind=apply]')
    if (!form) return
    const fields = form.elements
    const entry = data.items.find(x=>x.id===+fields.templateId.value)
    const isList = entry.kind==='list'
    const child = fields.listId.querySelector('[value=child]')
    if (child) {
      child.hidden = child.disabled = isList || entry.count!==1
      if (child.disabled && child.selected) fields.listId.selectedIndex = 0
    }
    for (const input of [fields.listId,fields.namedItem('name')]) {
      input.closest('label').hidden = input.disabled = input===fields.listId ? isList : !isList
    }
    const target = fields.namedItem('name')
    if (!target.dataset.edited) target.value = entry.name
    find('[data-reference]').textContent = templateLabel(entry)+' · 原基准日 '+entry.baseDate+' · 将创建 '+entry.count+' 项待办'
  }
  async function open(button) {
    if (dialog.open || busy || !model.drafts || store.busy()) return toast('正在加载或保存，请稍后再试')
    owner = button.id==='task-template-library' ? null : selected()
    dirty = false
    const relation = button.id==='task-relations'
    path = relation ? '/'+owner.id+'/relations' : '/templates'
    dialog.innerHTML = `<header><h2 id="task-structure-title">${relation?'任务依赖':'任务与清单模板'}</h2>
      <button data-dismiss aria-label="关闭">${icon('x',18)}</button></header>
      <div data-body></div>
      <footer><output role="status"></output><button data-reload hidden>重新读取</button>
      <button data-retry hidden>重试原请求</button></footer>`
    dialog.showModal()
    layer.filterOpen(true)
    await load()
  }
  async function load() {
    const token = ++generation
    const relation = path!=='/templates'
    find('[data-reload]').hidden = true
    output('读取中…','progress')
    try {
      if (model.drafts.pending()) await model.drafts.flushAll()
      if (signal.aborted || token!==generation || !dialog.open) return
      if (owner) owner = model.items.get(owner.id)
      const result = await read(path)
      if (signal.aborted || token!==generation || !dialog.open) return
      if (model.instance!==result.instance || (relation && result.version!==owner?.version)) {
        await store.refresh()
        if (token===generation) output('任务已变化，请重新打开。')
        return
      }
      data = result
      find('[data-body]').innerHTML = relation ? relationsHTML(owner,data,model) : templatesHTML(owner,data,model)
      if (!relation) {
        const listId = owner?.listId || (model.view.startsWith('list:') && Number(model.view.split(':')[1]))
        for (const select of dialog.querySelectorAll('select[name=sourceId],select[name=listId]')) {
          if ([...select.options].some(o=>+o.value===listId)) select.value = listId
        }
        adjustTemplate()
      }
      output('')
    } catch (e) {
      if (token!==generation || !dialog.open || signal.aborted) return
      output(message(e))
      if (e.message!=='PAIR') find('[data-reload]').hidden = false
    }
  }
  async function submit(body) {
    if (busy || !dialog.open) return
    pending ||= {...body,requestId:requestId(),instance:model.instance}
    busy = true
    find('[data-body]').inert = true
    find('[data-retry]').hidden = true
    output('正在保存…','progress')
    let saved = false
    try {
      const result = await store.request(path,pending)
      if (!result?.id || !result.version) throw Error('无效回执')
      saved = true
    } catch (e) {
      if (signal.aborted) return
      if (e.message==='PAIR' || e.status && e.status<500 && e.status!==408) {
        pending = null
        find('[data-body]').inert = false
        output(message(e))
        if (e.status===409) await store.refresh()
      } else {
        output('保存结果未知，请重试原请求。','warning')
        find('[data-retry]').hidden = false
        find('[data-retry]').focus()
      }
    } finally {
      busy = false
    }
    if (!saved || signal.aborted) return
    const text = success[pending.action]
    pending = null
    dialog.close()
    await store.afterAdvice()
    if (!signal.aborted) toast(text+(model.error?'，刷新失败，请重新加载':''))
  }
  root.addEventListener('click',e=>{
    const btn = e.target.closest('#task-relations,#task-templates,#task-template-library')
    if (btn) open(btn)
  },{signal})
  dialog.addEventListener('submit',e=>{
    e.preventDefault()
    if (pending || busy) return
    const form = e.target
    const body = {action:form.dataset.kind,...Object.fromEntries(new FormData(form))}
    if (body.listId==='child') {
      delete body.listId
      Object.assign(body,{parentId:owner.id,version:owner.version})
    }
    for (const k of ['peerId','templateId','sourceId','listId']) if (k in body) body[k] = +body[k]
    if (body.action==='saveTask') Object.assign(body,{sourceId:owner.id,version:owner.version})
    if (body.action==='add') Object.assign(body,{version:data.version,peerVersion:model.items.get(body.peerId)?.version})
    if (body.action==='apply') {
      const item = data.items.find(x=>x.id===body.templateId)
      if ((item.kind==='list' || item.count>1) && !confirm('套用“'+templateLabel(item)+'”并创建 '+item.count+' 项待办？')) return
    }
    submit(body)
  },{signal})
  dialog.addEventListener('input',e=>{
    if (e.target.matches('input')) dirty = true
    if (e.target.matches('[data-kind=apply] input[name=name]')) e.target.dataset.edited = 'true'
  },{signal})
  dialog.addEventListener('change',e=>{ if (e.target.name==='templateId') adjustTemplate() },{signal})
  dialog.addEventListener('click',e=>{
    const b = e.target.closest('button')
    if (!b || busy) return
    if (b.hasAttribute('data-dismiss')) return dismiss()
    if (b.hasAttribute('data-reload')) {
      find('[data-dismiss]').focus()
      return load()
    }
    if (b.hasAttribute('data-retry')) return submit()
    if (pending) return
    if (b.hasAttribute('data-copy')) submit({action:'copyTree',sourceId:owner.id,version:owner.version,listId:owner.listId,baseDate:model.today})
    if (b.hasAttribute('data-delete')) {
      const item = data.items.find(x=>x.id===+find('[name=templateId]').value)
      if (confirm('删除模板“'+templateLabel(item)+'”？已创建的任务将保留。')) submit({action:'delete',templateId:item.id})
    }
    if (b.dataset.remove) {
      const peer = data.items.find(x=>x.id===+b.dataset.remove)
      submit({action:'remove',peerId:peer.id,peerVersion:peer.version,version:data.version,direction:peer.direction})
    }
  },{signal})
  function dismiss() {
    if (busy) return
    if (pending || dirty) {
      if (!confirm(pending?'保存结果尚未确认，仍要退出并稍后核对？':'放弃尚未保存的模板输入？')) return
    }
    dialog.close()
  }
  window.addEventListener('beforeunload',e=>{
    if (!dialog.open || !(busy || pending || dirty)) return
    e.preventDefault()
    e.returnValue=true
  },{signal})
  dialog.addEventListener('cancel',e=>{ e.preventDefault(); dismiss() },{signal})
  dialog.addEventListener('close',()=>{
    generation++
    if (!busy) pending = null
    layer.filterOpen(false)
  },{signal})
  signal.addEventListener('abort',()=>dialog.remove(),{once:true})
  return {paint}
}
