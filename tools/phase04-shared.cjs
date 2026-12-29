// node tools/phase04-shared.cjs <独立发布目录的 daybook.exe> [openssl 可执行路径]
// 测试证书只在临时目录使用，忽略证书校验仅限本脚本创建的回环浏览器上下文。
const { chromium } = require('playwright')
const { spawn, execFileSync } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const program = fs.realpathSync(process.argv[2])
assert.ok(program.startsWith(root + path.sep) && path.dirname(program) !== root && path.basename(program) === 'daybook.exe')
const dir = fs.mkdtempSync(path.join(root, 'settings-https-'))

async function check() {
  const key = path.join(dir, 'temporary.key')
  const cert = path.join(dir, 'temporary.crt')
  const config = path.join(dir, 'loopback.cnf')
  fs.writeFileSync(config,'[req]\ndistinguished_name=dn\nprompt=no\nx509_extensions=ext\n[dn]\nCN=localhost\n[ext]\nsubjectAltName=IP:127.0.0.1\n')
  let browser, proc
  try {
    execFileSync(process.argv[3] || 'openssl', ['req','-new','-x509','-config',config,'-newkey','rsa:2048',
      '-nodes','-days','1','-keyout',key,'-out',cert], { cwd:dir, windowsHide:true, stdio:'ignore' })
    proc = spawn(program, ['-port','0','-data',path.join(dir,'data'),'-share','127.0.0.1:0','-cert',cert,'-key',key],
      { cwd:dir, windowsHide:true })
    const local = await start(proc)
    const api = client(local)
    const { sharing } = await api('system/status')
    assert.ok(sharing.enabled && sharing.web && sharing.port > 0)
    const url = 'https://127.0.0.1:' + sharing.port
    browser = await chromium.launch({ channel:'msedge' })
    const page = await browser.newPage({ ignoreHTTPSErrors:true, serviceWorkers:'block', viewport:{ width:375, height:812 } })
    page.setDefaultTimeout(8000)
    const calls = []
    page.on('request',req => {
      if (/\/api\/(system|settings|assistant|qq\/)/.test(req.url())) calls.push(req.method())
    })
    await page.goto(url+'/#settings')
    await page.waitForSelector('#pairing')
    const status = endpoint => page.evaluate(async endpoint => {
      const auth = localStorage.getItem('pair')
      const headers = { 'X-Daybook':'1' }
      if (auth) headers.Authorization = 'Bearer '+auth
      return (await fetch('/api/'+endpoint,{ headers })).status
    },endpoint)
    assert.equal(await status('info'),401)
    const { pair } = await api('settings')
    await page.locator('#pairing [name=code]').evaluate((input,code) => { input.value = code }, pair)
    await page.click('#pairing .primary')
    await page.waitForSelector('[data-act=unpair]')
    assert.equal(await status('info'),200)
    await page.click('.sc-menu a[href="#settings/data"]')
    await page.waitForSelector('#settings-data .sys-facts')
    await page.click('#settings-data [href="#knowledge/backups"]')
    await page.waitForSelector('[data-backup=policy]')
    assert.equal(await page.locator('[data-backup=integrity],[data-backup=project]').count(),0)
    await page.goto(url+'/#settings/system')
    await page.waitForSelector('.sc[data-section=overview]')
    assert.deepEqual(calls,[])
    for (const endpoint of ['settings','settings?view=channels','assistant?view=wechat','assistant?view=connections',
      'assistant/models','system/status','system/storage','system/version','system/jobs'])
      assert.equal(await status(endpoint),403,endpoint)
    await api('settings',{ action:'pair', requestId:undefined })
    assert.equal(await status('info'),401)
    await page.reload()
    await page.waitForSelector('#pairing')
    console.log('PASS 回环 HTTPS 配对、逻辑备份入口、9 项管理拒绝、旧码失效与重新配对提示')
  } finally {
    await browser?.close()
    if (proc?.pid && proc.exitCode === null) proc.kill()
    for (const file of [key,cert]) if (fs.existsSync(file)) fs.unlinkSync(file)
  }
}
check().catch(error => { console.error(error); process.exitCode = 1 })
