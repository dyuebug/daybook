import { api } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { esc, money } from '../../shared/ui.js'
import { toast, confirmDialog } from '../../app/dialog.js'
import { requestId } from '../tasks/drafts.js'
import { ensureScope } from '../calendar/knowledge.js'
import { openResult } from '../palette/locate.js'
import { linkSources } from './entries.js'
import { labels, options, layer, button, readError } from './forms.js'

const financial=['transaction','budget','saving']
const targets={
  project:'task event document note transaction budget inbox goal tag',
  goal:'project task habit saving tag',tag:'project goal inbox task note document event focus habit transaction budget saving',
  inbox:'project tag',task:'project goal note tag',note:'task project tag',document:'project tag',event:'project tag',
  habit:'goal tag',transaction:'project tag',budget:'project tag',saving:'goal tag',focus:'tag',
}
export const routes={project:'projects',goal:'goals',tag:'tags',inbox:'inbox'}
export const route=ref=>'#'+routes[ref.kind]+'/'+ref.id
export const read=(params,instance,signal)=>api('links?'+new URLSearchParams(params),null,undefined,
  AbortSignal.any([signal,AbortSignal.timeout(15000)]),undefined,instance)

export function writer(instance,after,origin) {
  return async function save(ui,change) {
    if (ui.busy||ui.signal.aborted) return
    const body=ui.pending||{...change,instance,requestId:requestId()}
    if (body.item?.category==='money'||[body.ref,body.target].some(r=>financial.includes(r?.kind))) body.finance=true
    if ([body.ref,body.target].some(r=>r?.kind==='document')) body.knowledge=true
    ui.busy=true
    ui.error('正在保存…')
    ui.controls??=[...ui.d.querySelectorAll('input:enabled,button:enabled,select:enabled,textarea:enabled')]
    ui.controls.forEach(el=>el.disabled=true)
    const retryButton=ui.find('[data-op=retry]')
    if (retryButton) retryButton.disabled=true
    let data
    try {
      data=await api('links',body,undefined,AbortSignal.timeout(20000),undefined,instance)
      if (data.instance!==instance||!data.ref?.id||data.ref.instance!==instance) throw Error('回执不完整')
    } catch (err) {
      if (ui.signal.aborted) return
      ui.busy=false
      if (!err.status||err.status>=500||err.status===408) {
        ui.pending=body
        ui.dirty=true
        ui.error('写入结果未知，请核对后按原请求重试。')
        ui.find('[data-dismiss]').disabled=false
        let retry=ui.find('[data-op=retry]')
        if (!retry) {
          ui.d.insertAdjacentHTML('beforeend',button('retry','按原请求重试'))
          retry=ui.find('[data-op=retry]')
        }
        retry.onclick=()=>save(ui,body)
        retry.disabled=false
        retry.focus()
      } else {
        ui.controls.forEach(el=>el.disabled=false)
        ui.controls=null
        ui.pending=null
        retryButton?.remove()
        ui.error(err)
        ui.find('[autofocus],input:enabled:not([type=hidden]),select:enabled,[data-op=ok]')?.focus()
      }
      return
    }
    if (ui.signal.aborted||s.instance!==instance) return
    ui.busy=false
    ui.close()
    toast('已保存','success')
    window.dispatchEvent(new CustomEvent('daybook:links-changed',{detail:{instance,kind:data.ref.kind,origin}}))
    await after?.(data.ref,body)
  }
}

export function picker(ref,owner,save,merge=false,initial='') {
  const kinds=(merge?['tag']:targets[ref.kind].split(' ')).filter(k=>s.local||!financial.includes(k))
  const ui=layer(merge?'选择保留的标签':'关联原件',`<form class="lk-bar">
    <select aria-label="对象类型" name="kind">${options(Object.fromEntries(kinds.map(k=>[k,labels[k]])),initial)}</select>
    <input type="search" aria-label="查找原件" name="q" autofocus maxlength="200" placeholder="输入名称查找">
    <input type="date" aria-label="筛选日期" name="day"><button type="submit" class="line">查找</button>
    </form><div data-list></div>`,owner)
  const {kind,q,day}=ui.find('form').elements
  const results=ui.find('[data-list]')
  let controller
  async function search(e) {
    e?.preventDefault()
    if (ui.busy||ui.pending) return
    controller?.abort()
    controller=new AbortController()
    const signal=AbortSignal.any([ui.signal,controller.signal])
    const key=kind.value, internal=Object.hasOwn(linkSources,key)
    day.hidden=!['transaction','event'].includes(key)
    results.innerHTML='<p role="status">正在查找…</p>'
    ui.error('')
    try {
      const params=internal?{kind:key}:{candidates:key,day:day.hidden?'':day.value}
      if (key==='document') { await ensureScope(signal);params.knowledge=1 }
      if (financial.includes(key)) params.finance=1
      const data=await read({...params,q:q.value},ref.instance,signal)
      if (signal.aborted) return
      const items=data.items.filter(it=>it.ref.kind!==ref.kind||it.ref.id!==ref.id)
      results.innerHTML=items.map((it,n)=>`<button type="button" class="lk-row" data-pick="${n}"><span>${esc(it.title)}</span>
        <small>${esc([it.date,'#'+it.ref.id,it.ref.occurrenceId,financial.includes(key)?money((it.value||0)/100):''].filter(Boolean).join(' · '))}</small></button>`).join('')||'<p>没有找到可选原件</p>'
      if (data.items.length>=50) results.insertAdjacentHTML('beforeend','<small>仅显示前 50 条，请缩小查找范围。</small>')
      results.onclick=async event=>{
        const row=event.target.closest('[data-pick]')
        if (!row||signal.aborted) return
        const it=items[row.dataset.pick]
        if (merge&&!await confirmDialog({title:'合并标签',message:'将当前标签的全部关联转入「'+it.title+'」，并删除当前标签。',confirmText:'合并'})) return
        await save(ui,{action:merge?'merge':'link',ref,target:it.ref,finance:!!params.finance})
      }
    } catch(err) {
      if (!signal.aborted) {results.textContent='';ui.error(readError(err))}
    }
  }
  kind.onchange=()=>{q.value='';search()}
  ui.find('form').onsubmit=search
  search()
  return ui
}

