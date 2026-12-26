// npm ci --prefix tools 后运行本脚本。可传入隔离安装的 node_modules 目录。
const fs = require('node:fs')
const path = require('node:path')
const modules = process.argv[2] || path.join(__dirname, 'node_modules')
const output = path.join(__dirname, '../frontend/pages/knowledge/vendor')
fs.mkdirSync(output, { recursive: true })
for (const [key, pkg, file] of [
  ['marked', 'marked', 'lib/marked.esm.js'],
  ['purify', 'dompurify', 'dist/purify.es.mjs'],
  ['highlight', '@highlightjs/cdn-assets', 'es/highlight.min.js'],
  ['katex', 'katex', 'dist/katex.mjs'],
  ['mermaid', 'mermaid', 'dist/mermaid.min.js'],
]) {
  const dir = path.join(modules, pkg)
  const source = fs.readFileSync(path.join(dir, file), 'utf8').replace(/^\/\/# sourceMappingURL=.*$/gm, '')
  fs.writeFileSync(path.join(output, key + '.js'), source.trimEnd() + '\n')
  for (const name of fs.readdirSync(dir).filter((name) => /^(LICENSE|THIRD_PARTY_NOTICES)/.test(name))) {
    fs.copyFileSync(path.join(dir, name), path.join(output, key + '-' + name + '.txt'))
  }
}

// 仅分发 WOFF2。将公式计数器限定在知识库正文，避免影响其他模块。
const dist = path.join(modules, 'katex/dist')
const css = fs
  .readFileSync(path.join(dist, 'katex.min.css'), 'utf8')
  .replace(/,url\(fonts\/[^)]+\) format\("(?:woff|truetype)"\)/g, '')
  .replace('body{counter-reset:', '.kb .kb-body{counter-reset:')
fs.writeFileSync(path.join(output, 'katex.css'), css)
fs.mkdirSync(path.join(output, 'fonts'), { recursive: true })
for (const file of fs.readdirSync(path.join(dist, 'fonts')).filter((file) => file.endsWith('.woff2'))) {
  fs.copyFileSync(path.join(dist, 'fonts', file), path.join(output, 'fonts', file))
}
