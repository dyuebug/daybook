import { esc } from '../../shared/ui.js'

// 由 Marked 处理转义、代码围栏与行内代码。清洗前仅输出已转义的源码。
export const mathExtensions = [
  {
    name: 'kbDisplayMath',
    level: 'block',
    start: (src) => src.indexOf('\n$$'),
    tokenizer(src) {
      const raw = /^\$\$(?!\$)[\s\S]+?\$\$[ \t]*(?:\n|$)/.exec(src)?.[0]
      if (raw) return { type: 'kbDisplayMath', raw }
    },
    renderer: ({ raw }) => '<span class="kb-math kb-display-math">' + esc(raw.trimEnd()) + '</span>\n',
  },
  {
    name: 'kbInlineMath',
    level: 'inline',
    start: (src) => src.indexOf('$'),
    tokenizer(src) {
      const raw = /^\$(?![\s$])(?:\\[^\n]|[^$\\\n])+(?<!\s)\$(?![\d$])/.exec(src)?.[0]
      if (raw) return { type: 'kbInlineMath', raw }
    },
    renderer: ({ raw }) => '<span class="kb-math">' + esc(raw) + '</span>',
  },
]

let katex
function loadKaTeX() {
  if (katex) return katex
  const style = document.createElement('link')
  style.rel = 'stylesheet'
  style.href = new URL('./vendor/katex.css', import.meta.url).href
  const loaded = new Promise((resolve, reject) => {
    style.onload = resolve
    style.onerror = reject
    document.head.append(style)
  })
  katex = Promise.all([import('./vendor/katex.js'), loaded])
    .then(([module]) => module.default)
    .catch(() => {
      style.remove()
      katex = undefined
    })
  return katex
}

async function renderMath(nodes) {
  const engine = await loadKaTeX()
  for (const element of nodes) {
    if (!element.isConnected) continue
    const raw = element.textContent
    const displayMode = element.classList.contains('kb-display-math')
    const n = displayMode ? 2 : 1
    try {
      if (!engine || raw.length > 8192) throw new Error()
      engine.render(raw.slice(n, -n), element, {
        displayMode,
        trust: false,
        strict: 'error',
        throwOnError: true,
        maxExpand: 500,
        maxSize: 20,
      })
    } catch {
      element.textContent = raw
      element.classList.add('kb-math-error')
      element.title = '公式无法渲染，已保留源码'
    }
  }
}

// 图表按顺序绘制。分屏连续输入时跳过已卸载的旧预览，超时终止并重建 Worker。
let worker, idleTimer, themeObserver
let queue = Promise.resolve()
const darkMode = () => document.body.classList.contains('kb-dark')
function releaseWorker() {
  worker?.terminate()
  worker = undefined
}

function draw(source, dark) {
  clearTimeout(idleTimer)
  worker ??= new Worker(new URL('./diagram-worker.js', import.meta.url))
  return new Promise((resolve) => {
    const fail = () => {
      clearTimeout(timer)
      releaseWorker()
      resolve(null)
    }
    const timer = setTimeout(fail, 8000)
    worker.onerror = fail
    worker.onmessage = ({ data }) => {
      clearTimeout(timer)
      idleTimer = setTimeout(releaseWorker, 30000)
      resolve(data)
    }
    worker.postMessage({ source, dark })
  })
}

function watchTheme() {
  if (themeObserver) return
  let dark = darkMode()
  themeObserver = new MutationObserver(() => {
    if (dark === darkMode()) return
    dark = darkMode()
    for (const figure of document.querySelectorAll('.kb .kb-diagram')) {
      figure.dispatchEvent(new Event('kb-theme'))
    }
  })
  themeObserver.observe(document.body, {
    attributes: true,
    attributeFilter: ['class'],
  })
}

function diagram(pre) {
  const source = pre.textContent.trim()
  const strip = pre.previousElementSibling
  const toggle = document.createElement('button')
  toggle.type = 'button'
  toggle.disabled = true
  toggle.textContent = '绘制中…'
  strip.lastElementChild.before(toggle)
  const figure = document.createElement('div')
  figure.className = 'kb-diagram'
  figure.hidden = true
  pre.after(figure)
  const show = (preview) => {
    figure.hidden = !preview
    pre.hidden = preview
    toggle.textContent = preview ? '查看源码' : '查看图表'
  }
  const failed = () => {
    show(false)
    toggle.disabled = true
    toggle.textContent = '仅显示源码'
    toggle.title = '图表无法安全渲染，请检查语法和资源限制'
  }
  if (
    source.length > 32768 ||
    !/^(?:\s*%%(?!\s*\{)[^\n]*\n)*\s*(?:graph|flowchart|sequenceDiagram|(?:state|class)Diagram(?:-v2)?|gantt|mindmap)\b/.test(
      source,
    ) ||
    /%%\s*\{|(?:^|[;\n])\s*(?:click|link|links)\s|(?:javascript|data|https?|file):|<\s*\/?\s*(?:image|script|iframe|foreignObject|object|embed)\b/i.test(
      source,
    )
  )
    return failed()
  toggle.onclick = () => show(figure.hidden)
  let version = 0
  function schedule() {
    const current = ++version
    queue = queue
      .then(async () => {
        if (!figure.isConnected || current !== version) return
        const svg = await draw(source, darkMode())
        if (!figure.isConnected || current !== version) return
        if (!svg) return failed()
        const image = new Image()
        image.alt = 'Mermaid 图表'
        const url = URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml' }))
        image.onload = image.onerror = () => {
          URL.revokeObjectURL(url)
          if (!figure.isConnected || current !== version) return
          if (!image.naturalWidth) return failed()
          const preview = toggle.disabled || pre.hidden
          figure.replaceChildren(image)
          toggle.disabled = false
          show(preview)
        }
        image.src = url
      })
      .catch(failed)
  }
  watchTheme()
  figure.addEventListener('kb-theme', schedule)
  schedule()
}

export function enhanceMarkdown(body) {
  const formulas = body.querySelectorAll('.kb-math')
  if (formulas.length) renderMath(formulas)
  for (const pre of body.querySelectorAll('.kb-code-strip + pre')) {
    if (pre.previousElementSibling.firstChild.textContent === 'mermaid') diagram(pre)
  }
}