export function rows(links,filter=()=>true) {
  return links.map((v,n)=>{
    if (!filter(v)) return ''
    const k=v.ref.kind
    const amount=financial.includes(k)?' · '+money((v.value||0)/100):''
    return `<div class="lk-bar lk-entry"><button class="lk-row" type="button" data-open="${n}" ${v.missing?'disabled':''}>
      <span>${v.done?'✓ ':''}${esc(v.title)}</span><small>${labels[k]} · ${esc(v.date||'#'+v.ref.id)}${amount}</small></button>
      ${v.native?'<small>由原业务管理</small>':button('unlink-'+n,'解除')}</div>`
  }).join('')||'<p class="lk-empty">暂无关联内容</p>'
}

export async function openView(v,signal) {
  const {kind,id,instance}=v.ref
  if (Object.hasOwn(routes,kind)) {
    await read({kind,id,...(v.category==='money'?{finance:1}:{})},instance,signal)
    location.hash=route(v.ref)
    return
  }
  if (['focus','habit','budget','saving'].includes(kind)) {
    const {view}=await read({ref:JSON.stringify(v.ref),...(financial.includes(kind)?{finance:1}:{})},instance,signal)
    layer(labels[kind],`<h3>${esc(view.title)}</h3><p>#${esc(id)} · ${esc(view.date)} ${kind==='focus'?view.value+' 秒':financial.includes(kind)?money((view.value||0)/100):''}</p>
      <a href="${esc(view.route)}">进入${labels[kind]}</a>`,signal)
    return
  }
  await openResult({...v.ref,source:kind==='transaction'?'finance':kind,sourceId:id,date:v.date,userId:v.userId},
    {signal,close:()=>{},showDetail:html=>layer(labels[kind],html,signal)})
}

export function confirmChange(ref,owner,save,action,target,finance=false) {
  const review=action==='review'
  const title={review:'记录复盘',archive:'归档',restore:'恢复',delete:'删除',unlink:'解除关联'}[action]
  const ui=layer(title,review?'<label>记录当前进度与心得<textarea required maxlength="2000" autofocus></textarea></label>':
    `<p>${action==='delete'?'删除本条内容、历史与关联，保留所有关联原件。此操作无法撤销。':action==='unlink'?'仅解除这条关联，保留两端原件。':'确定'+title+'当前内容？'}</p>`,owner)
  ui.d.insertAdjacentHTML('beforeend',button('ok',title,'primary'))
  ui.d.oninput=()=>{ui.dirty=true}
  ui.find('[data-op=ok]').onclick=()=>{
    const memo=ui.find('textarea')?.value
    if (review&&!memo.trim()) return ui.error('请填写复盘内容')
    save(ui,{ref,action,target,memo,finance})
  }
  return ui
}

export async function relatedLinks(ref) {
  if (!Object.hasOwn(targets,ref.kind)||ref.instance!==s.instance) return toast('原件实例已变化，请重新加载。','error')
  const ui=layer('跨模块关联',`<section>正在读取…</section>`)
  window.addEventListener('hashchange',ui.close,{signal:ui.signal})
  const save=writer(ref.instance,refresh)
  async function refresh() {
    const root=ui.find('section')
    root.innerHTML=''
    ui.error('')
    try {
      const params={ref:JSON.stringify({...ref,id:String(ref.id)})}
      if (financial.includes(ref.kind)) params.finance=1
      if (['document','task','event'].includes(ref.kind)) {await ensureScope(ui.signal);params.knowledge=1}
      const {view,links}=await read(params,ref.instance,ui.signal)
      if (ui.signal.aborted) return
      root.innerHTML=`<h3>${esc(view.title)}</h3>${button('link','添加关联','primary')}${rows(links)}`
      root.onclick=async e=>{
        const b=e.target.closest('button')
        if (!b) return
        const op=b.dataset.op
        if (op==='link') return picker(view.ref,ui.signal,save)
        if (op?.startsWith('unlink-')) return confirmChange(view.ref,ui.signal,save,'unlink',links[+op.slice(7)].ref)
        if (!b.hasAttribute('data-open')) return
        const v=links[b.dataset.open]
        try {
          if (document.querySelector('dialog[open]:not(.lk-dialog)')) return ui.error('请先关闭原编辑窗口，再从关联列表进入。')
          ui.close()
          await openView(v,new AbortController().signal)
        } catch(err) { toast(err.message,'error') }
      }
    } catch(err) { if (!ui.signal.aborted) ui.error(err) }
  }
  await refresh()
}
