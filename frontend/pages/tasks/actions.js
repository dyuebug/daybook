import { groupOf, manualOrder, scopeOf, viewScope, message } from './store.js'
import { updateDestination } from './views.js'

const labels = {
  complete:'完成', reopen:'取消完成', date:'修改截止日', clear:'清除截止日', priority:'修改优先级',
  move:'移动清单', archive:'归档', unarchive:'取消归档', delete:'移入回收站',
  restore:'恢复', purge:'永久删除', empty:'清空回收站', reorder:'调整顺序', undo:'撤销',
}
const kinds = {
  active:['complete','reopen','date','clear','priority','move','archive','delete'],
  archived:['unarchive'], trash:['restore','purge'],
}

export function actions(root,{store,signal,draw,toast,closeDetail,childDrafts}) {
  const m = store.model
  const find = q => root.querySelector(q)
  const bar = find('#task-batch'), operation = find('#task-operation')
  const list = find('#task-batch-list'), priority = find('#task-batch-priority'), date = find('#task-batch-date')
  // 选择时记住版本，后台刷新不得悄悄替用户接受其他窗口的修改。
  const chosen = new Map()
  let results = [], catalog, scope, busy = false

  function controls() {
    date.hidden = operation.value !== 'date'
    priority.hidden = operation.value !== 'priority'
    list.hidden = operation.value !== 'move'
    find('#task-apply').disabled = !chosen.size || busy || m.loading || !!m.error
    find('#task-apply').textContent = busy ? '处理中…' :
      ['delete','purge','archive'].includes(operation.value) ? labels[operation.value] : '应用'
  }
  operation.addEventListener('change',controls,{signal})
  function paint(filtered) {
    results = filtered
    const trash = m.view === 'trash'
    const clear = find('#task-empty')
    clear.hidden = !trash || m.selecting
    clear.disabled = busy || m.loading || !!m.error || ![...m.items.values()].some(t => t.deletedAt)
    find('#task-select').setAttribute('aria-pressed',String(!!m.selecting))
    bar.hidden = !m.selecting
    if (!m.selecting) return
    const ids = new Set(results.map(t => t.id))
    if (!busy) {
      for (const [id,version] of chosen) {
        const task = m.items.get(id)
        if (!task || task.version !== version || scopeOf(task) !== viewScope(m.view)) {
          chosen.clear()
          toast('所选任务已变化，请重新选择')
          break
        }
        if (!ids.has(id)) chosen.delete(id)
      }
    }
    if (scope !== viewScope(m.view)) {
      scope = viewScope(m.view)
      operation.replaceChildren(...kinds[scope].map(key => new Option(labels[key],key)))
    }
    if (catalog !== m.lists) {
      catalog = m.lists
      updateDestination(list,catalog,list.value)
    }
    bar.querySelector('strong').textContent = '已选 '+chosen.size+' / '+results.length
    find('#task-all').textContent = chosen.size && chosen.size === results.length ? '取消全选' : '全选结果'
    find('#task-all').disabled = busy || !results.length || m.loading || !!m.error
    controls()
  }
  function cancel() {
    chosen.clear()
    scope = undefined
    date.value = ''
    priority.selectedIndex = 0
    list.selectedIndex = 0
    m.selecting = false
  }
  function select(id) {
    if (!m.drafts || busy) return
    if (id && !matches(id)) return toast('该任务已不在当前结果中')
    const entering = !m.selecting
    if (m.selected) closeDetail()
    m.selecting = true
    if (id) {
      if (chosen.has(id)) chosen.delete(id)
      else chosen.set(id,m.items.get(id).version)
    }
    draw()
    if (entering) (find(`.tk-row[data-id="${id}"] .tk-pick-row`) || find('#task-all')).focus({preventScroll:true})
  }
  function matches(id) {
    return results.some(t => t.id === id)
  }
  function all() {
    if (chosen.size === results.length) chosen.clear()
    else for (const t of results) chosen.set(t.id,t.version)
    draw()
  }
  function children(id) {
    return [...m.items.values()].filter(t => t.parentId === id && scopeOf(t) === 'active').sort(manualOrder)
  }
  function completedPrompt(ids) {
    const parents = new Set(ids)
    const left = [...m.items.values()].filter(t => parents.has(t.parentId) && scopeOf(t) === 'active' &&
      !parents.has(t.id) && t.status !== 'done')
    return !left.length || confirm('还有 '+left.length+' 个未完成的子任务。保留其状态并完成所选任务？')
  }
  function completeFamily(id) {
    const parent = m.items.get(id)
    if (m.loading || m.error || !parent || scopeOf(parent) !== 'active' || parent.status === 'done') {
      return toast('任务列表尚未就绪或已变化，请刷新后重试')
    }
    if (childDrafts.pending(id)) return toast('请先保存或清空新增子任务的草稿')
    const pending = children(id).filter(t => t.status !== 'done')
    if (!pending.length) return toast('已没有待完成的子任务')
    return run('complete',[id,...pending.map(t => t.id)])
  }
  function feedback(text,token,ids) {
    if (!token) return toast(text)
    toast(text,async () => {
      const result = await store.batch('undo',ids,{undoToken:token})
      if (result) toast('已撤销')
    })
  }
  async function run(action,ids,options = {}) {
    if (busy) return toast('正在处理上一批任务，请稍后再试')
    if (!ids.length) return
    if (action === 'complete' && !completedPrompt(ids)) return
    if (action === 'delete' || action === 'move') {
      const targets = new Set(ids)
      for (const t of m.items.values()) {
        if (targets.has(t.parentId) && scopeOf(t) === 'active') targets.add(t.id)
      }
      const extra = targets.size - ids.length
      if (extra && !confirm('同时'+labels[action]+' '+extra+' 个关联的活动子任务？')) return
      ids = [...targets]
    }
    if (action === 'purge' || action === 'empty') {
      const description = action === 'empty' ? '清空整个回收站（包括搜索范围外）' : '永久删除选中任务'
      const draft = ids.some(id => m.missing.has(id) || childDrafts.pending(id)) ? '其中有本地未保存的草稿，永久删除也会丢弃草稿。' : ''
      if (!confirm(description+'，共 '+ids.length+' 项？'+draft+'未选中的子任务会保留并解除关联。') ||
          !confirm('最后确认：永久删除这 '+ids.length+' 项及其标签关联？此操作无法撤销。')) return
      options.confirm = true
    }
    busy = true
    try {
      const result = await store.batch(action,ids,options)
      if (!result) return
      if (result.removed?.length) childDrafts.forget(result.removed)
      if (m.selecting) cancel()
      const count = action === 'restore' ? result.items.length : ids.length
      feedback('已'+labels[action]+' · '+count+' 项', result.undoToken,ids)
    } finally {
      busy = false
      if (!signal.aborted) draw()
    }
  }
  function apply() {
    const action = operation.value, ids = [...chosen.keys()]
    if (action === 'date' && (!date.value || !date.reportValidity())) return toast('请选择有效的截止日期')
    if (action === 'clear' || action === 'date') return run('date',ids,{dueDate:action === 'clear' ? '' : date.value})
    if (action === 'move') {
      if (!list.value || list.selectedOptions[0].disabled) return toast('原清单不可用，请重新选择目标清单')
      return run(action,ids,{listId:Number(list.value)})
    }
    if (action === 'priority') return run(action,ids,{priority:Number(priority.value)})
    return run(action,ids)
  }
  function empty() {
    return run('empty',[...m.items.values()].filter(t => t.deletedAt).map(t => t.id))
  }
  function movable(id,childPanel) {
    const t = m.items.get(id)
    if (!t || scopeOf(t) !== 'active' || (!childPanel && (m.sort !== 'manual' || m.view === 'done'))) return []
    if (childPanel) return children(t.parentId)
    const key = groupOf(store.tick(t),m)
    return results.filter(r => groupOf(r,m) === key)
  }
  function neighbors(id,childPanel) {
    const group = movable(id,childPanel)
    const pos = group.findIndex(r => r.id === id)
    if (pos < 0) return
    return {up:group[pos-1]?.id,down:group[pos+1]?.id}
  }
  function move(id,target,after,childPanel) {
    if (busy || id === target) return
    // 只交换实际经过的可见排序槽，隐藏任务及其他分组的版本保持不变。
    const group = movable(id,childPanel).map(t => t.id)
    const from = group.indexOf(id), to = group.indexOf(target)
    if (from < 0 || to < 0) return
    const dest = to + Number(after) - Number(from < to)
    if (dest === from) return
    const ids = group.slice(Math.min(from,dest),Math.max(from,dest)+1)
    if (from < dest) ids.push(ids.shift())
    else ids.unshift(ids.pop())
    if (!childPanel && m.direction === 'desc') ids.reverse()
    return run('reorder',ids).catch(err => toast(message(err)))
  }
  return {paint,select,cancel,chosen,matches,all,children,completedPrompt,completeFamily,feedback,run,apply,empty,neighbors,move}
}
