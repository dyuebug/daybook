// 只在筛选之后合并同一原件、同一时刻的提醒。各渠道仍有独立状态与操作。
export function groupNotifications(items) {
  const groups = new Map()
  for (const item of items) {
    const source = item.taskId || item.eventId || item.habitId || item.countdownId || item.noteId
    const key = source && item.at
      ? JSON.stringify([item.module, source, item.originalKey, item.at])
      : item.id
    if (!groups.has(key)) groups.set(key, [])
    groups.get(key).push(item)
  }
  return [...groups.values()]
}
