// node tools/habit-mobile-smoke.cjs <内嵌前端的单程序> [--baseline]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client, seed } = require('./habit-home-smoke.cjs')
const root = path.resolve(__dirname, '..')
const baseline = process.argv.includes('--baseline')
const sizes = [[320,568],[360,800],[375,812],[390,844],[412,915],[430,932],[768,1024],[1440,900]]
const routes = {
  habit: '.hh-card [data-heat-date]',
  health: '.hp-card',
  'habit-stats': '.hr-summary',
  streak: '.hr-year',
  awards: '.hr-award',
  'habit-notices': '.hr-notice',
}

async function settle(page) {
  await page.evaluate(async () => {
    await document.fonts.ready
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
  })
}

async function inspect(page, dir, name) {
  await settle(page)
  const problems = await page.evaluate(() => {
    const errors = []
    const nav = document.querySelector('.hr-nav')
    for (const el of document.querySelectorAll('.hh-greeting .th-date,.hh-greeting > div,.te-heading h1,#top h1')) {
      if (el.clientHeight>Math.max(44,parseFloat(getComputedStyle(el).lineHeight)*1.5)+1 ||
          (el.matches('.hh-greeting > div') && el.clientHeight>32)) errors.push(['意外折行',el.innerText])
    }
    for (const el of document.querySelectorAll('.hh-bottom:has(.hh-start-timer) b,.hh-start-timer')) {
      const range=document.createRange()
      range.selectNodeContents(el.lastChild)
      if (range.getClientRects().length>1) errors.push(['计时或数量折行',el.innerText])
    }
    for (const el of document.querySelectorAll('.ha-tools button,.hl-health,.hh-start-timer')) {
      const rect=el.getBoundingClientRect()
      if (rect.width && (rect.width<44 || rect.height<44)) errors.push(['触摸区域过小',el.outerHTML])
    }
    if (nav?.clientWidth && !nav.querySelector('a[href="#habit-notices"] svg')?.getBoundingClientRect().width) errors.push('提醒图标不可见')
    const sleep = document.querySelector('.hp-card[data-hp-metric=sleep] strong')
    if (sleep && sleep.clientHeight>parseFloat(getComputedStyle(sleep).lineHeight)+1) errors.push('睡眠时长换行')
    for (const el of document.querySelectorAll('html,#top,#bottom,#view,#tasks,.th-habits,.th-list,.hh-hero,.hh-health,.hh-card,.hh-chart,.hp-card,.hp-content,.hr-panel,.hr-nav,dialog[open]')) {
      if (el.clientWidth && el.scrollWidth > el.clientWidth+1) errors.push([el.id||el.className,el.scrollWidth,el.clientWidth])
    }
    for (const card of document.querySelectorAll('.hh-card')) {
      const box = card.getBoundingClientRect()
      for (const cell of card.querySelectorAll('[data-heat-date]')) {
        const rect = cell.getBoundingClientRect()
        if (rect.right>box.right || rect.left<box.left || rect.bottom>box.bottom) {
          errors.push(['越界方格',cell.dataset.heatDate])
          break
        }
      }
    }
    return errors
  })
  await page.screenshot({path:path.join(dir,name+'.png'),animations:'disabled'})
  if (problems.length) console.log(name,problems)
  if (!baseline) assert.deepEqual(problems,[],name)
}

async function manifest(page) {
  const session = await page.context().newCDPSession(page)
  try {
    const parsed = await session.send('Page.getAppManifest')
    assert.deepEqual(parsed.errors,[])
    const config = JSON.parse(parsed.data)
    assert.equal(config.display,'standalone')
    assert.equal(config.start_url,'/#habit')
    assert.deepEqual(await page.evaluate(async icons=>Promise.all(icons.map(async spec=>{
      const image = new Image()
      image.src = spec.src
      await image.decode()
      return [image.naturalWidth,image.naturalHeight]
    })),config.icons),[[192,192],[512,512]])
    const {installabilityErrors} = await session.send('Page.getInstallabilityErrors')
    console.log('Manifest',parsed.url,{installabilityErrors})
    assert.deepEqual(installabilityErrors,[])
  } finally { await session.detach() }
}

