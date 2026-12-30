import { esc, icon } from '../../shared/ui.js'
import { add } from '../../shared/dates.js'
import { highlight, sortNames } from './query.js'
import { grip } from './gestures.js'
import { blockText } from './time-block.js'

const priorities = ['无优先级', '低优先级', '中优先级', '高优先级']
const options = entries => entries.map(([value, text]) => `<option value="${value}">${esc(text)}</option>`).join('')
export const listsHTML = lists => options(lists.filter(l => !l.archivedAt).map(l => [l.id, l.name]))
// 刷新目录时保留用户指定的目标，失效后必须重新选择，不能静默改投收集箱。
export function updateDestination(select,lists,id) {
  select.innerHTML = listsHTML(lists)
  if (!id) return
  if (!lists.some(l => l.id === +id && !l.archivedAt)) {
    const unavailable = new Option('原清单不可用，请重选',id)
    unavailable.disabled = true
    select.add(unavailable)
  }
  select.value = id
}
const priorityOptions = options([3, 2, 1, 0].map(i => [i, priorities[i]]))
const swipeOptions = options([['off','关闭'],['menu','更多操作'],['detail','打开详情'],['select','多选任务']])
const dates = 'min="1900-01-01" max="9998-12-31"'
const button = (id, name, title, attr = '') =>
  `<button type="button" class="tk-icon" ${id ? `id="${id}"` : ''} title="${title}" aria-label="${title}" ${attr}>${icon(name)}</button>`

