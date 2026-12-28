import { icon } from '../../shared/ui.js'
import { healthRequest } from '../tasks/habit-measurements.js'

const pages = [
  ['habit-stats','统计','chart-no-axes-combined'], ['streak','连续','flame'],
  ['awards','勋章','sparkle'], ['habit-notices','提醒','bell'],
]

export function reportNav(page) {
  return '<nav class="hr-nav" aria-label="习惯回顾">'+pages.map(([key,label,glyph])=>
    `<a href="#${key}" ${page===key?'aria-current="page"':''}>${icon(glyph,16)}${label}${key==='habit-notices'?'<b data-hr-badge hidden></b>':''}</a>`).join('')+'</nav>'
}

export function setBadge(root,unread) {
  const b=root.querySelector('[data-hr-badge]')
  b.hidden=!unread
  b.textContent=unread>99?'99+':String(unread||'')
  b.parentNode.setAttribute('aria-label',unread?'提醒，'+unread+' 条未读':'提醒')
}

// 角标读取失败不阻塞首页打卡，进入提醒页可重试。
export function badgeReader(root,signal) {
  let loading
  signal.addEventListener('abort',()=>loading?.abort(),{once:true})
  return async instance=>{
    if (signal.aborted) return
    loading?.abort()
    const ctl=loading=new AbortController()
    const badge=root.querySelector('[data-hr-badge]')
    try {
      const data=await healthRequest('tasks/awards?'+new URLSearchParams({instance,compact:1}),undefined,ctl.signal)
      if (ctl!==loading || signal.aborted || data.instance!==instance) return
      setBadge(root,data.unread)
    } catch {
      if (ctl!==loading || signal.aborted) return
      badge.hidden=true
      badge.parentNode.setAttribute('aria-label','提醒，未读数暂不可用')
    }
  }
}
