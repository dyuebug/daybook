import { monthStart } from './dates.js'

export const meta = {
  home: ['今日概览', 'layout-dashboard'],
  projects: ['项目管理', 'folder-open'],
  goals: ['目标管理', 'target'],
  tags: ['全局标签', 'tag'],
  inbox: ['统一收集箱', 'folder-input'],
  calendar: ['全局日历', 'calendar-days'],
  stats: ['数据统计', 'chart-no-axes-combined'],
  insights: ['效率复盘', 'chart-no-axes-combined'],
  task: ['待办管理', 'circle-check-big'],
  focus: ['番茄专注', 'timer'],
  habit: ['习惯与健康', 'target'],
  'habit-stats': ['习惯统计', 'chart-no-axes-combined'],
  streak: ['连续打卡', 'flame'],
  awards: ['我的勋章', 'sparkle'],
  'habit-notices': ['习惯提醒', 'bell'],
  health: ['健康管理', 'heart-pulse'],
  med: ['用药记录', 'pill'],
  water: ['喝水记录', 'glass-water'],
  weight: ['体重记录', 'scale'],
  sport: ['运动打卡', 'bike'],
  count: ['倒数日', 'timer'],
  note: ['备忘录', 'notebook-pen'],
  knowledge: ['知识库', 'book-open'],
  ledger: ['个人记账', 'wallet'],
  expense: ['支出', 'arrow-up-right'],
  income: ['收入', 'arrow-down-left'],
  assistant: ['微信助手', 'headset'],
  notifications: ['通知中心', 'bell'],
  settings: ['设置', 'settings'],
  search: ['搜索结果', 'search'],
}

const labels = { task: '待办', habit: '习惯', med: '用药', water: '喝水', weight: '体重', sport: '运动', count: '倒数日', note: '备忘录', expense: '支出', income: '收入' }
export const kinds = Object.keys(labels)
export const label = (kind) => labels[kind]
export const pageSize = 50
export const s = {
  page: 'home',
  day: '',
  today: '',
  month: '',
  offset: 0,
  rows: [],
  q: '',
  span: 7,
  chart: 'task',
}

// 月视图始终跟随选中日期，避免翻月和新建记录各自维护月份。
export function selectDay(day) {
  s.day = day
  s.month = monthStart(day)
}

// 首页和统计按类别取数据，月历和趋势图按日期取数据。先分组，避免逐格扫描全部记录。
export function groupBy(rows, key) {
  const groups = new Map()
  for (const row of rows) {
    const value = row[key]
    if (!groups.has(value)) groups.set(value, [])
    groups.get(value).push(row)
  }
  return (value) => groups.get(value) || []
}

export const isHabitReport = page => ['habit-stats','streak','awards','habit-notices'].includes(page)
