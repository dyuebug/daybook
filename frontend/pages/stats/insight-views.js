import { esc, icon } from '../../shared/ui.js'
import { duration } from '../tasks/focus-time.js'
import { percent, arrow, blank, ring, trend, bars, hours, heatmap } from './insight-charts.js'

const group = (name,body,help='',extra='')=>`<article class="ir-group">
  <div class="ir-heading"><h2>${name}</h2>${extra}</div>${help?'<small>'+help+'</small>':''}${body}</article>`
const pair = (a,b)=>'<div class="ir-pair">'+a+b+'</div>'
const more = (kind)=>'<button data-drill="'+kind+'">查看全部'+arrow+'</button>'
const drill = kind=>'data-drill="'+kind+'"'
const tile = (label,value,action='',sub='',glyph='')=>{
  const tag = action?'button':'div'
  return `<${tag} class="ir-tile" ${action}><span>${glyph?icon(glyph,17):''}${label}${action?arrow:''}</span>
    <strong>${value}</strong>${sub?'<small>'+sub+'</small>':''}</${tag}>`
}
const tiles = (...values)=>'<div class="ir-tiles">'+values.join('')+'</div>'
const goal = (label,done,planned,action='',empty='暂无计划')=>{
  const tag = action?'button':'div'
  return `<${tag} class="ir-goal" ${action}>${ring(done,planned)}<span>${label}
    <small>${planned?done+' / '+planned+' 达标':empty}</small></span>${action?arrow:''}</${tag}>`
}
const unknown = t => {
  const items = []
  if (t.unknownCreated) items.push(t.unknownCreated+' 项创建时间未知')
  if (t.unknownCompleted) items.push(t.unknownCompleted+' 项完成时间未知')
  return items.length ? '<small class="ir-caveat">全库有 '+items.join('，')+'。相应时间统计不包含这些记录。</small>' : ''
}

function overview({tasks:t,focus:f,habits:h},days) {
  const flow = tiles(
    tile('完成任务',t.completed+' 项',drill('completed'),'','circle-check-big'),
    tile('有效专注',duration(f.seconds),'data-tab="focus"','','timer'),
    tile('习惯达成率',percent(h.done,h.planned),'data-tab="habits"',h.planned?h.done+' / '+h.planned+' 个计划期':'暂无计划','target'))
  const stock = tiles(tile('待完成',t.pending+' 项',drill('pending')),
    tile('其中已逾期',t.overdue+' 项',drill('overdue')),tile('累计完成',t.all+' 项',drill('all')))
  const live = group('今天',tiles(tile('完成任务',t.today+' 项',drill('today')),tile('专注时长',duration(f.todaySeconds),'data-tab="focus" data-range="today"'))+
    goal('今日习惯',h.todayDone,h.todayPlanned,'data-tab="habits" data-range="today"'))
  return flow+pair(group('每日完成趋势',trend(days,['completed']),'按完成日期统计 · 项',
    '<button data-tab="tasks">任务统计'+arrow+'</button>'),live)+
    pair(group('当前任务',stock+unknown(t),'实时数量，累计完成含有可靠时间的归档任务'),
      group('本周至今',tiles(tile('完成任务',t.week+' 项',drill('week')),tile('专注时长',duration(f.weekSeconds),'data-tab="focus" data-range="week"')),'从周一开始'))
}

export function taskRows(rows) {
  return rows.map(r=>{
    const meta = [r.listName,r.archived?'已归档':'',r.completedDate?'完成于 '+r.completedDate:r.createdDate?'创建于 '+r.createdDate:'',
      r.dueDate?'截止 '+r.dueDate+' '+r.dueTime:''].filter(Boolean).join(' · ')
    return `<button class="ir-row" data-task="${r.id}" data-archived="${r.archived}">${icon(r.status==='done'?'circle-check':'circle',17)}
      <span>${esc(r.title)}<small>${esc(meta)}</small></span>${arrow}</button>`
  }).join('') || blank('没有符合条件的任务')
}
function tasks(t,days) {
  const share = (rows,kind)=>bars(rows.filter(r=>r.count),'count',r=>drill(kind)+' data-id="'+r.id+'" data-name="'+esc(r.name)+'"')
  return tiles(tile('新增',t.created+' 项',drill('created')),tile('完成',t.completed+' 项',drill('completed')),
    tile('新增任务完成率',percent(t.cohortDone,t.created),'',t.created?t.cohortDone+' / '+t.created+' 项已完成':'暂无新增任务'),
    tile('当前逾期',t.overdue+' 项',drill('overdue')))+
    '<small>完成率按区间新增任务中截至当前有完成时间且仍已完成的比例计算。子任务、实际生成的重复实例分别计数，含归档，排除已删除和跳过的实例。</small>'+unknown(t)+
    pair(group('每日趋势',trend(days,['completed','created']),'新增与完成按各自发生日期统计 · 项'),
      group('完成时效',goal('按时完成',t.onTime,t.onTime+t.late,'','无有效截止')+
        tiles(tile('按时',t.onTime+' 项'),tile('延期',t.late+' 项'),tile('无有效截止',t.undated+' 项')),
      '仅有有效截止时间的已完成任务参与按时率计算'))+
    pair(group('清单分布',share(t.lists,'list'),'所选期间新增 · 按当前清单'),
      group('优先级分布',share(t.priorities,'priority'),'所选期间新增 · 按当前优先级'))+
    pair(group('最近完成',taskRows(t.recent),'所选期间内最近 8 项',more('completed')),
      group('长期未完成',taskRows(t.stale),'当前仍未完成，创建已满 30 个自然日 · 最早 8 项',more('stale')))
}

