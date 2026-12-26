import { api } from '../../shared/api.js'
import { createDrafts, requestId } from './drafts.js'
import { views } from './views.js'

export const message = e => e.message === 'PAIR' ? '配对已失效，请重新连接' :
  e.status ? e.message : '无法连接服务，请检查网络后重试'

export function preference(key, value) {
  try {
    if (value === undefined) return localStorage.getItem('tasks.' + key)
    localStorage.setItem('tasks.' + key, String(value))
  } catch { /* 允许禁用本地存储 */ }
}

export function createStore(changed, signal, editing = () => false) {
  const model = {
    items: new Map(), names:new Map(), tags:new Map(), lists:[], views:[],
    selected:0, view:'all', sort:preference('sort') || 'new', keyword:'',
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
    const timer = setTimeout(abort, 15000)
    try {
      return await api('tasks'+path, data, undefined, ctl.signal)
    } finally {
      parent.removeEventListener('abort',abort)
      clearTimeout(timer)
    }
  }

  function catalog(lists) {
    if (model.lists.length && JSON.stringify(lists) === JSON.stringify(model.lists)) {
      model.views = views(model.lists,model.today)
      return
    }
    model.lists = lists
    model.names = new Map(lists.map(l => [l.id,l.name]))
    model.views = views(lists,model.today)
  }
  function put(t, committed = true) {
    if (committed) revision++
    model.items.set(t.id,t)
    if (!t.deletedAt) model.missing.delete(t.id)
    changed(t.id)
  }
  let reading
  function refresh() {
    const trash = model.view === 'trash'
    if (reading && reading.trash === trash) return reading.promise
    const current = {trash}
    reading = current
    current.promise = loadScope(trash).finally(() => {
      if (reading === current) reading = null
    })
    return current.promise
  }
  async function loadScope(trash) {
    if (signal.aborted) return
    load?.abort()
    const controller = load = new AbortController()
    const started = revision
    model.loading = true
    model.error = ''
    changed()
    try {
      const items = []
      let result
      do {
        result = await request(`?limit=200&scope=${trash ? 'trash':'active'}&offset=${items.length}`, undefined, controller.signal)
        if (controller !== load || signal.aborted) return
        if (!result.instance || (model.instance && model.instance !== result.instance)) {
          model.error = '数据目录已切换，请先保留输入并重新加载页面'
          return
        }
        model.instance = result.instance
        items.push(...result.items)
      } while (result.more && result.items.length)
      if (started !== revision) {
        // 仅已提交写入使查询过期，键入草稿由 sync 合并。
        return loadScope(trash)
      }
      model.today = result.today
      model.zone = result.timezone
      timeOffset = result.nowUnix * 1000 - Date.now()
      catalog(result.lists)
      model.tags = new Map(result.tags.map(t => [t.id,t.name]))
      if (!model.drafts) {
        model.drafts = createDrafts({
          instance:model.instance,
          save:async (id, patch) => {
            const saved = await request('/'+id,{...patch,instance:model.instance})
            revision++
            return saved
          },
          change:(id,t) => { if (!signal.aborted) put(t,false) },
        })
      }
      // 请求发出后才获得焦点的编辑器仍显示旧值，不能替它升级提交版本。
      const focused = editing() ? model.selected : 0
      for (const [id,t] of model.items) {
        if (id !== focused && !locked.has(id) && !!t.deletedAt === trash && model.drafts.state(id).status === 'saved') model.items.delete(id)
      }
      for (const t of items) {
        if (t.id === focused || locked.has(t.id)) continue
        if (trash && model.drafts.state(t.id).status !== 'saved') continue
        model.items.set(t.id, trash ? t : model.drafts.sync(t))
      }
      model.missing = new Set(model.drafts.missing())
      if (!model.views.some(v => v[0] === model.view)) model.view = 'all'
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
    mutations.delete(key)
    return result
  }
  async function operate(id, op) {
    if (locked.has(id)) return
    locked.add(id)
    changed(id)
    try {
      const t = op === 'restore' ? model.items.get(id) : await model.drafts.flush(id)
      const result = await write('/'+id+'/'+op,{version:t.version},op+id)
      if (signal.aborted) return
      put(result.deletedAt ? result : model.drafts.sync(result))
      return result
    } finally {
      locked.delete(id)
      changed(id)
    }
  }
  async function create(input) {
    const result = await request('',{...input,instance:model.instance})
    if (!signal.aborted) put(model.drafts.sync(result))
    return result
  }
  async function newList(name) {
    const list = await write('/lists',{name},'list')
    if (!signal.aborted) {
      revision++
      catalog([...model.lists.filter(l => l.id !== list.id),list])
    }
    return list
  }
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
    const active = !!t.dueDate && t.status !== 'done' && !t.deletedAt
    const instant = active && !!t.dueTime && t.dueUnix != null
    const overdue = instant ? now >= t.dueUnix+60 : active && t.dueDate < model.today
    const dueNow = instant && now >= t.dueUnix && !overdue
    return overdue === t.overdue && dueNow === t.dueNow ? t : {...t, overdue, dueNow}
  }
  signal.addEventListener('abort', () => { load?.abort(); model.drafts?.destroy() })
  return { model, refresh, create, newList, operate, discard, tick, locked:id => locked.has(id), busy:() => locked.size > 0 }
}
