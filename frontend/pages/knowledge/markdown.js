import { esc } from '../../shared/ui.js'
import { Marked } from './vendor/marked.js'
import DOMPurify from './vendor/purify.js'
import hljs from './vendor/highlight.js'
import { attachmentID } from './viewer.js'
import { enhanceCode } from './code-view.js'
import { enhanceMarkdown, mathExtensions } from './math-diagrams.js'

const options = {
  gfm: true,
  renderer: {
    html: ({ text }) => esc(text),
    // 清洗前不生成任何 src。图片候选地址仅作为文本属性，挂载前再验证。
    image: ({ href, text, title, raw }) =>
      `<img alt="${esc(title || text)}" data-image="${esc(href)}" data-ref="${esc(raw)}">`,
    link({ href, text, raw }) {
      if (!attachmentID(href)) return false
      return `<span data-file="${esc(href)}" data-ref="${esc(raw)}">${esc(text)}</span>`
    },
    code({ text, lang }) {
      const language = lang?.split(/\s+/)[0]?.toLowerCase() || ''
      let code = esc(text)
      if (language && text.length <= 65536 && hljs.getLanguage(language)) {
        code = hljs.highlight(text, { language, ignoreIllegals: true }).value
      }
      return `<pre><code title="${esc(language)}">${code}</code></pre>`
    },
  },
}
const parser = new Marked(options, { extensions: mathExtensions })
// 只在知识库正文启用行内语法。代码围栏、转义字符和行内代码继续交给 Markdown 词法器。
const wikiParser = new Marked(options, {
  extensions: [
    ...mathExtensions,
    {
      name: 'kbWiki',
      level: 'inline',
      start: (src) => src.indexOf('[['),
      tokenizer(src) {
        const raw = /^\[\[[^\[\]\r\n]+\]\](?!\()/.exec(src)?.[0]
        if (raw) return { type: 'kbWiki', raw }
      },
      renderer({ raw }) {
        const [target, label] = raw.slice(2, -2).split('|', 2)
        return `<span data-wiki="${esc(raw)}">${esc(label || target)}</span>`
      },
    },
  ],
})

const allow = {
  RETURN_DOM_FRAGMENT: true,
  ALLOW_DATA_ATTR: false,
  ALLOW_ARIA_ATTR: false,
  ALLOWED_TAGS:
    'h1 h2 h3 h4 h5 h6 p br hr a img ul ol li input blockquote pre code span strong em del table thead tbody tr th td'.split(
      ' ',
    ),
  ALLOWED_ATTR: 'href alt title data-image data-file data-ref data-wiki type checked disabled start align class'.split(
    ' ',
  ),
}
const slug = (text) =>
  text
    .trim()
    .toLowerCase()
    .replace(/\s+/g, '-')
    .replace(/[^\p{L}\p{N}_-]/gu, '') || 'section'

function linkTargets(fragment, headings) {
  const targets = new Map()
  const counts = new Map()
  for (const heading of headings) {
    const base = slug(heading.textContent)
    let name = base,
      n = counts.get(base) || 0
    while (targets.has(name)) name = base + '-' + ++n
    counts.set(base, n)
    heading.id = 'kb-heading-' + name
    targets.set(name, heading)
  }
  for (const link of fragment.querySelectorAll('a')) {
    const href = link.getAttribute('href')?.trim() || ''
    if (href.startsWith('#')) {
      link.removeAttribute('href')
      let name
      try {
        name = decodeURIComponent(href.slice(1))
      } catch {
        continue
      }
      const target = targets.get(slug(name))
      if (!target) continue
      link.href = '#' + encodeURIComponent(target.id)
      link.onclick = (event) => {
        event.preventDefault()
        const preview = target.closest('.kb-preview')
        preview.scrollTop += target.getBoundingClientRect().top - preview.getBoundingClientRect().top - 16
      }
    } else if (/^(https?:\/\/|mailto:)/i.test(href) && ['https:', 'http:', 'mailto:'].includes(link.protocol)) {
      link.target = '_blank'
      link.rel = 'noopener noreferrer'
    } else link.removeAttribute('href')
  }
}

function loadImage(img) {
  const path = img.dataset.image || ''
  if (attachmentID(path)) return
  img.removeAttribute('data-ref')
  img.removeAttribute('data-image')
  let url
  try {
    url = new URL(path, location.href)
  } catch {
    /* 非法地址仅显示替代文字。 */
  }
  if (
    !path ||
    url?.origin !== location.origin ||
    !/^https?:$/.test(url.protocol) ||
    url.username ||
    url.password ||
    url.pathname.startsWith('/api/')
  ) {
    img.replaceWith('〔图片未加载' + (img.alt ? ' · ' + img.alt : '') + '〕')
    return
  }
  img.loading = 'lazy'
  img.referrerPolicy = 'no-referrer'
  img.src = url.href
}

function codeBlock(pre) {
  const code = pre.querySelector('code')
  if (!code) return
  const line = document.createElement('div')
  line.className = 'kb-code-strip'
  const copy = document.createElement('button')
  copy.type = 'button'
  copy.textContent = '复制'
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(code.textContent)
      copy.textContent = '已复制'
    } catch {
      const range = document.createRange()
      range.selectNodeContents(code)
      const selection = window.getSelection()
      selection.removeAllRanges()
      selection.addRange(range)
      copy.textContent = document.execCommand?.('copy') ? '已复制' : '已选中，请手动复制'
    }
    setTimeout(() => {
      copy.textContent = '复制'
    }, 1800)
  }
  line.append(code.title || '代码', copy)
  code.removeAttribute('title')
  pre.before(line)
}

