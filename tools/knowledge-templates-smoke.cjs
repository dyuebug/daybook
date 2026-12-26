// node tools/knowledge-templates-smoke.cjs [--split]，真实 Go 服务和临时数据库。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-templates-'))
const split = process.argv.includes('--split')
const children = []
const failures = []

let origin, browser, page
async function start(name, pkg, args) {
  const file = path.join(dir, name + (process.platform === 'win32' ? '.exe' : ''))
  execFileSync('go', ['build', '-o', file, pkg], {
    cwd: root,
    windowsHide: true,
  })
  const child = spawn(file, ['-port', '0', ...args], {
    cwd: dir,
    windowsHide: true,
  })
  children.push(child)
  let timer
  try {
    return await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(new Error('临时服务启动超时')), 10000)
      child.once('error', reject)
      child.once('exit', (code) => reject(new Error('临时服务退出 ' + code)))
      let log = ''
      child.stderr.setEncoding('utf8')
      child.stderr.on('data', (part) => {
        log += part
        const match = log.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (match) resolve(match[0])
      })
    })
  } finally {
    clearTimeout(timer)
  }
}

async function api(path, data) {
  const response = await page.request.fetch(origin + '/api/knowledge/' + path, {
    method: data ? 'POST' : 'GET',
    headers: { 'X-Daybook': '1', Origin: origin },
    data,
  })
  assert.equal(response.status(), 200, await response.text())
  return response.json()
}

