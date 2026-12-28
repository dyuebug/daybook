import { esc, icon } from '../../shared/ui.js'
import { cn } from '../../shared/dates.js'
import { firstDay } from './calendar-time.js'
import { button, shade, symbol, status, dayStep } from './habits-view.js'
import { heatmaps } from './habit-heatmap.js'
import { habitCompanion } from './habit-companion.js'
import { moodStrip } from '../../shared/mood.js'
import { timerTarget } from '../../shared/habit-timer.js'

const metrics = [
  ['water','饮水','droplet','mL','#2789dc'],
  ['steps','步数','footprints','步','#dd793f'],
  ['sport','运动','activity','分钟','#139875'],
  ['sleep','睡眠','moon','小时','#8264ca'],
  ['weight','体重','scale','kg','#c76085'],
]

function healthStrip(data) {
  const health = data.home.health
  const values = metrics.filter(([key])=>!health.hidden?.includes(key))
  if (!values.length) return ''
  return '<div class="hh-health" role="group" aria-label="健康概览">'+values.map(([key,label,glyph,unit,color])=>{
    const n = health[key]
    const value = n==null ? '—' : key==='sleep' ? Math.floor(n/60)+'时'+String(n%60).padStart(2,'0') : String(n)
    const suffix = key==='sleep' && n!=null ? '分' : unit
    const hint = label+' '+value+suffix+(key==='water' && health.waterGoal ? ' · 目标 '+health.waterGoal+' mL':'')
    return `<button type="button" data-th="health" data-metric="${key}" style="--tint:${color}" title="${hint}" aria-label="记录${hint}">
      <span>${icon(glyph,16)}${label}</span><strong>${value}<small>${suffix}</small></strong></button>`
  }).join('')+'</div>'
}

function greeting(data) {
  const {date,today,home} = data
  const {done,planned,remaining,rate,hour} = home
  const current = date===today
  const greeting = !current ? '这一天的习惯' : hour<5?'夜深了':hour<11?'早上好':hour<14?'中午好':hour<18?'下午好':'晚上好'
  const caption = !current ? '回到今天' : !planned ? '今天没有计划' : !remaining ? '今天的习惯全部达成' : done ? '继续保持自己的节奏' : '从第一个小目标开始'
  const stamp = current ? cn(date).replace(/^\d+年/,'') :
    cn(date).replace(/(星期.)$/, '<span class="hh-weekday">$1</span>')
  return `<section class="hh-welcome">
    <div class="hh-hero">
      <div class="hh-greeting">
        <label class="th-date">${icon('calendar-days',15)}${stamp}${icon('chevron-down',13)}
          <input id="th-date" type="date" min="${firstDay}" max="${today}" value="${date}" aria-label="选择打卡日期">
        </label>
        <h2>${greeting} <span>${current?caption:button('today',caption,'arrow-right','',caption)}</span></h2>
        <div aria-live="polite"><span>已完成 <b>${done}</b> 项</span><span>还剩 <b>${remaining}</b> 项</span></div>
      </div>
      ${habitCompanion(data)}
      <div class="hh-ring" role="img" aria-label="${current?'今日':'当日'}完成率 ${rate==null?'暂无计划':rate+'%'}">
        <svg viewBox="0 0 100 100" aria-hidden="true"><circle cx="50" cy="50" r="45"/><circle cx="50" cy="50" r="45" pathLength="100" opacity="${rate?1:0}" stroke-dasharray="${rate||0} 100"/></svg>
        <strong>${rate==null?'—':rate+'<em>%</em>'}</strong><small>${current?'今日':'当日'}完成率</small>
      </div>
    </div>${healthStrip(data)}
    ${current && !home.health.hidden?.includes(home.health.moodMetric) ? moodStrip(home.health.moodMetric,home.health.mood) : ''}
  </section>`
}

const filters = {all:'全部',pending:'待完成',done:'已完成'}
function toolbar(data,archived,filter,category) {
  const cats = (data.categories||[]).map(c=>`<option value=":${esc(c)}" ${category===':'+c?'selected':''}>${esc(c||'未分类')}</option>`).join('')
  return `<div class="hh-tabs">
    ${archived ? '<strong>已归档</strong>' : Object.entries(filters).map(([key,text])=>
      button('filter',text,'',`data-filter="${key}" aria-pressed="${key===filter}"`)).join('')}
    <span class="hh-gap"></span>
    ${!archived && cats?`<label class="hh-categories" title="按分类筛选">${icon('folder',17)}<span>${esc(category ? category.slice(1)||'未分类' : '分类')}</span>${icon('chevron-down',12)}
      <select aria-label="按分类筛选" id="hh-category"><option value="">全部分类</option>${cats}</select></label>`:''}
    ${button('archived',archived?'返回进行中':'已归档','', 'id="th-archive" aria-pressed="'+archived+'"',archived?'返回列表':'归档')}
  </div>`
}

