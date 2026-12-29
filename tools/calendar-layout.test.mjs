import assert from 'node:assert/strict'
import test from 'node:test'
import { dayParts, clockChanges, clockLayout, segment, weekBands } from '../frontend/pages/calendar/layout.js'
import { indexItems, viewDays } from '../frontend/pages/calendar/range.js'
import { renderView } from '../frontend/pages/calendar/views.js'
import { canDrag, proposal } from '../frontend/pages/calendar/gesture-time.js'

const day = '2028-02-29'
const next = '2028-03-01'
const event = (id, start, end) => ({
  key: 'event:' + id, source: 'event', title: '安排 ' + id,
  start: day + 'T' + start + ':00+08:00',
  end: end && day + 'T' + end + ':00+08:00',
})
const spanning = { key:'event:span', source:'event', allDay:true, startDate:'2028-02-26', endDate:next, title:'跨周' }
const task = { key:'task:2', source:'task', timeKind:'deadline', title:'提交', allDay:true, startDate:day, clock:'13:00' }
function render(mode, items = [], overrides = {}) {
  const days = viewDays(mode, day)
  return renderView({ mode, day, days, today:day, now:day+'T12:00:00+08:00', ...indexItems(days,items),
    canCreate:true, labels:{event:'日程', task:'待办'}, prefs:{workWeek:31,workStart:'09:00',workEnd:'17:00'}, ...overrides })
}

test('全天日期左闭右开，业务点日期不扩展为时间段，全天重复键只出现一次', () => {
  assert.equal(segment(spanning, next), null)
  assert.equal(segment(spanning, day).before, true)
  assert.equal(segment(spanning, day).after, false)
  assert.equal(segment(task, day).end, undefined)
  assert.equal(segment(task, next), null)
  const groups = new Map([[day,[event(3,'16:00','17:00'),task,task,event(1,'09:00','10:00')]]])
  const parts = dayParts(day,groups)
  assert.deepEqual(parts.map(p=>p.item.key), ['task:2','event:1','event:3'])
  assert.equal(clockLayout(parts).length,2)
  assert.match(render('day',[task]), /13:00 截止/)
})

test('跨夜按显示时区切分，午夜结束不占次日', () => {
  const item = { ...event(1,'22:45'), end:next+'T00:00:00+08:00' }
  assert.equal(segment(item,next),null)
  assert.deepEqual(segment(item,day),{item,day,before:false,after:false,start:1365,end:1440})
  item.end = next+'T02:15:00+08:00'
  assert.equal(segment(item,day).after,true)
  assert.deepEqual(segment(item,next),{item,day:next,before:true,after:false,start:0,end:135})
  const list = render('agenda',[item])
  assert.match(list,/延续，00:00–02:15/)
  assert.match(list,/22:45–24:00，跨天/)
  assert.equal((list.match(/data-cw-open=/g)||[]).length,2)
})

