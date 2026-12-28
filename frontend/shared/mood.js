import { esc, icon } from './ui.js'

export const moodLabels = ['很差','低落','一般','不错','很好']
const palette = ['#f69b8d','#c0aff2','#9acbf6','#86dbb9','#ffd770']
const mouths = ['M10 22Q16 14 22 22','M11 21Q16 18 21 21','M12 20H20','M10 18Q16 25 22 18','M9 18H23Q16 31 9 18Z']

export function moodFace(score,size=28) {
  if (!moodLabels[score-1]) return ''
  const eyes=score===5?'M8 14q2 -5 5 0m6 0q2 -5 5 0':score===1?'M9 12l3 2m8 0l3 -2':'M11 12v2m10 -2v2'
  return `<svg width="${size}" height="${size}" viewBox="0 0 32 32" aria-hidden="true" class="hh-face">
    <circle cx="16" cy="16" r="15" fill="${palette[score-1]}" stroke="none"/>
    <path d="${eyes} ${mouths[score-1]}" fill="${score===5?'#583c26':'none'}" stroke="#343136" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  </svg>`
}

// 首页只展示服务端已确认的最新一笔。离线页不保存已同步心情或备注。
export function moodStrip(metric,score,offline=false) {
  if (!metric) return ''
  const title=offline?'<strong>记心情</strong>':`<button type="button" data-th="health" data-metric="${esc(metric)}"
    aria-label="心情记录与备注">${score?'心情 · '+moodLabels[score-1]:'此刻心情'}${icon('chevron-right',14)}</button>`
  return `<div class="hh-mood" role="group" aria-label="快速记录心情">${title}${moodLabels.map((label,i)=>
    `<button type="button" data-th="mood" data-score="${i+1}" aria-label="记录心情，${label}" title="${label}"
    aria-pressed="${score===i+1}">${moodFace(i+1)}</button>`).join('')}</div>`
}

export function moodRecord(metric,amount) {
  // 断网期间也固定发生时刻，恢复时由服务端按原件时区确定归属日。
  const measuredAt=new Date().toISOString().replace(/\.\d{3}Z$/,'Z')
  return {action:'create',metric,amount,measuredAt}
}

export function moodOptions(score) {
  return '<div class="hh-mood-options" role="radiogroup" aria-label="心情">'+moodLabels.map((label,i)=>
    `<label><input type="radio" name="amount" value="${i+1}" required ${score===i+1?'checked':''}>
    ${moodFace(i+1,32)}${label}</label>`).join('')+'</div>'
}