export function isBinary(g) {
  return g.recordType==='boolean' || (!g.recordType && g.kind==='daily' && g.target===1)
}

function quickAction(h,c) {
  const d=h.day, g=d.goal, limit=['limit','quit'].includes(g.recordType)
  if (h.archived || !d.planned) return ''
  if (limit && !d.recorded) return button('confirm','确认 '+h.name+' 为零','check','class="hh-quick"','确认 0')
  if (limit || ((isBinary(g) || c?.link?.mode==='exists') && d.recorded && d.amount>0))
    return button('review','查看或修改 '+h.name,d.done?'check':'pencil-line','class="hh-quick hh-checked"',d.done?'已达标':d.amount && !limit?'已记录':'记录')
  const measured = c?.link && (c.link.mode==='exists' || ['sleep','distance','kcal'].includes(c.link.metric))
  const amount = dayStep(h)
  const label = measured?'记录':isBinary(g)?'打卡':amount+' '+(g.unit||'次')
  return button('check',label+' '+h.name,measured?'pencil-line':isBinary(g)?'check':'plus','class="hh-quick"',label)
}

// 极浅或极深的自选颜色会让图标、进度和格子融入背景，仅修正卡片显示。
function cardColor(value) {
  const color=shade(value)
  const [r,g,b]=color.slice(1).match(/../g).map(channel=>parseInt(channel,16))
  const lightness=.299*r+.587*g+.114*b
  if(lightness>175) return `color-mix(in srgb,${color} ${17500/lightness}%,#000)`
  if(lightness<90) return `color-mix(in srgb,${color} ${16500/(255-lightness)}%,#fff)`
  return color
}

function card(h,info,current) {
  const {day:d} = h, g=d.goal
  const unit = g.unit || '次', rounded = Math.round(d.periodCompletion*100)
  const pct = rounded===0 && d.periodCompletion>0 ? '&lt;1' : rounded===100 && d.periodCompletion<1 ? '&gt;99' : rounded
  const canWrite = d.planned && !h.archived
  const text = d.planned ? (g.kind==='weekly'?'本周 ':'')+(d.recorded || d.progress>0 ? d.progress : '0')+' / '+g.target+' '+unit : status(h)
  const limit = ['limit','quit'].includes(g.recordType)
  const actual = limit && d.planned ? (d.recorded?(d.amount?'已记录 '+d.amount+unit:'已确认 0'):'待确认')+' · 上限 '+g.target+unit : text
  const streak = '连续 '+info.streak+' '+info.streakUnit
  const extra = !h.archived && (info.lastEventId || info.link && d.recorded) ? button('undo',(info.link?'管理健康记录 ':'撤销上一笔 ')+h.name,'undo-2'):''
  const progress = limit ? [d.periodCompletion,1] : [Math.min(d.progress,g.target),g.target]
  return `<div class="hh-top">
    <button type="button" data-th="open" class="hh-title" title="${esc(h.name)}" aria-label="查看${esc(h.name)}详情与月历，${esc(streak)}${info.link?'，已关联健康记录':''}">
      ${symbol(h)}<span><strong>${esc(h.name)}${h.pinned?icon('pin',13):''}</strong><small>${icon('flame',13)}${esc(streak)}${info.link?icon('link-2',12):''}</small></span>
    </button>
    ${quickAction(h,info)}
    ${button('manage','管理 '+h.name,'ellipsis','class="hh-options"')}
  </div>
  <div class="hh-chart"></div>
  <div class="hh-bottom">
    <div class="hh-amount">${d.done?icon('circle-check',15):''}<b>${esc(actual)}</b></div>
    ${d.planned?`<progress value="${progress[0]}" max="${progress[1]}" aria-label="${esc(h.name)}目标进度" aria-valuetext="${pct}%${d.done?'，已达标':''}"></progress><span>${pct}%</span>`:''}
    ${current && canWrite && timerTarget(h,info)?button('timer','开始计时 '+h.name,'timer','class="hh-start-timer"','计时'):''}
    ${canWrite?button('entry','记录数量和备注 '+h.name,'pencil-line','class="hh-edit"'):''}${extra}
  </div>
  <div class="hh-queued" hidden></div>`
}

