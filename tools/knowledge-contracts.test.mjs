import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parsers } from 'prettier/plugins/babel'

// 仅检查模块源码，不启动服务，不接触个人数据。
function sources(dir, ext) {
  const root = new URL('../' + dir + '/', import.meta.url)
  return new Map(
    readdirSync(root)
      .filter((name) => name.endsWith(ext) && !name.endsWith('_test.go'))
      .map((name) => [name, readFileSync(new URL(name, root), 'utf8')]),
  )
}
const web = sources('frontend/pages/knowledge', '.js')
const go = sources('backend/internal/knowledge', '.go')
const main = web.get('knowledge.js')

function* calls(node) {
  if (!node || typeof node !== 'object') return
  if (node.type === 'CallExpression') yield node
  for (const [key, value] of Object.entries(node)) {
    if (!['loc', 'tokens', 'comments', 'extra'].includes(key)) yield* calls(value)
  }
}

function serverRoutes() {
  const routes = new Set()
  for (const source of go.values()) {
    for (const [, method, path] of source.matchAll(/"(GET|POST) \/api\/knowledge\/([^"]+)"/g))
      routes.add(method + ' ' + path)
  }
  // 部分路由分开判断方法和子路径。
  const backups = go.get('backup_http.go')
  for (const [, method, action] of backups.matchAll(/"(GET|POST) (\/\w+)?"/g))
    routes.add(method + ' backups' + (action || ''))
  if (backups.includes('r.Method == "GET" && action == "/download"')) routes.add('GET backups/download')
  if (backups.includes('r.Method == http.MethodGet && r.URL.Path == "/api/knowledge/integrity"'))
    routes.add('GET integrity')
  const upload = go.get('import_http.go')
  if (upload.includes('r.Method == "GET" && r.URL.Path == "/api/knowledge/import/progress"'))
    routes.add('GET import/progress')
  if (upload.includes('r.Method != "POST"')) {
    for (const [, path] of upload.matchAll(/"(?:\/api\/knowledge\/)(import\/(?:apply|preview))"/g))
      routes.add('POST ' + path)
  }
  const portable = go.get('portable.go')
  if (portable.includes('r.Method != "GET"')) {
    for (const [, path] of portable.matchAll(/case "\/api\/knowledge\/(portable[^"]*)"/g)) routes.add('GET ' + path)
  }
  return routes
}

function paths(node, file) {
  if (node.type === 'StringLiteral') return [node.value.split('?')[0]]
  if (node.type === 'ConditionalExpression') return [...paths(node.consequent, file), ...paths(node.alternate, file)]
  if (node.callee?.name === 'query') return paths(node.arguments[0], file)
  if (node.callee?.name === 'contentPath') {
    assert.match(web.get('viewer.js'), /contentPath = .*'knowledge\/attachments\/file\?id='/)
    return ['knowledge/attachments/file']
  }
  if (node.name === 'path' && file === 'backups.js') {
    assert.match(web.get(file), /const path = 'knowledge\/integrity'/)
    return ['knowledge/integrity']
  }
  if (node.operator === '+' && node.left.type === 'StringLiteral') {
    const prefix = node.left.value
    if (prefix.includes('?')) return paths(node.left, file)
    if (prefix === 'notes/' && file === 'notes.js') {
      const keys = web.get(file).match(/\[('[a-z]+'(?:,\s*'[a-z]+')*)\]\.includes\(key\)/)[1]
      return [...keys.matchAll(/'([a-z]+)'/g)].map(([, key]) => prefix + key)
    }
    if (prefix === 'recycle/' && file === 'recycle.js')
      return [...web.get(file).matchAll(/submit\('([a-z]+)'/g)].map(([, key]) => prefix + key)
    return paths(node.right, file).map((p) => prefix + p)
  }
  assert.fail('需要核对新的动态路径 ' + file + ':' + node.loc.start.line)
}

test('知识库请求方法与后端路由对应', async (t) => {
  const routes = serverRoutes()
  const used = new Set()
  let count = 0
  for (const [file, source] of web) {
    const tree = await parsers.babel.parse(source)
    for (const {
      callee,
      arguments: [path, body],
    } of calls(tree.program)) {
      const name = callee.name || (callee.object?.type === 'ThisExpression' && callee.property.name)
      if (!['request', 'api', 'attachmentBlob', 'download'].includes(name)) continue
      if (file === 'knowledge.js' && (path?.name === 'path' || path?.left?.value === 'knowledge/')) continue
      const post = ['request', 'api'].includes(name) && body && body.type !== 'NullLiteral' && body.name !== 'undefined'
      const options = paths(path, file)
      assert.ok(options.length, file)
      for (const option of options) {
        if (name !== 'request') assert.ok(option.startsWith('knowledge/'), file)
        const key = (post ? 'POST ' : 'GET ') + option.replace(/^knowledge\//, '')
        assert.ok(routes.has(key), file + ':' + path.loc.start.line + ' ' + key)
        used.add(key)
      }
      count++
    }
  }
  assert.ok(count > 0)
  t.diagnostic(
    count +
      ' 处调用，' +
      used.size +
      ' 个方法与路径组合，未从上述入口引用 ' +
      [...routes].filter((r) => !used.has(r)).join(', '),
  )
})

test('静态 data-kb 操作有分发入口，按需加载的工具页导出了指定函数', (t) => {
  const actions = new Set([...main.matchAll(/(?:case |key === )'([a-z-]+)'/g)].map(([, key]) => key))
  for (const [, key] of main.matchAll(/\['([a-z-]+)', \['/g)) actions.add(key)
  const controls = new Set()
  for (const [file, source] of web) {
    // 撤销提示在自身 onclick 中拦截冒泡，除恢复操作外统一关闭。
    if (file === 'workspace-ux.js' && /box\.onclick = [^}]*undo-delete[^}]*else dismiss\(\)/.test(source))
      actions.add('hide-undo')
    for (const [, key] of source.matchAll(/dataset\.kb [!=]== '([a-z-]+)'/g)) actions.add(key)
    for (const [, key] of source.matchAll(/data-kb="([a-z-]+)"/g)) controls.add(key)
    if (file === 'tree.js' || /import \{[^}]*\bbutton\b[^}]*\} from '\.\/tree.js'/.test(source))
      for (const [, key] of source.matchAll(/\bbutton\('([a-z-]+)'/g)) controls.add(key)
  }
  assert.ok(controls.size > 0)
  for (const key of controls) assert.ok(actions.has(key), key)
  const lazy = [...main.matchAll(/lazy\(\(\) => import\('\.\/([^']+)'\), '(\w+)'\)/g)]
  assert.ok(lazy.length > 0)
  for (const [, file, name] of lazy) assert.match(web.get(file), new RegExp('export (async )?function ' + name + '\\b'))
  t.diagnostic(controls.size + ' 个静态操作，' + lazy.length + ' 个延迟加载工具页')
})
