import { s } from '../../shared/state.js'
import { esc, icon, money } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { ensureScope } from '../calendar/knowledge.js'
import { openConvert } from './convert.js'
import { button, editor, labels, states, modes, inboxTypes, readError } from './forms.js'
import { picker, writer, rows, openView, confirmChange, read, routes, route } from './relations.js'
export { relatedLinks } from './relations.js'

const actions={create:'创建',edit:'编辑',review:'复盘',archive:'归档',restore:'恢复',link:'添加关联',unlink:'解除关联',merge:'合并标签'}
const sections={overview:'概览',tasks:'任务',timeline:'时间线',calendar:'日历',files:'资料',finance:'财务',activity:'活动记录'}
const status=i=>i.status==='archived'?'已归档':i.kind==='inbox'?inboxTypes[i.category]:i.kind==='tag'?'全局标签':states[i.status]
const title=i=>`<span class="lk-name"><i style="--lk-color:${/^#[\da-f]{6}$/i.test(i.color)?i.color:'var(--green)'}"></i>${esc(i.icon)} ${esc(i.title)}</span>`
const dates=i=>[i.start,i.end].filter(Boolean).join(' 至 ')||i.date
const back=page=>`<a href="#${page}">${icon('chevron-left',15)}返回列表</a>`
const check=(name,label,checked)=>`<label class="lk-check"><input type="checkbox" data-toggle="${name}" ${checked?'checked':''}>${label}</label>`
let moneyRoute=''
// 仅在同类列表和详情之间保留最近一次浏览位置，不缓存业务对象。
let listPosition
window.addEventListener('daybook:unpair',()=>{listPosition=undefined;moneyRoute=''})
export function quickLink(kind,text='') {
  return new Promise(resolve=>{
    const instance=s.instance
    let saved=false
    const ui=editor({kind,title:text},null,async (ui,change)=>{
      const save=writer(instance,()=>{saved=true})
      await save(ui,change)
    })
    ui.signal.addEventListener('abort',()=>queueMicrotask(()=>resolve(saved)),{once:true})
  })
}

function toolbar(kind,q,archived,finance) {
  return `<header class="lk-tools"><form class="lk-bar" role="search"><input type="search" name="q" aria-label="搜索" placeholder="搜索名称和内容" value="${esc(q)}" maxlength="500">
    <button type="submit" class="line">搜索</button></form>${button('new',icon('plus',16)+' 新建'+labels[kind],'primary')}</header>
    <div class="lk-bar lk-filters">${check('archived','包含归档',archived)}
    ${s.local&&kind==='goal'?check('finance','显示金额目标',finance):''}<small data-count aria-live="polite"></small></div>
    <div data-results></div>`
}
function catalog(data,kind,q,offset) {
  return `<div class="lk-body">${data.items.map(i=>`<a class="lk-row" data-item="${esc(i.ref.id)}" href="${esc(route(i.ref))}">
      <span>${title(i)}<small class="lk-preview">${esc([i.owner,i.description].filter(Boolean).join(' · ').replace(/\s+/g,' ').trim().slice(0,160))}</small></span>
      <small>${status(i)} · ${esc(dates(i))}</small></a>`).join('')||`<p class="lk-empty">${q?'没有匹配的内容，请更换关键词。':'还没有'+labels[kind]+'，可从上方新建。'}</p>`}</div>
    ${offset||data.more?`<footer>${offset?button('prev','上一页'):''}<small>第 ${offset/25+1} / ${Math.ceil(data.total/25)} 页</small>${data.more?button('next','下一页'):''}</footer>`:''}`
}
function historyList(data) {
  const unit=n=>data.item.category==='money'?money(n/100):n
  return data.history.map(h=>`<div class="lk-entry"><strong>${actions[h.action]||'更新'}</strong> ·
    <small>${esc(new Date(h.at*1000).toLocaleString())} · v${h.version}</small>
    ${['archive','review'].includes(h.action)&&h.total?`<p>${unit(h.current)} / ${unit(h.total)}</p>`:''}
    ${h.memo?`<p>${esc(h.memo)}</p>`:''}</div>`).join('')
}
function details(data,section,finance,knowledge) {
  const {item:i,progress:p,links}=data
  const project=i.kind==='project',goal=i.kind==='goal',archived=i.status==='archived'
  const unit=n=>i.category==='money'?money(n/100):n
  const tabs=project?`<nav aria-label="项目分区">${Object.entries(sections).map(([k,v])=>
    `<button type="button" data-tab="${k}" aria-pressed="${section===k}">${v}</button>`).join('')}</nav>`:''
  const progress=project||goal?`<div class="lk-progress"><strong>${unit(p.current)} / ${unit(p.total)}</strong>
    <progress aria-label="完成进度" value="${Math.max(0,Math.min(p.current,p.total))}" max="${p.total||1}"></progress>
    <small>${modes[p.mode]}${project?' · 有任务时按任务计 · 专注 '+Math.floor(p.focusSeconds/60)+' 分 '+p.focusSeconds%60+' 秒':''}</small></div>`:''
  const tools=`<div class="lk-bar">${archived?button('restore','恢复'):button('edit','编辑')+
    (goal?button('review','记录复盘'):i.kind==='tag'?button('merge','合并到…'):i.kind==='inbox'?'<button type="button" class="primary" data-convert>整理与转换</button>':'')+
    button('archive','归档')}${button('delete','删除','line lk-danger')}</div>`
  const head=`<header>${back(routes[i.kind])}${tools}</header><h2>${title(i)}</h2>
    <small>${esc([status(i),dates(i),i.owner].filter(Boolean).join(' · '))}</small>${progress}${tabs}`
  const milestones=i.milestones||[]
  if (section==='activity') return head+historyList(data)
  if (section==='timeline') {
    const points=[{date:i.start,title:'项目开始'},{date:i.end,title:'项目结束'},...milestones,
      ...links.filter(v=>['event','task'].includes(v.ref.kind))]
    return head+(points.filter(m=>m.date).sort((a,b)=>a.date.localeCompare(b.date)).map(m=>
      `<div class="lk-entry"><small>${esc(m.date)}</small>　${m.done?'✓ ':''}${esc(m.title)}</div>`).join('')||'<p>请为项目、里程碑或关联事项设置日期。</p>')
  }
  const filter={tasks:['task'],calendar:['event'],files:['note','document','inbox'],finance:['transaction','budget']}[section]
  const overview=section==='overview'?`<p>${esc(i.description)}</p>${milestones.length?'<h3>里程碑</h3>':''}
    ${milestones.map(m=>`<div class="lk-entry">${m.done?'已完成':'待完成'} · ${esc(m.title)} <small>${esc(m.date)}</small></div>`).join('')}`:''
  const docs=['project','tag'].includes(i.kind)&&['overview','files'].includes(section)
  const financial=s.local&&['project','goal','tag'].includes(i.kind)&&['overview','finance'].includes(section)
  return head+overview+`<header><h3>关联内容</h3>${archived?'':button('link','添加关联','primary')}</header>
    <div class="lk-bar">${docs?check('knowledge','显示知识文档',knowledge):''}
    ${financial?check('finance','显示财务内容',finance):''}</div>
    ${rows(links,v=>!filter||filter.includes(v.ref.kind))}
    ${goal?'<h3>历史复盘与活动</h3>'+historyList(data):''}`
}

