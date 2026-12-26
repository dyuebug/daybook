import { esc, icon } from '../../shared/ui.js'
import { add } from '../../shared/dates.js'

const priorities = ['无优先级', '低优先级', '中优先级', '高优先级']
const options = entries => entries.map(([value, text]) => `<option value="${value}">${esc(text)}</option>`).join('')
export const listsHTML = lists => options(lists.filter(l => !l.archivedAt).map(l => [l.id, l.name]))
const priorityOptions = options([3, 2, 1, 0].map(i => [i, priorities[i]]))
const dates = 'min="1900-01-01" max="9998-12-31"'
const button = (id, name, title, attr = '') =>
  `<button type="button" class="tk-icon" ${id ? `id="${id}"` : ''} title="${title}" aria-label="${title}" ${attr}>${icon(name)}</button>`

export const workspace = `
<div id="tasks">
  <div class="tk-shade" hidden></div>
  <nav id="task-nav" aria-label="任务导航" tabindex="-1">
    <div class="tk-brand">待办管理${button('task-nav-close','x','关闭清单导航')}</div>
    <div id="task-views"></div>
    <div class="tk-group">我的清单${button('task-new-list','plus','新建清单')}</div>
    <form id="task-list-create" hidden><input name="name" required maxlength="120" placeholder="清单名称" aria-label="清单名称">
      <button type="submit" aria-label="确认新建清单">${icon('check',16)}</button>
      ${button('task-list-cancel','x','取消新建清单')}</form>
    <div id="task-lists"></div>
    <div id="task-archive"></div>
  </nav>
  <div class="tk-list">
    <div class="tk-heading">
      ${button('task-nav-toggle','panel-left','切换清单导航','aria-controls="task-nav"')}
      <h1 id="task-heading">全部任务</h1><span id="task-total" title="当前任务数量，已完成单独计数"></span>
      ${button('task-search','search','搜索当前清单')}
      <label class="tk-sort" title="任务排序">${icon('list-ordered',19)}<span></span>
        <select id="task-sort" aria-label="任务排序">${options([['new','最新创建'],['due','截止日期'],['priority','优先级'],['manual','手动顺序']])}</select>
      </label>
    </div>
    <div class="tk-filter" hidden>${icon('search',16)}<input type="search" id="task-keyword" placeholder="搜索标题或描述" aria-label="搜索标题或描述">${button('task-search-close','x','关闭搜索')}</div>
    <div class="tk-compose">
      <form id="task-quick" aria-label="快速添加任务">
        <div class="tk-quick-line">${icon('plus',21)}<input name="title" maxlength="120" autocomplete="off" required placeholder="添加任务，按 Enter 保存" aria-label="任务标题">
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
    <div class="tk-scroll" tabindex="-1"><div id="task-rows"></div>
      <button id="task-done-toggle" hidden></button><div id="task-done"></div>
    </div>
    <button id="task-add" aria-label="添加任务">${icon('plus',26)}</button>
  </div>
  <aside id="task-detail" aria-label="任务详情" tabindex="-1" hidden></aside>
  <div id="task-menu" role="group" aria-label="任务操作" hidden></div>
  <div id="task-toast" role="status" hidden></div>
</div>`

export function views(lists, today) {
  const tomorrow = add(today, 1), until = add(today, 7)
  const day = t => t.dueDate || t.startDate
  return [
    ['all', '全部任务', 'list-checks', () => true],
    ['inbox', '收集箱', 'folder', t => t.listId === 1],
    ['today', '今天', 'sun', t => day(t) === today],
    ['tomorrow', '明天', 'sunrise', t => day(t) === tomorrow],
    ['week', '最近 7 天', 'calendar-days', t => day(t) >= today && day(t) < until],
    ['late', '已逾期', 'clock-3', t => t.overdue && t.status !== 'done'],
    ...lists.filter(l => l.id !== 1 && !l.archivedAt).map(l => ['list:' + l.id, l.name, 'list', t => t.listId === l.id]),
    ['done', '已完成', 'circle-check', t => t.status === 'done'],
    ['trash', '回收站', 'trash-2', t => !!t.deletedAt],
  ]
}

