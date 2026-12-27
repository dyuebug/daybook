import { esc, icon } from '../../shared/ui.js'
import { message } from './store.js'
import { predicate } from './query.js'

function fields(m,c) {
  const flags = [['1','是'],['0','否']]
  function select(key,label,choices) {
    const value = c[key] || ''
    if (value && !choices.some(([id]) => String(id) === value)) choices = [...choices,[value,'已失效，请重新选择']]
    return '<label>'+label+'<select name="'+key+'"><option value="">不限</option>'+
      choices.map(([id,text]) => '<option value="'+esc(id)+'"'+(value === String(id) ? ' selected':'')+'>'+esc(text)+'</option>').join('')+'</select></label>'
  }
  const date = (key,label) => '<label>'+label+'<input name="'+key+'" type="date" min="1900-01-01" max="9998-12-31" value="'+esc(c[key])+'"></label>'
  return '<label class="tq-wide">关键词<input name="q" maxlength="120" placeholder="标题、描述、标签或清单" value="'+esc(c.q)+'"></label>'+
    select('listId','所属清单',m.lists.map(l => [l.id,l.name+(l.archivedAt ? '（已归档）':'')]))+
    select('tagId','标签',m.tagList.map(t => [t.id,t.name]))+
    select('priority','优先级',[[3,'高'],[2,'中'],[1,'低'],[0,'无']])+
    select('status','状态',[['todo','待处理'],['doing','进行中'],['done','已完成']])+
    select('overdue','已逾期',flags)+select('dated','有日期',flags)+
    select('children','包含活动子任务',flags)+select('includeDone','包含已完成',flags)+
    date('startFrom','开始日期从')+date('startTo','开始日期至')+date('dueFrom','截止日期从')+date('dueTo','截止日期至')
}

export function createFilters(root,{store,signal,switchView,toast,layer}) {
  const m = store.model
  const dialog = document.createElement('dialog')
  dialog.id = 'task-filter-dialog'
  dialog.setAttribute('aria-labelledby','tq-heading')
  root.append(dialog)
  let id, revision, busy = false, previous
  const form = document.createElement('form')
  dialog.append(form)
  function fit() {
    if (!dialog.open) return
    const vv = window.visualViewport
    const height = Math.max(72,(vv?.height || innerHeight)-16)
    dialog.style.setProperty('--tq-height',height+'px')
    dialog.toggleAttribute('data-short',height<280)
    dialog.style.top = (vv?.offsetTop || 0)+'px'
    dialog.style.bottom = Math.max(0,innerHeight-(vv?.height || innerHeight)-(vv?.offsetTop || 0))+'px'
    if (form.contains(document.activeElement)) document.activeElement.scrollIntoView({block:'nearest'})
  }
  window.visualViewport?.addEventListener('resize',fit,{signal})
  window.visualViewport?.addEventListener('scroll',fit,{signal})
  function open(key) {
    if (!m.drafts || dialog.open || busy) return
    const saved = m.filters.find(f => f.id === key)
    id = saved?.id || 0
    revision = m.catalogRevision
    const criteria = saved?.criteria || (m.searching ? {q:root.querySelector('#task-keyword').value.trim(),includeDone:m.includeDone?'1':'0'} :
      m.view === 'advanced' ? m.criteria : {})
    previous = document.activeElement
    form.innerHTML = '<header><h2 id="tq-heading">'+(id?'修改筛选器':'高级筛选')+'</h2>'+
      '<button class="tk-icon" type="button" data-close aria-label="关闭筛选">'+icon('x')+'</button></header>'+
      '<div class="tq-fields">'+fields(m,criteria)+
      '<label class="tq-wide">筛选器名称<input name="filterName" maxlength="120" value="'+esc(saved?.name)+'" placeholder="保存到导航时填写"></label></div>'+
      '<output role="status"></output><footer><button type="button" data-reset>重置</button>'+
      '<button value="save">'+(id?'保存修改':'保存筛选器')+'</button><button class="primary" value="apply">应用</button></footer>'
    dialog.showModal()
    layer.filterOpen(true)
    fit()
    preview()
  }
  function criteria() {
    const data = new FormData(form)
    data.delete('filterName')
    return Object.fromEntries([...data].map(([k,v]) => [k,v.trim()]).filter(([,v]) => v))
  }
  function preview() {
    const c = criteria()
    const status = form.querySelector('output')
    status.dataset.error = ''
    for (const key of ['start','due']) {
      if (c[key+'From'] && c[key+'To'] && c[key+'From'] > c[key+'To']) {
        status.textContent = '日期范围的起点不能晚于终点'
        return false
      }
    }
    if (c.status === 'done' && c.includeDone === '0') {
      status.textContent = '选择已完成状态时请允许包含已完成'
      return false
    }
    const test = predicate(c,m)
    let count = 0
    for (const t of m.items.values()) if (!t.deletedAt && !t.archivedAt && test(store.tick(t))) count++
    delete status.dataset.error
    status.textContent = '全部任务中匹配 '+count+' 项'
    return true
  }
  let timer
  form.addEventListener('keydown',e => {
    if (e.key !== 'Enter') return
    if (e.isComposing || e.keyCode === 229 || e.repeat) return e.preventDefault()
    // 默认提交按钮是“保存”，在关键词框回车仅预览当前结果，避免改写已保存的筛选器。
    if (e.target.name === 'q') {
      e.preventDefault()
      form.querySelector('[value=apply]').click()
    }
  })
  form.addEventListener('input',() => {
    clearTimeout(timer)
    timer = setTimeout(preview,150)
  })
  form.addEventListener('click',e => {
    if (e.target.closest('[data-close]') && !busy) dialog.close()
    if (e.target.closest('[data-reset]')) {
      clearTimeout(timer)
      for (const el of form.querySelectorAll('input:not([name=filterName]),select')) el.value = ''
      preview()
    }
  })
  form.addEventListener('submit',async e => {
    e.preventDefault()
    clearTimeout(timer)
    if (busy || !preview()) return
    const c = criteria()
    if (e.submitter?.value === 'save') {
      const name = form.elements.filterName.value.trim()
      if (!name) {
        form.querySelector('output').dataset.error = ''
        form.querySelector('output').textContent = '请填写筛选器名称'
        return form.elements.filterName.focus()
      }
      busy = form.inert = true
      try {
        const out = await store.manage({kind:'filter',action:id?'update':'create',...(id ? {id}:{}),name,criteria:c,revision})
        if (signal.aborted) return
        dialog.close()
        switchView('filter:'+out.id)
        toast('已保存筛选器')
      } catch (err) {
        form.querySelector('output').dataset.error = ''
        form.querySelector('output').textContent = message(err)
      } finally { busy = form.inert = false }
      return
    }
    dialog.close()
    m.criteria = c
    switchView('advanced')
  })
  dialog.addEventListener('cancel',e => { if (busy) e.preventDefault() })
  dialog.addEventListener('close',() => {
    clearTimeout(timer)
    // 系统返回可能绕过 cancel 事件直接关闭弹层。未收到保存回执前保留原表单。
    if (busy && !signal.aborted && location.hash === '#task') {
      dialog.showModal()
      layer.filterOpen(true)
      fit()
      return
    }
    layer.filterOpen(false)
    if (previous?.isConnected) previous.focus({preventScroll:true})
  })
  signal.addEventListener('abort',() => dialog.close())
  return {open}
}
