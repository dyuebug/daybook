// 页面计时只负责显示，服务端时间和上次封口时长决定实际进度。
export function progressAt(session,now,dayStart=0,dayEnd=Infinity) {
  const running = session?.state === 'running'
  const until = running && session.targetAt ? Math.min(now,session.targetAt) : now
  const extra = running ? Math.max(0,until-session.resumedAt) : 0
  const elapsed = (session?.elapsed || 0)+extra
  const planned = session?.planned || 0
  const focus = session?.mode==='countup' || session?.mode==='pomodoro'
  const today = focus && running ? Math.max(0,Math.min(dayEnd,until)-Math.max(dayStart,session.resumedAt)) : 0
  return {
    seconds:planned ? Math.max(0,planned-elapsed) : elapsed,
    fraction:planned ? Math.min(1,elapsed/planned) : (elapsed%3600)/3600,
    due:!!(running && session.targetAt && now>=session.targetAt),
    today,
  }
}

export function timerText(seconds) {
  const part = value => String(Math.floor(value)).padStart(2,'0')
  const hours = Math.floor(seconds/3600)
  return (hours ? part(hours)+':' : '')+part(seconds/60%60)+':'+part(seconds%60)
}

export function duration(seconds) {
  const h = Math.floor(seconds/3600), m = Math.floor(seconds%3600/60), s = seconds%60
  return [h && h+' 时',m && m+' 分',s && s+' 秒'].filter(Boolean).join(' ') || '0 秒'
}
