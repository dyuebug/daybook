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
function listRow(record) {
  const detail = s.page === 'water'
    ? btn('detail:' + record.id, icon('panel-right', 17), 'plain', '查看饮水详情')
    : ''
  return row(record, false, detail)
}

export function list(more) {
  const k = s.page
  const health = ['water','weight','sport','med'].includes(k)
  return `<section class="listing" aria-label="${k === 'search' ? '搜索结果' : label(k) + '记录'}"><div class="section-title"><h2>${k === 'search' ? '“' + esc(s.q) + '”' : k === 'habit' ? cn(s.today) : (s.rows.length ? '本页 ' + s.rows.length + ' 条' : '全部记录')}</h2>
 ${k === 'search' ? btn('search', icon('search') + '重新搜索', 'line') : create(k, '新增' + label(k))}</div>
 ${health?'<a class="hp-legacy" href="#health/'+k+'">'+icon('chart-no-axes-combined',17)+'查看健康趋势与目标'+icon('chevron-right',15)+'</a>':''}
 ${s.rows.map(listRow).join('') || empty(k, k === 'search' ? '没有匹配的记录' : '还没有' + label(k) + '记录')}
 ${pager(more)}</section>`
}
