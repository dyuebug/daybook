import { add } from '../../shared/dates.js'
import { esc } from '../../shared/ui.js'

export const sortNames = {created:'创建时间',updated:'更新时间',due:'截止日期',priority:'优先级',title:'任务名称',manual:'手动顺序'}
const intersects = (t,from,to) => (t.startDate || t.dueDate) <= to && (t.dueDate || t.startDate) >= from
const yes = (condition,value) => !condition || (condition === '1') === !!value
const between = (date,lo,hi) => (!lo && !hi) || (!!date && (!lo || date >= lo) && (!hi || date <= hi))
// 与 Go 单码点小写一致，避免 İ 展开影响高亮偏移，以及词尾 Σ 依上下文转为 ς。
const searchText = text => text.replaceAll('İ','i').replaceAll('Σ','σ').toLowerCase()

// 与 GET /api/tasks 共用条件语义，工作区已加载的数据无需每次输入都重新分页。
export function predicate(c,m) {
  const q = searchText(c.q?.trim() || '')
  const contains = text => text && searchText(text).includes(q)
  return t => (!c.listId || t.listId === +c.listId) &&
    (!c.tagId || t.tagIds?.includes(+c.tagId)) &&
    (!c.priority || t.priority === +c.priority) && (!c.status || t.status === c.status) &&
    (c.includeDone !== '0' || t.status !== 'done') &&
    yes(c.overdue,t.overdue) && yes(c.dated,t.startDate || t.dueDate) && yes(c.children,t.childCount) &&
    between(t.startDate,c.startFrom,c.startTo) && between(t.dueDate,c.dueFrom,c.dueTo) &&
    (!q || contains(t.title) || contains(t.body) || contains(m.names.get(t.listId)) ||
      t.tagIds?.some(id => contains(m.tags.get(id))))
}

export function views(m) {
  const today = m.today, tomorrow = add(today,1), last = add(today,6)
  return [
    ['inbox','收集箱','folder',t => t.listId === 1],
    ['today','今天','sun',t => t.overdue || intersects(t,today,today)],
    ['tomorrow','明天','sunrise',t => intersects(t,tomorrow,tomorrow)],
    ['week','最近 7 天','calendar-days',t => intersects(t,today,last)],
    ['all','全部任务','list-checks',() => true],
    ['late','已逾期','clock-3',t => t.overdue],
    ['high','高优先级','flag',t => t.priority === 3 && t.status !== 'done'],
    ['undated','无日期','calendar',t => !t.startDate && !t.dueDate],
    ['calendar','任务日历','calendar-days',() => false],
    ['advanced','筛选结果','search',() => true],
    ...m.lists.filter(l => l.id !== 1 && !l.archivedAt).map(l => ['list:'+l.id,l.name,l.icon,t => t.listId === l.id]),
    ...m.tagList.map(tag => ['tag:'+tag.id,tag.name,'tag',t => t.tagIds?.includes(tag.id)]),
    ...m.filters.map(f => ['filter:'+f.id,f.name,'search',predicate(f.criteria,m)]),
    ['done','已完成','circle-check',t => t.status === 'done'],
    ['archived','已归档','library',t => !!t.archivedAt && !t.deletedAt],
    ['trash','回收站','trash-2',t => !!t.deletedAt],
  ]
}

export function countsFor(tasks,m) {
  const counts = new Map([['archived',m.archivedCount],['trash',m.trashCount]])
  const inc = key => counts.set(key,(counts.get(key) || 0)+1)
  const smart = m.views.filter(([key]) => !key.includes(':') && !['advanced','archived','trash','done'].includes(key))
  const saved = m.views.filter(([key]) => key.startsWith('filter:'))
  for (const t of tasks) {
    for (const [key,,,match] of saved) if (match(t)) inc(key)
    if (t.status === 'done') { inc('done'); continue }
    for (const [key,,,match] of smart) if (match(t)) inc(key)
    inc('list:'+t.listId)
    for (const id of t.tagIds || []) inc('tag:'+id)
  }
  return counts
}

// 与 SQLite daybook_task_title 一致，连续 ASCII 数字按有效位数比较，平局交给任务 ID。
const digit = point => point >= 48 && point <= 57
function compareTitles(a,b) {
  let i = 0, j = 0
  while (i < a.length && j < b.length) {
    const x = a.codePointAt(i), y = b.codePointAt(j)
    if (digit(x) && digit(y)) {
      const startA = i, startB = j
      while (digit(a.charCodeAt(i))) i++
      while (digit(b.charCodeAt(j))) j++
      const left = a.slice(startA,i).replace(/^0+/,'')
      const right = b.slice(startB,j).replace(/^0+/,'')
      if (left.length !== right.length) return left.length-right.length
      if (left !== right) return left < right ? -1 : 1
      continue
    }
    if (x !== y) return x-y
    i += x > 0xffff ? 2 : 1
    j += y > 0xffff ? 2 : 1
  }
  return (a.length-i)-(b.length-j)
}

