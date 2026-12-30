import { api, knowledgeScope } from '../../shared/api.js'
import { ensureScope } from '../calendar/knowledge.js'
import { hiddenCalendarIds } from './locate.js'
import { settingItems } from './model.js'
import { linkSources, searchLinks } from '../links/entries.js'

export const pageSize = 8
export function createReaders({instance,local,q,from,to,source}, signal) {
  // 同一轮共享一次知识库身份读取；失败后允许在单组重试中重新获取。
  let pending
  function scope() {
    pending ??= ensureScope(AbortSignal.any([signal,AbortSignal.timeout(10000)])).finally(() => { pending = null })
    return pending
  }
  return async function read(key, offset, requestSignal) {
    if (Object.hasOwn(linkSources,key)) return searchLinks({instance,q,from,to},key,offset,pageSize,requestSignal)
    if (key === 'settings') {
      const items = settingItems(q,local,instance)
      return { items:items.slice(offset,offset+pageSize), more:items.length>offset+pageSize }
    }
    const body = {source:key,instance,q,from,to,offset,limit:pageSize}
    if (key === 'finance') {
      if (!local || source !== 'finance') throw Error('请在本机单独选择财务')
      body.financeEnabled = true
    }
    if (key === 'event') body.hiddenCalendarIds = hiddenCalendarIds(instance)
    let owner
    if (key === 'document' || key === 'annotation') {
      owner = await scope()
      body.knowledgeInstance = owner.instanceId
      body.userId = owner.userId
    }
    if (requestSignal.aborted) throw requestSignal.reason
    const data = await api('discover',body,undefined,requestSignal,undefined,instance)
    if (owner && owner !== knowledgeScope()) throw Error('知识库范围已变化')
    if (!Array.isArray(data?.items) || typeof data.more !== 'boolean' ||
        data.items.some(r => r.instance !== instance || r.source !== key || !r.sourceId ||
          !r.capabilities?.open || (owner && (r.userId !== owner.userId || r.knowledgeInstance !== owner.instanceId))))
      throw Error('搜索响应无效，请刷新核对版本')
    return data
  }
}

export async function recent(instance, signal) {
  const owner = await ensureScope(signal)
  const data = await api('knowledge/home',null,undefined,signal,undefined,instance)
  if (owner !== knowledgeScope() || !Array.isArray(data?.recent)) throw Error('知识库范围已改变')
  return data.recent.filter(d => d.id && d.bookId).map(d=>({
    source:'document',sourceId:String(d.id),instance,title:d.title || '无标题',summary:'最近访问',
    route:'knowledge/'+encodeURIComponent(d.bookId)+'/'+encodeURIComponent(d.id),date:'',
    capabilities:{open:true},knowledgeInstance:owner.instanceId,userId:owner.userId,
  }))
}
