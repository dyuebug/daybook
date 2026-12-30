import { api, knowledgeScope } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { esc } from '../../shared/ui.js'
import { displayDate } from '../../shared/preferences.js'
import { routeFor } from '../calendar/range.js'
import { repeatText, types } from '../countdown/cards.js'
import { openLinkedTask } from '../tasks/notices.js'
import { linkSources, checkLinkResult } from '../links/entries.js'

const missing = '原件已删除、被隐藏或已移出当前范围，请重新搜索。'
const changed = '数据实例已改变，请刷新后重新搜索。'
const knowledgeChanged = '知识库访问范围已改变，请刷新后重新搜索。'
const financeDenied = '仅本机允许在关闭财务隐私后查看这笔收支。'
const invalid = message => Object.assign(new Error(message), { invalidate: true })

export function hiddenCalendarIds(instance) {
  try {
    const hidden = JSON.parse(localStorage.getItem('daybook.calendar.v2.' + instance))?.hidden
    if (Array.isArray(hidden)) return hidden.filter(id => typeof id === 'string')
  } catch {}
  return []
}

function checkScope(item, owner) {
  if (!s.instance || item.instance !== s.instance) throw invalid(changed)
  // 本机隐私可能刚在另一个标签页变更，重核接口在读取同一事务内判断当前隐私状态。
  if (item.source === 'finance' && !s.local) throw invalid(financeDenied)
  if (item.source === 'document' || item.source === 'annotation') {
    if (!owner || knowledgeScope() !== owner || owner.instanceId !== item.knowledgeInstance ||
        owner.userId !== item.userId) throw invalid(knowledgeChanged)
  }
}

// 只发送定位字段，标题、摘要、导航目标与原件内容一律取自本次授权后的查询。
async function recheck(item, signal) {
  const { source, instance, sourceId } = item
  const owner = knowledgeScope()
  checkScope(item, owner)
  const ref = { source, instance, sourceId }
  if (!sourceId || typeof sourceId !== 'string') throw invalid(missing)
  if (source === 'event') {
    ref.hiddenCalendarIds = hiddenCalendarIds(instance)
    ref.occurrenceId = item.occurrenceId
    ref.date = item.date
  } else if (source === 'finance') ref.financeEnabled = true
  else if (source === 'document' || source === 'annotation') {
    ref.knowledgeInstance = owner.instanceId
    ref.userId = owner.userId
  }
  // 复核期间整个面板只允许一个定位请求，回执丢失时也要及时解锁。
  const request = AbortSignal.any([signal, AbortSignal.timeout(10000)])
  let data
  try {
    if (Object.hasOwn(linkSources,source)) {
      const route = await checkLinkResult(item,request)
      checkScope(item,owner)
      return {...ref,route}
    }
    data = await api('discover', ref, undefined, request, undefined, instance)
  } catch (e) {
    signal.throwIfAborted()
    if (request.aborted || e.status === 504) throw new Error('核对原件超时，请重新打开这条结果。')
    if (e.code === 'SCOPE_CONFLICT') throw invalid(knowledgeChanged)
    if (e.status === 409) throw invalid(changed)
    if (e.status === 404) throw invalid(missing)
    if (e.status === 403) throw invalid(source === 'finance' ? financeDenied : '当前没有权限访问此原件。')
    if (e.message === 'PAIR') throw e
    throw new Error('暂时无法核对原件，请检查连接后重试。')
  }
  signal.throwIfAborted()
  // 已删除由接口明确返回 404。响应损坏不能当作删除，否则会清空仍可重试的结果。
  const found = data?.items?.[0]
  if (!Array.isArray(data?.items) || data.items.length !== 1 || data.more !== false ||
      found?.capabilities?.open !== true || found.source !== source || found.sourceId !== sourceId)
    throw new Error('原件响应无效，请重试或刷新核对版本。')
  checkScope(found, owner)
  if (source === 'event' && (found.occurrenceId !== item.occurrenceId ||
      hiddenCalendarIds(instance).includes(found.calendarId))) throw invalid(missing)
  return found
}

// 备忘录、倒数日及流水没有可精确跳转的 Hash。在原面板显示该条完整正文和业务字段。
function detailHTML({source, sourceId, title, date, detail}) {
  if (typeof detail?.body !== 'string') throw new Error('原件详情不完整，请刷新后重试。')
  const label = {note:'备忘录', countdown:'倒数日', finance:'收支明细'}[source]
  const fields = [[source === 'countdown' ? '目标日期' : '日期', displayDate(date)]]
  if (source === 'countdown') {
    fields.push(['开始日期', detail.startDate && displayDate(detail.startDate)],
      ['类型', types[detail.eventType]], ['重复', repeatText(detail)])
  } else if (source === 'finance') {
    fields.push(['类型', detail.kind], ['金额', detail.amount], ['账户', detail.account],
      ['分类', detail.category], ['商户', detail.merchant])
  }
  const rows = fields.filter(([,value]) => value).map(([key,value]) =>
    '<dt>' + key + '</dt><dd>' + esc(value) + '</dd>').join('')
  return `<article class="palette-original" data-original="${esc(source)}" data-id="${esc(sourceId)}">
    <small>${label} · #${esc(sourceId)}</small><h3>${esc(title || '无标题')}</h3>
    <dl>${rows}</dl><p>${esc(detail.body || (source === 'note' ? '暂无正文' : '暂无备注'))}</p>
  </article>`
}

export async function openResult(item, { signal, close, showDetail }) {
  const found = await recheck(item, signal)
  signal.throwIfAborted()
  const { source, instance, sourceId, bookId, date, occurrenceId } = found
  if (['note','countdown','finance'].includes(source)) return showDetail(detailHTML(found))
  if (document.querySelector('dialog[open]:not(#palette)')) throw new Error('请先保存或关闭正在编辑的弹窗。')
  if (source === 'task') {
    if (!Number.isSafeInteger(+sourceId) || +sourceId <= 0) throw new Error(missing)
    close()
    return openLinkedTask(+sourceId, instance)
  }
  let path
  if (Object.hasOwn(linkSources,source)) path = found.route
  else if (source === 'event') {
    path = ['calendar','day',date,'event',instance,sourceId,occurrenceId].join('/')
    if (!routeFor(path, {}, s.today).eventRef) throw new Error(missing)
  } else if (source === 'document' || source === 'annotation') {
    if (source === 'document' && !bookId) throw new Error(missing)
    const parent = source === 'document' ? encodeURIComponent(bookId) : 'notes'
    path = 'knowledge/' + parent + '/' + encodeURIComponent(sourceId)
  } else throw new Error(missing)
  const { go } = await import('../../app/navigation.js')
  signal.throwIfAborted()
  checkScope(found,knowledgeScope())
  close()
  return go(path)
}