test('跨周切带保持同一行，超出可见上限时计数仍完整', () => {
  const days = viewDays('week', day)
  const items = [spanning,...Array.from({length:6},(_,i)=>event(i,'10:00','11:00'))]
  const { byDay } = indexItems(days, items)
  const bands = weekBands(days.map(d=>dayParts(d,byDay)))
  assert.equal(bands.length,4)
  assert.equal(bands[0].part.before,true)
  assert.deepEqual([bands[0].from,bands[0].to,bands[0].row],[0,1,0])
  const html = render('month',items)
  assert.equal(html.match(/data-cw-open="event:span"/g).length,2)
  assert.equal(html.match(/class="cv-date"/g).length,42)
  assert.match(html,/cv-count-4">\+3 项/)
  assert.match(html,/cv-total">7 项/)
  assert.equal(html.match(/aria-current="date"/g).length,1)
})

test('重叠连通组独立分栏，复用已结束的位置，短条目视觉增高不改动时间', () => {
  const items = [event(1,'09:00','10:30'),event(2,'09:30','10:00'),event(3,'10:00','11:00'),
    event(4,'11:00','11:05'),event(5,'23:59')]
  const parts = items.map(item=>segment(item,day))
  const blocks = clockLayout(parts)
  assert.deepEqual(blocks.map(b=>b.group.width), [2,2,2,1,1])
  assert.equal(blocks[1].lane,blocks[2].lane)
  assert.equal(blocks[3].end,665)
  assert.equal(blocks[3].bottom,680)
  assert.equal(blocks[4].bottom,1440)
  assert.equal(blocks[4].end,null)
  assert.equal(parts[4].start,1439)
})

test('共享时间轴适配不同天数，保留工作时段、今日时间线和窄列密集项入口', () => {
  const crowded = Array.from({length:4},(_,i)=>event(i,'09:00','10:00'))
  for (const [mode,columns] of Object.entries({day:1,'3day':3,'4day':4,week:7})) {
    const html = render(mode,crowded)
    assert.equal(html.match(/class="cv-column"/g).length,columns)
    assert.equal(html.match(/data-cw-time=/g).length,48*columns)
    assert.equal(html.match(/data-cw-time="09:00" tabindex="0"/g).length,columns)
    assert.equal(html.match(/tabindex="0"/g).length,columns)
    assert.equal(html.match(/class="cv-office"/g).length,Math.min(columns,5))
    assert.match(html,/class="cv-now" style="top:50%"/)
    if (columns !== 1) assert.match(html,/class="cv-cluster"[^>]*data-cw-day="2028-02-29"/)
  }
})

test('年视图只按密度显示，闰年可进入十二个月和 366 天', () => {
  const html = render('year',[task],{density:{[day]:6}})
  assert.equal(html.match(/data-cw-mode="month"/g).length,12)
  assert.equal(html.match(/data-cw-mode="day"/g).length,366)
  assert.match(html,/cv-level-3/)
  assert.doesNotMatch(html,/提交|data-cw-open/)
})

test('美国东部跳时不提供快建，回拨标记重复钟点，未知的服务器时区保持原样', () => {
  const zone = 'America/New_York'
  const spring = '2026-03-08', fall = '2026-11-01'
  assert.deepEqual([...clockChanges(spring,zone)],[[120,'gap'],[150,'gap']])
  assert.deepEqual([...clockChanges(fall,zone)],[[60,'fold'],[90,'fold']])
  assert.equal(clockChanges(spring,'Local').size,0)
  assert.equal(clockChanges(spring,'Unknown/Zone').size,0)
  const html = render('day',[],{zone,day:spring,days:[spring]})
  assert.doesNotMatch(html,/data-cw-time="02:/)
  assert.match(html,/data-cw-time="03:00"/)
  const folded = {key:'event:2',source:'event',title:'偏移',
    start:fall+'T01:00:00-05:00',end:fall+'T01:45:00-05:00'}
  const view = render('day',[],{zone,day:fall,days:[fall],byDay:new Map([[fall,[folded]]])})
  assert.match(view,/01:00 -05:00–01:45 -05:00/)
  assert.match(view,/重复钟点默认采用较早时刻/)
})

test('无权限不绘制快建，标题与 key 转义，非法颜色不进入样式，空视图有提示', () => {
  const unsafe = {...event(1,'12:30','13:00'),title:'很长的标题'.repeat(100)+'<img>',key:'event:"<img>',color:'red;background:url(bad)'}
  for (const mode of ['month','day','agenda']) {
    const html = render(mode,[unsafe],{canCreate:false})
    assert.match(html,/&lt;img&gt;/)
    assert.doesNotMatch(html,/<img>|url\(bad\)|data-cw-create|data-act=/)
  }
  assert.match(render('agenda'),/没有可显示的条目/)
})

test('完全重叠、长包短、部分重叠连成一组，紧邻下一组不多占列', () => {
  const arrange = (...pairs) => clockLayout(pairs.map(([a,b],i)=>segment(event(i,a,b),day)))
  const same = arrange(...Array(8).fill(['09:00','09:30']))
  assert.equal(same[0].group.width,8)
  assert.equal(new Set(same.map(b=>b.lane)).size,8)
  const nested = arrange(['09:00','12:00'],['09:15','10:00'],['10:00','10:30'],['11:00','11:30'])
  assert.deepEqual(nested.map(b=>b.lane),[0,1,1,1])
  const chain = arrange(['09:00','10:00'],['09:30','11:00'],['10:30','12:00'],['11:30','13:00'],['13:00','14:00'])
  assert.deepEqual(chain.map(b=>b.lane),[0,1,0,1,0])
  assert.deepEqual(chain.map(b=>b.group.size),[4,4,4,4,1])
  const tiny = arrange(['23:56','23:57'],['23:58','23:59'])
  assert.ok(tiny.every(b=>b.bottom<=1440 && b.bottom-b.top>=20))
  assert.notEqual(tiny[0].lane,tiny[1].lane)
})

const capabilities = { edit:true, move:true, resize:true }
const writable = { ...event(4,'23:00'), end:next+'T01:30:00+08:00', capabilities, timezone:'UTC' }
const point = (day,minute) => ({day,minute})
const zone = 'Asia/Shanghai'

test('时间轴和月格仅对允许拖动的原生日程显示手柄，跨夜分段只允许调整真实边缘', () => {
  const html = render('week',[writable],{zone})
  assert.equal(html.match(/data-cv-move/g).length,2)
  assert.equal(html.match(/data-cv-resize="start"/g).length,1)
  assert.equal(html.match(/data-cv-resize="end"/g).length,1)
  const all = render('month',[{...spanning,capabilities}])
  assert.equal(all.match(/data-cv-move/g).length,2)
  assert.equal(all.match(/data-cv-resize/g).length,2)
  assert.doesNotMatch(render('day',[writable],{zone:'Local'}),/data-cv-move|data-cv-resize/)
  assert.equal(canDrag({...writable,capabilities:{edit:true,move:true}},zone,'end'),false)
  for (const source of ['focus','task','health','finance','count']) {
    const item = {...writable,source}
    assert.doesNotMatch(render('day',[item],{zone}),/data-cv-move|data-cv-resize/)
    assert.throws(()=>proposal({item,from:point(day,1380)},point(day,1395),zone),/编辑器/)
  }
})

test('拖选支持正反向、15 分钟吸附、午夜跨年、闰日、排他结束边界', () => {
  const select = (from,to)=>proposal({from},to,zone).options
  assert.deepEqual(select(point(day,548),point(day,593)),{day,time:'09:00',endDate:day,endTime:'10:00'})
  assert.deepEqual(select(point(day,600),point(day,544)),{day,time:'09:00',endDate:day,endTime:'10:00'})
  assert.deepEqual(select(point(day,1439),point(day,1440)),{day,time:'23:45',endDate:next,endTime:'00:00'})
  assert.deepEqual(select(point('2027-12-31',1425),point('2028-01-01',46)),
    {day:'2027-12-31',time:'23:45',endDate:'2028-01-01',endTime:'00:45'})
  assert.deepEqual(select(point(next),point(day)),{day,endDate:'2028-03-02'})
  assert.equal(select(point('9998-12-31',1439),point('9998-12-31',1440)).endDate,'9999-01-01')
})

test('拖动跨夜第二段保持抓取点和绝对时长，调整单端不改变另一端，提交原时区', () => {
  const change = (from,to,edge)=>proposal({item:writable,from,edge},to,zone)
  const moved = change(point(next,60),point('2028-03-02',94))
  assert.deepEqual(moved.preview,{start:next+'T23:30',end:'2028-03-02T02:00'})
  assert.deepEqual(moved.options.change,{allDay:false,startDate:next,endDate:next,startTime:'15:30',endTime:'18:00',
    timezone:'UTC',startOffset:0,endOffset:0})
  const early = change(point(day,1380),point(day,1323),'start')
  assert.deepEqual(early.preview,{start:day+'T22:00',end:next+'T01:30'})
  const shorter = change(point(next,90),point(day,1440),'end')
  assert.deepEqual(shorter.preview,{start:day+'T23:00',end:next+'T00:00'})
  assert.throws(()=>change(point(next,90),point(day,1380),'end'),/晚于/)
  assert.equal(change(point(day,1390),point(day,1391)),undefined)
  assert.equal(change(point(day),point(next)).preview.start,next+'T23:00')
})

test('全天跨周条带移动以抓住的日期为基准，尾部含落点，越界不能提交', () => {
  const item = {...spanning,capabilities}
  const change = (from,to,edge)=>proposal({item,from:point(from),edge},point(to),'Local').options.change
  assert.deepEqual(change('2028-02-28',next),{allDay:true,startDate:'2028-02-28',endDate:'2028-03-03'})
  assert.equal(change(day,next,'end').endDate,'2028-03-02')
  assert.equal(change('2028-02-26',day,'start').startDate,day)
  assert.throws(()=>change(day,'1900-01-01'),/范围/)
  assert.throws(()=>change('2028-02-26','9998-12-31'),/范围/)
})

test('春季缺口不可放置，正常移动保留实际时长，回拨第二个钟点保留偏移秒数', () => {
  const zone = 'America/New_York'
  const spring = '2026-03-08', fall = '2026-11-01'
  const item = { ...writable, timezone:zone, start:'2026-03-07T01:30:00-05:00',end:'2026-03-07T02:30:00-05:00' }
  const from = point('2026-03-07',90)
  const moved = proposal({item,from},point(spring,90),zone)
  assert.deepEqual(moved.preview,{start:spring+'T01:30',end:spring+'T03:30'})
  assert.equal(moved.options.change.endOffset,-14400)
  assert.throws(()=>proposal({item,from},point(spring,120),zone),/跳过/)
  assert.throws(()=>proposal({from:point(spring,120)},point(spring,180),zone),/跳过/)
  const second = {...item,start:fall+'T01:00:00-05:00',end:fall+'T01:45:00-05:00'}
  const resize = proposal({item:second,from:point(fall,60),edge:'start'},point(fall,75),zone)
  assert.equal(resize.options.change.startOffset,-18000)
  assert.equal(resize.options.change.endOffset,-18000)
})
