// node tools/habit-appearance-smoke.cjs <内嵌前端的单程序>
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client, seed } = require('./habit-home-smoke.cjs')
const root = path.resolve(__dirname,'..')

function inspect() {
  const style = getComputedStyle(document.documentElement)
  const ctx = document.createElement('canvas').getContext('2d')
  function luminance(color) {
    ctx.fillStyle=color
    ctx.fillRect(0,0,1,1)
    const [r,g,b] = Array.from(ctx.getImageData(0,0,1,1).data,x=>{
      const n=x/255
      return n<=0.04045?n/12.92:((n+0.055)/1.055)**2.4
    })
    return .2126*r+.7152*g+.0722*b
  }
  const dialog=document.querySelector('#habit-look')
  const bg=luminance(getComputedStyle(dialog).backgroundColor)
  const contrast=['h2','p','.ha-row svg'].map(selector=>{
    const fg=luminance(getComputedStyle(dialog.querySelector(selector)).color)
    return (Math.max(bg,fg)+.05)/(Math.min(bg,fg)+.05)
  })
  const cards=[...document.querySelectorAll('.hh-card')].map(el=>{
    const cell=el.querySelector('[data-cell=done]')
    return [getComputedStyle(el).getPropertyValue('--hue'),cell && getComputedStyle(cell).backgroundColor]
  })
  return {mode:style.colorScheme,accent:style.getPropertyValue('--green'),cards,contrast,
    overflow:dialog.scrollWidth-dialog.clientWidth, palette:document.body.dataset.habitPalette}
}

async function check(page,url,ids,dir) {
  const shot=name=>page.screenshot({path:path.join(dir,name+'.png'),animations:'disabled'})
  const look=page.locator('#habit-look')
  const open=()=>page.locator('.ha-tools [data-habit-look]').tap()
  const back=async()=>{ await page.goBack(); await look.waitFor({state:'detached'}) }
  const mode=id=>look.locator('[data-choice=mode][value='+id+']').tap()
  const ready=()=>page.waitForSelector('[data-offline-shell=true] .hh-card [data-cell=done]')
  let reads=0
  page.on('request',r=>{ if (r.url().includes('/api/')) reads++ })
  await page.goto(url+'/#habit')
  await ready()
  const before=reads
  await open()
  const colors=look.locator('[data-choice=palette]')
  assert.equal(await colors.count(),12)
  let min=Infinity
  for (const scheme of ['dark','light']) {
    await page.emulateMedia({colorScheme:scheme==='dark'?'light':'dark'})
    await mode(scheme)
    const accents=new Set()
    const initial=await page.evaluate(inspect)
    assert.equal(initial.cards.length,5)
    assert.ok(initial.cards.some(([,cell])=>cell))
    for (const color of await colors.all()) {
      await color.tap()
      const data=await page.evaluate(inspect)
      assert.equal(data.mode,scheme)
      assert.equal(data.palette,await color.getAttribute('value'))
      assert.equal(await color.getAttribute('aria-pressed'),'true')
      assert.deepEqual(data.cards,initial.cards)
      assert.ok(data.overflow<=1)
      accents.add(data.accent)
      min=Math.min(min,...data.contrast)
      assert.ok(min>=4.5,JSON.stringify(data))
      if (data.palette==='iris') await shot('palette-'+scheme)
    }
    assert.equal(accents.size,12)
  }
  await mode('system')
  await page.waitForSelector('[data-habit-mode=dark]')
  await page.emulateMedia({colorScheme:'light'})
  await page.waitForSelector('[data-habit-mode=light]')
  assert.equal(reads,before,'切换外观不应读取 API')
  console.log('24 palettes, system change and independent heatmaps passed. Minimum sampled contrast',min)
  await colors.nth(5).tap()
  await look.getByRole('switch').tap()
  await back()
  await page.reload()
  await ready()
  assert.equal(await page.locator('.hh-companion').isVisible(),false)
  assert.equal(await page.locator('body').getAttribute('data-habit-palette'),'lilac')
  await page.setViewportSize({width:800,height:360})
  await open()
  await look.getByRole('switch').tap()
  await look.locator('[data-install]').tap()
  await page.waitForSelector('#habit-install[open]')
  await page.goBack()
  await page.waitForSelector('#habit-install',{state:'detached'})
  await back()
  await page.setViewportSize({width:320,height:568})
  const yesterday=new Date(ids.today+'T00:00:00Z')
  yesterday.setUTCDate(yesterday.getUTCDate()-1)
  await page.locator('#th-date').fill(yesterday.toISOString().slice(0,10))
  await page.waitForSelector('[data-pose=history]')
  await shot('history')
  assert.ok(await page.locator('.hh-hero').evaluate(el=>el.scrollWidth<=el.clientWidth+1))
  await page.locator('.hh-hero [data-th=today]').tap()
  await page.waitForSelector('[data-pose=cheer]')
  await page.emulateMedia({reducedMotion:'reduce'})
  let done=2
  for (const id of [ids.water,ids.reading,ids.binary]) {
    await page.locator('[data-th-id="'+id+'"] [data-th=check]').first().tap()
    await page.waitForFunction(n=>+document.querySelector('.hh-greeting b')?.textContent===n,++done)
  }
  await page.waitForSelector('[data-pose=complete]')
  assert.equal(await page.locator('.hh-companion').evaluate(el=>el.getAnimations({subtree:true}).length),0)
  await shot('timer')
  await page.locator('.hh-hero').scrollIntoViewIfNeeded()
  await shot('complete')
  await page.goto(url+'/#home')
  await page.waitForSelector('body:not(.habit-shell)')
  assert.equal(await page.locator('[data-habit-mode],link[data-habit-theme]').count(),0)
  for (const hash of ['habit','health','habit-stats','streak','awards','habit-notices']) {
    await page.goto(url+'/#'+hash)
    await page.waitForSelector('.ha-tools')
    await page.context().setOffline(true)
    await page.reload({waitUntil:'domcontentloaded'})
    await page.waitForSelector('.hh-offline [data-th=check]')
    assert.equal(await page.locator('#top:visible,#bottom:visible,#side:visible').count(),0)
    if (hash==='habit') await shot('offline')
    await page.context().setOffline(false)
    await page.waitForSelector('.hh-offline',{state:'detached'})
    await page.waitForSelector(hash==='habit'?'.hh-card':hash==='health'?'.hp-card':'#habit-report')
    assert.equal(new URL(page.url()).hash,'#'+hash)
  }
  console.log('Persistence, short landscape, history, reduced motion, cleanup and six offline routes passed')
}

async function main() {
  fs.mkdirSync(path.join(root,'artifacts'),{recursive:true})
  const dir=fs.mkdtempSync(path.join(root,'artifacts','habit-appearance-'))
  console.log(dir)
  const app=spawn(path.resolve(process.argv[2]),['-data',dir,'-port','0'],{cwd:root,windowsHide:true})
  let browser
  try {
    const url=await start(app)
    const ids=await seed(client(url))
    browser=await chromium.launch({channel:'msedge',headless:true})
    const page=await browser.newPage({hasTouch:true,isMobile:true,viewport:{width:360,height:800}})
    const errors=[]
    page.on('pageerror',e=>errors.push(e.message))
    page.setDefaultTimeout(7000)
    try { await check(page,url,ids,dir) }
    catch (e) { await page.screenshot({path:path.join(dir,'failure.png')}); throw e }
    assert.deepEqual(errors,[])
  } finally { await browser?.close(); app.kill() }
}
main().catch(e=>{ console.error(e); process.exitCode=1 })
