import { api } from '../../shared/api.js'
import { esc } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { requestId } from '../tasks/drafts.js'
import { action } from './source-dialog.js'

const names={email:'邮件',wecom:'企业微信',feishu:'飞书',qq:'QQ',wechat:'微信',dingtalk:'钉钉'}
const states={queued:'等待发送',sending:'发送中',sent:'已发送',failed:'失败',expired:'已过期',
  cancelled:'已取消',unknown:'结果不确定，请核对收件端'}
const units={minute:'分钟',hour:'小时',day:'天'}
const options=(keys,labels,selected)=>keys.map(k=>
  `<option value="${esc(k)}"${k===selected?' selected':''}>${esc(labels[k]||k)}</option>`).join('')

export async function reminders(dialog,m,event,refresh) {
  const d=dialog.open('日程提醒','正在读取提醒…')
  if (!d) return
  const {id,occurrenceId,version}=event
  const {instance}=m
  try {
    const query=new URLSearchParams({instance,id,occurrenceId})
    const data=await api('calendar/reminders?'+query,undefined,undefined,d.signal)
    if (!d.current()) return
    if (data.instance!==instance || version!==data.version || !data.rules) {
      d.render('日程或权限已变化，请刷新后重试。',{})
      return
    }
    render(d,data,{id,instance,occurrenceId,version},refresh)
  } catch(e) { d.message(e.message) }
}

function render(d,data,header,refresh) {
  const {rules,times,channels,allDay,series,history}=data
  const format=row=>`<li>${esc(new Date(row.fireAt*1000).toLocaleString())} · ${esc(names[row.channel]||row.channel)}
    · ${esc(states[row.state])}（${row.attempts} 次）</li>`
  const actions={add:()=>add({value:allDay?0:10,unit:allDay?'day':'minute',clock:'09:00',channel:channels[0]}),save}
  const historyHTML=history.length?`<h4>本次投递记录 · 设备时间</h4><ul class="cw-deliveries">${history.map(format).join('')}</ul>`:''
  const heading=`<h3>${esc(data.title)}</h3><small>${series?'整个重复系列':'本次日程'} · ${esc(data.timezone)}</small>`
  if (!channels.length) {
    d.render(heading+'<p>还没有可用的通知渠道。请先在本机设置中绑定。</p>'+
      '<div class="ct-actions"><a class="primary" href="#settings">前往设置</a></div>'+historyHTML,{})
    return
  }
  d.render(heading+`<p>按${allDay?'全天钟点':'开始时间'}计算，提前 0 表示准时。最多 8 条，最长提前 30 天。</p>
    <div class="cw-rules"></div>
    <div class="ct-actions">${action('add','添加提醒')}${action('save','保存提醒','primary')}</div>
    <small>移除全部后保存即可关闭。外发包含时间和标题，需要后台运行。改期后新的未来时刻会重新提醒。解绑或更换渠道后请重新设置。</small>`+historyHTML,actions)
  const list=d.find('.cw-rules')
  const addButton=d.find('[data-source-action=add]')
  const update=()=>{ addButton.hidden=list.children.length>=8 }
  let number=0
  function add(rule,at) {
    if (list.children.length>=8) return
    const key='remove-'+(++number)
    list.insertAdjacentHTML('beforeend',`<div class="cw-rule">
      <label>提前<input type="number" name="value" min="0" max="43200" step="1" required value="${rule.value}"></label>
      <label>单位<select name="unit">${options(Object.keys(units),units,rule.unit)}</select></label>
      <label>渠道<select name="channel">${options(channels,names,rule.channel)}</select></label>
      ${allDay?`<label>全天钟点<input type="time" name="clock" required value="${esc(rule.clock)}"></label>`:''}
      ${action(key,'移除')}${at?`<small>已保存的本次触发时间 · ${esc(at)}</small>`:''}
    </div>`)
    const row=list.lastElementChild
    actions[key]=()=>{ row.remove(); delete actions[key]; update(); addButton.focus() }
    update()
    if (!at) row.querySelector('input').focus()
    row.dataset.clock=rule.clock
  }
  rules.forEach((rule,i)=>add(rule,times[i]))
  const read=()=>Array.from(list.children,row=>{
    const get=name=>row.querySelector('[name='+name+']')?.value
    return {value:get('value'),unit:get('unit'),channel:get('channel'),clock:get('clock')??row.dataset.clock}
  })
  const initial=JSON.stringify(read())
  d.protect(()=>initial!==JSON.stringify(read()))
  function save() {
    for (const input of list.querySelectorAll('input')) if (!input.reportValidity()) return
    const body={...header,requestId:requestId(),rules:read().map(r=>({...r,value:Number(r.value)}))}
    return d.write(async signal=>{
      const result=await api('calendar/reminders',body,undefined,signal)
      if (!d.current()) return
      d.close()
      toast(result.refreshRequired?'提醒版本已变化，请重新核对':body.rules.length?'提醒已保存':'提醒已关闭')
      return refresh()
    })
  }
}
