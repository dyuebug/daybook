import { esc } from '../../shared/ui.js'
import { healthRequest } from '../tasks/habit-measurements.js'
import { exportCSV, exportData } from './export-data.js'

function download(data,format) {
  const csv=format==='csv'
  const blob=new Blob([csv?exportCSV(data):JSON.stringify(data,null,2)],{
    type:(csv?'text/csv':'application/json')+';charset=utf-8',
  })
  const a=document.createElement('a')
  a.href=URL.createObjectURL(blob)
  a.download=`habit-${data.from}-${data.to}.${format}`
  a.click()
  setTimeout(()=>URL.revokeObjectURL(a.href),30000)
}

export function reportExporter(root,signal,errorText) {
  let controller, snapshot, context, metrics=[]
  const panel=()=>root.querySelector('#hr-export')
  const trigger=()=>root.querySelector('[data-hr=export]')
  function reset() {
    controller?.abort()
    controller=snapshot=null
  }
  function close() {
    reset()
    context=null
    if (!panel()) return
    panel().replaceChildren()
    panel().hidden=true
    trigger().setAttribute('aria-expanded','false')
  }
  signal.addEventListener('abort',close,{once:true})

  function toggle({instance,from,to},query) {
    if (context) return close()
    context={instance,from,to,query}
    const options=metrics.map(m=>`<option value="${esc(m.code)}">${esc(m.name)}</option>`).join('')
    panel().innerHTML=`<div class="hr-row"><strong>导出本期报告</strong>
      <select aria-label="文件格式" name="format"><option>CSV</option><option>JSON</option></select></div>
      <p>${from} 至 ${to}<br>默认仅含习惯统计，文件保存在本机。</p>
      <label><input type="checkbox" name="events">附手动打卡明细</label>
      <label>健康明细<select name="metric"><option value="">不包含</option>${options}</select></label>
      <label><input type="checkbox" name="notes" disabled>附所选明细的备注</label>
      <p role="status"></p><button type="button" class="soft" data-preview>预览报告</button>`
    panel().hidden=false
    trigger().setAttribute('aria-expanded','true')
  }
  const field=name=>panel().querySelector('[name='+name+']')
  root.addEventListener('change',e=>{
    if (!e.target.closest('#hr-export')) return
    reset()
    const notes=field('notes')
    notes.disabled=!field('events').checked && !field('metric').value
    if (notes.disabled) notes.checked=false
    const button=panel().querySelector('[data-preview]')
    button.disabled=false
    button.textContent='预览报告'
    panel().querySelector('[role=status]').textContent=''
  })
  root.addEventListener('click',async e=>{
    const button=e.target.closest('[data-preview]')
    if (!button || !context || controller) return
    const format=field('format').value.toLowerCase()
    const message=panel().querySelector('[role=status]')
    if (snapshot) {
      download(snapshot,format)
      close()
      return trigger().focus({preventScroll:true})
    }
    const {instance,from,to,query}=context
    const events=field('events').checked, metric=field('metric').value, notes=field('notes').checked
    const params=new URLSearchParams({instance,...query})
    if (events) params.set('events',1)
    if (metric) params.set('metric',metric)
    if (notes) params.set('notes',1)
    button.disabled=true
    message.textContent='正在生成预览…'
    const ctl=controller=new AbortController()
    try {
      const out=await healthRequest('tasks/habit-export?'+params,undefined,ctl.signal)
      if (ctl!==controller) return
      if (out.instance!==instance || out.from!==from || out.to!==to || !out.export) {
        message.textContent='数据目录或区间已变化，请重新查询'
        return
      }
      snapshot=exportData(out,{events,metric,notes})
      const details=[snapshot.items.length+' 个习惯',snapshot.days.length+' 天']
      if (events) details.push(snapshot.events.length+' 笔手动打卡')
      if (metric) details.push(snapshot.measurements.length+' 笔'+field('metric').selectedOptions[0].text)
      details.push(notes?'含备注':'无备注')
      message.innerHTML=details.map(text=>`<span>${esc(text)}</span>`).join('')
      button.textContent='确认下载 '+format.toUpperCase()
    } catch (err) {
      if (controller===ctl) message.textContent=err.status===400?'请检查指标或缩短区间，明细合计最多 10000 笔':errorText(err)
    } finally {
      if (controller===ctl) {
        controller=null
        button.disabled=false
      }
    }
  })
  return {close,toggle,set metrics(list){metrics=list}}
}