export const workspace = `
<div id="tasks">
  <div class="tk-shade" hidden></div>
  <nav id="task-nav" aria-label="任务导航" tabindex="-1">
    <div class="tk-brand">待办管理${button('task-nav-close','x','关闭清单导航')}</div>
    <button id="task-global-search">${icon('search',17)}搜索任务</button>
    <button id="task-template-library" class="te-link" aria-haspopup="dialog">${icon('copy',17)}<span>任务与清单模板</span></button>
    <button id="task-calendar" data-view="calendar">${icon('calendar-days',17)}<span>任务日历</span></button>
    <button data-act="go:focus" class="te-link">${icon('timer',17)}<span>番茄专注</span></button>
    <button data-act="go:habit" class="te-link">${icon('target',17)}<span>习惯打卡</span></button>
    <button data-act="go:insights" class="te-link">${icon('chart-no-axes-combined',17)}<span>效率复盘</span></button>
    <div id="task-views"></div>
    <div class="tk-group">我的清单${button('task-new-list','plus','新建清单')}</div>
    <form id="task-list-create" hidden><input name="name" required maxlength="120" placeholder="清单名称" aria-label="清单名称">
      <button type="submit" aria-label="确认新建清单">${icon('check',16)}</button>
      ${button('task-list-cancel','x','取消新建清单')}</form>
    <div id="task-lists"></div>
    <div id="task-archive"></div>
    <details class="tk-swipes">
      <summary>列表滑动设置</summary>
      <label>左滑<select data-swipe="left">${swipeOptions}</select></label>
      <label>右滑<select data-swipe="right">${swipeOptions}</select></label>
    </details>
  </nav>
  <div class="tk-list">
    <div class="tk-heading">
      ${button('task-nav-toggle','panel-left','切换清单导航','aria-controls="task-nav"')}
      <h1 id="task-heading">全部任务</h1><span id="task-total" title="当前任务数量，已完成单独计数"></span>
      ${button('task-search','search','搜索任务')}
      <button id="task-filter" aria-label="高级筛选" title="高级筛选" class="tk-icon"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M3 6h18M6 12h12M10 18h4"/></svg></button>
      ${button('task-select','check-check','多选任务','aria-pressed="false"')}
      <label class="tk-sort" title="任务排序">${icon('list-ordered',19)}<span></span>
        <select id="task-sort" aria-label="任务排序">${options(Object.entries(sortNames))}</select>
      </label>
      <button class="tk-icon" id="task-direction" aria-label="切换排序方向"></button>
    </div>
    <div class="tb-switch" role="group" aria-label="任务视图">
      <button id="task-calendar-list" data-layout="list">${icon('list-checks',16)}列表</button>
      <button data-layout="board"><svg width="16" height="16" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><rect x="1" y="2" width="3.5" height="11" rx="1"/><rect x="6.25" y="2" width="3.5" height="7" rx="1"/><rect x="11.5" y="2" width="3.5" height="9" rx="1"/></svg>看板</button>
      <button id="task-calendar-switch" data-layout="calendar">${icon('calendar-days',16)}日历</button>
      <button data-layout="matrix"><svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><rect x="1.5" y="1.5" width="13" height="13" rx="2"/><path d="M8 2v12M2 8h12"/></svg>四象限</button>
      <button data-ai="tools" aria-label="AI 整理与排期" title="智能整理与排期">AI</button>
    </div>
    <div id="task-criteria" hidden></div>
    <div class="tk-filter" hidden>${icon('search',16)}<input type="search" id="task-keyword" placeholder="标题、描述、标签或清单" maxlength="120" aria-label="搜索任务"><label><input type="checkbox" id="task-include-done">含已完成</label>${button('task-search-close','x','关闭搜索')}</div>
    <div id="task-batch" hidden>
      <div><strong role="status"></strong><button id="task-all">全选</button><button id="task-cancel">退出多选</button></div>
      <small>全选当前搜索与清单的所有分页，含折叠的已完成任务</small>
      <div>
        <select id="task-operation" aria-label="批量操作"></select>
        <input type="date" id="task-batch-date" aria-label="批量截止日期" ${dates} hidden>
        <select id="task-batch-priority" aria-label="批量优先级" hidden>${priorityOptions}</select>
        <select id="task-batch-list" aria-label="批量移动至清单" hidden></select>
        <button id="task-apply" class="primary">应用</button>
      </div>
    </div>
    <button id="task-empty" hidden>清空回收站</button>
    <div class="tk-compose">
      <form id="task-quick" aria-label="快速添加任务">
        <div class="tk-quick-line">${icon('plus',21)}<input name="title" maxlength="120" autocomplete="off" required placeholder="添加任务，按 Enter 保存" aria-label="任务标题">
          <button type="button" data-ai="parse">智能识别</button>
          ${button('task-quick-close','x','关闭快速添加')}</div>
        <div class="tk-picks">
          <label class="tk-pick">${icon('calendar',15)}<span>日期</span><input type="date" name="dueDate" aria-label="截止日期" ${dates}></label>
          <label class="tk-pick">${icon('flag',15)}<span>优先级</span><select name="priority" aria-label="优先级">${priorityOptions}</select></label>
          <label class="tk-pick">${icon('list',15)}<span>收集箱</span><select name="listId" aria-label="所属清单"></select></label>
          <button type="submit" class="primary">添加</button>
        </div>
        <output hidden></output>
      </form>
    </div>
    <div id="task-notice" role="status"></div>
    <div id="tk-calendar" role="region" aria-label="任务日历" hidden></div>
    <div id="tk-board" role="region" aria-label="任务分列" hidden></div>
    <div class="tk-scroll" tabindex="-1"><div id="task-rows"></div>
      <button id="task-done-toggle" hidden></button><div id="task-done"></div>
    </div>
    <button id="task-add" aria-label="添加任务">${icon('plus',26)}</button>
  </div>
  <aside id="task-detail" aria-label="任务详情" tabindex="-1" hidden></aside>
  <div id="task-menu" role="group" aria-label="任务操作" hidden></div>
  <div id="task-toast" role="status" hidden></div>
</div>`

export function navButton([id, name, glyph], count, current) {
  return `<button data-view="${id}" aria-current="${current === id ? 'page' : 'false'}">${icon(glyph,18)}
    <span>${esc(name)}</span><small>${count || 0}</small></button>`
}

export function dateLabel(day, today) {
  if (!day) return ''
  if (day === today) return '今天'
  if (day === add(today, 1)) return '明天'
  return (day.slice(0,4) === today.slice(0,4) ? '' : day.slice(0,4)+'年') + (+day.slice(5,7)) + '月' + (+day.slice(8)) + '日'
}

export function checkbox(t) {
  const done = t.status === 'done'
  return `<button type="button" class="tk-check" role="checkbox" aria-checked="${done}" aria-label="${done ? '撤销完成' : '标记完成'}"><span>${done ? icon('check',14) : ''}</span></button>`
}

