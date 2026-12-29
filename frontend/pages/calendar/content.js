import { api } from '../../shared/api.js'
import { add } from '../../shared/dates.js'
import { esc } from '../../shared/ui.js'
import { openNote } from '../../app/note-dialog.js'
import { toast } from '../../app/dialog.js'
import { requestId } from '../tasks/drafts.js'
import { knowledgeActions } from './knowledge.js'
import { action } from './source-dialog.js'

export function calendarContent(dialog,m,{valid,refresh,get}) {
  const {instance}=m
  const target=n=>({kind:'note',targetId:String(n.id),targetInstance:instance,targetVersion:n.version})

  function compose(day,event) {
    openNote({date:day},saved=>{
      if (!valid()) return
      if (saved && event) {
        const d=dialog.open('关联备忘录','<p>备忘录已保存，正在关联日程…</p>')
        return mutate(d,event,target(saved),true)
      }
      return refresh()
    })
  }

  async function note(id) {
    const d=dialog.open('打开备忘录','正在读取…')
    if (!d) return
    try {
      const data=await api('notes/detail?'+new URLSearchParams({instance,id}),undefined,undefined,d.signal)
      if (!d.current()) return
      if (data.instance!==instance || String(data.note.id)!==String(id) || !(data.note.version>0))
        return d.message('记录已变化，请刷新。')
      d.close()
      openNote(data.note,()=>valid() && refresh())
    } catch(e) { d.message(e.message) }
  }

  function mutate(d,event,fields,link) {
    if (!link && !confirm('确定解除关联？原件会保留。')) return
    const body={...event,...fields,instance,requestId:requestId()}
    return d.write(async signal=>{
      await api('calendar/relations/'+(link?'link':'unlink'),body,undefined,signal)
      if (!d.current()) return
      d.close()
      toast(link?'已关联日程':'已解除关联')
      return refresh()
    })
  }

  async function relations(event,day,title) {
    const d=dialog.open('关联内容','正在读取…')
    if (!d) return
    try {
      const {id,occurrenceId}=event
      const [notes,kb]=await Promise.all([
        get('relations',{id,occurrenceId},d.signal),
        knowledgeActions(d,{day,title,instance,event,get,mutate}),
      ])
      const {relations}=notes
      if (!d.current()) return
      const actions={
        ...kb.actions,
        newNote:()=>{d.close();compose(day,event)},
        existing:()=>selectNote(d,event,day,relations),
      }
      const list=relations.map(({kind,targetId,targetInstance,title,version},i)=>{
        actions['note-'+i]=()=>note(targetId)
        actions['unlink-'+i]=()=>mutate(d,event,{kind,targetInstance,targetId,targetVersion:version},false)
        return '<div class="cw-relation">'+action('note-'+i,title || '未命名备忘录','plain')+
          action('unlink-'+i,'解除','line')+'</div>'
      }).join('')
      d.render('<h3>'+esc(title)+'</h3><small>'+esc(day)+' · 仅关联本次日程</small>'+
        '<h4>备忘录</h4>'+(list || '<p>还没有关联的备忘录</p>')+
        '<div class="ct-actions">'+action('newNote','新建关联备忘录','primary')+
        action('existing','关联当天备忘录')+'</div><small>新建时，保存并返回后关联。</small>'+kb.html,actions)
    } catch(e) { d.message(e.message) }
  }

  async function selectNote(d,event,day,relations) {
    d.render('正在读取当天备忘录…',{})
    try {
      const {items}=await get('range',{from:day,until:add(day,1),sources:'note'},d.signal)
      const linked=new Set(relations.filter(r=>r.kind==='note').map(r=>r.targetId))
      const actions={}
      const list=items.filter(n=>!linked.has(n.sourceId)).map((n,i)=>{
        actions[i]=()=>mutate(d,event,target({id:n.sourceId,version:n.version}),true)
        return action(i,n.title)
      }).join('')
      d.render('<h3>'+esc(day)+' · 选择备忘录</h3><div class="ct-actions">'+
        (list || '没有可关联的备忘录')+'</div>',actions)
    } catch(e) { d.message(e.message) }
  }
  return {note,compose,relations}
}