async function shellPrivacy(page) {
  const origin = new URL(page.url()).origin
  await page.waitForFunction(()=>navigator.serviceWorker.controller?.scriptURL===location.origin+'/habit-sw.js')
  const keys = await page.evaluate(()=>caches.keys())
  assert.equal(keys.length,1)
  assert.match(keys[0],/^daybook-habit-shell-\d+$/)
  const paths = await page.evaluate(async name=>{
    const cache = await caches.open(name)
    return Promise.all((await cache.keys()).map(async request=>{
      const response = await cache.match(request)
      const url = new URL(request.url)
      if (url.origin!==location.origin || url.search || request.method!=='GET' ||
          request.headers.has('Authorization') || request.headers.has('X-Daybook') ||
          response.url!==request.url || response.status!==200 || response.type!=='basic' ||
          /\bprivate\b/i.test(response.headers.get('Cache-Control')) ||
          /\b(?:Authorization|Cookie|X-Daybook)\b/i.test(response.headers.get('Vary'))) {
        throw Error('发现非公开静态缓存 '+url.pathname)
      }
      return url.pathname
    }))
  },keys[0])
  for (const file of paths) {
    assert.match(file,/^\/(?:(?:app|pages|shared)\/[\w/-]+\.(?:css|js)|(?:brand|icons|landscape|pages\/tasks\/habit-hills)\.svg|habit-(?:192|512)\.png|habit\.webmanifest)?$/)
  }
  for (const file of ['/','/app/main.js','/pages/health/page.js','/pages/tasks/efficiency.js']) assert.ok(paths.includes(file),file)
  await page.context().setOffline(true)
  try {
    const results = await page.evaluate(async base=>{
      async function available(path,headers) {
        try { return (await fetch(base+path,{headers,cache:'no-store'})).ok }
        catch { return false }
      }
      return Promise.all([
        available('/app/main.js'),available('/app/main.js',{Authorization:'Bearer test'}),
        available('/app/main.js',{'X-Daybook':'1'}),available('/app/main.js?test'),
        available('/api/health'),available('/api/info'),
      ])
    },origin)
    assert.deepEqual(results,[true,false,false,false,false,false])
  } finally { await page.context().setOffline(false) }
  console.log('Public static shell only',paths.length,'files, private requests bypassed')
}

async function bottom(page, route) {
  const inset = await page.evaluate(async () => {
    const host = document.querySelector('.th-habits') || document.scrollingElement
    host.scrollTop = host.scrollHeight
    await new Promise(requestAnimationFrame)
    const top = document.querySelector('#bottom').getBoundingClientRect().top
    const last = document.querySelector('.hh-key, .hp-content, .hr-content')
    const gap = top-last.getBoundingClientRect().bottom
    host.scrollTop = 0
    return gap
  })
  assert.ok(inset>=-1,route+' 底部被遮挡 '+inset)
}

async function shortSheet(page, dir, key, selector) {
  const sheet = page.locator('#'+key+'-dialog[open]')
  const field = sheet.locator(selector)
  await field.focus()
  await page.setViewportSize({width:320,height:260})
  await inspect(page,dir,key+'-keyboard')
  const visible = await sheet.evaluate(el=>{
    const hit = node=>{
      const b = node.getBoundingClientRect()
      return b.top>=0 && b.bottom<=innerHeight+1 && node.contains(document.elementFromPoint(b.x+b.width/2,b.y+b.height/2))
    }
    return [hit(document.activeElement),hit(el.querySelector('.primary')),hit(el.querySelector('button'))]
  })
  assert.deepEqual(visible,[true,true,true],key+' 输入、保存和关闭可达')
  await page.setViewportSize({width:320,height:568})
}

async function actions(page,dir,ids,requests) {
  await page.setViewportSize({width:320,height:568})
  await page.goto(new URL(page.url()).origin+'/#habit')
  await page.locator('.hh-card [data-heat-date]').first().waitFor()
  await manifest(page)
  const stamp = await page.evaluate(()=>performance.timeOrigin)
  const menu = page.locator('#bottom [data-act=menu]')
  await menu.tap()
  await page.locator('#side[aria-modal]').waitFor()
  await page.goBack()
  await page.locator('body.open').waitFor({state:'hidden'})
  assert.equal(await page.evaluate(()=>document.activeElement.dataset.act),'menu')
  const water = page.locator('[data-th-id="'+ids.water+'"]')
  await page.locator('[data-hr-badge]').waitFor()
  requests.length = 0
  await water.locator('[data-th=check]').tap()
  await page.locator('.hh-completed').waitFor()
  await settle(page)
  assert.deepEqual(requests.filter(r=>/\/(health|habits|awards)$/.test(r)).sort(),
    ['GET /api/tasks/awards','GET /api/tasks/habits','POST /api/health'])
  assert.equal(stamp,await page.evaluate(()=>performance.timeOrigin))
  await inspect(page,dir,'complete-320')
  const row = page.locator('[data-th-id="'+ids.reading+'"]')
  const cell = row.locator('[data-heat-date="'+ids.today+'"]')
  await cell.tap()
  await page.locator('#th-details [data-th=entry]').first().tap()
  await shortSheet(page,dir,'th','[name=note]')
  const note = page.locator('#th-dialog [name=note]')
  await note.fill('保留输入')
  await page.setViewportSize({width:1024,height:768})
  await page.waitForFunction(()=>!history.state?.taskFilter && !history.state?.habitDetail)
  assert.ok(page.url().endsWith('#habit'))
  await page.setViewportSize({width:320,height:568})
  await page.waitForFunction(()=>history.state?.habitDetail && history.state?.taskFilter)
  assert.equal(await note.inputValue(),'保留输入')
  page.once('dialog',d=>d.dismiss())
  await page.goBack()
  await page.waitForFunction(()=>history.state?.taskFilter)
  assert.equal(await note.inputValue(),'保留输入')
  page.once('dialog',d=>d.accept())
  await page.goBack()
  await page.locator('#th-dialog').waitFor({state:'hidden'})
  await page.locator('#th-details').waitFor()
  await page.goBack()
  await page.locator('#th-details').waitFor({state:'hidden'})
  // 返回时 ResizeObserver 可能刚好替换热图节点，核对重排后的实际焦点。
  await settle(page)
  assert.equal(await cell.evaluate(el=>el===document.activeElement),true)
  await menu.tap()
  await page.locator('#side [data-act="go:health"]').tap()
  await page.locator('[data-hp=add]').tap()
  const sheet=page.locator('#hp-dialog[open]')
  const amount=sheet.locator('[name=amount]')
  assert.match(await amount.getAttribute('inputmode'),/numeric|decimal/)
  await amount.fill('321')
  await shortSheet(page,dir,'hp','textarea')
  page.once('dialog',d=>d.dismiss())
  await page.goBack()
  await page.waitForFunction(()=>history.state?.healthEdit)
  assert.equal(await amount.inputValue(),'321')
  page.once('dialog',d=>d.accept())
  await page.goBack()
  await sheet.waitFor({state:'hidden'})
  assert.ok(page.url().endsWith('#health'))
  await page.goBack()
  await page.locator('.hh-card').first().waitFor()
  await page.locator('#bottom [data-act="go:home"]').tap()
  await page.locator('body:not(.habit-shell)').waitFor()
  assert.equal(await page.locator('link[rel=manifest],main[inert],#bottom[inert]').count(),0)
  await shellPrivacy(page)
  console.log('Keyboard, back, dirty form, API counts, menu and route cleanup passed')
}