export function more() {
  return `<button type="button" class="tk-more tk-icon" aria-label="更多操作" aria-controls="task-menu">${icon('ellipsis',19)}</button>`
}

export function row(t, ctx) {
  const match = (text,summary) => highlight(text,ctx.matchText,summary)
  const done = t.status === 'done', trash = !!t.deletedAt
  const when = t.dueDate || t.startDate
  const clock = t.dueDate ? t.dueTime : t.startTime
  const history = trash || !!t.archivedAt
  const due = !done && !history && (t.overdue ? '已逾期' : t.dueNow ? '到期' : '')
  const summary = [
    history && ctx.missing.has(t.id) && '<b class="tk-doing">本地草稿</b>',
    history && `<span class="tk-stamp">${trash ? '删除':'归档'} · ${esc(stamp(t.deletedAt || t.archivedAt,ctx.zone))}</span>`,
    t.parentId && `<span>${icon('list-tree',13)}子任务</span>`,
    t.status === 'doing' && '<b class="tk-doing">进行中</b>',
    t.timeBlock && `<span>执行 ${esc(blockText(t.timeBlock,ctx.zone))}</span>`,
    t.childCount > 0 && `<span>${icon('list-tree',13)}${t.childDone}/${t.childCount}</span>`,
    ...(t.tagIds || []).map(id => ctx.tags.has(id) && `<span class="tk-tag" data-row-tag="${id}" style="--tag-color:${ctx.tagColors.get(id)}">#${match(ctx.tags.get(id))}</span>`),
    `<span>${icon('list',13)}${match(ctx.names.get(t.listId) || '收集箱')}</span>`,
    t.body && `<span class="tk-summary">${match(t.body,true)}</span>`,
  ].filter(Boolean).join('')
  return `<div class="tk-row${done ? ' tk-complete' : ''}${ctx.selected === t.id ? ' tk-selected' : ''}" data-id="${t.id}" data-p="${t.priority}">
    ${ctx.selecting ? '<button class="tk-pick-row" role="checkbox" aria-label="选择任务"><span>'+icon('check',14)+'</span></button>' :
      history ? icon(trash ? 'trash-2':'library',17) : (ctx.sort === 'manual' && ctx.view !== 'done' ? grip() : '') + checkbox(t)}
    <button class="tk-open">
      <span class="tk-copy"><span class="tk-title">${match(t.title || '未命名任务')}</span>
        <span class="tk-meta">${summary}</span>
      </span>
      <span class="tk-aside">
        ${t.repeating ? icon('repeat-2',15) : ''}${t.remind || t.alertCount ? icon('bell',15) : ''}
        <span class="tk-flag" title="${priorities[t.priority]}" aria-label="${priorities[t.priority]}">${icon('flag',14)}<span>${['无','低','中','高'][t.priority]}</span></span>
        ${when ? `<span class="tk-date ${due ? 'tk-late' : ''}">${due ? due+' · ' : ''}${dateLabel(when,ctx.today)} ${esc(clock)}</span>` : ''}
      </span>
    </button>
    ${ctx.selecting ? '' : (history ? '<button class="tk-restore">恢复</button>' : '') + more()}
  </div>`
}

export function menu(t, movement, handle, canSelect, archivedList, hasUnfinished) {
  const action = (op,glyph,text,disabled = false) =>
    `<button data-action="${op}" ${disabled ? 'disabled' : ''}>${icon(glyph,16)}${text}</button>`
  const moves = movement ? action('up','chevron-up','上移',!movement.up) + action('down','chevron-down','下移',!movement.down) : ''
  if (handle) return moves + action('edit','eye','查看详情')
  const select = canSelect ? action('select','check-check','多选任务') : ''
  if (t.deletedAt) return action('restore','undo-2','恢复任务') + select + action('purge','trash-2','永久删除')
  if (t.archivedAt) return action('unarchive','undo-2','取消归档') + select
  const complete = hasUnfinished ? action('complete-family','check-check','连同子任务完成') : ''
  return action('edit','pencil-line','编辑详情') + action('copy','copy',archivedList ? '恢复清单后可复制' : '复制任务',archivedList) +
    complete + select + moves + action('archive','library','归档任务') + action('delete','trash-2','移入回收站')
}

