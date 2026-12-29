// 浏览器恢复滚动时列表可能还是骨架屏。只在本标签页保存短期位置，
// 历史项只带序号，任务、日历、知识库等内部滚动容器仍由工作区管理。
const positions = new Map()
const sharedPages = new Set(['home', 'stats', 'settings', 'med', 'water', 'weight', 'sport', 'expense', 'income', 'search'])
let nextPosition = 0
let visible

function capture() {
  if (visible) visible.y = window.scrollY
}
window.addEventListener('scroll', capture, { passive: true })
window.addEventListener('popstate', capture)
window.addEventListener('daybook:unpair', () => {
  visible = undefined
  positions.clear()
})

export function enterPosition(state) {
  visible = undefined
  if (!sharedPages.has(state.page)) return
  const saved = positions.get(history.state?.daybookPosition)
  if (!saved || saved.hash !== location.hash || saved.instance !== state.instance) return
  if (state.page === 'search' && saved.query !== state.q) return
  return saved
}

export function showPosition(state, saved) {
  if (!sharedPages.has(state.page)) return
  let key = history.state?.daybookPosition
  if (!positions.has(key)) {
    key = `${performance.timeOrigin}-${++nextPosition}`
    history.replaceState({ ...history.state, daybookPosition: key }, '')
  }
  visible = { hash: location.hash, instance: state.instance, offset: state.offset, y: window.scrollY }
  if (state.page === 'search') visible.query = state.q
  positions.delete(key)
  positions.set(key, visible)
  if (positions.size > 100) positions.delete(positions.keys().next().value)
  if (saved && saved.hash === location.hash && saved.instance === state.instance) {
    window.scrollTo(0, saved.y)
    capture()
  }
}
