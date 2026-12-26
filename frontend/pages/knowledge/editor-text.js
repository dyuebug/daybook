// 使用字面量和 UTF-16 偏移，与 textarea 选区一致。
export function matches(text, query) {
  const offsets = []
  if (query) for (let at = text.indexOf(query); at !== -1; at = text.indexOf(query, at + query.length)) offsets.push(at)
  return offsets
}

export function replaceMatches(text, query, replacement, count) {
  if (!query) return text
  if (text.length + (replacement.length - query.length) * count > 2 * 1024 * 1024)
    throw new Error('替换结果超过正文大小限制')
  return text.replaceAll(query, () => replacement)
}

export function tableOfContents(headings) {
  const levels = []
  return headings
    .map(({ level, text, anchor }) => {
      while (levels.length && levels.at(-1) >= level) levels.pop()
      const indent = '  '.repeat(levels.length)
      levels.push(level)
      const label = (text || '未命名章节').replace(/\s+/g, ' ').replace(/[\\\[\]*_`<>~$&]/g, '\\$&')
      // chapterTargets 已将锚点限制为字母、数字、下划线和短横线，保留中文便于阅读源码。
      return indent + '- [' + label + '](#' + anchor + ')'
    })
    .join('\n')
}