export function stamp(value,zone) {
  if (!value) return '未知'
  const date = new Date(value*1000)
  try { return date.toLocaleString('zh-CN',{timeZone:zone === 'Local' ? undefined : zone,hour12:false}) }
  catch { return date.toLocaleString('zh-CN') }
}

export function snapshot(t,m) {
  const fields = [
    ['清单',m.names.get(t.listId) || '原清单不可用'],['状态',{todo:'待处理',doing:'进行中',done:'已完成'}[t.status]],
    ['分组',t.sectionId && m.sections.find(s => s.id === t.sectionId)?.name],
    ['优先级',priorities[t.priority]],['父任务', t.parentId && (m.items.get(t.parentId)?.title || '#'+t.parentId)],
    ['标签',(t.tagIds || []).map(id => m.tags.get(id)).join('、')],
    ['开始',[t.startDate,t.startTime].join(' ').trim()],['截止',[t.dueDate,t.dueTime].join(' ').trim()],
    ['全天',t.allDay && '是'],['预计耗时',t.estimateMinutes && t.estimateMinutes+' 分钟'],
    ['重复',t.seriesId && '系列任务'],['提醒', (t.remind || t.alertCount) && '已暂停'],
    ['创建时间',stamp(t.createdAt,m.zone)],['更新时间',stamp(t.updatedAt,m.zone)],
    ['完成时间',t.status === 'done' && stamp(t.completedAt,m.zone)],
    ['归档时间',t.archivedAt && stamp(t.archivedAt,m.zone)],['删除时间',t.deletedAt && stamp(t.deletedAt,m.zone)]
  ]
  return `<div class="tk-detail-top">${button('task-close','panel-right','关闭详情')}<strong>${t.deletedAt ? '回收站':'已归档'}</strong>
    <button class="tk-restore">恢复</button>${more()}</div>
    <div class="tk-detail-scroll tk-snapshot"><h2>${esc(t.title)}</h2><p>${esc(t.body)}</p>
    <dl>${fields.filter(([,v]) => v).map(([k,v]) => '<dt>'+k+'</dt><dd>'+esc(v)+'</dd>').join('')}</dl></div>`
}