export function pager(offset,more) {
  if (!offset && !more) return ''
  return `<div class="ir-pager"><button data-offset="${offset-40}" ${offset?'':'disabled'}>上一页</button>
    第 ${offset/40+1} 页<button data-offset="${offset+40}" ${more?'':'disabled'}>下一页</button></div>`
}
export function focusRows({items,more},offset=0) {
  const rows = items.map(r=>{
    const tag = r.available?'button':'div'
    const state = {running:'进行中',paused:'已暂停',finished:'已结束'}[r.state]
    const info = [r.date+' '+r.clock,r.mode==='pomodoro'?'番茄':'正计时',state,r.note].filter(Boolean).join(' · ')
    return `<${tag} class="ir-row" ${r.available?'data-task="'+r.taskId+'"':''}>
      <span>${esc(r.title || '自由专注')}<small>${esc(info)}</small></span>
      <strong>${duration(r.seconds)}</strong>${r.available?arrow:''}</${tag}>`
  }).join('')
  return (rows || blank(offset?'本页暂无记录，请返回上一页':'本期没有有效专注记录'))+pager(offset,more)
}
function focus(f,days) {
  const weeks = f.weekly.map(r=>({...r,name:r.date}))
  return tiles(tile('有效专注',duration(f.seconds)),tile('有效次数',f.count+' 次'),
    tile('平均时长',f.averageSeconds==null?'—':duration(f.averageSeconds)))+
    '<small>按有效片段拆分，含正在进行和已暂停会话的已投入时间。每个有贡献的会话计一次。休息、暂停间隔、放弃和已删除记录不计入。</small>'+
    pair(group('每日专注',trend(days,['seconds']),'按个人时区拆分跨日记录'),
      group('专注时段',hours(f.hours),'点选小时查看累计时长'))+
    pair(group('每周专注',bars(weeks,'seconds',()=>'',duration),'按周一标记，只累计所选期间'),
      group('当前进度',tiles(tile('今天',duration(f.todaySeconds)),tile('本周',duration(f.weekSeconds)),tile('本月',duration(f.monthSeconds))),'截至当前时刻'))+
    pair(group('任务投入',bars(f.tasks,'seconds',r=>r.available?'data-task="'+r.id+'"':'',duration),'区间内含进行中和已暂停的投入，任务详情只累计已结算时长'),
      group('清单分布',bars(f.lists,'seconds',()=>'',duration),'按当前清单汇总有效时长'))+
    group('专注记录','<div class="ir-history">'+focusRows(f.history)+'</div>','显示会话开始时刻与区间内投入时长',
      '<button data-act="go:focus">去专注'+arrow+'</button>')
}
function scores(rows,byHabit=false) {
  const body = rows.map(r=>{
    const tag = byHabit?'button':'div'
    return `<${tag} class="ir-score" ${byHabit?'data-act="go:habit/'+r.id+'"':''}>
      <span>${esc(byHabit?r.name:r.date)}${byHabit && r.archived?' · 已归档':''}
      ${byHabit?'<small>连续 '+r.streak+r.unit+' · 最佳 '+r.longest+r.unit+'</small>':''}</span>
      <span><small>${r.planned?r.done+' / '+r.planned+' 期':'无计划'} · ${percent(r.done,r.planned)}</small>
        <progress max="${r.planned || 1}" value="${r.done}"></progress></span>${byHabit?arrow:''}</${tag}>`
  }).join('')
  return body?'<div class="ir-bars">'+body+'</div>':blank('暂无习惯')
}
function habits(h,{from,to},month) {
  return tiles(goal('区间达成率',h.done,h.planned),goal('今日达成率',h.todayDone,h.todayPlanned,'data-act="go:habit"'))+
    '<small>按执行计划计算，非计划日与归档暂停期不计入。周目标按整周累计，归入该周首个有效计划日。今日按当前适用的目标判断。</small>'+
    pair(group('打卡热力图','<div class="ir-calendar">'+heatmap(month,h.days,from,to)+'</div>'),
      group('各习惯达成率',scores(h.items,true),'达成率按所选期间计算，连续与最佳截至今天。点击查看习惯。'))+
    pair(group('每周完成情况',scores(h.weeks),'按周一标记 · 达标期数 / 计划期数'),
      group('每月完成情况',scores(h.months),'仅限所选期间 · 达标期数 / 计划期数'))
}

export function report(response,days,month) {
  const {section,data} = response
  if (section==='overview') return overview(data,days)
  if (section==='tasks') return tasks(data,days)
  if (section==='focus') return focus(data,days)
  return habits(data,response,month)
}
