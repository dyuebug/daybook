import { api } from '../../shared/api.js'
import { check, field } from '../../shared/forms.js'
import { esc } from '../../shared/ui.js'
import { priorityNames } from './task-panel.js'
import { readRule, ruleFields, showRule } from './editor-rule.js'
import { action } from './source-dialog.js'

const names = {event:'新建日程',task:'新建待办',agenda:'日程查询',free:'未来空闲时间',conflicts:'冲突检查',
  schedule:'安排待办',today:'今日安排建议',tomorrow:'明日安排建议',review:'周时间复盘'}
const samples = ['明天下午两点开会一小时','每周一早上九点开例会','添加待办，周五前提交报告',
  '明天有什么日程？','未来七天有哪些空档？','下周上午安排未排程任务','检查明天的冲突',
  '建议今天的安排','建议明天的安排','复盘上周时间']
const pair = (a,b)=>'<div class="cw-pair">'+a+b+'</div>'
const zoneName = zone=>zone==='Local'?'服务器本地时间':esc(zone)
const zones = p=>'日历时区 · '+zoneName(p.zone)+(p.taskZone!==p.zone?'　任务时区 · '+zoneName(p.taskZone):'')
const list = (lines,cls)=>lines?.length?`<ul class="${cls}">${lines.map(line=>'<li>'+esc(line)+'</li>').join('')}</ul>`:''

function editor(i) {
  const {kind}=i
  const duration=label=>field('duration',label,i.duration||'','number','min="1" step="1"')
  const date=label=>field('startDate',label,i.date,'date','required')
  if (kind==='event') return field('title','日程名称',i.title,'text','required')+
    pair(date('开始日期'),check('allDay','全天',i.allDay))+
    pair(field('time','开始时间',i.time,'time'),duration('时长（分钟）'))+
    ruleFields({startDate:i.date,rule:i})
  if (kind==='task') return field('title','任务名称',i.title,'text','required')+
    pair(field('dueDate','截止日期',i.dueDate,'date'),field('time','截止时间',i.time,'time'))+
    pair(`<label>优先级<select name="priority">${priorityNames.map((name,n)=>
      `<option value="${n}" ${+i.priority===n?'selected':''}>${name}</option>`).join('')}</select></label>`,duration('估时（分钟）'))
  if (kind==='review') return date('选择要复盘的一周中的任一天')
  const plan=['today','tomorrow','schedule'].includes(kind)
  return (['today','tomorrow'].includes(kind)?'':pair(date('开始日期'),field('until','结束日期（含当天）',i.until,'date')))+
    pair(field('after','不早于',i.after,'time'),field('before','不晚于',i.before,'time'))+
    (plan?field('preference','任务标题包含',i.preference)+pair(duration('默认估时（分钟）'),
      field('habitMinutes','每项习惯预留（分钟）',i.habitMinutes,'number','required min="1" max="180" step="1"')):
      kind==='free'?duration('最短空档（分钟）'):duration('从起始时刻起的分钟数（与结束时刻二选一）'))
}

function filters(i) {
  if (['event','task','review'].includes(i.kind)) return ''
  const durationLabel=i.kind==='free'?'最短空档':['agenda','conflicts'].includes(i.kind)?'时长':'默认估时'
  const parts=[i.after && '从 '+i.after,i.before && '至 '+i.before,i.duration && durationLabel+' '+i.duration+' 分钟',
    i.preference && '任务标题包含「'+i.preference+'」'].filter(Boolean)
  return '<small>'+esc(['含隐藏日历和待办执行块',...parts].join(' · '))+'</small>'
}

function readIntent(form,kind) {
  const f=form.elements
  const result={kind}
  for (const key of ['time','title','priority','dueDate','after','before','preference']) {
    if (f[key]?.value.trim() && !f[key].disabled) result[key]=f[key].value.trim()
  }
  if (f.habitMinutes) result.habitMinutes=+f.habitMinutes.value
  if (f.startDate) result.date=f.startDate.value
  if (f.duration?.value && !f.duration.disabled) result.duration=+f.duration.value
  if (kind==='event') return {...result,allDay:f.allDay.checked,...readRule(f)}
  if (f.until?.value) result.until=f.until.value
  return result
}