function empty(data,archived,filter) {
  const blank = !data.items.some(h=>!h.archived)
  const title = archived?'还没有归档习惯':blank?'从一个小习惯开始':filter==='pending'?'这里没有待完成的习惯':'没有符合条件的习惯'
  const hint = archived?'归档后，仍可在这里查看打卡历史。':blank?'选一个容易坚持的目标，记录今天的第一步。':'可切换分类，或查看全部习惯。'
  return `<div class="hh-empty">${icon(blank?'sprout':'circle-check-big',35)}<strong>${title}</strong><p>${hint}</p>
    ${archived?'':blank?button('add','新建习惯','plus','class="primary"','新建习惯'):button('reset','查看全部习惯')}</div>`
}

const legend = `<details class="hh-key"><summary>${icon('circle-help',15)} 热力图说明与设置</summary>
  <p>每列一周，右侧为最近一周。点击方格查看或补录，方向键切换日期。周目标的色块表示当天贡献。</p>
  <div>${Object.entries({unrecorded:'未记录',partial:'部分完成',done:'达标',failed:'未达标',non_plan:'休息',paused:'暂停',skipped:'跳过'}).map(([state,text])=>'<span><i data-cell="'+state+'"></i>'+text+'</span>').join('')}</div>
  <p>描边标出所选日，开始前仅显示浅色轮廓，结束后与未来日期留空。小格不方便点选时，可从卡片标题打开月历。</p>
  <label><input type="checkbox" id="hh-sunday">热力图从周日开始，周目标仍从周一计算</label></details>`

export function createHome(list,host,signal) {
  list.innerHTML = '<div class="hh-head"></div><div class="hh-filter"></div><div class="hh-cards"></div>'+legend
  const maps = heatmaps(host,signal)
  const feed = list.querySelector('.hh-cards')
  const rows = new Map()
  let pending=[]
  function showPending(records=pending) {
    pending=records
    const counts=new Map()
    for (const {body,path} of records) {
      const id=path==='health'?body.habitId:body.id
      if (id) counts.set(id,(counts.get(id)||0)+1)
    }
    for (const [id,row] of rows) {
      const badge=row.querySelector('.hh-queued')
      badge.hidden=!counts.has(id)
      badge.textContent=badge.hidden?'':counts.get(id)+' 笔待同步 · 进度以服务端确认为准'
    }
  }
  const update = (cls,html)=>{
    const node=list.querySelector(cls)
    if (node._html!==html) node.innerHTML=node._html=html
  }
  const render = (data,selected,archived,filter,category)=>{
    update('.hh-head',greeting(data))
    update('.hh-filter',toolbar(data,archived,filter,category))
    const items=data.items.filter(h=>!!h.archived===archived && (archived ||
      ((!category || ':'+h.category===category || category===':'&&!h.category) &&
       (filter==='all' || h.day.planned && h.day.done===(filter==='done')))))
    const ids=new Set(items.map(h=>h.id))
    for (const [id,row] of rows) if (!ids.has(id)) {
      maps.remove(row); row.remove(); rows.delete(id)
    }
    if (!items.length) {
      const html=empty(data,archived,filter)
      if(!feed.firstElementChild || feed._empty!==html) feed.innerHTML=feed._empty=html
      return
    }
    feed.querySelector('.hh-empty')?.remove()
    let before=feed.firstElementChild
    for (const h of items) {
      let row=rows.get(h.id)
      if (!row) {
        row=document.createElement('article')
        row.className='hh-card'
        row.dataset.thId=h.id
        rows.set(h.id,row)
      }
      const info=data.home.cards[h.id]
      const current=data.date===data.today
      const key=JSON.stringify([h,info.streak,info.streakUnit,info.link,info.lastEventId,current])
      if (row._key!==key) {
        const chart=row.querySelector('.hh-chart')
        row._key=key
        row.style.setProperty('--hue',cardColor(h.color))
        row.classList.remove('hh-completed')
        row.innerHTML=card(h,info,current)
        if(chart) row.querySelector('.hh-chart').replaceWith(chart)
      }
      maps.set(row,info.days,data.date)
      row.toggleAttribute('data-current',selected===h.id)
      if (before!==row) feed.insertBefore(row,before)
      before=row.nextElementSibling
    }
    showPending()
  }
  function restoreFocus(id,date) {
    const row=rows.get(id)
    if (date && maps.focus(row,date)) return
    row?.querySelector('[data-th=open]')?.focus({preventScroll:true})
  }
  return {render,restoreFocus,showPending}
}
