const assert = require('node:assert/strict')

// 使用 smoke 的隔离库。先确认服务器已提交，再丢弃回执，最后从 API 核对实际数量。
module.exports = async function taskWrites(browser,url) {
  const p=await browser.newPage({viewport:{width:1366,height:800}})
  const errors=[], quick=[], advice=[]
  let hold
  const title='第九阶段回执核对'
  const field=p.locator('#task-quick [name=title]')
  const priority=p.locator('#task-quick [name=priority]')
  const dialog=p.locator('#task-ai')
  p.setDefaultTimeout(6500)
  p.on('pageerror',e=>errors.push(e.message))
  const count=async q=>{
    const res=await p.request.get(url+'/api/tasks?q='+encodeURIComponent(q),{headers:{Origin:url,'X-Daybook':'1'}})
    assert.equal(res.status(),200)
    return (await res.json()).items.filter(t=>t.title===q).length
  }
  const intercept=async route=>{
    const req=route.request()
    if (req.method()!=='POST') return route.continue()
    const data=req.postDataJSON()
    if (data.action && data.action!=='apply') return route.continue()
    const sent=data.action ? advice : quick
    sent.push(data)
    if (hold && sent===advice) {
      const response=await route.fetch()
      hold.saved(response.status())
      await hold.wait
      return route.fulfill({response})
    }
    if (sent.length!==1) return route.continue()
    const response=await route.fetch()
    assert.equal(response.status(),200)
    return route.abort()
  }
  const stay=async (leave,expected)=>{
    const prompt=p.waitForEvent('dialog').then(async d=>{
      assert.match(d.message(),expected)
      await d.dismiss()
    })
    await Promise.all([prompt,leave()])
    await p.waitForURL('**/#task')
  }
  try {
    await p.goto(url+'/#home')
    await p.click('#side [data-act="go:task"]')
    await p.click('#task-new-list')
    await p.fill('#task-list-create input','保留新清单名称')
    await stay(()=>p.click('#side [data-act="go:home"]'),/清单名称/)
    assert.equal(await p.inputValue('#task-list-create input'),'保留新清单名称')
    await p.click('#task-list-cancel')

    await p.route('**/api/tasks',route=>route.fulfill({status:400,json:{error:'请修正标题'}}),{times:1})
    await field.fill('被明确拒绝的标题')
    await field.press('Enter')
    await p.getByText('请修正标题',{exact:true}).waitFor()
    assert.ok(await field.isEditable())
    assert.ok(await priority.isEnabled())

    await p.route('**/api/tasks',intercept)
    await field.fill(title)
    await field.press('Enter')
    await p.waitForSelector('#task-quick output:not([hidden])')
    assert.equal(await field.isEditable(),false)
    assert.equal(await priority.isDisabled(),true)
    await p.reload()
    await p.getByRole('button',{name:'重试保存',exact:true}).waitFor()
    assert.equal(await priority.isDisabled(),true)
    await p.click('#task-quick button[type=submit]')
    await p.waitForFunction(()=>document.querySelector('#task-quick [name=title]')?.value==='')
    assert.equal(quick.length,2)
    assert.deepEqual(quick[0],quick[1])
    assert.equal(await count(title),1)
    assert.ok(await priority.isEnabled())

    // 桌面打开后缩窄视口仍应确认，拒绝离开须完整保留已修改的建议。
    await p.goto(url+'/#home')
    await p.click('#side [data-act="go:task"]')
    await p.click('[data-ai=parse]')
    await dialog.locator('[name=input]').fill('回执核对甲\n回执核对乙')
    await dialog.locator('[data-do=local]').click()
    const edits=dialog.locator('article [data-key=title]')
    await edits.nth(1).fill('回执核对丙')
    await p.setViewportSize({width:390,height:740})
    await stay(()=>p.goBack(),/未应用/)
    assert.equal(await edits.nth(1).inputValue(),'回执核对丙')
    await p.setViewportSize({width:1366,height:800})

    await p.route('**/api/tasks/ai',intercept)
    await dialog.locator('[data-do=apply]').click()
    await dialog.getByRole('button',{name:'重试保存'}).waitFor()
    assert.ok(await edits.nth(1).isDisabled())
    await p.reload()
    await p.click('[data-ai=parse]')
    await dialog.getByText('回执核对丙',{exact:true}).waitFor()
    assert.equal(advice.length,1)
    await dialog.getByRole('button',{name:'重试保存'}).click()
    await dialog.waitFor({state:'detached'})
    assert.equal(advice.length,2)
    assert.deepEqual(advice[0],advice[1])
    assert.equal(await count('回执核对甲'),1)
    assert.equal(await count('回执核对丙'),1)

    // 服务器已提交但尚未交付回执时，桌面返回不能销毁正在保存的面板。
    await p.goto(url+'/#home')
    await p.click('#side [data-act="go:task"]')
    await p.click('[data-ai=parse]')
    await dialog.locator('[name=input]').fill('正在提交核对')
    await dialog.locator('[data-do=local]').click()
    await edits.first().waitFor()
    hold={}
    const saved=new Promise(resolve=>{hold.saved=resolve})
    hold.wait=new Promise(resolve=>{hold.release=resolve})
    try {
      await dialog.locator('[data-do=apply]').click()
      const status=await Promise.race([saved,p.waitForTimeout(5000).then(()=>0)])
      assert.equal(status,200)
      await p.goBack()
      await p.waitForURL('**/#task')
      assert.ok(await dialog.isVisible())
    } finally {
      hold.release()
    }
    await dialog.waitFor({state:'detached'})
    assert.equal(await count('正在提交核对'),1)
    assert.deepEqual(errors,[])
    console.log('Task write guards passed: list draft, AI navigation, lost receipts, locked edits, reload and replay')
  } finally {
    await p.close()
  }
}