export function renderMarkdown(body, markdown, wiki = false) {
  if (!DOMPurify.isSupported) throw new Error('浏览器不支持安全预览')
  const fragment = DOMPurify.sanitize((wiki ? wikiParser : parser).parse(markdown), allow)
  const headings = Array.from(fragment.querySelectorAll('h1,h2,h3,h4,h5,h6'))
  linkTargets(fragment, headings)
  for (const img of fragment.querySelectorAll('img')) loadImage(img)
  for (const input of fragment.querySelectorAll('input')) {
    input.type = 'checkbox'
    input.disabled = true
    const label = input.closest('li')?.textContent.trim().split('\n', 1)[0]
    input.setAttribute('aria-label', label?.slice(0, 160) || '任务')
  }
  for (const pre of fragment.querySelectorAll('pre')) codeBlock(pre)
  for (const table of fragment.querySelectorAll('table')) {
    const wrapper = document.createElement('div')
    wrapper.className = 'kb-table-scroll'
    wrapper.setAttribute('role', 'region')
    wrapper.setAttribute('aria-label', '文档表格，可横向滚动')
    wrapper.tabIndex = 0
    table.before(wrapper)
    wrapper.append(table)
  }
  body.replaceChildren(fragment)
  enhanceCode(body)
  enhanceMarkdown(body)
  return headings
}

// 仅对用户明确选择的单篇文档提取章节，不触发图片及附件加载。
export function chapterTargets(markdown) {
  if (!DOMPurify.isSupported) return []
  const fragment = DOMPurify.sanitize(wikiParser.parse(markdown), allow)
  const headings = [...fragment.querySelectorAll('h1,h2,h3,h4,h5,h6')]
  linkTargets(fragment, headings)
  return headings.map((h) => ({
    level: Number(h.tagName[1]),
    text: h.textContent.trim(),
    anchor: h.id.slice('kb-heading-'.length),
  }))
}

export function chapterLabels(markdown) {
  return chapterTargets(markdown)
    .map((item) => item.text)
    .filter((label) => label && !/[\[\]|\r\n]/.test(label))
}