export function mountLinks(root,page,id) {
  const kind=Object.keys(routes).find(k=>routes[k]===page),instance=s.instance
  const owner=new AbortController(),{signal}=owner
  let previous=!id&&listPosition?.instance===instance&&listPosition.page===page?listPosition:null
  let section='overview',q=previous?.q||'',offset=previous?.offset||0,archived=!!previous?.archived
  let knowledge=false,finance=!!id&&moneyRoute===id
  moneyRoute=''
  let data,reader,ui
  root.innerHTML=`<section class="lk" data-links-page="${page}"></section>`
  const panel=root.firstElementChild
  if (!id) panel.innerHTML=toolbar(kind,previous?.input??q,archived,finance)
  const results=id?panel:panel.querySelector('[data-results]')
  const count=panel.querySelector('[data-count]')
  const active=()=>!signal.aborted&&instance===s.instance
  const changed=()=>!!(ui&&!ui.signal.aborted&&(ui.busy||ui.dirty)||document.querySelector('#modal[open] #inbox-convert'))
  const canLeave=()=>!changed()
  const save=writer(instance,(ref,body)=>{
    if (!active()) return
    if (body.action==='delete') location.hash=page
    else if (body.action==='create'||body.action==='merge') {
      if (body.item?.category==='money') moneyRoute=ref.id
      location.hash=route(ref)
    } else refresh()
  },signal)
  function render() {
    if (count) count.textContent=`共 ${data.total} 条`
    results.innerHTML=id?details(data,section,finance,knowledge):catalog(data,kind,q,offset)
  }
  async function refresh(moveToFirst=false) {
    if (!active()||changed()) return
    reader?.abort()
    reader=new AbortController()
    const request=AbortSignal.any([signal,reader.signal])
    const params=id?{kind,id}:{kind,q,offset,archived:+archived,limit:25}
    if (finance) params.finance=1
    const focused=document.activeElement
    const toggle=results.contains(focused)&&focused.dataset.toggle
    const action=results.contains(focused)&&focused.dataset.op
    const y=window.scrollY
    if (count) count.textContent=''
    results.innerHTML='<p class="lk-empty" role="status">正在读取…</p>'
    try {
      if (knowledge) { await ensureScope(request);params.knowledge=1 }
      const next=await read(params,instance,request)
      if (request.aborted||!active()) return
      if (next.instance!==instance) throw Error('工作区已变化，请刷新页面')
      if (!id&&offset&&offset>=next.total) {
        offset=Math.max(0,Math.ceil(next.total/25)-1)*25
        return refresh(true)
      }
      data=next
      render()
      if (document.activeElement===document.body) {
        const row=previous&&[...panel.querySelectorAll('[data-item]')].find(el=>el.dataset.item===previous.item)
        if (moveToFirst) {
          window.scrollTo(0,0)
          panel.querySelector('[data-item]')?.focus({preventScroll:true})
        } else if (previous) {
          window.scrollTo(0,previous.y)
          row?.focus({preventScroll:true})
        } else if (toggle || action) {
          const selector=toggle?'[data-toggle="'+toggle+'"]':'[data-op="'+action+'"]'
          window.scrollTo(0,y)
          const target=panel.querySelector(selector)||panel.querySelector('[data-op=edit],[data-op=restore],[name=q]')
          target?.focus({preventScroll:true})
        }
      }
      previous=null
    } catch(err) {
      if (!request.aborted&&active()) results.innerHTML=`${id?back(page):''}<p role="alert">${esc(readError(err))}</p>
        <div class="lk-bar">${button('refresh','重试')}${knowledge?check('knowledge','显示知识文档',true):''}
        ${id&&s.local&&(finance||kind==='goal')?check('finance','显示财务内容',finance):''}</div>`
    }
  }
  panel.onsubmit=e=>{
    e.preventDefault()
    e.stopPropagation()
    q=e.target.elements.q.value
    previous=null
    offset=0
    refresh()
  }
  panel.onchange=e=>{
    const key=e.target.dataset.toggle
    if (!key) return
    if (key==='archived') archived=e.target.checked
    if (key==='knowledge') knowledge=e.target.checked
    if (key==='finance') finance=e.target.checked
    offset=0
    refresh()
  }
  panel.onclick=async e=>{
    const item=e.target.closest('[data-item]')
    if (item&&finance) moneyRoute=item.dataset.item
    const b=e.target.closest('button[type=button]')
    if (!b||!active()) return
    const {op,tab,open}=b.dataset
    if (tab) {
      section=tab
      render()
      panel.querySelector('[aria-pressed=true]').focus({preventScroll:true})
      return
    }
    if (op==='refresh') return refresh()
    if (op==='next'||op==='prev') {offset+=op==='next'?25:-25;return refresh(true)}
    if (op==='new') {ui=editor({kind},signal,save);return}
    const i=data.item
    if (op==='edit') ui=editor(i,signal,save)
    else if (op==='merge'||op==='link') {
      const initial={tasks:'task',calendar:'event',files:'document',finance:'transaction'}[section]
      ui=picker(i.ref,signal,async (layer,change)=>{
        if (change.target.kind==='document') knowledge=true
        if (change.finance) finance=true
        if (i.category==='money') change.finance=true
        await save(layer,change)
      },op==='merge',initial)
    } else if (b.hasAttribute('data-convert')) openConvert(i,{instance,signal,refresh})
    else if (open!=null) {
      b.disabled=true
      try {
        const v=data.links[open]
        if (v.category==='money') moneyRoute=v.ref.id
        await openView(v,signal)
      } catch(err) {if (active()) toast(err.message,'error')}
      finally { b.disabled=false }
    } else if (op?.startsWith('unlink-')) ui=confirmChange(i.ref,signal,save,'unlink',data.links[+op.slice(7)].ref,finance)
    else if (op) ui=confirmChange(i.ref,signal,save,op,undefined,i.category==='money')
  }
  window.addEventListener('daybook:links-changed',e=>{
    if (e.detail?.origin!==signal&&e.detail?.instance===instance&&!ui?.busy&&!document.querySelector('#modal[open] #inbox-convert')&&!id&&(!ui||ui.signal.aborted)) refresh()
  },{signal})
  window.addEventListener('daybook:knowledge-invalid',()=>{knowledge=false;refresh()},{signal})
  function leave() {
    const convert=document.querySelector('#modal[open] #inbox-convert')
    if (convert) return convert.canLeave?.() ?? false
    return canLeave()||(!ui?.busy&&confirm('有未保存的内容，确定离开？'))
  }
  function destroy(destination='') {
    if (destination!==page&&!destination.startsWith(page+'/')) listPosition=undefined
    else if (!id) listPosition={instance,page,q,offset,archived,y:window.scrollY,
      input:panel.querySelector('[name=q]').value,item:document.activeElement?.dataset.item}
    owner.abort()
    panel.remove()
  }
  return {refresh,changed,canLeave,leave,destroy}
}
