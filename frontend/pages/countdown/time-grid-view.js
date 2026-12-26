import { periodProgress, localDay } from './dates.js'
import { timeGrid } from './time-grid.js'

const states = { past: '已过去', today: '今天', future: '未到来' }

// 详情初始只输出折叠入口，展开后才计算分组、创建格子。
export function gridSummary(event, today) {
  const progress = event.progress || periodProgress(event.startDate, event.date, today)
  if (!progress) return ''
  return `<details class="cd-time-grid">
    <summary>时间格子<span>共 ${progress.total} 天</span></summary>
    <div class="cd-time-body"></div>
  </details>`
}

function gridBody(event, today) {
  const data = timeGrid(event.startDate, event.date, today)
  if (!data) return ''
  const { cells, unit, step, progress } = data
  const { percent, elapsed, remaining } = progress
  const scale = unit === 'day' ? '1 天' : unit === 'week' ? '1 周' : step + ' 个月'
  const legend = Object.entries(states)
    .map(
      ([state, label]) =>
        `<span><i data-state="${state}"></i>${state === 'today' && unit !== 'day' ? '含今天' : label}</span>`,
    )
    .join('')
  const tiles = cells
    .map(({ start, end, state }) => {
      const range = start === end ? start : start + ' 至 ' + end
      return `<i data-state="${state}" title="${range} · ${states[state]}"></i>`
    })
    .join('')
  const status = today < event.startDate ? '尚未开始' : today >= event.date ? '已到期' : '时间消耗'
  const current = cells.find((cell) => cell.state === 'today')
  const position =
    current && unit !== 'day'
      ? `<div>今天所在格　<time>${current.start}</time> 至 <time>${current.end}</time></div>`
      : ''
  return `<div class="cd-time-stats">
      <span><strong>${percent}%</strong> ${status}</span>
      <span>已过 ${elapsed} 天 · 剩余 ${remaining} 天</span>
    </div>
    <div class="cd-time-cells" data-unit="${unit}" aria-hidden="true">${tiles}</div>
    <div class="cd-time-key">${legend}<span>每格 ${scale}</span></div>
    <div class="cd-time-caption">
      <div><time>${event.startDate}</time> 起，<time>${event.date}</time> 到期</div>
      ${position}
      ${current ? '今天计入剩余，' : ''}目标日不占格。仅表示时间消耗。
    </div>`
}

export function bindTimeGrid(root, event, expanded, refreshDetail) {
  const details = root.querySelector('.cd-time-grid')
  if (!details) return
  const body = details.querySelector('.cd-time-body')
  function render() {
    if (!details.open) body.replaceChildren()
    else if (!body.childElementCount) body.innerHTML = gridBody(event, localDay())
  }
  details.ontoggle = render
  if (expanded) {
    details.open = true
    render()
  }
  // 倒数日页已有午夜更新机制。概览、搜索、日历入口只在详情打开期间安排一次唤醒。
  const now = new Date()
  const refresh = () => {
    if (root.isConnected && localDay() !== localDay(now)) refreshDetail()
  }
  let timer
  if (refreshDetail) {
    const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1)
    timer = setTimeout(refresh, midnight - now + 30)
    document.addEventListener('visibilitychange', refresh)
    window.addEventListener('focus', refresh)
  }
  return () => {
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', refresh)
    window.removeEventListener('focus', refresh)
    details.ontoggle = null
    body.replaceChildren()
  }
}
