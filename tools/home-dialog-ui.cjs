// node tools/home-dialog-ui.cjs ui-before|ui-after|scratch artifacts/<独立批次>
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const [stage, dir] = process.argv.slice(2)
assert.ok(['ui-before', 'ui-after', 'scratch'].includes(stage))
const dev = stage === 'scratch'
const base = path.resolve(__dirname, '../artifacts/phase-review/phase-05')
fs.mkdirSync(base, {recursive:true})
const out = dev ? fs.mkdtempSync(path.join(base,'scratch-dialog-')) : path.join(base,stage)
fs.mkdirSync(out, {recursive:true})
const bins = dev ? ['daybook-backend.exe','daybook-frontend.exe'] : ['daybook.exe']
process.argv.splice(2, 2, ...bins.map(name => path.join(dir,name)))
if (dev) process.argv.push('--dev')
const review = require('./review04-fixture.cjs')

async function dragCard(p, source, target) {
  const session = await p.context().newCDPSession(p)
  const touch = (type,touchPoints) => session.send('Input.dispatchTouchEvent',{type,touchPoints})
  const a = await source.boundingBox()
  const b = await target.boundingBox()
  const x = a.x + a.width / 2
  try {
    await touch('touchStart',[{x,y:a.y + a.height / 2}])
    await touch('touchMove',[{x,y:b.y + b.height / 2}])
    await touch('touchEnd',[])
  } finally {
    await session.detach()
  }
}

review(async ({browser, api, url, instance}) => {
  const {today} = await api('info')
  const tomorrow = new Date(Date.parse(today + 'T12:00:00Z') + 86400000).toISOString().slice(0,10)
  for (let i = 1; i <= 18; ++i)
    await api('tasks', {instance, title:'核对季度计划 · 第 ' + i + ' 项', dueDate:today})
  let a = await api('tasks', {instance, title:'首页重点 <研讨> · ' + '阅读产品评审记录并整理建议'.repeat(6), dueDate:today, dueTime:'14:35'})
  const layout = '[data-home-layout]'
  const pick = '[data-priority=pick]'
  const select = '#hp-picker .hp-list input[value="' + a.id + '"]'
  const edit = '[data-priority-id="' + a.id + '"] [data-priority=date]'
  const errors = []
  for (const [width, height, colorScheme] of [[390,844,'dark'],[844,390,'light'],[1366,768,'light'],
    [768,1024,'dark'],[1440,900,'dark'],[1920,1080,'light'],[320,568,'light']]) {
    const hasTouch = width <= 844
    const p = await browser.newPage({hasTouch, colorScheme, viewport:{width,height}, serviceWorkers:'block'})
    p.setDefaultTimeout(7000)
    p.on('pageerror', e => errors.push(e.message))
    const hit = selector => hasTouch ? p.tap(selector) : p.click(selector)
    async function shot(name) {
      const tag = 'dlg-' + width + 'x' + height + '-' + colorScheme + '-' + name
      await p.screenshot({path:path.join(out, tag + '.png'), animations:'disabled'})
      const dims = await p.evaluate(() => {
        const m = document.querySelector('#modal')
        const list = m.querySelector('ol,.hp-list')
        const b = m.querySelector('[type=submit],[data-change=save]').getBoundingClientRect()
        return {overflowX:m.scrollWidth-m.clientWidth, overflowY:m.scrollHeight-m.clientHeight,
          list:list?.clientHeight, saveBottom:Math.round(b.bottom), focus:document.activeElement.tagName}
      })
      console.log(tag, JSON.stringify(dims))
      assert.ok(dims.overflowX <= 1)
      if (stage !== 'ui-before') {
        assert.ok(dims.overflowY <= 1, tag)
        assert.ok(dims.saveBottom <= height, tag)
        if (name === 'conflict') assert.equal(await p.locator('#hp-date input:focus').count(),1)
      }
    }
    await p.goto(url + '/#home')
    await p.waitForSelector(pick)
    await hit(layout)
    await p.waitForSelector('#home-layout ol li')
    // 仅截图等待浏览器的触摸高亮淡出，避免把原按钮的按压反馈拍在弹窗正文上。
    if (hasTouch) await p.waitForTimeout(400)
    await shot('layout')
    const second = await p.getAttribute('#home-layout ol li:nth-child(2)','data-id')
    const moving = '#home-layout [data-id=' + second + ']'
    const timeline = '#home-layout [data-id=timeline]'
    const topCard = () => p.getAttribute('#home-layout ol li:first-child','data-id')
    const initial = await topCard()
    await p.focus(moving + ' [data-change=up]')
    await p.keyboard.press('Enter')
    assert.equal(await topCard(), second)
    if (stage !== 'ui-before') {
      assert.equal(await p.locator(moving + ':focus').count(),1)
      await p.keyboard.press('Enter')
      assert.equal(await p.getAttribute(moving, 'data-hidden'),'false')
      assert.equal(await topCard(),second)
    }
    const handle = p.locator(moving + ' [draggable]')
    const destination = p.locator('#home-layout [data-id="' + initial + '"]')
    if (hasTouch) await dragCard(p,handle,destination)
    else await handle.dragTo(destination)
    assert.equal(await topCard(),initial)
    await hit('[data-preset=minimal]')
    await hit(timeline + ' [data-change=hide]')
    assert.equal(await p.getAttribute(timeline,'data-hidden'),'true')
    await hit(timeline + ' [data-change=hide]')
    await hit('[data-change=reset]')
    await hit(timeline + ' [data-change=size]')
    await hit('[data-change=save]')
    await p.waitForSelector('#modal[open]',{state:'hidden'})
    await p.waitForSelector('.home-wide[data-home-card=timeline]')
    if (stage !== 'ui-before' && !(await p.locator(layout + ':focus').count())) {
      errors.push(width + 'px 保存布局刷新后焦点未返回入口')
    }
    await p.reload()
    await p.waitForSelector('.home-wide[data-home-card=timeline]')
    await p.waitForSelector(pick)
    await p.focus(pick)
    await p.keyboard.press('Enter')
    await p.waitForSelector(select)
    await shot('picker')
    await p.focus('#hp-picker input[type=search]')
    await p.keyboard.press('Tab')
    assert.ok(await p.locator('#hp-picker .hp-list input:focus').count())
    await p.keyboard.press('Escape')
    await p.waitForSelector(pick + ':focus')
    if (width === 390) {
      await p.route('**/api/tasks/links', route => route.abort('failed'), {times:1})
      await hit(pick)
      await p.waitForSelector('#hp-picker .hp-list:has-text("无法读取任务")')
      assert.ok(await p.isDisabled('#hp-picker [type=submit]'))
      await p.keyboard.press('Escape')
      await p.waitForSelector(pick + ':focus')
    }
    await hit(pick)
    await p.waitForSelector(select)
    await p.fill('#hp-picker input[type=search]', '研讨')
    await hit(select)
    await hit('#hp-picker [type=submit]')
    await hit(edit)
    await p.fill('#hp-date input[name=date]',tomorrow)
    a = await api('tasks/' + a.id,{instance,version:a.version,body:'并发修改 ' + width})
    await hit('#hp-date [type=submit]')
    await p.waitForFunction(() => document.querySelector('#hp-date output')?.textContent.length > 0)
    assert.equal(await p.inputValue('#hp-date input[name=date]'),tomorrow)
    await shot('conflict')
    await p.keyboard.press('Escape')
    await p.waitForSelector(edit + ':focus')
    await p.close()
  }
  assert.deepEqual(errors,[])
  console.log('PASS 布局排序、保存、重点选择、冲突保留、Esc 与焦点', out)
})