async function main() {
  const artifacts = path.join(root,'artifacts')
  fs.mkdirSync(artifacts,{recursive:true})
  const dir = fs.mkdtempSync(path.join(artifacts,baseline?'mobile-before-':'mobile-after-'))
  console.log(dir)
  const app = spawn(path.resolve(process.argv[2]),['-data',dir,'-port','0'],{cwd:root,windowsHide:true})
  let browser, page
  try {
    const url = await start(app)
    const api = client(url)
    const ids = await seed(api)
    // 空路径使用隔离的临时配置，隐私窗口无法检查安装条件。
    browser = await chromium.launchPersistentContext('',{channel:'msedge',headless:true,
      hasTouch:true,viewport:{width:390,height:844},colorScheme:'light'})
    page = browser.pages()[0] || await browser.newPage()
    page.setDefaultTimeout(8000)
    const errors = [], requests = []
    page.on('pageerror',err=>errors.push(err.message))
    page.on('request',r=>{
      const u = new URL(r.url())
      if (u.pathname.startsWith('/api/')) requests.push(r.method()+' '+u.pathname)
    })
    for (const [route,selector] of Object.entries(routes)) {
      requests.length = 0
      await page.goto(url+'/#'+route)
      await page.locator(selector).first().waitFor()
      await page.locator('#view [aria-busy=true]').first().waitFor({state:'hidden'})
      await settle(page)
      console.log(route,requests.join(', '))
      const count = requests.length
      for (const [w,h] of sizes) {
        await page.setViewportSize({width:w,height:h})
        for (const scheme of ['light','dark']) {
          await page.emulateMedia({colorScheme:scheme})
          await inspect(page,dir,[route,w,scheme].join('-'))
          if (!baseline && w<=980) await bottom(page,route+' '+w)
        }
      }
      if (!baseline) assert.equal(requests.length,count,'切换视口与主题不应重读 '+route)
      await page.setViewportSize({width:390,height:844})
      await page.emulateMedia({colorScheme:'light'})
      if (!baseline && route==='habit-stats') {
        await page.locator('[data-hr-range]').selectOption('lastWeek')
        await page.locator('.hr-content[aria-busy=true]').waitFor({state:'hidden'})
        const info = page.locator('.hp-point-info')
        const latest = await info.innerText()
        const before = requests.length
        await page.locator('[data-step="-1"]').tap()
        assert.notEqual(await info.innerText(), latest)
        await page.locator('[data-step="1"]').tap()
        assert.equal(await info.innerText(), latest)
        await page.keyboard.press('ArrowLeft')
        assert.notEqual(await info.innerText(), latest)
        assert.equal(requests.length,before,'趋势图切换不应重新读取')
      }
    }
    if (!baseline) await actions(page,dir,ids,requests)
    assert.deepEqual(errors,[])
    console.log('Mobile layouts passed')
  } catch(err) {
    await page?.screenshot({path:path.join(dir,'failure.png')}).catch(()=>{})
    throw err
  } finally {
    try { await browser?.close() } finally { app.kill() }
  }
}
main().catch(err=>{ console.error(err); process.exitCode=1 })