async function main() {
  console.log('知识库模板与编辑器隔离测试目录', dir)
  origin = await start('daybook', split ? './cmd/backend' : '.', ['-data', dir])
  if (split)
    origin = await start('frontend', './cmd/frontend', [
      '-api-port',
      new URL(origin).port,
      '-dir',
      path.join(root, 'frontend'),
    ])

  browser = await chromium.launch(process.platform === 'win32' ? { channel: 'msedge' } : {})
  page = await browser.newPage({
    viewport: { width: 1366, height: 900 },
    hasTouch: true,
  })
  page.setDefaultTimeout(8000)
  page.on('pageerror', (error) => failures.push(error.stack || error.message))
  await page.route(/^https?:\/\//, (route) => {
    if (new URL(route.request().url()).origin === origin) return route.continue()
    failures.push('浏览器尝试直接连接其他服务')
    return route.abort()
  })

  const book = await api('books/save', { name: '开发资料' })
  const daily = await api('daily')
  await api('daily/settings', { ...daily.settings, bookId: book.id, timezone: 'Pacific/Honolulu' })
  const today = (await api('daily')).today
  const folder = await api('folders/create', { bookId: book.id, title: '工具' })
  const child = await api('folders/create', { bookId: book.id, parentId: folder.id, title: '浏览器' })
  const text = '# {{title}}\n\n{{book}} / {{folder}}\n\n## 校验\n\n校验 A\n\n## 校验\n\n```js\n# 忽略\n```\n\n'
  const expanded = text.replace('{{title}}', '新文档').replace('{{book}}', '开发资料').replace('{{folder}}', '浏览器')
  const $ = (s) => page.locator(s)
  const tool = (k) => $('[data-editor=' + k + ']')
  const tpl = (k) => $('[data-tpl=' + k + ']')
  const extra = async (k) => {
    await tool('tools').click()
    await $('[data-extra=' + k + ']').click()
  }
  const submit = async () => {
    await $('dialog [type=submit]').click()
    await $('.kb > dialog').waitFor({ state: 'hidden' })
  }
  const shot = async (name) => {
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true)
    await page.screenshot({ path: path.join(dir, name + '.png') })
  }
  await page.goto(origin + '/#knowledge')
  await $('[data-kb=templates]').click()
  await $('[data-item=builtin-blank]').waitFor()
  assert.equal(await $('[data-item]').count(), 20)
  await $('[data-item=builtin-daily]').click()
  await $('.kb-templates .kb-body h1').waitFor()
  await shot('center')
  await tpl('new').click()
  await $('dialog [name=name]').fill('检查表')
  await $('dialog [name=category]').fill('测试')
  await $('dialog [name=body]').fill(text)
  await submit()
  await tpl('edit').click()
  await $('dialog [name=name]').fill('测试用例')
  await submit()
  await tpl('favorite').click()
  await tpl('favorite').filter({ hasText: '已收藏' }).waitFor()
  await $('[aria-label=模板来源]').selectOption('favorite')
  await $('[aria-label=模板分类]').selectOption('测试')
  assert.equal(await $('[data-item]').count(), 1)
  await tpl('copy').click()
  await submit()
  await $('.kb-tpl-actions strong').filter({ hasText: '副本' }).waitFor()
  page.once('dialog', (d) => d.accept())
  await tpl('delete').click()
  await $('.kb-tpl-actions strong').filter({ hasText: '副本' }).waitFor({ state: 'detached' })
  assert.equal((await api('templates')).filter((t) => !t.builtin).length, 1)
  await $('[aria-label=搜索模板]').fill('测试用例')
  await $('.kb-tpl-actions strong').filter({ hasText: '测试用例' }).waitFor()
  await tpl('use').click()
  await $('dialog [name=title]').fill('新文档')
  await $('dialog [name=parentId]').selectOption(folder.id)
  await $('dialog [name=parentId]').selectOption(child.id)
  await submit()
  await tool('edit').click()
  const src = $('.kb-source')
  assert.equal(await src.inputValue(), expanded)
  const id = page.url().split('/').at(-1)
  const read = () => api('document?id=' + id)
  assert.equal((await read()).parentId, child.id)
  await src.press('Control+Home')
  await extra('toc')
  await page.waitForFunction(() => document.querySelector('.kb-source').value.startsWith('- ['))
  const toc = await src.inputValue()
  assert.equal(toc.split('# 新文档')[0].includes('忽略'), false)
  await tool('split').click()
  await $('.kb-body a').nth(2).waitFor()
  assert.match(decodeURIComponent(await $('.kb-body a').nth(2).getAttribute('href')), /校验-1$/)
  await shot('toc')
  await src.press('Control+z')
  assert.equal(await src.inputValue(), expanded)
  await src.press('Control+Home')
  await src.press('Control+f')
  await $('[aria-label=查找正文]').fill('校验')
  await $('[data-find=next]').click()
  assert.equal(await src.evaluate((t) => t.selectionStart), expanded.indexOf('校验 A'))
  await $('[data-find=prev]').click()
  await $('[aria-label=替换为]').fill('替换')
  await $('[data-find=one]').click()
  assert.equal(await src.inputValue(), expanded.replace('校验', '替换'))
  page.once('dialog', (d) => d.accept())
  await $('[data-find=all]').click()
  assert.equal(await src.inputValue(), expanded.replaceAll('校验', '替换'))
  await src.press('Control+z')
  assert.equal(await src.inputValue(), expanded.replace('校验', '替换'))
  await src.press('Control+z')
  assert.equal(await src.inputValue(), expanded)
  await src.press('Escape')
  await tool('edit').click()
  await tool('tools').click()
  await $('dialog [name=font]').selectOption('20')
  await $('dialog [name=width]').selectOption('720')
  await $('dialog summary').click()
  await $('[data-extra=focus]').click()
  await $('.kb-work.kb-focus').waitFor()
  await tool('fullscreen').click()
  await $('.kb-reader.kb-full').waitFor()
  await src.press('Escape')
  await src.press('Escape')
  await $('.kb-work.kb-focus').waitFor({ state: 'detached' })
  await src.press('Control+End')
  await page.keyboard.type('/template')
  await $('[data-slash=template]').waitFor()
  await src.press('Enter')
  await $('[aria-label=搜索模板]').fill('测试用例')
  await $('.kb-tpl-actions strong').filter({ hasText: '测试用例' }).waitFor()
  const saved = page.waitForResponse((r) => r.url().endsWith('/documents/save') && r.status() === 200)
  await tpl('use').click()
  await $('.kb > dialog').waitFor({ state: 'hidden' })
  assert.equal(await src.inputValue(), expanded.repeat(2))
  await saved
  assert.equal((await read()).body, expanded.repeat(2))
  await src.press('Control+z')
  assert.equal(await src.inputValue(), expanded)
  await src.press('Control+s')
  await $('.kb-save-state').filter({ hasText: '已保存' }).waitFor()
  await extra('template')
  assert.equal(await $('dialog [name=body]').inputValue(), expanded)
  await submit()
  assert.ok((await api('templates')).some((t) => t.name === '新文档' && t.body === expanded))
  const settings = await api('ai/settings', {
    action: 'save',
    revision: (await api('ai/settings')).revision,
    model: {
      provider: 'openai',
      name: '本地面板测试',
      model: 'writer',
      baseUrl: origin + '/v1',
      stream: true,
      temperature: 0.2,
      timeoutSeconds: 10,
      contextLimit: 8192,
      maxTokens: 1000,
    },
  })
  await api('ai/settings', { action: 'enable', enabled: true, revision: settings.revision })
  await page.reload()
  await tool('edit').click()
  await src.press('Control+End')
  await page.keyboard.type('/ai')
  await $('[data-slash=ai]').click()
  await $('.kb-writer').waitFor()
  await page.keyboard.press('Escape')
  await $('.kb-writer').waitFor({ state: 'detached' })
  assert.equal(await src.inputValue(), expanded)
  await src.press('Control+End')
  await page.keyboard.type('/date')
  await $('[data-slash=date]').click()
  assert.equal(await src.inputValue(), expanded + today)
  await src.press('Control+z')
  assert.equal(await src.inputValue(), expanded + '/date')
  for (let n = 0; n < 5 && (await src.inputValue()) !== expanded; n++) await src.press('Control+z')
  assert.equal(await src.inputValue(), expanded)
  assert.equal(await src.evaluate((t) => getComputedStyle(t).fontSize), '20px')
  assert.equal(await $('.kb-paper').evaluate((t) => getComputedStyle(t).maxWidth), '720px')
  await page.setViewportSize({ width: 320, height: 740 })
  await src.press('Control+End')
  await page.keyboard.type('/')
  await $('[data-slash=h2]').tap()
  assert.ok((await src.inputValue()).includes('## ', expanded.length))
  await src.press('Control+z')
  if ((await src.inputValue()) === expanded + '/') await src.press('Control+z')
  assert.equal(await src.inputValue(), expanded)
  await extra('insert')
  await $('[data-item=builtin-daily]').tap()
  await shot('picker-mobile')
  await page.goBack()
  await $('.kb > dialog').waitFor({ state: 'hidden' })
  await shot('editor-mobile')
  await tool('read').tap()
  await $('.kb-code [data-code=lines]').first().tap()
  await $('.kb-code [data-code=wrap]').first().tap()
  await $('.kb-code [data-code=fold]').first().tap()
  await $('.kb-code [data-code=fold]').first().tap()
  await $('.kb-code [data-code=full]').first().tap()
  await page.keyboard.press('Escape')
  await tool('fullscreen').tap()
  await extra('insert')
  await $('[data-item=builtin-daily]').tap()
  await tpl('use').tap()
  await src.waitFor()
  await page.waitForFunction((d) => document.querySelector('.kb-source').value.includes('# ' + d), today)
  await src.press('Control+z')
  assert.equal(await src.inputValue(), expanded)
  await tool('read').tap()
  await $('.kb-reader[data-mode=read]').waitFor()
  await page.goto(origin + '/#knowledge/templates')
  await $('[data-item=builtin-daily]').tap()
  await shot('center-mobile')
  assert.deepEqual(failures, [])
  console.log('模板、插入与撤销、查找替换、自动保存、目录、外观、斜杠菜单和代码块通过', split ? '分离部署' : '单程序')
}
function stop() {
  while (children.length) children.pop().kill()
}
process.once('exit', stop)
main()
  .catch(async (error) => {
    console.error(error, failures)
    process.exitCode = 1
    if (page) await page.screenshot({ path: path.join(dir, 'failed.png') }).catch(() => {})
  })
  .finally(async () => {
    stop()
    await browser?.close()
  })
