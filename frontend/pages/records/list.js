import { label, s } from '../../shared/state.js'
import { cn } from '../../shared/dates.js'
import { btn, empty, esc, icon, pager } from '../../shared/ui.js'
import { row } from '../../shared/record-row.js'
import { dialog, field } from '../../shared/forms.js'

export const search = () =>
  dialog(
    '搜索全部记录',
    field('q', '标题、备注或标签', s.q, 'search', 'required autofocus maxlength="100"'),
    'find',
    '搜索',
  )
const create = (k, text) => btn('new:' + k, icon('plus', 16) + text, 'soft')
export function list(more) {
  const k = s.page
  return `<section class="listing"><div class="section-title"><h2>${k === 'search' ? '“' + esc(s.q) + '”' : k === 'habit' ? cn(s.today) : '全部' + label(k)}</h2>
 ${k === 'search' ? btn('search', icon('search') + '重新搜索', 'line') : create(k, '新增' + label(k))}</div>
 ${s.rows.map((r) => row(r)).join('') || empty(k, k === 'search' ? '没有匹配的记录' : '还没有' + label(k) + '记录', k === 'search' ? '' : create(k, '添加第一条'))}
 ${pager(more)}</section>`
}