export function calendarAssistant(dialog,m,get,refresh) {
  if (!m.prefs.canManage) return
  const d=dialog.open('智能日历','<p role="status">正在读取默认模型…</p>')
  if (!d) return
  const {instance}=m
  let model, text='', pending
  d.signal.addEventListener('abort',()=>pending?.abort(),{once:true})
  function compose() {
    d.render(`<div class="cw-ai">
      <div class="ct-plan"><strong>${esc(model.model)}</strong><small>${zones(model)}</small>
      <small>只发送本次输入、当前日期、时区和每周起始日。日程、待办和习惯由本机查询。请勿输入无关隐私。</small></div>
      <label>你想做什么？<textarea rows="3" data-ai-text placeholder="例如，明天下午两点开会一小时">${esc(text)}</textarea></label>
      <details><summary>试试这些说法</summary><div class="ct-actions">${samples.map((s,n)=>action('sample'+n,s)).join('')}</div></details>
      <div class="ct-actions">${action('reload','刷新模型')}${action('parse','发送并预览','primary')}</div>
      <small>确认前不会写入。按 Ctrl + Enter 也可预览。</small></div>`,{
      parse,
      reload:()=>{text=input.value;readModel()},
      ...Object.fromEntries(samples.map((s,n)=>['sample'+n,()=>{
        if (input.value.trim() && !confirm('使用示例替换当前输入？')) return
        input.value=s
        input.focus()
      }])),
    })
    const input=d.find('[data-ai-text]')
    input.focus()
    input.onkeydown=e=>{
      if (e.key==='Enter' && (e.ctrlKey || e.metaKey) && !e.isComposing && !e.repeat) {e.preventDefault();parse()}
    }
    d.protect(()=>!!input.value.trim())
    function parse() {
      text=input.value.trim()
      if (!text) return d.message('请先输入需求。')
      preview({text,modelToken:model.modelToken})
    }
  }
  async function readModel() {
    const form=d.find('fieldset')
    if (form.disabled) return
    form.disabled=true
    try {
      const zone=Intl.DateTimeFormat().resolvedOptions().timeZone
      model=await get('ai/model',{zone},d.signal)
      if (d.current()) compose()
    } catch(e) {
      if (model) return d.message(e.message)
      if (d.current()) d.render(`<p>${esc(e.message)}</p><small>在设置中检查 Agent 助手模型服务，或继续手动安排日程。</small>
        <div class="ct-actions"><a class="soft" href="#settings">打开设置</a>${action('reload','刷新模型')}${action('close','返回日历')}</div>`,{reload:readModel})
    } finally {
      form.disabled=false
    }
  }
  async function preview(input) {
    if (pending) return
    const form=d.find('fieldset')
    form.disabled=true
    const ctrl=pending=new AbortController()
    const timeout=setTimeout(()=>ctrl.abort(),35000)
    d.message(input.text?'正在解析，请稍候…':'正在本机重新校验…')
    try {
      const p=await api('calendar/ai/preview',{instance,...input},undefined,ctrl.signal)
      if (!d.current() || ctrl.signal.aborted) return
      if (p.instance!==instance) throw new Error('数据已切换，请重新打开日历。')
      show(p)
    } catch(e) {
      d.message(ctrl.signal.aborted?'预览超时，请稍后重试。':e.message)
    } finally {
      clearTimeout(timeout)
      form.disabled=false
      pending=null
    }
  }
  function show(p) {
    const {intent,token}=p, rows=p.rows||[], {kind}=intent
    let changed=false
    d.render(`<div class="cw-ai">
      <h3>${esc(names[kind])}</h3><small>${zones(p)}</small>${filters(intent)}
      ${list(p.notes,'ct-plan')}<details class="cw-ai-edit"><summary>调整条件与默认值</summary>
      <form>${editor(intent)}<div class="ct-actions">${action('revise','在本机重新校验','soft')}</div></form></details>
      <div class="cw-ai-result">
      ${list(p.lines,'cw-ai-lines')}
      ${rows.length?'<h4>勾选要写入的变更</h4>':p.lines?.length?'':'<p>暂无符合条件的结果。</p>'}
      ${rows.map((r,n)=>`<label class="cw-ai-row">
        <input type="checkbox" data-ai-row="${n}" ${r.conflicts?.length?'disabled':''}>
        <span><strong>${esc(r.title)}</strong><small>${esc(r.detail)}</small>
        ${r.conflicts?.length?'<b class="danger">冲突，需调整</b>'+list(r.conflicts,'cw-ai-conflict'):'<small>未发现冲突</small>'}</span></label>`).join('')}
      ${rows.length?'<small>预览有效期至 '+esc(new Date(p.expiresAt).toLocaleTimeString('zh-CN'))+'（设备时间）</small>':''}
      </div><div class="ct-actions">${action('back','返回输入')}
        ${rows.some(r=>!r.conflicts?.length)?action('save','确认写入所选','primary'):''}</div>
      </div>`,{
      back:()=>{if (!changed || confirm('放弃调整，返回原输入？')) compose()},
      revise:()=>{if (form.reportValidity()) preview({token,intent:readIntent(form,kind)})},
      save,
    })
    const form=d.find('form'), f=form.elements, button=d.find('[data-source-action="save"]')
    const choices=[...d.find('.cw-ai-result').querySelectorAll('[data-ai-row]')]
    const selected=()=>choices.filter(box=>box.checked && !box.disabled).map(box=>rows[box.dataset.aiRow])
    d.protect(()=>changed || !!rows.length)
    let start=intent.date
    function sync() {
      if (kind==='event') {
        showRule(f,start)
        start=f.startDate.value
        for (const input of [f.time,f.duration]) input.disabled=input.parentElement.hidden=f.allDay.checked
      }
      if (button) button.disabled=changed || !selected().length
    }
    form.onsubmit=e=>{e.preventDefault();e.stopPropagation()}
    form.oninput=()=>{
      changed=true
      d.find('.cw-ai-result').hidden=true
      d.message('调整后请重新校验，之前的预览已失效。')
      sync()
    }
    for (const box of choices) box.onchange=sync
    sync()
    function save() {
      const pick=selected()
      if (changed || !pick.length || pending) return
      const body={instance,token,confirmed:true,selected:pick.map(r=>r.id)}
      d.write(async signal=>{
        const result=await api('calendar/ai/confirm',body,undefined,signal)
        if (!d.current()) return
        if (result.instance!==instance || result.ids.length!==pick.length) throw new Error('请核对写入结果')
        d.protect(()=>false)
        d.render(`<h3>已保存 ${pick.length} 项</h3>${pick.map(r=>`<p>${esc(r.title)}<small>${esc(r.detail)}</small></p>`).join('')}
          <div class="ct-actions">${action('close','返回日历','primary')}</div>`,{})
        refresh()
      })
    }
  }
  readModel()
}
