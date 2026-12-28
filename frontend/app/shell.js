import { isHabitReport, kinds, meta, s } from '../shared/state.js'
import { $, btn, icon } from '../shared/ui.js'

const nav = (k) => btn('go:' + k, icon(meta[k][1]) + (k === 'health' ? '健康概览' : meta[k][0]), s.page === k || k === 'habit' && isHabitReport(s.page) || k === 'stats' && s.page === 'insights' ? 'selected' : '')
// 仅在习惯与健康页面提供安装入口。保持原有联网读取，不注册请求拦截器。
function habitAppearance(enabled) {
  const manifest = document.querySelector('link[rel="manifest"][data-habit-theme]')
  document.body.classList.toggle('habit-shell',enabled)
  if (enabled && !manifest) {
    document.head.insertAdjacentHTML('beforeend','<link rel="manifest" data-habit-theme href="/habit.webmanifest">')
    document.querySelector('meta[name="theme-color"]').insertAdjacentHTML('beforebegin',
      '<meta name="theme-color" media="(prefers-color-scheme: dark)" content="#141c1b" data-habit-theme>')
  } else if (!enabled && manifest) {
    manifest.remove()
    document.querySelector('meta[data-habit-theme]')?.remove()
  }
}

export function shell() {
  habitAppearance(s.page === 'habit' || s.page === 'health' || isHabitReport(s.page))
  const group = (title, keys) =>
    `<div class="group">${title ? `<small>${title}</small>` : ''}${keys.map(nav).join('')}</div>`
  $('#side').innerHTML =
    `<a class="brand" href="#home"><img src="/brand.svg" alt="">日序<span>Daybook</span></a>
 ${group('', ['home', 'calendar', 'stats'])}${group('计划与记录', ['task', 'focus', 'habit', 'count', 'note', 'knowledge', 'ledger'])}${group('健康管理', ['health', 'water', 'med', 'weight', 'sport'])}
 <div class="foot">${s.local ? nav('assistant') : ''}${nav('settings')}<small><i></i> ${s.local ? '本地存储' : '已配对设备'}</small></div>`
  const create = isHabitReport(s.page) ? btn('go:habit',icon('arrow-left',17)+'习惯','soft') : s.page === 'health' ? btn('go:habit',icon('target',17)+'习惯','soft') : s.page === 'ledger'
    ? btn('new:income', icon('plus', 16) + '记收入', 'line') + btn('new:expense', icon('minus', 16) + '记支出', 'line') + btn('quick-money',icon('plus', 17)+'记一笔','primary','记一笔 (N)')
    : btn('new:' + (kinds.includes(s.page) ? s.page : 'choose'), icon('plus') + '新建', 'primary')
  $('#top').innerHTML = `${btn('menu', icon('menu'), 'mobile', '打开导航')}<h1>${meta[s.page][0]}</h1>
 ${btn('search', icon('search', 17) + '<span>搜索记录</span><kbd>Ctrl K</kbd>', 'search', '搜索记录')}
 ${btn('alerts', icon('bell', 21), 'plain bell', '提醒中心')}
 ${create}`
  $('#bottom').innerHTML = ['home', 'task', 'habit', 'calendar', 'menu']
    .map((k, i) =>
      btn(
        s.page === 'ledger' && i === 2 ? 'quick-money' : k === 'menu' ? 'menu' : 'go:' + k,
        s.page === 'ledger' && i === 2 ? icon('circle-plus',21)+'记一笔' : icon(meta[k]?.[1] || 'menu', 21) + ['今日', '待办', '习惯', '日历', '更多'][i],
        s.page === k || k === 'habit' && (s.page === 'health' || isHabitReport(s.page)) ? 'active' : '',
      ),
    )
    .join('')
  if (document.body.classList.contains('habit-shell')) $('#bottom .active')?.setAttribute('aria-current','page')
  document.title = meta[s.page][0] + ' · 日序'
}
