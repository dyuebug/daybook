const assert = require('node:assert/strict')
const review = require('./review04-fixture.cjs')

review(async ({p,api,url,dir,visit,list}) => {
  const input = '#goal input'
  await visit('preferences')
  await p.waitForSelector('#task-list:enabled')
  const post = r => r.url().endsWith('/api/settings') && r.request().method()==='POST'
  let writes = 0
  p.on('request',r=>{if(r.url().endsWith('/api/settings') && r.method()==='POST') writes++})
  for (const value of ['','-1','0','1.5','50001']) {
    await p.fill(input,value)
    await p.click('#goal button')
    assert.equal(await p.locator(input).evaluate(el=>el.validity.valid),false)
  }
  assert.equal(writes,0)
  for (const value of ['1','50000']) {
    await p.fill(input,value)
    const response = p.waitForResponse(post)
    await p.click('#goal button')
    assert.equal((await response).status(),200)
    await p.waitForFunction(v=>document.querySelector('#goal input')?.defaultValue===v,value)
    assert.equal((await api('info')).goal,+value)
  }
  await p.route('**/api/settings',async r=>{
    const res = await r.fetch()
    assert.equal(res.status(),200)
    await r.abort('failed')
  },{times:1})
  await p.fill(input,'3434')
  await p.locator('#goal').evaluate(form=>{form.requestSubmit();form.requestSubmit()})
  await p.waitForSelector('#toast[data-kind=unknown]')
  assert.equal(writes,3)
  assert.equal((await api('info')).goal,3434)
  assert.equal(await p.inputValue(input),'3434')
  p.once('dialog',dialog=>dialog.accept())
  await p.reload()
  await p.waitForSelector('#task-list:enabled')
  assert.equal(await p.inputValue(input),'3434')
  await p.selectOption('#task-list',String(list.id))
  await p.click('#pref-task')
  const title = '#task-quick [name=title]'
  await p.waitForFunction(id=>document.querySelector('#task-quick [name=listId]')?.value===String(id),list.id)
  await p.fill(title,'测试 📝 123')
  await p.press(title,'Enter')
  await p.waitForFunction(()=>document.querySelector('#task-quick [name=title]')?.value==='')
  const tasks = (await api('tasks?limit=100')).items
  assert.deepEqual(tasks.map(t=>[t.title,t.listId]),[['测试 📝 123',list.id]])
  console.log('PASS 5 个非法值、上下界、重复提交、丢回执、重载、默认清单实际创建',dir)
})