export function navButton([id, name, glyph], count, current) {
  return `<button data-view="${id}" aria-current="${current === id ? 'page' : 'false'}">${icon(glyph,18)}
    <span>${esc(name)}</span><small>${count || ''}</small></button>`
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
  const done = t.status === 'done', trash = !!t.deletedAt
  const when = t.dueDate || t.startDate
  const clock = t.dueDate ? t.dueTime : t.startTime
  const due = !done && !trash && (t.overdue ? '已逾期' : t.dueNow ? '到期' : '')
  const summary = [
    trash && ctx.missing.has(t.id) && '<b class="tk-doing">本地草稿</b>',
    t.status === 'doing' && '<b class="tk-doing">进行中</b>',
    t.childCount > 0 && `<span>${icon('list-tree',13)}${t.childDone}/${t.childCount}</span>`,
    ...(t.tagIds || []).map(id => ctx.tags.has(id) && `<span class="tk-tag">#${esc(ctx.tags.get(id))}</span>`),
    `<span>${icon('list',13)}${esc(ctx.names.get(t.listId) || '收集箱')}</span>`,
    t.body && `<span class="tk-summary">${esc(t.body.slice(0,100))}</span>`,
  ].filter(Boolean).join('')
  return `<div class="tk-row${done ? ' tk-complete' : ''}${ctx.selected === t.id ? ' tk-selected' : ''}" data-id="${t.id}" data-p="${t.priority}">
    ${trash ? icon('trash-2',17) : checkbox(t)}
    <button class="tk-open" ${trash ? 'disabled' : ''}>
      <span class="tk-copy"><span class="tk-title">${esc(t.title || '未命名任务')}</span>
        <span class="tk-meta">${summary}</span>
      </span>
      <span class="tk-aside">
        ${t.seriesId ? icon('repeat-2',15) : ''}${t.remind ? icon('bell',15) : ''}
        <span class="tk-flag" title="${priorities[t.priority]}" aria-label="${priorities[t.priority]}">${icon('flag',14)}<span>${['无','低','中','高'][t.priority]}</span></span>
        ${when ? `<span class="tk-date ${due ? 'tk-late' : ''}">${due ? due+' · ' : ''}${dateLabel(when,ctx.today)} ${esc(clock)}</span>` : ''}
      </span>
    </button>
    ${trash ? '<button class="tk-restore">恢复</button>' : more()}
  </div>`
}

export function menu() {
  return `<button data-action="edit">${icon('pencil-line',16)}编辑详情</button>
    <button data-action="copy">${icon('copy',16)}复制任务</button>
    <button data-action="delete">${icon('trash-2',16)}移入回收站</button>`
}

export function detail(t, lists) {
  const line = (glyph, label, content) => `<div class="tk-property"><span>${icon(glyph,16)}${label}</span>${content}</div>`
  const dateLine = (key, label) => line('calendar', label, `<div class="tk-date-pair">
    <input type="date" name="${key}Date" aria-label="${label}日期" ${dates}>
    <input type="time" name="${key}Time" aria-label="${label}时间"></div>`)
  return `<div class="tk-detail-top">${button('task-close','panel-right','关闭详情')}<strong>任务详情</strong>
    <span role="status" id="task-save-state"></span>${more()}</div>
    <div class="tk-detail-scroll">
      <div class="tk-save-error" hidden><span></span>
        <button id="task-retry">重试</button><button id="task-discard">载入最新</button></div>
      <div class="tk-detail-title">${checkbox(t)}<textarea name="title" maxlength="120" rows="1" placeholder="任务标题" aria-label="任务标题"></textarea></div>
      <textarea name="body" rows="4" aria-label="任务描述" placeholder="添加描述…"></textarea>
      ${line('circle-check','状态', `<select name="status" aria-label="任务状态">${options([['todo','待处理'],['doing','进行中'],['done','已完成']])}</select>`)}
      ${line('flag','优先级', `<select name="priority" aria-label="优先级">${priorityOptions}</select>`)}
      ${line('list','清单', `<select name="listId" aria-label="所属清单">${listsHTML(lists)}</select>`)}
      <hr>
      ${line('sun','全天','<label class="tk-hit"><input type="checkbox" name="allDay" aria-label="全天任务"></label>')}
      ${dateLine('start','开始')}
      ${dateLine('due','截止')}
      ${line('bell','到时提醒','<label class="tk-hit"><input type="checkbox" name="remind" aria-label="到时提醒"></label>')}
      <small class="tk-help"></small>
      ${line('timer','预计耗时','<div class="tk-duration"><input name="estimateMinutes" aria-label="预计耗时（分钟）" aria-describedby="task-estimate-error" type="number" min="0" step="1" inputmode="numeric"> 分钟</div>')}
      <small id="task-estimate-error" role="alert" hidden>请输入非负整数分钟，无效输入不会保存</small>
      <div class="tk-stamps"></div>
    </div>`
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
