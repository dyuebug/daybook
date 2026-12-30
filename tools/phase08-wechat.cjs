// 仅从全新空库读取未绑定状态。绑定身份及微信操作均在测试页拦截，禁止外发。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const run = require('./review04-fixture.cjs')

run(async ({ p, api, visit, instance, url }) => {
  const base = await api('assistant?view=wechat')
  assert.equal(base.wechat.bound, false)
  const folder = path.join(__dirname, '../artifacts/phase-review/phase-08')
  fs.mkdirSync(folder, { recursive:true })
  const shots = fs.mkdtempSync(path.join(folder, 'wechat-'))
  console.log('截图', shots)
  const root = p.locator('#settings-wechat')
  const form = root.locator('#wechat-policy')
  const save = form.locator('[type=submit]')
  const input = key => form.locator('[name="' + key + '"]')
  const act = action => root.locator('[data-connection="' + action + '"]').click()
  const seen = text => root.getByText(text, { exact:true }).waitFor()
  const dialogs = answer => p.once('dialog', async d => answer ? d.accept() : d.dismiss())
  const shot = async (name, target, width, height) => {
    await p.setViewportSize({ width, height })
    await target.evaluate(el => el.scrollIntoView({ block:'center' }))
    await p.screenshot({ path:path.join(shots,name+'.png'),animations:'disabled' })
    assert.ok(await root.evaluate(el => el.scrollWidth <= el.clientWidth + 1 && document.documentElement.scrollWidth <= innerWidth + 1))
  }
  const defaults = {
    enabled:false, mode:'cautious', grants:{}, mask:true, sessionMinutes:30,
    retentionDays:7, quiet:false, quietStart:'22:00', quietEnd:'07:00',
  }
  const wx = {
    ...base.wechat, bound:true, identity:'微信 · 0123abcd', online:true, canNotify:true, status:'connected',
    policy:defaults, history:[], pending:[],
  }
  const unexpected = [], calls = []
  let connected = false
  await p.route(/^https?:/, async route => {
    const req = route.request(), u = new URL(req.url())
    if (u.origin !== url) {
      unexpected.push('外部请求')
      return route.abort()
    }
    if (u.pathname !== '/api/assistant') return route.continue()
    if (req.method() === 'GET' && (!connected || !u.search)) return route.continue()
    const data = req.method() === 'GET' ? { action:'' } : req.postDataJSON()
    const action = data.action
    if (action === 'login' && u.searchParams.get('view') === 'wechat' && data.instance === instance && data.revision === base.wechat.revision) {
      return route.fulfill({status:409,json:{error:'登录身份已变化'}})
    }
    if (u.searchParams.get('view') !== 'wechat' || (action && (data.instance !== instance || data.revision !== wx.revision))) {
      unexpected.push('实例、身份或接口范围不符')
      return route.abort()
    }
    if (action) {
      calls.push(action)
      if (action === 'policy') {
        const count = calls.filter(name => name === 'policy').length
        if (count === 1) return route.fulfill({status:409,json:{error:'授权版本已变化'}})
        if (count === 2) return route.abort()
        if (count === 3) return route.fulfill({json:{...base,action,wechat:{...wx,revision:'inconsistent'}}})
        wx.policy = data.policy
      } else if (action === 'revoke') {
        wx.policy = defaults
        wx.notify = false
      } else if (action !== 'end-session') {
        unexpected.push(action)
        return route.abort()
      }
      wx.revision = 'revision-' + calls.length
      wx.pending = []
    }
    return route.fulfill({json:{...base,action,wechat:wx,model:'本地测试模型'}})
  })
  await visit('wechat')
  await seen('未绑定')
  assert.equal(await form.count(), 0)
  connected = true
  await act('refresh')
  await seen('微信 · 0123abcd')
  assert.ok(await save.isDisabled())
  assert.equal(await form.locator('.wechat-grants :checked').count(), 0)
  assert.equal(await form.locator('.wechat-grants input').count(), 16)
  for (const name of ['project','goal','tag','inbox'])
    assert.equal(await form.locator('.wechat-grants input[name="'+name+'"]').isChecked(),false)
  assert.ok(await input('mask').isChecked())
  await input('enabled').check()
  await input('drink').check()
  await input('focus').check()
  await form.getByText('便捷', {exact:true}).click()
  await input('sessionMinutes').fill('45')
  await input('retentionDays').fill('3')
  await input('quiet').check()
  await input('quietEnd').fill('22:00')
  assert.ok(!await form.evaluate(f => f.checkValidity()))
  await input('quietEnd').fill('08:00')
  dialogs(false)
  await p.evaluate(() => { location.hash = 'settings/general' })
  await p.waitForFunction(() => location.hash === '#settings/wechat')
  await save.click()
  await seen('授权版本已变化')
  await save.click()
  await root.getByText(/操作结果未确认/).waitFor()
  await save.click()
  await p.waitForFunction(() => !document.querySelector('#settings-wechat').hasAttribute('aria-busy'))
  await root.getByText(/操作结果未确认/).waitFor()
  assert.equal(await input('sessionMinutes').inputValue(), '45')
  await save.evaluate(button => { button.click(); button.click() })
  await seen('授权设置已保存。')
  assert.equal(calls.length, 4)
  assert.deepEqual(Object.keys(wx.policy.grants).filter(key => wx.policy.grants[key]).sort(), ['drink','focus'])
  assert.deepEqual([wx.policy.enabled,wx.policy.mode,wx.policy.quiet,wx.policy.quietEnd,wx.policy.sessionMinutes,wx.policy.retentionDays],
    [true,'convenient',true,'08:00',45,3])
  const at = Math.floor(Date.now()/1000)
  wx.pending = [{ at,state:'waiting_confirmation',planId:'plan-12345678',expiresAt:at+1000 }]
  wx.history = [...wx.pending,{ at,state:'failed',error:'<em>模拟投递异常</em>' },{ at,state:'forbidden' }]
  await p.reload()
  await root.locator('h3 + .wechat-log').getByText('待确认 · 12345678', {exact:true}).waitFor()
  assert.ok(await input('drink').isChecked())
  assert.ok(await save.isDisabled())
  await shot('desktop', form.locator('.wechat-grants'), 1366, 768)
  await p.emulateMedia({ colorScheme:'dark' })
  await shot('mobile', form.locator('.wechat-grants'), 390, 844)
  await root.locator('[data-log=errors] summary').click()
  await root.locator('[data-log=errors]').getByText('<em>模拟投递异常</em>', {exact:true}).waitFor()
  await root.locator('[data-log=errors]').getByText('未授权', {exact:true}).waitFor()
  assert.equal(await root.locator('em').count(),0)
  await shot('history', root.locator('[data-log=errors]'), 390, 844)
  dialogs(false)
  await act('end-session')
  assert.equal(calls.length, 4)
  dialogs(true)
  await act('end-session')
  await seen('暂无待处理计划')
  assert.ok(await input('enabled').isChecked())
  dialogs(true)
  await act('revoke')
  await seen('已撤销业务授权并关闭微信提醒。')
  assert.equal(await form.locator('.wechat-grants :checked').count(),0)
  assert.ok(!await input('enabled').isChecked())
  assert.deepEqual(calls.slice(4), ['end-session','revoke'])
  await p.goto(url + '/#assistant')
  await p.locator('[data-tab=connect]').click()
  await p.locator('[data-wx=login]').click()
  await p.getByText('登录身份已变化', {exact:true}).waitFor()
  await p.getByRole('link',{name:'管理微信授权、会话与执行历史'}).click()
  await seen('微信 · 0123abcd')
  assert.deepEqual(unexpected, [])
  console.log('通过微信默认权限、授权设置、离页保护、冲突、丢响应、回执核验、防重、历史转义、结束会话、撤销与布局检查。')
})
