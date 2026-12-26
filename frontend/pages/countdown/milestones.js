import { diff } from '../../shared/dates.js'
import { anniversaryDate, localDay, reminderOn, shiftDay, validDay } from './dates.js'

export const presetDays = [100, 200, 365, 500, 520, 1000, 1314, 2000, 5000, 10000]
export const defaultMilestones = {
  enabled: true,
  days: presetDays,
  annual: true,
  mode: 'elapsed',
  remind: false,
  time: '09:00',
}

// 原始日是第 1 天，次日才满 1 天。周年独立于天数口径与事件重复周期。
export function dayOffset(n, mode) {
  return n - (mode === 'ordinal' ? 1 : 0)
}

export function specialDates(event, today = localDay()) {
  const { date, milestones: config = defaultMilestones } = event
  const result = { reached: null, upcoming: null }
  if (!config?.enabled || !validDay(date) || !validDay(today)) return result
  if (config.mode && config.mode !== 'elapsed' && config.mode !== 'ordinal') return result
  function consider(target, label) {
    if (!target) return
    const key = target <= today ? 'reached' : 'upcoming'
    const entry = result[key]
    if (entry?.date === target) {
      entry.labels.push(label)
    } else if (!entry || (key === 'reached' ? target > entry.date : target < entry.date)) {
      result[key] = { date: target, labels: [label], days: Math.abs(diff(target, today)) }
    }
  }
  const prefix = config.mode === 'ordinal' ? '第' : '已满'
  for (const n of config.days || []) {
    consider(shiftDay(date, dayOffset(n, config.mode)), `${prefix} ${n} 天`)
  }
  if (config.annual) {
    // 只需看今天附近的周年，即使原始日期在数百年前也不逐年展开。
    const year = +today.slice(0, 4) - +date.slice(0, 4)
    const latest = year > 0 && anniversaryDate(date, year) > today ? year - 1 : Math.max(0, year)
    if (latest) consider(anniversaryDate(date, latest), `第 ${latest} 周年`)
    consider(anniversaryDate(date, latest + 1), `第 ${latest + 1} 周年`)
  }
  return result
}

export function customDays(text) {
  const parts = text
    .trim()
    .split(/[\s,，、;；]+/)
    .filter(Boolean)
  if (parts.some((part) => !/^\d+$/.test(part) || +part < 1 || +part > 3000000))
    throw new Error('自定义天数请填写 1–3000000 的整数，用逗号分隔')
  return parts.map(Number)
}

// 页面提示、概览和提醒中心共用同一份列表。与普通提醒同一时刻只出现一次。
export function todayReminders(events, today = localDay(), enabled = true) {
  const rows = []
  for (const e of events) {
    if (e.archived) continue
    const normal = reminderOn(e, today)
    const config = enabled && e.milestones
    const reached = config?.enabled && config.remind && specialDates(e, today).reached
    const special = reached && reached.date === today
    const merged = special && normal && config.time === e.time
    if (normal && !merged) rows.push(e)
    if (special) {
      const lead = merged ? (e.reminderDays ? `还有 ${e.reminderDays} 天 · ` : '就是今天 · ') : ''
      rows.push({ ...e, time: config.time, title: `${e.title} · ${lead}${reached.labels.join(' · ')}` })
    }
  }
  return rows.sort((a, b) => a.time.localeCompare(b.time) || a.id - b.id)
}
