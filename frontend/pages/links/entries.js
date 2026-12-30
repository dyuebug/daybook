import { api } from '../../shared/api.js'
import { readScope } from '../../shared/async.js'
import { s } from '../../shared/state.js'
import { esc, icon } from '../../shared/ui.js'

export const linkSources = {
  project: ['项目', 'folder-open'], goal: ['目标', 'target'],
  tag: ['全局标签', 'tag'], inbox: ['收集箱条目', 'folder-input'],
}
const pages = { project: 'projects', goal: 'goals', tag: 'tags', inbox: 'inbox' }
const route = ref => pages[ref.kind] + '/' + ref.id
const valid = (item, instance, kind) => item?.ref?.instance === instance &&
  Object.hasOwn(pages,item.ref.kind) && (!kind || item.ref.kind === kind) &&
  typeof item.ref.id === 'string' && /^[a-zA-Z0-9_-]+$/.test(item.ref.id)

// 各入口只取默认授权范围，不申请财务或知识库正文。
async function list(instance,signal,params) {
  const data = await api('links?' + new URLSearchParams(params),null,undefined,signal,undefined,instance)
  if (data?.instance !== instance || !Number.isSafeInteger(data.total) || !Array.isArray(data.items) ||
      !data.items.every(item => valid(item,instance,params.kind))) throw Error('内容范围已变化，请刷新核对')
  return data
}

export async function searchLinks({instance,q,from,to},kind,offset,limit,signal) {
  const data = await list(instance,signal,{kind,q,from,to,offset,limit})
  const items = data.items.slice(0,limit).map(item => ({
    source:kind,sourceId:item.ref.id,instance,title:item.title,route:route(item.ref),
    summary:[item.start && item.end && item.start+' 至 '+item.end, item.description?.slice(0,120)].filter(Boolean).join(' · '),
    date:item.start || item.end || item.date,capabilities:{open:true},
  }))
  return {items,more:offset+items.length<data.total}
}

export async function checkLinkResult({instance,source:kind,sourceId:id},signal) {
  const data = await api('links?' + new URLSearchParams({kind,id}),null,undefined,signal,undefined,instance)
  if (data?.instance !== instance || !valid(data.item,instance,kind) || data.item.ref.id !== id)
    throw Error('找不到原件，请重新搜索')
  return route(data.item.ref)
}

// 由各业务详情在确认保存状态后调用。动态加载期间切页、切换对象或换库，放弃打开。
export async function openRelated(control,ref,active=()=>true) {
  if (!control || control.hasAttribute('aria-busy')) return
  control.setAttribute('aria-busy','true')
  try {
    const { relatedLinks } = await import('./relations.js')
    if (!control.isConnected || s.instance!==ref.instance || !active()) return
    await relatedLinks(ref)
  } catch (error) {
    if (control.isConnected && active()) {
      const { toast } = await import('../../app/dialog.js')
      toast(error.message,'warning')
    }
  } finally {
    control.removeAttribute('aria-busy')
  }
}

const shortcuts = () => '<div class="link-shortcuts" role="group" aria-label="打开工作区">' + Object.entries(linkSources).map(([kind,[title,glyph]]) =>
  '<a class="line" href="#'+pages[kind]+'">'+icon(glyph,15)+(kind==='inbox'?'收集箱':title)+'</a>').join('') + '</div>'
const row = item => {
  const [label,glyph] = linkSources[item.ref.kind]
  return '<a class="home-doc link-entry" href="#'+route(item.ref)+'">'+icon(glyph,16)+
    '<span>'+(item.ref.kind==='inbox'?'收集箱':label)+'</span><bdi>'+esc(item.title)+'</bdi></a>'
}

export async function homeLinks({instance,signal}) {
  const {items} = await list(instance,signal,{offset:0,limit:4})
  return shortcuts()+(items.slice(0,4).map(row).join('') || '<p class="home-hint">暂无最近更新，选择上方入口开始整理。</p>')
}

// 仅展示业务动态，不占提醒未读数，不写投递队列。日历限定选中日。
export function mountLinkFeed(root,instance,day='') {
  const reader = readScope(), owner = new AbortController()
  let offset = 0
  root.innerHTML = shortcuts()+'<p>'+(day?'按起止日期筛选，无起止日期时使用创建日。':'最近更新 · 不含归档内容')+
    '</p><div data-feed></div>'
  const feed = root.querySelector('[data-feed]')
  const control = (value,label) => '<button type="button" class="line" data-offset="'+value+'">'+label+'</button>'
  function refresh(next=offset, navigate=false) {
    return reader.run(async ({signal,current}) => {
      feed.innerHTML = '<p role="status" tabindex="-1">正在读取…</p>'
      const loading = feed.firstElementChild
      if (navigate) loading.focus({preventScroll:true})
      // 翻页或重试后只接回仍在本列表内的焦点，慢请求期间允许用户离开。
      function render(html) {
        const restore = document.activeElement === loading
        feed.innerHTML = html
        if (restore) feed.querySelector('a,button,[tabindex]')?.focus()
      }
      try {
        const params = {offset:next,limit:10,...(day && {from:day,to:day})}
        const data = await list(instance,AbortSignal.any([signal,AbortSignal.timeout(10000)]),params)
        if (!current() || s.instance!==instance) return
        offset = next
        const items = data.items.slice(0,10)
        const previous = offset>0 ? control(offset-10,'上一页') : ''
        const more = offset+items.length<data.total ? control(offset+10,'下一页') : ''
        const range = items.length ? (offset+1)+'–'+(offset+items.length)+' / '+data.total : ''
        const pager = previous || more ? '<div class="link-pages"><span>'+range+'</span>'+previous+more+'</div>' : ''
        render((items.map(row).join('') || '<p tabindex="-1">暂无内容</p>')+pager)
      } catch (error) {
        if (current() && s.instance===instance) {
          const message = error.message==='PAIR' ? '请重新配对' : error.name==='TimeoutError' ? '读取超时，请重试' :
            error instanceof TypeError ? '无法连接服务，请检查网络' : error.message
          render('<p role="alert">'+esc(message)+'</p>'+control(next,'重试'))
        }
      }
    })
  }
  const {signal} = owner
  feed.addEventListener('click',event=>{
    const button = event.target.closest('[data-offset]')
    if (button) refresh(+button.dataset.offset,true)
  },{signal})
  window.addEventListener('daybook:links-changed',event=>{
    if (!event.detail?.instance || event.detail.instance===instance) refresh(0)
  },{signal})
  return {ready:refresh(),refresh:()=>refresh(),close() { owner.abort(); reader.cancel() }}
}
