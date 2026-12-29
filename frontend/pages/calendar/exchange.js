import { api, download } from '../../shared/api.js'
import { esc } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { requestId } from '../tasks/drafts.js'
import { action } from './source-dialog.js'

const labels = {new:'新增',duplicate:'已存在',conflict:'UID 冲突',unsupported:'不支持'}
function period(t) {
  if (!t.startDate) return ''
  if (t.allDay) return `${t.startDate} 至 ${t.endDate}（全天，不含结束日）`
  return `${t.startDate} ${t.startTime} 至 ${t.endDate} ${t.endTime} · ${t.timezone}`
}
const check = (attrs,text) => `<label class="cw-ics-check"><input type="checkbox" ${attrs}><span>${text}</span></label>`

export function exchange(dialog,m,refresh) {
  if (!m.prefs.canManage) return
  const {instance}=m
  const calendars=m.calendars.filter(c=>!c.archived)
  const chosen=c=>c.id===m.prefs.defaultCalendarId
  const d=dialog.open('导入与导出日程','')
  if (!d) return
  function home() {
    d.render(`<h3>导入 ICS</h3>
      <label>保存到<select data-ics-target>${calendars.map(c=>
        `<option value="${esc(c.id)}" ${chosen(c)?'selected':''}>${esc(c.name)}</option>`).join('')}</select></label>
      <label>选择文件<input type="file" data-ics-file accept=".ics,text/calendar"></label>
      <small>UTF-8，最多 1 MiB、500 组。先核对预览，不覆盖已有日程。</small>
      <div class="ct-actions">${action('preview','预览文件','primary')}</div>
      <h3>导出 ICS</h3>
      <small>仅导出所选日历的原生日程、忙闲及重复规则，不含提醒和关联内容。非 UTC 定时重复系列暂不支持导出。</small>
      <div class="ct-plan">${calendars.map(c=>check('data-ics-calendar '+(chosen(c)?'checked':''),esc(c.name))).join('')}</div>
      ${check('data-ics-location','包含地点')}${check('data-ics-description','包含描述')}
      <div class="ct-actions">${action('export','下载日程')}</div>`,{preview,export:save})
  }
  const checked=selector=>[...d.find('fieldset').querySelectorAll(selector)]
  // 读请求只在当前弹窗可用，发出后锁定输入，关闭弹窗即可取消。
  async function read(fn) {
    const form=d.find('fieldset')
    if (form.disabled) return
    form.disabled=true
    d.message('正在处理…')
    try {
      await fn()
    } catch(e) {
      d.message(e.message)
    } finally {
      form.disabled=false
    }
  }
  function save() {
    const calendarIds=checked('[data-ics-calendar]').flatMap((el,i)=>el.checked?[calendars[i].id]:[])
    if (!calendarIds.length) return d.message('请选择至少一个日历')
    const body={instance,calendarIds,location:d.find('[data-ics-location]').checked,description:d.find('[data-ics-description]').checked}
    read(async()=>{
      await download('calendar/ics/export','daybook.ics',d.signal,body)
      d.message('已请求下载日程文件')
    })
  }
  function preview() {
    const file=d.find('[data-ics-file]').files[0]
    if (!file || file.size>1048576) return d.message('请选择不超过 1 MiB 的 ICS 文件')
    const target=calendars.find(c=>c.id===d.find('[data-ics-target]').value)
    read(async()=>{
      const bytes=await file.arrayBuffer()
      if (!d.current()) return
      let content
      try { content=new TextDecoder('utf-8',{fatal:true}).decode(bytes) }
      catch {return d.message('文件编码应为 UTF-8')}
      const body={instance,calendarId:target.id,version:target.version,content}
      const {digest,rows}=await api('calendar/ics/preview',body,undefined,d.signal)
      if (!d.current()) return
      const choices=rows.map((r,i)=>check(`data-ics-row="${i}" ${r.status==='new'?'checked':'disabled'}`,
        `<b>${labels[r.status]} · ${esc(r.title || r.uid)}</b>
         <small>${esc(period(r.timing))}</small><small>${esc(r.uid)}</small>
         ${r.keys?.length?'<small>例外日期 · '+esc(r.keys.join('、'))+'</small>':''}
         ${r.reason?'<small>'+esc(r.reason)+'</small>':''}`)).join('')
      const total=rows.filter(r=>r.status==='new').length
      d.render(`<h3>导入到「${esc(target.name)}」</h3>
        <p>共 ${rows.length} 组，可新增 ${total} 组。重复系列及其例外将一起保存。</p>
        <div class="cw-ics-list">${choices}</div>
        <div class="ct-actions">${action('back','重新选择')}${total?action('confirm','导入所选','primary'):''}</div>`,{
        back:home,
        confirm:()=>{
          const selected=checked('[data-ics-row]:checked').map(el=>rows[el.dataset.icsRow].uid)
          if (!selected.length) return d.message('请勾选可新增的日程')
          const command={...body,digest,selected,requestId:requestId()}
          d.write(async signal=>{
            const result=await api('calendar/ics/confirm',command,undefined,signal)
            if (!d.current()) return
            d.close()
            toast('已导入 '+result.imported+' 组日程')
            refresh()
          })
        },
      })
    })
  }
  home()
}