function compareNullable(a,b,sign) {
  const missing = value => value == null || value === ''
  if (missing(a) || missing(b)) return Number(missing(a))-Number(missing(b))
  return (a > b ? 1 : a < b ? -1 : 0)*sign
}
export function ordering(m) {
  const sign = m.direction === 'desc' ? -1 : 1
  const titles = m.sort === 'title' ? new Map() : null
  function lower(title) {
    if (!titles.has(title)) titles.set(title,searchText(title))
    return titles.get(title)
  }
  return (a,b) => {
    if (m.view === 'done') return compareNullable(a.completedAt,b.completedAt,-1) || b.id-a.id
    let n
    switch (m.sort) {
      case 'manual': n = (a.sortOrder-b.sortOrder)*sign; break
      case 'due': n = compareNullable(a.dueDate,b.dueDate,sign) || compareNullable(a.dueTime,b.dueTime,sign); break
      case 'created': n = compareNullable(a.createdAt,b.createdAt,sign); break
      case 'updated': n = (a.updatedAt-b.updatedAt)*sign; break
      case 'priority': n = (a.priority-b.priority)*sign; break
      case 'title': n = compareTitles(lower(a.title),lower(b.title))*sign; break
    }
    return n || (a.id-b.id)*sign
  }
}

function completionDay(m) {
  // Local 指后端本地时区，优先使用服务端返回的自然日。
  let fmt
  try { fmt = new Intl.DateTimeFormat('sv-SE',{timeZone:m.zone === 'Local' ? undefined : m.zone}) }
  catch { /* 浏览器不认识服务端时区时，仅依赖服务端的完成日期。 */ }
  return t => t.completedDate || (t.completedAt == null || !fmt ? '' : fmt.format(t.completedAt*1000))
}

export function dateBucket(m,t) {
  if (m.view === 'week') return (t.startDate || t.dueDate) < m.today ? m.today : t.startDate || t.dueDate
  if (m.view === 'today') return t.overdue ? 'late' : 'today'
  return ''
}

// 先按完整结果分桶，再限制渲染行数，跨天任务只归入第一个相交日。
export function groupsFor(m,tasks) {
  const buckets = new Map()
  function group(key,name,sectionId) {
    buckets.set(key,{key,name,sectionId,items:[]})
  }
  let keyOf
  if (m.view === 'week') {
    for (let i=0;i<7;i++) {
      const date = add(m.today,i)
      group(date,(i===0 ? '今天 · ' : i===1 ? '明天 · ' : '')+date)
    }
    keyOf = t => dateBucket(m,t)
  } else if (m.view === 'today') {
    group('late','已逾期')
    group('today','今天')
    keyOf = t => dateBucket(m,t)
  } else if (m.view === 'done') {
    keyOf = completionDay(m)
  } else {
    const listId = m.view === 'inbox' ? 1 : m.view.startsWith('list:') ? +m.view.slice(5) : 0
    const sections = m.sections.filter(s => s.listId === listId)
    if (!sections.length) return null
    group(0,'未分组',0)
    for (const s of sections) group(s.id,s.name,s.id)
    keyOf = t => t.sectionId || 0
  }
  for (const task of tasks) {
    const key = keyOf(task)
    if (!buckets.has(key)) group(key,key || '完成时间未知')
    buckets.get(key).items.push(task)
  }
  return [...buckets.values()].filter(g => g.items.length || g.sectionId != null)
}

// 只在原始文本上找匹配，分别转义每段，避免把搜索词当成 HTML 或正则表达式。
export function highlight(text,keyword,summary = false) {
  const source = String(text || '')
  const q = searchText(keyword?.trim() || '')
  if (!summary && !q) return esc(source)
  const lower = q ? searchText(source) : ''
  let start = summary ? Math.max(0,lower.indexOf(q)-26) : 0
  let end = summary ? Math.min(source.length,start+Math.max(100,q.length+26)) : source.length
  // 摘要的任意一端都不能把 UTF-16 代理对切开。
  if (start && source.codePointAt(start-1)>0xffff) start--
  if (end && source.codePointAt(end-1)>0xffff) end++
  if (!q) return esc(source.slice(0,end))
  let pos = start, html = start ? '…' : ''
  while (pos < end) {
    const i = lower.indexOf(q,pos)
    if (i < 0 || i >= end) break
    html += esc(source.slice(pos,i))+'<mark>'+esc(source.slice(i,i+q.length))+'</mark>'
    pos = i+q.length
  }
  return html+esc(source.slice(pos,end))
}