export function detail(t, lists) {
  const line = (glyph, label, content) => `<div class="tk-property"><span>${icon(glyph,16)}${label}</span>${content}</div>`
  const dateLine = (key, label) => line('calendar', label, `<div class="tk-date-pair">
    <input type="date" name="${key}Date" aria-label="${label}日期" ${dates}>
    <input type="time" name="${key}Time" aria-label="${label}时间"></div>`)
  return `<div class="tk-detail-top">${button('task-close','panel-right','关闭详情')}<strong>任务详情</strong>
    <span role="status" id="task-save-state"></span>${more()}</div>
    <div class="tk-detail-scroll"><fieldset class="tk-fields" aria-label="任务属性">
      <div class="tk-save-error" hidden><span></span>
        <button id="task-retry">重试</button><button id="task-discard">载入最新</button></div>
      <div class="tk-property" id="task-scope-line" hidden><span>${icon('repeat-2',16)}编辑范围</span>
        <select id="task-repeat-scope" aria-label="重复任务编辑范围"><option value="one">仅本次</option><option value="future">本次及后续</option></select></div>
      <div class="tk-detail-title">${checkbox(t)}<textarea name="title" maxlength="120" rows="1" placeholder="任务标题" aria-label="任务标题"></textarea></div>
      <textarea name="body" rows="4" aria-label="任务描述" placeholder="添加描述…"></textarea>
      ${!t.parentId?'<button type="button" data-ai="split">AI 拆解任务</button>':''}
      <div id="task-properties"></div>
      <div id="task-children" role="group" aria-label="子任务"></div>
      ${line('circle-check','状态', `<select name="status" aria-label="任务状态">${options([['todo','待处理'],['doing','进行中'],['done','已完成']])}</select>`)}
      ${line('link-2','依赖',`<button type="button" class="tk-schedule-open" id="task-relations" aria-haspopup="dialog"><span>前置与后置</span>${icon('chevron-right',14)}</button>`)}
      ${line('copy','模板',`<button type="button" class="tk-schedule-open" id="task-templates" aria-haspopup="dialog"><span>保存模板或复制结构</span>${icon('chevron-right',14)}</button>`)}
      ${line('flag','优先级', `<select name="priority" aria-label="优先级">${priorityOptions}</select>`)}
      ${line('list','清单', `<select name="listId" aria-label="所属清单">${listsHTML(lists)}</select>`)}
      <hr>
      ${line('sun','全天','<label class="tk-hit"><input type="checkbox" name="allDay" aria-label="全天任务"></label>')}
      ${dateLine('start','开始')}
      ${dateLine('due','截止')}
      ${line('calendar-clock','计划执行',`<button type="button" class="tk-schedule-open" data-task-block aria-haspopup="dialog"><span></span>${icon('chevron-down',14)}</button>`)}
      <div class="tk-execution" role="group" aria-label="执行时段"></div>
      <div class="tk-detail-actions">
        <button type="button" data-segment="add" aria-haspopup="dialog" hidden>${icon('plus',15)}添加执行段</button>
        <button type="button" data-task-global>${icon('calendar-days',15)}在全局日历中查看</button>
      </div>
      ${line('repeat-2','重复',`<button type="button" class="tk-schedule-open" id="task-repeat" aria-label="重复规则" aria-haspopup="dialog"><span>不重复</span>${icon('chevron-down',14)}</button>`)}
      ${line('bell','站内提醒',`<button type="button" class="tk-schedule-open" id="task-alerts" aria-label="管理站内提醒" aria-haspopup="dialog"><span>添加提醒</span>${icon('chevron-down',14)}</button>`)}
      ${line('bell','渠道提醒','<label class="tk-hit"><input type="checkbox" name="remind" aria-label="到时提醒"></label>')}
      <small class="tk-help"></small>
      ${line('timer','预计耗时','<div class="tk-duration"><input name="estimateMinutes" aria-label="预计耗时（分钟）" aria-describedby="task-estimate-error" type="number" min="0" step="1" inputmode="numeric"> 分钟</div>')}
      <small id="task-estimate-error" role="alert" hidden>请输入非负整数分钟，无效输入不会保存</small>
      ${line('timer','累计专注',`<button type="button" id="task-focus" data-act="go:focus/${t.id}" title="关联此任务开始专注"><span>读取中…</span>去专注${icon('chevron-right',14)}</button>`)}
      <div class="tk-detail-actions">
        <button type="button" data-execution="activity" aria-haspopup="dialog">${icon('clock',15)}任务动态</button>
        <button type="button" data-execution="documents" aria-haspopup="dialog">${icon('link-2',15)}关联文档</button>
        <button type="button" data-execution="links" aria-haspopup="dialog">${icon('tag',15)}项目与标签</button>
      </div>
      <div class="tk-stamps"></div>
    </fieldset></div>`
}

export function empty(text) {
  return `<div class="tk-empty"><svg width="144" height="108" viewBox="0 0 144 108" aria-hidden="true">
    <ellipse cx="72" cy="92" rx="59" ry="6" fill="var(--light)" stroke="none"/>
    <path d="M17 78Q7 56 30 34T79 16Q126 12 131 57T104 86H32Z" fill="var(--canvas)" stroke="none"/>
    <g stroke="var(--green)" stroke-width="1.6"><path d="M29 86Q13 57 23 59Q32 60 32 79Q35 47 45 53Q50 59 34 86" fill="var(--light)"/>
    <g transform="rotate(7 73 53)"><rect x="44" y="18" width="58" height="71" rx="7" fill="var(--paper)"/>
    <rect x="60" y="13" width="24" height="11" rx="5" fill="var(--light)"/>
    <path d="m54 40 3 3 5-6m-8 17 3 3 5-6M69 40h20M69 54h16M54 69h20"/></g>
    <circle cx="99" cy="75" r="17" fill="var(--green)"/><path d="m92 75 5 5 10-11" stroke="var(--paper)" stroke-width="3"/>
    <path d="M116 25v10m-5-5h10M25 37v6m-3-3h6"/></g></svg><strong>${text}</strong></div>`
}
