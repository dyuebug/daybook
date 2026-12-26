import { api, attachmentBlob, records } from '../../shared/api.js'
import { pageSize } from '../../shared/state.js'
import { localDay } from './dates.js'

export async function loadCounts(signal) {
  try {
    return await api('countdowns', null, undefined, signal)
  } catch (e) {
    if (e.status === 404) e.message = '请先更新并重启日序后端，再重试倒数日'
    throw e
  }
}

// 分离部署期间旧服务可能尚未更新。只对旧版缺少接口的情况使用原始记录。
export async function countEvents() {
  try {
    const { events, milestonesEnabled, workCalendar } = await loadCounts()
    // 概览、搜索和日历中的行独立渲染，共享本次读取的规则。
    return events.map(({ milestones, ...event }) => ({
      ...event,
      workCalendar,
      milestones: milestonesEnabled ? milestones : undefined,
    }))
  } catch (e) {
    if (e.status !== 404) throw e
    const events = []
    const day = localDay()
    for (;;) {
      const batch = await records(day, 'count', events.length)
      events.push(...batch)
      if (batch.length <= pageSize) return events
    }
  }
}

export async function change(action, body) {
  try {
    return await api('countdowns/' + action, body)
  } catch (e) {
    if (e instanceof TypeError) throw new Error('网络连接失败，请核对保存结果后重试')
    throw e
  }
}

// 图片与事件一次提交，避免保存失败后留下孤立文件。
export function saveCount(event, file) {
  // 里程碑有独立保存入口，普通编辑不覆盖其他设备刚更新的规则。
  if (event.id && event.milestones) {
    event = { ...event }
    delete event.milestones
  }
  if (!file) return change('save', event)
  const data = new FormData()
  data.append('event', JSON.stringify(event))
  data.append('file', file)
  return change('save', data)
}

// 同一轮渲染中只下载一次相同规格的图片，缩略图滚入视口附近再加载。
export function pictures(root) {
  const controller = new AbortController()
  const cache = new Map()
  async function load(img) {
    observer?.unobserve(img)
    const key = img.dataset.picture
    if (!cache.has(key)) {
      cache.set(
        key,
        attachmentBlob('countdowns/image?' + key, controller.signal).then((blob) => {
          if (!controller.signal.aborted) return URL.createObjectURL(blob)
        }),
      )
    }
    try {
      const url = await cache.get(key)
      if (url) img.src = url
    } catch {
      img.remove()
    }
  }
  const observer =
    window.IntersectionObserver &&
    new IntersectionObserver(
      (entries) => {
        for (const entry of entries) if (entry.isIntersecting) load(entry.target)
      },
      { rootMargin: '180px' },
    )
  root.querySelectorAll('[data-picture]').forEach((img) => (observer ? observer.observe(img) : load(img)))
  return () => {
    controller.abort()
    observer?.disconnect()
    cache.forEach((promise) =>
      promise.then(
        (url) => {
          if (url) URL.revokeObjectURL(url)
        },
        () => {},
      ),
    )
  }
}
