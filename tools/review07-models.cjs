// 仅运行隔离应用。--before 记录基线，其余运行断言修复结果。--shots 输出对照图。
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const before = process.argv.includes('--before')
const capture = before || process.argv.includes('--shots')
process.argv = process.argv.filter(a => !['--before', '--shots'].includes(a))
const check = require('./review04-fixture.cjs')

check(async ({p, api, instance, visit}) => {
  const dir = path.resolve(__dirname, '../artifacts/phase-review/phase-07', before ? 'ui-before' : 'ui-after')
  if (capture) fs.mkdirSync(dir, {recursive:true})
  const panel = p.locator('#assistant-models')
  const routes = panel.locator('#model-routes')
  const form = panel.locator('#model-service')
  const action = (name, root = panel) => root.locator(`[data-am="${name}"]`)
  const select = name => routes.locator(`select[name="${name}"]`)
  const viewport = async (width, height, dark) => {
    await p.setViewportSize({width, height})
    await p.emulateMedia({colorScheme:dark ? 'dark' : 'light'})
  }
  const shot = async label => {
    if (capture) await p.screenshot({path:path.join(dir, 'models-' + label + '.png'), animations:'disabled'})
    assert.ok(await panel.evaluate(el => Math.max(el.scrollWidth - el.clientWidth, document.documentElement.scrollWidth - innerWidth) <= 1), label)
  }
  const current = () => p.evaluate(() => document.activeElement.dataset.am || document.activeElement.name || document.activeElement.tagName)
  const endpoint = 'assistant/models'
  const save = async (name, model, revision) => api(endpoint, {
    instance, revision, action:'save', requestId:undefined,
    model:{name, model, baseUrl:'http://127.0.0.1:11434', provider:'ollama', stream:false,
      maxTokens:128, contextLimit:4096, timeoutSeconds:15},
  })
  await viewport(390,844,false)
  await visit('ai')
  await form.waitFor()
  await shot('empty')
  const prefix = '本机离线长文本整理与智能事务规划中文模型用于工作与学习资料的分类归纳与摘要提取'
  const first = (await save(prefix + '主服务','zh-main',0)).defaultId
  const second = (await save(prefix + '备用服务','zh-fallback',1)).models[1].id
  const row = id => panel.locator(`.am-model[data-id="${id}"]`)
  await p.reload()
  await row(first).waitFor()
  await shot('list')
  if (!before) for (const key of ['assign','refresh']) assert.ok((await action(key).boundingBox()).height >= 44)
  await action('assign').tap()
  await select('agent').selectOption(first)
  await select('agentFallback').selectOption(second)
  if (!before) {
    assert.match(await routes.locator('#am-agent').textContent(), /主服务 · zh-main/)
    assert.match(await routes.locator('#am-agentFallback').textContent(), /备用服务 · zh-fallback/)
  }
  for (const [w,h,dark] of [[390,844,true],[844,390,false],[768,1024,true],[1366,768,false],[1440,900,true],[1920,1080,false]]) {
    await viewport(w,h,dark)
    await routes.evaluate(el => el.scrollIntoView({block:'center'}))
    await shot(w + 'x' + h)
  }
  await viewport(390,844,true)
  await action('routes').tap()
  const ok = panel.locator(':scope > output')
  await ok.getByText('已保存',{exact:true}).waitFor()
  const rect = await ok.boundingBox()
  console.log('手机保存提示',rect,await current())
  await shot('saved')
  if (!before) {
    assert.ok(rect.y >= 0 && rect.y + rect.height < 780)
    assert.equal(await current(), 'assign')
  }
  assert.equal((await api(endpoint)).routes.agent.fallbackId, second)
  await action('edit',row(second)).tap()
  await action('close',form).tap()
  console.log('取消编辑焦点', await current())
  if (!before) assert.ok(await action('edit', row(second)).evaluate(el => el === document.activeElement))
  await action('refresh').tap()
  await p.locator('#assistant-models:not([aria-busy])').waitFor()
  console.log('刷新焦点',await current())
  if (!before) {
    assert.equal(await current(), 'refresh')
    assert.equal(await ok.textContent(), '已刷新统计')
  }
  await action('edit',row(second)).click()
  const name = form.locator('[name=name]')
  await name.fill('手机更新的服务')
  await name.press('Enter')
  await form.waitFor({state:'detached'})
  assert.equal((await api(endpoint)).models[1].name, '手机更新的服务')
  if (!before) {
    assert.ok(await action('edit', row(second)).evaluate(el => el === document.activeElement))
    assert.equal(await row(second).locator('output').textContent(), '已保存')
  }
  await action('assign').click()
  await select('chat').selectOption(second)
  await save('第二个页面新增','second-window',4)
  await action('routes').click()
  await routes.getByText(/模型设置已变化/).waitFor()
  assert.equal(await select('chat').inputValue(), second)
  assert.equal((await api(endpoint)).routes.chat, undefined)
  await shot('conflict')
  console.log('冲突焦点',await current())
  if (!before) assert.equal(await current(), 'reload')
  p.once('dialog',d => d.dismiss())
  await action('reload',routes).click()
  assert.equal(await select('chat').inputValue(), second)
  p.once('dialog',d => d.accept())
  await action('reload',routes).click()
  await panel.getByText('第二个页面新增').waitFor()
  await action('assign').click()
  assert.equal(await select('chat').inputValue(), '')
  assert.equal(await select('agent').inputValue(), first)
  assert.equal(await select('agentFallback').inputValue(), second)
  await action('close',routes).click()
  await p.route('**/api/assistant/models',route => route.abort(),{times:1})
  await action('refresh').click()
  await action('reload').waitFor()
  console.log('刷新失败焦点',await current())
  if (!before) assert.equal(await current(), 'reload')
  assert.ok(await ok.evaluate(el => el.classList.contains('am-failed')))
  assert.equal(await row(second).count(), 1)
  await shot('offline')
  await action('reload').click()
  await action('assign').waitFor()
  let last
  for (let n = 4; n <= 32; n++) {
    const result = await save('隔离模型 ' + n, 'local-' + n, n + 1)
    last = result.models.at(-1).id
  }
  await p.reload()
  await row(last).waitFor()
  assert.equal(await panel.locator('.am-model').count(), 32)
  await action('edit',row(last)).click()
  assert.equal(await name.inputValue(),'隔离模型 32')
  await action('close',form).click()
  if (!before) assert.ok(await action('edit',row(last)).evaluate(el =>
    el === document.activeElement && el.getBoundingClientRect().bottom < innerHeight - 60))
  await shot('large')
  console.log('通过模型场景确认、配置回读、并发冲突、恢复与 32 个配置')
},true)
