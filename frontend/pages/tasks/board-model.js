import { manualOrder } from './store.js'
import { quadrant, quadrantNames } from './matrix.js'

const status = [['todo','待处理'],['doing','进行中'],['done','已完成']]
const priority = [['3','高优先级'],['2','中优先级'],['1','低优先级'],['0','无优先级']]

// 各模式只保存 ID 顺序。列成员始终从当前任务属性计算。
export function columnsFor(mode,tasks,layout,model,listId) {
  const definitions = {
    status,priority,matrix:Object.entries(quadrantNames),
    section:[['0','未分组'],...model.sections.filter(s=>s.listId===listId).map(s=>[String(s.id),s.name])],
  }
  const columns = definitions[mode].map(([key,label])=>({key,label,tasks:[]}))
  const byKey = new Map(columns.map(c=>[c.key,c]))
  const ranks = new Map((layout.orders[mode] || []).map((id,i)=>[id,i]))
  const rank = t => ranks.get(t.id) ?? ranks.size
  for (const task of tasks) {
    if (task.deletedAt || task.archivedAt || (mode==='section' && task.listId!==listId)) continue
    const key = mode==='matrix' ? quadrant(task,layout.rules,model.today) :
      mode==='section' ? String(task.sectionId || 0) : String(task[mode])
    byKey.get(key)?.tasks.push(task)
  }
  for (const column of columns) column.tasks.sort((a,b)=>rank(a)-rank(b) || manualOrder(a,b))
  return columns
}

export function reordered(tasks,id,target,after) {
  const from = tasks.findIndex(t=>t.id===id)
  const to = tasks.findIndex(t=>t.id===target)
  if (from < 0 || to < 0 || from===to) return
  const index = to+Number(after)-Number(from<to)
  if (from===index) return
  const items = tasks.map(({id,version})=>({id,version}))
  items.splice(index,0,...items.splice(from,1))
  return items
}

export function columnPatch(mode,key) {
  switch (mode) {
    case 'section': return {sectionId:+key}
    case 'status': return {status:key}
    case 'priority': return {priority:+key}
  }
}
