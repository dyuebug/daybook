const assert = require('node:assert/strict')

// 复用任务 B 已生成的跨页数据，在首响应送达浏览器前插入一次真实写入。
module.exports = async function taskWorkspace(browser,url) {
  const page = await browser.newPage({viewport:{width:1366,height:800}})
  page.setDefaultTimeout(9000)
  const errors = [], offsets = []
  page.on('pageerror',e=>errors.push(e.message))
  const api = async (path,data) => {
    const res = await page.request.fetch(url+'/api/tasks'+path,{
      method:data?'POST':'GET', data, headers:{Origin:url,'X-Daybook':'1'},
    })
    assert.equal(res.status(),200)
    return res.json()
  }
  try {
    const {instance,today} = await api('?limit=1')
    const create = title=>api('',{title,dueDate:today,instance,requestId:'workspace-'+title})
    const original = await create('workspace-before')
    const remove = t=>api('/'+t.id+'/delete',{instance,version:t.version,requestId:'workspace-delete-'+t.id})
    let inserted
    await page.route('**/api/tasks?*',async route=>{
      const response = await route.fetch()
      const data = await response.json()
      offsets.push(Number(new URL(route.request().url()).searchParams.get('offset')))
      if (offsets.length===1 && data.more) {
        await remove(original)
        inserted = await create('workspace-after')
      }
      await route.fulfill({response})
    })
    await page.goto(url+'/#task')
    await page.waitForSelector('#task-rows .tk-row')
    assert.deepEqual(offsets.slice(0,3),[0,200,0])
    await page.click('#task-search')
    await page.fill('#task-keyword','workspace-')
    await page.waitForSelector('.tk-row[data-id="'+inserted.id+'"]')
    assert.equal(await page.locator('.tk-row[data-id="'+original.id+'"]').count(),0)
    await page.fill('#task-keyword','')
    await page.waitForSelector('.tk-load')
    const before = Number(await page.textContent('#task-total'))
    await remove(inserted)
    const reread = page.waitForResponse(r=>r.url().includes('/api/tasks?limit=') && r.url().includes('offset=0'))
    await page.click('[data-layout=calendar]')
    await reread
    await page.waitForSelector('#tk-calendar-body:not([aria-busy]) > *')
    await page.click('[data-tc=queue]')
    const rows = '.tc-queue [data-cal-plan]'
    await page.waitForSelector('[data-tc=more-queue]')
    assert.equal(await page.locator(rows).count(),100)
    await page.click('[data-tc=more-queue]')
    assert.equal(await page.locator(rows).count(),200)
    await page.fill('.tc-backlog input','workspace-after')
    await page.waitForSelector('.tc-queue p')
    assert.equal(await page.locator(rows).count(),0)
    await page.click('[data-layout=list]')
    await page.waitForFunction(n=>Number(document.querySelector('#task-total').textContent)===n,before-1)
    assert.equal(await page.locator(rows).count(),0)
    assert.deepEqual(errors,[])
    console.log('Task workspace passed: consistent pages, remote deletion, bounded queue, search and release')
  } finally { await page.close() }
}
