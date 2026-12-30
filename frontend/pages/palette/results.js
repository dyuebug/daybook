import { esc, icon } from '../../shared/ui.js'
import { createReaders, recent, pageSize } from './adapters.js'
import { sources, highlight, selection } from './model.js'

// 每轮筛选有独立的取消信号。仅替换返回的分组，慢来源不会打断其它分组的键盘焦点。
export function results(root, filters, signal, onChange) {
  const {instance,local,source,q,from,to,mode} = filters
  const keys = mode === 'recent' ? ['document'] : selection(source,local,!!(from || to))
  const groups = new Map()
  const read = createReaders(filters,signal)
  const notice = document.createElement('div')
  notice.className = 'pl-status'
  notice.setAttribute('role','status')
  root.replaceChildren(notice)
  function status() {
    const all = [...groups.values()]
    const count = all.reduce((n,g)=>n+g.items.length,0)
    const busy = all.some(g=>g.busy)
    const failed = all.filter(g=>g.error)
    const first = failed[0]
    notice.textContent = busy ? '正在搜索…' : first ? '' :
      count ? '当前显示 '+count+' 项' : mode === 'recent' ? '最近没有访问过文档' : '没有匹配结果，试试其他关键词或日期'
    // 失败组可能在数屏之后。直接定位原重试按钮，不重新读取其它来源。
    if (first && !busy && count) {
      const jump = document.createElement('button')
      jump.type = 'button'
      jump.className = 'pl-problem'
      jump.textContent = '部分来源暂不可用 · 查看'+first.name+(failed.length>1?'等 '+failed.length+' 个来源':'')
      jump.onclick = () => first.node.querySelector('[data-page=retry]')?.focus()
      notice.append(jump)
    }
    notice.classList.toggle('pl-sr',!busy && (first ? !count : !!count))
    onChange()
  }
  function paint(key,g,restore) {
    const [name,glyph] = sources[key]
    g.node.hidden = !g.items.length && !g.busy && !g.error
    const heading = `<h3>${icon(glyph,16)}${name}${g.busy?' · 读取中…':''}</h3>`
    const rows = g.items.map((item,i) => `<button type="button" data-result="${i}" data-source="${key}"
      data-id="${esc(item.sourceId)}" class="pl-option"><span><bdi>${highlight(item.title,q)}</bdi>
      ${item.summary?'<small>'+highlight(item.summary,q)+'</small>':''}</span><time>${esc(item.date)}</time></button>`).join('')
    const button = (act,label,disabled=false) => `<button type="button" data-page="${act}" data-source="${key}" ${disabled?'disabled':''}>${label}</button>`
    const retry = g.error ? `<div class="pl-failure">${esc(g.error)} ${button('retry','重试')}</div>` : ''
    const pages = g.offset || g.more ? `<div class="pl-pages">${button('prev','上一页',!g.offset || g.busy)}
      第 ${g.offset/pageSize+1} 页 ${button('next','下一页',!g.more || g.busy)}</div>` : ''
    g.node.innerHTML = heading+rows+retry+pages
    if (restore) g.node.querySelector(g.error?'[data-page=retry]':'[data-result]')?.focus()
  }
  async function load(key,offset) {
    const g = groups.get(key)
    if (!g || g.busy || signal.aborted) return
    g.busy = true
    g.error = ''
    g.attempt = offset
    const active = document.activeElement
    const restore = g.node.contains(active)
    g.node.setAttribute('aria-busy','true')
    for (const b of g.node.querySelectorAll('[data-page]')) b.disabled = true
    if (!g.items.length && !restore) paint(key,g,false)
    status()
    const controller = new AbortController()
    const abort = () => controller.abort()
    signal.addEventListener('abort',abort,{once:true})
    const timeout = setTimeout(abort,10000)
    try {
      const data = mode === 'recent' ? {items:await recent(instance,controller.signal),more:false}
        : await read(key,offset,controller.signal)
      if (signal.aborted) return
      if (controller.signal.aborted) throw controller.signal.reason
      Object.assign(g,data,{offset})
    } catch(e) {
      if (signal.aborted) return
      if (e.status === 403 || e.status === 409 || e.message === 'PAIR') {
        g.items = []
        g.more = false
        g.offset = 0
      }
      g.error = controller.signal.aborted || e.name==='TimeoutError' ? '读取超时' : e instanceof TypeError ? '网络异常，请检查连接' :
        e.message === 'PAIR' ? '配对已失效' : e.message || '服务暂不可用'
    } finally {
      clearTimeout(timeout)
      signal.removeEventListener('abort',abort)
      if (!signal.aborted) {
        g.busy = false
        g.node.removeAttribute('aria-busy')
        paint(key,g,restore && (document.activeElement === document.body || g.node.contains(document.activeElement)))
        status()
      }
    }
  }
  for (const key of keys) {
    const node = document.createElement('section')
    node.className = 'pl-group'
    root.append(node)
    groups.set(key,{node,name:sources[key][0],items:[],offset:0,busy:false})
  }
  for (const key of keys) load(key,0)
  return {
    item: (key,index) => groups.get(key)?.items[index],
    page(key,action) {
      const g = groups.get(key)
      if (!g) return
      load(key,action === 'retry' ? g.attempt : g.offset + (action === 'next' ? pageSize : -pageSize))
    },
  }
}
