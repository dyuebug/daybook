import { add } from '../../shared/dates.js'

export const quadrantNames = {
  1:'重要且紧急',2:'重要不紧急',3:'不重要但紧急',4:'不重要不紧急',
}

const important = target => target === '1' || target === '2'
const urgent = target => target === '1' || target === '3'

// 使用个人时区的自然日。只看截止端点，避免移动后沿用旧任务的 overdue 标记。
function isUrgent(t,rules,today) {
  if (!t.dueDate) return false
  if (t.dueDate < today) return t.status !== 'done'
  return t.dueDate <= (rules.urgentDays === 1 ? today : add(today,rules.urgentDays-1))
}

export function quadrant(t,rules,today) {
  if (t.archivedAt || t.deletedAt || (!rules.includeDone && t.status === 'done')) return null
  if (!rules.includeUndated && !t.startDate && !t.dueDate) return null
  if (rules.listId && t.listId !== rules.listId) return null
  if (rules.tagId && !t.tagIds?.includes(rules.tagId)) return null
  return rules.important.includes(t.priority)
    ? (isUrgent(t,rules,today) ? '1' : '2')
    : (isUrgent(t,rules,today) ? '3' : '4')
}

// 只生成供用户确认的建议。保留原来的时刻及所有已满足目标象限的字段。
export function suggest(t,target,rules,today) {
  const choices = important(target) ? [2,3,1,0] : [0,1,2,3]
  const allowed = p => rules.important.includes(p) === important(target)
  const priority = allowed(t.priority ?? 0) ? t.priority ?? 0 : choices.find(allowed)
  if (priority === undefined) return null
  let dueDate = t.dueDate || ''
  const boundary = add(today,rules.urgentDays)
  if (urgent(target) && !isUrgent(t,rules,today)) {
    dueDate = t.startDate > today && t.startDate < boundary ? t.startDate : today
  }
  if (!urgent(target) && (isUrgent(t,rules,today) || (!rules.includeUndated && !dueDate && !t.startDate))) {
    dueDate = t.startDate > boundary ? t.startDate : boundary
  }
  return {priority,dueDate}
}

export function movePatch(task,fields) {
  const patch = Object.fromEntries(Object.entries(fields).filter(([k,v]) => (task[k] ?? '') !== v))
  if (!Object.keys(patch).length) return null
  const updated = {...task,...patch}
  if (task.remind && !(updated.dueDate ? updated.dueTime : updated.startTime)) patch.remind = false
  if (task.repeating) patch.repeatScope = 'one'
  return patch
}
