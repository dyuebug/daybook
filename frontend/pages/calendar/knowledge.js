import { api, knowledgeScope } from '../../shared/api.js'
import { esc } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { requestId } from '../tasks/drafts.js'
import { action } from './source-dialog.js'

const read=(path,signal)=>api('knowledge/'+path,undefined,undefined,signal)
export async function ensureScope(signal) {
  if (!knowledgeScope()) await read('scope',signal)
  const scope=knowledgeScope()
  if (!scope) throw new Error('请刷新后重新打开知识库。')
  return scope
}

export function openDocument({bookId,instanceId},id) {
  if (!instanceId || instanceId!==knowledgeScope()?.instanceId) return toast('知识库实例已变化，请刷新。')
  location.hash='knowledge/'+encodeURIComponent(bookId)+'/'+encodeURIComponent(id)
}

const target=(targetInstance,targetId,targetVersion)=>({kind:'knowledge',targetInstance,targetId,targetVersion})

export async function knowledgeActions(d,context) {
  const {event,get,mutate}=context
  const heading='<h4>知识库</h4>'
  try {
    const scope=await ensureScope(d.signal)
    const {id,occurrenceId}=event
    const {relations}=await get('relations',{id,occurrenceId,knowledge:1},d.signal)
    const actions={
      pickDoc:()=>chooseBook(d,context,scope,relations,false),
      meeting:()=>chooseBook(d,context,scope,relations,true),
    }
    const list=relations.map((r,i)=>{
      const {targetInstance,targetId,bookId,version,relationRef}=r
      const fields=r.unavailable?{kind:'knowledge',targetInstance,relationRef}:target(targetInstance,targetId,version)
      actions['unlinkKB-'+i]=()=>mutate(d,event,fields,false)
      if (!r.unavailable) actions['knowledge-'+i]=()=>{
        d.close()
        openDocument({bookId,instanceId:targetInstance},targetId)
      }
      return '<div class="cw-relation">'+(r.unavailable?'<span>关联不可用</span>':
        action('knowledge-'+i,r.title,'plain'))+action('unlinkKB-'+i,'解除')+'</div>'
    }).join('')
    return {actions,html:heading+list+'<div class="ct-actions">'+action('pickDoc','关联已有文档')+
      action('meeting','创建会议记录','soft')+'</div>'}
  } catch(e) {
    return {html:heading+'<p>'+esc(e.message)+'</p>'}
  }
}

export async function chooseBook(d,context,scope,relations,meeting) {
  d.render('正在读取知识库…',{})
  try {
    const books=await read('books',d.signal)
    if (!d.current()) return
    if (!books.length) return d.render('<p>请先创建知识库。</p>'+action('books','进入知识库'),{
      books:()=>{d.close();location.hash='knowledge'},
    })
    const select='<label>知识库<select data-kb-book>'+books.map(b=>
      '<option value="'+esc(b.id)+'">'+esc(b.name)+(b.archived?'（已归档）':'')+'</option>').join('')+'</select></label>'
    if (meeting) return meetingForm(d,context,scope,select)
    const linked=new Set(relations.map(r=>r.targetId))
    browse(d,context,scope,select,linked)
  } catch(e) { d.message(e.message) }
}

// 只按层读节点。切书或进入目录立即清空旧按钮，迟到的目录不能替换新选择。
function browse(d,{mutate,event},scope,select,linked) {
  const actions={}
  d.render('<h3>关联已有文档</h3>'+select+'<div class="ct-kids"></div>',actions)
  const book=d.find('[data-kb-book]'), list=d.find('.ct-kids')
  let seq=0
  async function load(path) {
    const mine=++seq
    const parent=path.at(-1)
    d.message('')
    list.textContent='正在读取目录…'
    for (const key of Object.keys(actions)) delete actions[key]
    try {
      const query=new URLSearchParams({bookId:book.value,parentId:parent?.id||''})
      const {nodes}=await read('tree?'+query,d.signal)
      if (!d.current() || mine!==seq) return
      actions.up=()=>load(path.slice(0,-1))
      const rows=nodes.map((n,i)=>{
        if (n.kind==='folder') {
          actions['folder-'+i]=()=>load([...path,n])
          return action('folder-'+i,'目录 · '+n.title+' ›','plain')
        }
        if (linked.has(n.id)) return '<p>已关联 · '+esc(n.title)+'</p>'
        actions['doc-'+i]=()=>mutate(d,event,target(scope.instanceId,n.id,n.revision),true)
        return action('doc-'+i,n.title,'plain')
      }).join('')
      list.innerHTML=(parent?action('up','‹ 上一级 · '+parent.title,'soft'):'')+
        (rows || '<p>当前目录为空</p>')
    } catch(e) {
      if (!d.current() || mine!==seq) return
      actions.retryTree=()=>load(path)
      list.innerHTML=action('retryTree','重试')
      d.message(e.message)
    }
  }
  book.addEventListener('change',()=>load([]))
  load([])
}

function meetingForm(d,{day,title,instance,event},scope,select) {
  const initial=Array.from(day+' · '+title+' 会议记录').slice(0,200).join('')
  d.render('<h3>新建关联会议记录</h3>'+select+
    '<label>文档标题<input data-kb-title value="'+esc(initial)+'" required></label>'+
    '<p>保存至所选知识库的根目录，关联本次日程后打开文档。</p>'+
    action('createMeeting','创建并打开','primary'),{createMeeting})
  const field=d.find('[data-kb-title]')
  d.protect(()=>field.value!==initial)
  function createMeeting() {
    const title=field.value.trim()
    if (!title || Array.from(title).length>200) {
      field.focus()
      return d.message('请填写 1 至 200 个字符的标题。')
    }
    const create={...scope,bookId:d.find('[data-kb-book]').value,title,requestId:requestId(),
      body:day+'\n\n## 议题\n\n## 讨论记录\n\n## 决议与后续行动\n'}
    const link={...event,instance,requestId:requestId()}
    let doc
    d.write(async signal=>{
      if (!doc) doc=await api('knowledge/documents/create',create,undefined,signal)
      if (!d.current()) return
      const visit=()=>{d.close();openDocument(doc,doc.id)}
      d.protect(null)
      try {
        await api('calendar/relations/link',{...link,...target(doc.instanceId,doc.id,doc.revision)},undefined,signal)
      } catch(e) {
        if (!e.status || e.status>=500 || e.status===408) throw e
        d.render('<p>文档已创建，关联失败。可重新打开日程，选择关联已有文档。</p>'+
          action('visit','打开文档'),{visit})
        return d.message(e.message)
      }
      if (d.current()) visit()
    })
  }
}
