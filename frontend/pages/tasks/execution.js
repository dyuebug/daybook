import { esc } from '../../shared/ui.js'
import { openRelated } from '../links/entries.js'
import { duration } from './focus-time.js'
import { stamp } from './views.js'
import { requestId } from './drafts.js'
import { blockText, taskBlocks } from './time-block.js'
import { sourceDialog, action } from '../calendar/source-dialog.js'
import { ensureScope, chooseBook, openDocument } from '../calendar/knowledge.js'

const status = {todo:'待办',doing:'进行中',done:'已完成'}
const label = {create:'创建',baseline:'升级快照',edit:'更新',block:'执行安排',estimate:'调整估时',
  status:'状态变化',delete:'删除或恢复',archive:'归档或恢复',due:'调整截止',document:'文档关联',relation:'任务依赖'}
const minutes = seconds => Math.round(seconds / 6) / 10 + ' 分钟'

export function executionDetails(root,panel,{store,signal,layer,toast}) {
  const {model:m} = store
  const dialog = sourceDialog(root,{signal,valid:()=>!signal.aborted})
  const modal = root.querySelector('#cw-source')
  modal.addEventListener('close',()=>{ if (!modal.open) layer.filterOpen(false) },{signal})
  function paint(t) {
    const box = panel.querySelector('.tk-execution')
    if (!box) return
    const seconds = panel.querySelector('#task-focus span')?.dataset.seconds
    const key = [t.id,t.version,t.status].join('/')
    const blocks=taskBlocks(t)
    const planned=blocks.reduce((n,b)=>n+b.endAt-b.startAt,0)
    const remaining = t.estimateMinutes && seconds!=null ? ' · 剩余估时 '+duration(Math.max(0,t.estimateMinutes*60-seconds)) : ''
    panel.querySelector('[data-segment=add]').hidden = !t.timeBlock || t.status==='done'
    // 专注统计异步返回时仅更新小计，保持执行段按钮的键盘焦点。
    if (box.dataset.key!==key) {
      box.dataset.key=key
      box.innerHTML = blocks.slice(1).map((b,i)=>`<div>
        <button type="button" data-segment="${b.blockId}" aria-haspopup="dialog" ${t.status==='done'?'disabled':''}>第 ${i+2} 段 · ${esc(blockText(b))}</button>
        <button type="button" data-segment="${b.blockId}" data-locate aria-label="在日历定位第 ${i+2} 段">定位</button></div>`).join('')+'<small></small>'
    }
    box.querySelector('small').textContent = `计划合计 ${minutes(planned)}（${blocks.length} 段）${remaining}`
  }
  async function open(kind) {
    const id=m.selected
    const t=await m.drafts.flush(id)
    if (!t || signal.aborted || id!==m.selected || store.locked(id) || m.drafts.state(id).status!=='saved') return
    if (kind==='links') return openRelated(panel.querySelector('[data-execution=links]'),
      {kind:'task',instance:m.instance,id:String(id),version:t.version},()=>!signal.aborted && id===m.selected)
    const docs=kind==='documents'
    const d=dialog.open(docs?'关联文档':'任务动态','正在读取…')
    if (!d) return
    layer.filterOpen(true)
    const path='/'+id+'/'+kind
    const instance=m.instance
    async function load(before) {
      try {
        const scope=docs && await ensureScope(d.signal)
        const data=await store.request(path+'?'+new URLSearchParams({instance,...(before?{before}:{})}),undefined,d.signal)
        if (!d.current()) return
        if (data.instance!==instance || data.version!==t.version) throw Error('任务已变化，请重新读取详情')
        if (!docs) {
          historyPage(d,data,load,m.zone)
          const holder=d.find('[data-focus-log]')
          try {
            const detail=await store.request('/focus?'+new URLSearchParams({instance,taskId:id,sessions:1}),undefined,d.signal)
            if (!d.current() || !holder.isConnected) return
            if (detail.instance!==instance || detail.taskId!==id || !detail.sessions) throw Error()
            d.find('[data-actual]').textContent=duration(detail.totalSeconds)
            const sessions=detail.sessions.map(s=>`<li>${s.mode==='countup'?'正计时':'番茄'} · ${duration(s.elapsed)}
              <small>${esc(stamp(s.startedAt,m.zone))}</small></li>`)
            holder.innerHTML=sessions.length?'<ol class="tk-history">'+sessions.join('')+'</ol>':'暂无已完成的专注'
          } catch {
            if (d.current() && holder.isConnected) {
              d.find('[data-actual]').textContent='暂不可用'
              holder.textContent='专注记录暂不可用'
            }
          }
          return
        }
        function mutate(_dialog,_task,doc,link) {
          const body={instance,version:t.version,requestId:requestId(),targetInstance:scope.instanceId,
            ...(link ? {action:'link',targetId:doc.targetId,revision:doc.targetVersion} : {action:'unlink',linkId:doc.linkId})}
          return d.write(async abort=>{
            const result=await store.request(path,body,abort)
            if (!d.current()) return
            d.close()
            store.applySchedule(result)
            toast(link?'已关联文档':'已解除关联')
          })
        }
        const links=data.links||[]
        const actions={pick:()=>chooseBook(d,{mutate,event:t},scope,links,false)}
        const list=links.map((r,i)=>{
          actions['open'+i]=()=>{d.close();openDocument({bookId:r.bookId,instanceId:scope.instanceId},r.targetId)}
          actions['remove'+i]=()=>mutate(d,t,r,false)
          return '<div class="cw-relation">'+(r.targetId?action('open'+i,r.title,'plain'):'文档不可用')+action('remove'+i,'解除')+'</div>'
        }).join('')
        d.render((list||'<p>尚未关联文档</p>')+action('pick','选择已有文档','primary'),actions)
      } catch(e) {
        if (d.current()) d.render('<p>'+esc(e.message)+'</p>'+action('retry','重试'),{retry:()=>load(before)})
      }
    }
    await load()
  }
  return {paint,open,leave:dialog.leave}
}

function historyPage(d,data,load,zone) {
  const rows=data.items.map(r=>`<li>${label[r.action]||'更新'} · ${status[r.status]} · ${r.estimate} 分钟
    <small>${esc(stamp(r.at,zone))} · v${r.version}${r.due?' · 截止 '+esc(r.due):''}</small></li>`)
  d.render(`<p>${data.baseline?'升级时':'原始'}估时 ${data.originalEstimate} 分钟 · 实际专注 <span data-actual>读取中…</span></p>
    <details><summary>专注记录 · 最近 20 次</summary><div data-focus-log>正在读取…</div></details>
    <ol class="tk-history">${rows.join('')}</ol>${data.before?action('older','更早记录'):''}`,
    {older:()=>load(data.before)})
}
