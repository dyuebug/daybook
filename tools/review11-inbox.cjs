// node tools/review11-inbox.cjs [--before] <单程序 | 后端 前端 [--dev]>
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const flag = process.argv.indexOf('--before')
const before = flag !== -1
if (before) process.argv.splice(flag,1)

require('./review04-fixture.cjs')(async ({ p, api, url, instance }) => {
  const out = path.resolve(__dirname,'../artifacts/phase-review/phase-11',before?'ui-before':'ui-after')
  fs.mkdirSync(out,{ recursive:true })
  const create = async item => (await api('links',{ instance, action:'create', item })).ref
  const title = '出发前与团队核对方案 · Daybook'
  const description = '确认会议纪要、日程与时区，保留原始材料。\n第二行待补充。'
  const source = await create({ kind:'inbox', title, description })
  const long = await create({ kind:'inbox', title:'关于本周项目迭代的沟通与执行安排'.repeat(10), description:description.repeat(60) })
  const form = p.locator('#inbox-convert')
  const type = form.locator('[data-kind]')
  const output = form.locator('output')
  const submit = form.locator('[type=submit]')
  const titleInput = form.locator('[name=title]')
  const locationFor = ref => url+'/#inbox/'+ref.id
  async function open(ref,width,height,dark=false) {
    await p.setViewportSize({width,height})
    await p.emulateMedia({colorScheme:dark?'dark':'light'})
    await p.goto(locationFor(ref))
    await p.locator('[data-convert]').first().tap()
    await titleInput.waitFor()
  }
  async function shot(name) {
    await p.screenshot({path:path.join(out,'inbox-'+name+'.png'),animations:'disabled'})
    const measure = await form.evaluate(f => {
      const scroller = f.querySelector('.qc-scroll')
      const dialog = f.closest('dialog')
      const focused = document.activeElement
      const bounds = focused.getBoundingClientRect()
      const scrollBounds = scroller.getBoundingClientRect()
      return { overflow:Math.max(...[dialog,f,scroller].map(el=>el.scrollWidth-el.clientWidth)),
        focus:focused.name || focused.tagName, visible:!scroller.contains(focused) ||
          bounds.top>=scrollBounds.top-1 && bounds.bottom<=scrollBounds.bottom+1,
        footer:f.querySelector('[type=submit]').getBoundingClientRect().bottom <= innerHeight }
    })
    console.log(name,measure)
    if (!before) {
      assert.ok(measure.overflow<=1 && measure.visible && measure.footer,name)
    }
  }
  const close = async () => {
    p.once('dialog',d=>d.accept())
    await form.locator('[data-close]').click()
    await form.waitFor({state:'hidden'})
    p.removeAllListeners('dialog')
  }
  await open(source,1366,768)
  await shot('task-desktop')
  await type.selectOption('document')
  await form.locator('[data-reload]').waitFor()
  await shot('book-empty')
  await close()
  await open(long,390,844,true)
  await type.selectOption('event')
  await form.locator('[name=allDay]').uncheck()
  await shot('event-long')
  await form.locator('[name=timezone]').focus()
  await p.keyboard.press('Tab')
  await shot('event-last')
  await close()
  await open(long,844,390,true)
  await shot('landscape')
  if (!before) {
    const summary = form.locator('summary')
    assert.ok(await titleInput.evaluate(el=>el.getBoundingClientRect().bottom<=el.closest('.qc-scroll').getBoundingClientRect().bottom))
    await summary.tap()
    assert.equal(await form.locator('details > small').textContent(), '关于本周项目迭代的沟通与执行安排'.repeat(10))
    await summary.tap()
  }
  await close()
  for (let i=0;i<51;i++) await create({kind:'project',title:'旅行计划 '+i})
  await open(source,390,844,true)
  let release
  const ready = new Promise(resolve=>{release=resolve})
  await p.route('**/api/links?kind=project&*',async route=>{ await ready;await route.continue() },{times:1})
  const request = p.waitForRequest('**/api/links?kind=project&*')
  await type.selectOption('project')
  await request
  await shot('project-loading')
  if (!before) assert.match(await output.textContent(), /正在读取项目列表/)
  release()
  await form.locator('[data-next]:enabled').waitFor()
  await shot('project-list')
  await form.locator('[data-next]').tap()
  await form.locator('[data-prev]:enabled').waitFor()
  await shot('project-page2')
  if (!before) {
    assert.match(await output.textContent(), /2 \/ 2 页 · 共 51 个项目/)
    assert.equal(await form.locator('[name=project]:focus').count(),1)
    assert.ok(await submit.isDisabled())
  }
  const search = form.locator('[data-search]')
  await search.fill('不存在的项目')
  await search.press('Enter')
  await output.filter({hasText:/没有|未找到/}).waitFor()
  await shot('project-empty')
  if (!before) {
    assert.doesNotMatch(await output.textContent(),/翻页/)
    assert.ok(await submit.isDisabled())
  }
  await close()
  await open(source,768,1024)
  await titleInput.fill('修改后的行程')
  await p.route('**/api/tasks',route=>route.fulfill({status:409,json:{error:'清单已变更，请重新选择'}}),{times:1})
  await submit.tap()
  await output.filter({hasText:'清单已变更'}).waitFor()
  assert.equal(await titleInput.inputValue(),'修改后的行程')
  await shot('task-error')
  if (!before) assert.equal(await form.locator('[type=submit]:focus').count(),1)
  await p.route('**/api/tasks',route=>route.abort(),{times:1})
  await submit.click()
  await output.filter({hasText:'结果未知'}).waitFor()
  await shot('task-unknown')
  if (!before) {
    assert.equal(await form.locator('[type=submit]:focus').count(),1)
    await p.route('**/api/tasks',route=>route.fulfill({status:409,json:{error:'清单已变更，请重新选择'}}),{times:1})
    await p.keyboard.press('Enter')
    await output.filter({hasText:'清单已变更'}).waitFor()
    assert.equal(await submit.textContent(),'复制')
    assert.equal(await titleInput.inputValue(),'修改后的行程')
  }
  // 关闭弹窗会短暂聚焦旧按钮，等详情刷新完成后再核对新节点。
  const previousButton = await p.locator('[data-convert]').first().elementHandle()
  await submit.click()
  await form.waitFor({state:'hidden'})
  if (!before) await p.waitForFunction(el=>!el.isConnected,previousButton)
  await p.locator('[data-convert]').first().waitFor()
  if (!before) await p.locator('[data-convert]:focus').waitFor()
  console.log('保存后焦点',await p.evaluate(()=>[document.activeElement.tagName,document.activeElement.dataset.convert,document.activeElement.dataset.act]))
  const saved=(await api('tasks?limit=20')).items.filter(t=>t.title==='修改后的行程')
  assert.equal(saved.length,1)
  console.log('PASS 待办明确失败、输入保留、结果未知、重试回读')
},true)
