// 在样式表加载前同步选择主题。这里只允许固定枚举，不把存储内容拼入 HTML 或 CSS。
;(() => {
  const key = 'daybook.appearance.v1'
  const media = matchMedia('(prefers-color-scheme: dark)')
  const motion = matchMedia('(prefers-reduced-motion: reduce)')
  const options = {
    mode: ['system', 'light', 'dark'],
    accent: ['pine', 'blue', 'iris', 'rose'],
    density: ['comfortable', 'compact'],
    font: ['normal', 'small', 'large'],
  }
  function normalize(input) {
    const value = { reduce: input?.reduce === true }
    for (const [name, choices] of Object.entries(options)) {
      value[name] = choices.includes(input?.[name]) ? input[name] : choices[0]
    }
    return Object.freeze(value)
  }
  function read() {
    try {
      return normalize(JSON.parse(localStorage.getItem(key)))
    } catch {
      return normalize()
    }
  }
  let prefs = read()
  let stored = true
  function paint() {
    const root = document.documentElement
    const theme = prefs.mode === 'system' ? (media.matches ? 'dark' : 'light') : prefs.mode
    Object.assign(root.dataset, {
      theme, accent: prefs.accent, density: prefs.density, font: prefs.font,
      motion: prefs.reduce || motion.matches ? 'reduce' : 'normal',
    })
    document.querySelector('meta[name="theme-color"]:not([data-habit-theme])').content =
      theme === 'dark' ? '#141c1b' : '#f5f7f3'
    window.dispatchEvent(new CustomEvent('daybook:appearance', { detail: prefs }))
  }
  window.daybookAppearance = Object.freeze({
    get value() { return prefs },
    get persisted() { return stored },
    set(update) {
      prefs = normalize({ ...prefs, ...update })
      try {
        localStorage.setItem(key, JSON.stringify(prefs))
        stored = true
      } catch {
        stored = false
      }
      paint()
    },
  })
  media.addEventListener('change', () => { if (prefs.mode === 'system') paint() })
  motion.addEventListener('change', paint)
  window.addEventListener('storage', (event) => {
    if (event.key === key || event.key === null) {
      prefs = read()
      stored = true
      paint()
    }
  })
  paint()
})()
