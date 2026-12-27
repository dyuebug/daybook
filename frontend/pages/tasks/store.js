import { api } from '../../shared/api.js'
import { createDrafts, requestId } from './drafts.js'
import { views, sortNames, dateBucket } from './query.js'
import { refreshNotices } from './notices.js'

export const message = e => e.message === 'PAIR' ? '配对已失效，请重新连接' :
  e.status ? e.message : '无法连接服务，请检查网络后重试'

export function preference(key, value) {
  try {
    if (value === undefined) return localStorage.getItem('tasks.' + key)
    localStorage.setItem('tasks.' + key, String(value))
  } catch { /* 允许禁用本地存储 */ }
}

export const scopeOf = t => t.deletedAt ? 'trash' : t.archivedAt ? 'archived' : 'active'
export const viewScope = view => ['trash','archived'].includes(view) ? view : 'active'
export const groupOf = (t,m) => [
  t.parentId ? 'p'+t.parentId : t.listId, t.sectionId, t.status === 'done', dateBucket(m,t),
].join('-')
export const manualOrder = (a,b) => a.sortOrder-b.sortOrder || a.id-b.id

export function createStore(changed, signal, editing = () => false) {
  const sort = preference('sort')
  const layout = preference('layout') || (preference('calendarActive') === 'true' ? 'calendar' : 'list')
  const model = {
    items: new Map(), names:new Map(), tags:new Map(), lists:[], views:[],
    folders:[], sections:[], tagList:[], filters:[], catalogRevision:0, archivedCount:0, trashCount:0,
    selected:0, view:'all', layout:['calendar','board','matrix'].includes(layout) ? layout : 'list', layoutVersion:0,
    sort:Object.hasOwn(sortNames,sort) ? sort : 'created', keyword:'',
    direction:preference('direction') || (sort === 'manual' || sort === 'due' ? 'asc' : 'desc'),
    criteria:{}, includeDone:false, searching:false,
    today:'', zone:'', instance:'', drafts:null, loading:false, error:'', missing:new Set(),
  }
  let load, revision = 0, timeOffset = 0
  const mutations = new Map()
  const locked = new Set()

  async function request(path, data, parent = signal) {
    const ctl = new AbortController()
    const abort = () => ctl.abort()
    if (parent.aborted) throw new DOMException('已取消','AbortError')
    parent.addEventListener('abort',abort,{once:true})
    const timer = setTimeout(abort, path==='/ai' && data?.action==='generate' ? 95000 : 15000)
    try {
      return await api('tasks'+path, data, undefined, ctl.signal)
    } finally {
      parent.removeEventListener('abort',abort)
      clearTimeout(timer)
    }
  }

  function catalog(data) {
    model.lists = data.lists
    model.names = new Map(data.lists.map(l => [l.id,l.name]))
    model.tagList = data.tags
    model.tags = new Map(data.tags.map(t => [t.id,t.name]))
    model.tagColors = new Map(data.tags.map(t => [t.id,/^#[0-9a-f]{6}$/i.test(t.color) ? t.color : 'var(--green)']))
    model.folders = data.folders || []
    model.sections = data.sections || []
    model.filters = data.filters || []
    model.catalogRevision = data.catalogRevision || 0
    model.archivedCount = data.archivedCount ?? model.archivedCount
    model.trashCount = data.trashCount ?? model.trashCount
    model.views = views(model)
    if (!model.views.some(v => v[0] === model.view)) model.view = 'all'
  }
  function countChange(before,after) {
    for (const kind of ['archived','trash']) {
      const delta = Number(!!after && scopeOf(after)===kind)-Number(!!before && scopeOf(before)===kind)
      model[kind+'Count'] = Math.max(0,model[kind+'Count']+delta)
    }
  }
  function put(t, committed = true) {
    if (committed) revision++
    countChange(model.items.get(t.id),t)
    model.items.set(t.id,t)
    if (!t.deletedAt) model.missing.delete(t.id)
    changed(t.id)
  }
  let reading, activeSnapshot
  function refresh() {
    const scope = viewScope(model.view)
    if (reading && reading.scope === scope) return reading.promise
    const current = {scope}
    reading = current
    current.promise = loadScope(scope).finally(() => {
      if (reading === current) reading = null
    })
    return current.promise
  }
  async function loadScope(scope, attempt = 0) {
    if (signal.aborted) return
    load?.abort()
    const controller = load = new AbortController()
    const started = revision
    model.loading = true
    model.error = ''
    changed()
    try {
      const items = []
      const retry = () => {
        if (attempt >= 2) throw Object.assign(new Error('同步期间任务持续变化，请重试'),{status:409})
        return loadScope(scope,attempt+1)
      }
      const check = scope === 'active' && !attempt && !editing() && !locked.size && !model.drafts?.pending() &&
        activeSnapshot?.revision === started && nextDay() > 0
      const token = check ? activeSnapshot.token : 'new'
      let result, header
      do {
        result = await request(`?limit=200&scope=${scope}&offset=${items.length}${items.length ? '&compact=1' : ''}&sync=${items.length ? 'new' : token}`, undefined, controller.signal)
        if (controller !== load || signal.aborted) return
        if (!result.instance || (model.instance && model.instance !== result.instance)) {
          model.error = '数据目录已切换，请先保留输入并重新加载页面'
          return
        }
        if (result.unchanged) {
          if (!check || started !== revision || result.today !== model.today || result.snapshot !== token) return retry()
          timeOffset = result.nowUnix*1000 - Date.now()
          return
        }
        if (header && header.snapshot !== result.snapshot) return retry()
        header ||= result
        model.instance = result.instance
        items.push(...result.items)
      } while (result.more && result.items.length)
      if (started !== revision) {
        // 仅已提交写入使查询过期，键入草稿由 sync 合并。
        return retry()
      }
      model.today = header.today
      model.layoutVersion = Math.max(model.layoutVersion,header.layoutVersion || 0)
      model.zone = header.timezone
      timeOffset = header.nowUnix * 1000 - Date.now()
      model.nextDayUnix = header.nextDayUnix
      catalog(header)
      if (!model.drafts) {
        model.drafts = createDrafts({
          instance:model.instance,
          save:async (id, patch) => {
            const saved = await request('/'+id,{...patch,instance:model.instance})
            revision++
            // 服务器可能创建下一期或收回未修改的后继。当前草稿仍由保存队列确认。
            if (saved.seriesId && patch.status) refresh()
            if (saved.seriesId || saved.alertCount || model.items.get(id)?.alertCount) refreshNotices()
            return saved
          },
          change:(id,t) => { if (!signal.aborted) put(t,false) },
        })
      }
      // 请求发出后才获得焦点的编辑器仍显示旧值，不能替它升级提交版本。
      const field = editing()
      const focused = field === true ? model.selected : Number(field) || 0
      for (const [id,t] of model.items) {
        if (id !== focused && !locked.has(id) && scopeOf(t) === scope && model.drafts.state(id).status === 'saved') model.items.delete(id)
      }
      for (const t of items) {
        if (t.id === focused || locked.has(t.id)) continue
        if (scope !== 'active' && model.drafts.state(t.id).status !== 'saved') continue
        model.items.set(t.id, scope === 'active' ? model.drafts.sync(t) : t)
      }
      model.missing = new Set(model.drafts.missing())
      revision++
      // 编辑器或锁定项跳过合并时不能把旧内容记作最新快照。
      activeSnapshot = scope === 'active' && header.snapshot && !focused && !locked.size && !model.drafts.pending()
        ? {token:header.snapshot,revision} : null
    } catch(e) {
      if (controller === load && !signal.aborted) model.error = message(e)
    } finally {
      if (controller === load && !signal.aborted) {
        model.loading = false
        changed()
      }
    }
  }

  async function write(path, data, key) {
    // 失败后重试原操作沿用同一请求号。成功后再次复制是新的用户操作。
    const fingerprint = JSON.stringify(data)
    const last = mutations.get(key)
    const token = last?.fingerprint === fingerprint ? last.token : requestId()
    mutations.set(key, {fingerprint, token})
    const result = await request(path, {...data, requestId:token, instance:model.instance})
    if (key !== 'catalog') mutations.delete(key)
    return result
  }
  async function operate(id, op) {
    if (locked.has(id)) return
    let conflict = false
    locked.add(id)
    changed(id)
    try {
      const t = op === 'restore' ? model.items.get(id) : await model.drafts.flush(id)
      const result = await write('/'+id+'/'+op,{version:t.version},op+id)
      if (signal.aborted) return
      put(result.deletedAt ? result : model.drafts.sync(result))
      if (t.alertCount || result.alertCount) refreshNotices()
      return result
    } catch (err) {
      conflict = err.status === 409
      throw err
    } finally {
      locked.delete(id)
      if (conflict && !signal.aborted) refresh()
      else changed(id)
    }
  }
  async function batch(action, ids, options = {}) {
    const fail = text => { throw Object.assign(new Error(text),{status:409}) }
    if (ids.length > 10000) fail('一次最多操作 10000 项，请缩小范围')
    if (ids.some(id => locked.has(id))) fail('正在保存，请稍后重试')
    if (ids.some(id => !model.items.has(id))) fail('任务列表已变化，请刷新')
    if (action === 'undo' && ids.some(id => model.drafts.state(id).status !== 'saved')) fail('任务已有新修改，无法撤销')
    let conflict = false
    const series = ids.some(id => model.items.get(id)?.seriesId)
    ids.forEach(id => locked.add(id))
    changed()
    try {
      for (const id of ids) {
        if (model.drafts.state(id).status !== 'saved') await model.drafts.flush(id)
      }
      const body = {action,...options}
      if (action !== 'undo') body.items = ids.map(id => ({id,version:model.items.get(id).version}))
      const result = await write('/batch',body,'batch:'+action)
      if (signal.aborted) return
      if (!['reorder','priority','move'].includes(action)) refreshNotices()
      revision++
      for (const id of result.removed || []) {
        countChange(model.items.get(id),null)
        model.items.delete(id)
        model.drafts.forget(id)
        model.missing.delete(id)
      }
      for (const t of result.items || []) {
        // 永久删除只解除保留子项的父级关系，未加载的归档子项已包含在总数中。
        if (action !== 'purge' && action !== 'empty') countChange(model.items.get(t.id),t)
        if (scopeOf(t) === 'active') {
          model.items.set(t.id,model.drafts.sync(t))
          model.missing.delete(t.id)
        } else model.items.set(t.id,t)
      }
      return result
    } catch (err) {
      conflict = err.status === 409
      throw err
    } finally {
      ids.forEach(id => locked.delete(id))
      if ((conflict || series && ['complete','reopen','undo'].includes(action)) && !signal.aborted) refresh()
      else changed()
    }
  }
  async function schedule(id,kind,data) {
    if (locked.has(id) || managing) throw Object.assign(new Error('正在保存，请稍后重试'),{status:409})
    locked.add(id)
    changed(id)
    let result
    try {
      const current = await model.drafts.flush(id)
      const body = {version:current.version,...data}
      result = await write('/'+id+'/'+kind,body,kind+id)
      revision++
    } catch (error) {
      if (error.status === 409) refresh()
      throw error
    } finally {
      locked.delete(id)
      changed(id)
    }
    if (!signal.aborted) {
      refreshNotices()
      if (kind === 'repeat') await refresh()
      else await syncItem(id)
    }
    return result
  }
  async function syncItem(id) {
    try {
      const t = await request('/'+id+'?instance='+encodeURIComponent(model.instance))
      if (signal.aborted || locked.has(id) || model.items.get(id)?.version > t.version) return
      const task = model.drafts.sync(t)
      put(task)
      return task
    } catch (err) {
      if (!signal.aborted) {
        model.error = '提醒列表已变化，请刷新任务。'+message(err)
        changed()
      }
    }
  }
  // 范围查询补入其他窗口已写入的任务。保留正在编辑的字段和失去响应的原请求版本。
  function mergeCalendar({items,snapshot,from,until}) {
    // 缺席可能来自改期、归档或删除。用版本一致的整个范围重新核对，不能直接删除草稿。
    const field = editing()
    const focused = field === true ? model.selected : Number(field)
    const seen = new Set(items.map(t=>t.id))
    const missing = snapshot && snapshot !== activeSnapshot?.token && [...model.items.values()].some(t =>
      scopeOf(t)==='active' && t.id !== focused && !seen.has(t.id) && !locked.has(t.id) && model.drafts.state(t.id).status==='saved' &&
      (t.startDate || t.dueDate) < until && (t.dueDate || t.startDate) >= from &&
      !(t.startDate && t.startDate < from && t.dueDate === from && t.dueTime === '00:00'))
    if (missing && !model.loading && !model.error) refresh()
    let merged = false
    for (const t of items) {
      const old = model.items.get(t.id)
      if (t.id === focused || locked.has(t.id) || old?.version >= t.version) continue
      countChange(old,t)
      model.items.set(t.id,model.drafts.sync(t))
      merged = true
    }
    if (merged) changed()
  }
  function applySchedule(t) {
    if (signal.aborted) return
    if (t.alertCount || model.items.get(t.id)?.alertCount) refreshNotices()
    put(model.drafts.sync(t))
  }
  // 拖动不产生乐观草稿。保留用户开始操作时的版本，收到回执才移动卡片。
  async function moveCard(task,patch) {
    const {id,version} = task
    if (locked.has(id) || model.drafts.state(id).status !== 'saved' || model.items.get(id)?.version !== version) {
      throw Object.assign(new Error('任务已变化或尚未保存，请核对后重试'),{status:409})
    }
    locked.add(id)
    changed(id)
    let reload = false
    try {
      const saved = await write('/'+id,{...patch,version},'card'+id)
      applySchedule(saved)
      reload = !!(saved.seriesId && patch.status)
      return saved
    } catch (err) {
      reload = err.status === 409 || err.status === 404
      throw err
    } finally {
      locked.delete(id)
      if (reload && !signal.aborted) await refresh()
      else changed(id)
    }
  }
  async function create(input) {
    const result = await request('',{...input,instance:model.instance})
    if (!signal.aborted) put(model.drafts.sync(result))
    return result
  }
  let managing = false
  async function manage(payload, legacy = false) {
    if (managing || locked.size) throw Object.assign(new Error('正在保存，请稍后再试'),{status:409})
    managing = true
    const expected = model.catalogRevision+1
    const data = legacy ? payload : {revision:model.catalogRevision,...payload}
    const changesTasks = (payload.action === 'delete' && ['list','tag','section'].includes(payload.kind)) ||
      (payload.kind === 'tag' && payload.action === 'update' && payload.name !== model.tags.get(payload.id))
    let committed = false
    try {
      if (changesTasks && model.drafts.pending()) await model.drafts.flushAll()
      const out = await write(legacy ? '/lists' : '/catalog',data,'catalog')
      committed = true
      revision++
      if (signal.aborted) return out
      // 仅刷新目录。任务归属改变或其他页面同时改动目录时才需要重新分页。
      const snapshot = changesTasks ? null : await request('/catalog')
      if (signal.aborted) return out
      if (snapshot && snapshot.instance === model.instance && snapshot.catalogRevision === expected &&
          model.catalogRevision <= expected) {
        catalog(snapshot)
      } else {
        // 活动任务读取失败时，不能由随后成功的归档或回收站请求清除错误。
        if (viewScope(model.view) !== 'active') await loadScope('active')
        if (!model.error || viewScope(model.view) === 'active') await refresh()
        if (model.error) throw Object.assign(new Error(model.error),{status:503})
      }
      mutations.delete('catalog')
      if (payload.kind === 'list' && payload.action === 'delete') refreshNotices()
      return out
    } catch (err) {
      if (committed) {
        const text = '分类已保存，刷新失败。请保持输入不变再重试。'+message(err)
        throw Object.assign(new Error(text),{status:503})
      }
      if (err.status === 409 && !signal.aborted) await refresh()
      throw err
    } finally { managing = false }
  }
  const newList = name => manage({name},true)
  async function discard(id) {
    if (locked.has(id)) return
    const resume = model.drafts.pause(id)
    if (!resume) return
    locked.add(id)
    changed(id)
    const original = model.items.get(id)
    try {
      const t = await request('/'+id+'?instance='+encodeURIComponent(model.instance))
      if (!signal.aborted && model.items.get(id) === original) {
        revision++
        model.drafts.discard(t)
      }
    } catch (e) {
      if (e.status !== 404) throw e
      if (signal.aborted || model.items.get(id) !== original) return
      // 用户已确认放弃，远端也已删除或归档，不能再用旧版本重试。
      model.drafts.forget(id)
      model.items.delete(id)
      revision++
    } finally {
      resume()
      locked.delete(id)
      changed(id)
    }
  }
  function tick(t) {
    const now = (Date.now()+timeOffset)/1000
    const active = !!t.dueDate && t.status !== 'done' && scopeOf(t) === 'active'
    const instant = active && !!t.dueTime && t.dueUnix != null
    const overdue = t.dueTime ? instant && now >= t.dueUnix+60 : active && t.dueDate < model.today
    const dueNow = instant && now >= t.dueUnix && !overdue
    return overdue === t.overdue && dueNow === t.dueNow ? t : {...t, overdue, dueNow}
  }
  signal.addEventListener('abort', () => { load?.abort(); model.drafts?.destroy() })
  const nextDay = () => model.nextDayUnix*1000 - (Date.now()+timeOffset)
  async function afterAdvice() {
    revision++
    await refresh()
  }
  return { model, request, schedule, syncItem, refresh, afterAdvice, create, newList, manage, nextDay, operate, batch, discard, tick,
    mergeCalendar, applySchedule, moveCard, revision:() => revision, locked:id => locked.has(id), busy:() => managing || locked.size > 0 }
}
