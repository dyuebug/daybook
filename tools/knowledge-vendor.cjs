// npm ci --prefix tools 后运行本脚本。仅分发本地 ESM 和许可证。
const fs = require('node:fs')
const path = require('node:path')
const output = path.join(__dirname, '../frontend/pages/knowledge/vendor')
fs.mkdirSync(output, { recursive: true })
for (const [key, pkg, file] of [
  ['marked', 'marked', 'lib/marked.esm.js'],
  ['purify', 'dompurify', 'dist/purify.es.mjs'],
  ['highlight', '@highlightjs/cdn-assets', 'es/highlight.min.js'],
]) {
  const dir = path.join(__dirname, 'node_modules', pkg)
  const source = fs.readFileSync(path.join(dir, file), 'utf8').replace(/^\/\/# sourceMappingURL=.*$/gm, '')
  fs.writeFileSync(path.join(output, key + '.js'), source.trimEnd() + '\n')
  for (const name of fs.readdirSync(dir).filter((name) => name.startsWith('LICENSE'))) {
    fs.copyFileSync(path.join(dir, name), path.join(output, key + '-' + name + '.txt'))
  }
}
