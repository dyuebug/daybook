import { api } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { openRelated } from '../links/entries.js'
import { esc } from '../../shared/ui.js'
import { requestId } from '../tasks/drafts.js'
import { duration } from '../tasks/focus-time.js'
import { action } from './source-dialog.js'

export function focusDetail(dialog,item,tasks) {
  const f=item.focus, instance=s.instance
  const state={finished:'已结束',paused:'已暂停',running:'进行中'}[f.state]
  const d=dialog.open('实际专注',`<h3>${esc(item.title)}</h3>
    <div class="ct-plan">
      <b>${f.mode==='countup'?'正计时':'番茄专注'} · ${esc(state)}</b>
      <span>${esc(item.start.replace('T',' '))}<br>至 ${esc(item.end.replace('T',' '))}</span>
      <span>当前片段 · ${duration(f.seconds)}</span>
      ${f.eventId?'<small>关联日程 · '+esc(f.occurrenceId==='single'?'单次':f.occurrenceId)+'</small>':''}
    </div><div class="ct-actions">
      ${f.taskId?action('task','任务 · '+f.taskTitle):''}
      ${f.state==='finished'?action('links','全局标签'):''}
      ${action('history','专注记录')}${action('insights','效率复盘','primary')}</div>`,{
    task:()=>{d.close();tasks.show(f.taskId)},
    links:()=>openRelated(d.find('[data-source-action=links]'),{kind:'focus',instance,id:String(item.sourceId)},d.current),
    history:()=>{d.close();location.hash='focus'},
    insights:()=>{d.close();location.hash='insights'},
  })
}

export function startFocus(dialog,m,event) {
  const d=dialog.open('开始番茄专注','')
  if (!d) return
  let command
  const view=()=>{d.close();location.hash='focus'}
  const status=text=>d.render('<p>'+esc(text)+'</p>'+action('view','查看专注','primary'),{view})
  d.write(async signal=>{
    if (!command) {
      const f=await api('tasks/focus?instance='+encodeURIComponent(m.instance),undefined,undefined,signal)
      if (!d.current()) return
      if (f.instance!==m.instance) return status('数据已切换，请刷新。')
      if (f.active) return status('已有专注或休息进行中，已保留当前计时。')
      command={action:'start',mode:'pomodoro',instance:m.instance,version:f.version,requestId:requestId(),event}
    }
    const result=await api('tasks/focus',command,undefined,signal)
    if (!d.current()) return
    const a=result.active
    if (result.instance!==m.instance || !a || result.version!==command.version+1 ||
      (event && (a.eventId!==event.id || a.occurrenceId!==event.occurrenceId)))
      return status('专注状态已改变，请在专注页核对。')
    view()
  })
}
