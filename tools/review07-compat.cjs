// 诊断版本、历史助手及工作区重入。长回复仅替换临时页面的读取响应，不写入业务库。
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const mode = ['--before','--after'].find(key=>process.argv.includes(key))
if (mode) process.argv.splice(process.argv.indexOf(mode),1)
require('./review04-fixture.cjs')(async ({p,api,url,visit})=>{
  const shot = async name=>{
    if(!mode) return
    const dir = path.resolve(__dirname,'../artifacts/phase-review/phase-07/ui-'+mode.slice(2))
    fs.mkdirSync(dir,{recursive:true})
    await p.screenshot({path:path.join(dir,name+'.png'),animations:'disabled'})
  }
  await p.setViewportSize({width:390,height:844})
  await visit('system')
  const row = p.locator('.sys-facts dt',{hasText:'智能中枢'})
  await row.scrollIntoViewIfNeeded()
  assert.equal((await api('system/storage')).agentVersion,1)
  assert.equal(await row.locator('..').locator('dd').innerText(),'v1')
  await shot('schema')
  const sample = '|编号|说明|\n|---|---|\n|01|中文🙂|\n~~~js\nconst html = "<b>纯文本</b>"\n~~~\n'+'LongToken'.repeat(40)+'\n'
  await p.route(url+'/api/assistant',async r=>{
    const response = await r.fetch()
    const d = await response.json()
    const at = 1800000000
    await r.fulfill({response,json:{...d,current:[{role:'user',text:'请解释下面的表格和代码',at},
      {role:'assistant',text:sample.repeat(4),at}]}})
  },{times:1})
  await p.goto(url+'/#assistant/agent')
  const log = p.locator('#wx-current')
  await log.waitFor()
  assert.equal(await log.locator('b').count(),0)
  assert.equal(await log.locator('.wx-message div').last().textContent(),sample.repeat(4))
  assert.ok(await log.evaluate(el=>el.scrollWidth<=el.clientWidth+1 && el.scrollHeight>el.clientHeight))
  await log.evaluate(el=>{el.scrollIntoView({block:'center'});el.scrollTop=0})
  await p.emulateMedia({colorScheme:'dark'})
  await p.waitForFunction(()=>document.documentElement.dataset.theme==='dark')
  const colors = await p.evaluate(async ()=>{
    const field = document.querySelector('#wx-chat textarea')
    const button = document.querySelector('.wx-bar button')
    const read = ()=>[getComputedStyle(field).backgroundColor,getComputedStyle(field).color,getComputedStyle(button).color]
    const first = read()
    await Promise.allSettled([field,button].flatMap(el=>el.getAnimations().map(a=>a.finished)))
    const style = getComputedStyle(document.documentElement)
    const token = name=>{
      const hex = style.getPropertyValue(name).trim()
      return 'rgb('+hex.slice(1).match(/../g).map(n=>parseInt(n,16)).join(', ')+')'
    }
    return {first,stable:read(),paper:token('--paper'),ink:token('--ink')}
  })
  console.log('深色控件切换和稳定值', colors)
  assert.deepEqual(colors.stable,[colors.paper,colors.ink,colors.ink])
  await shot('reply')
  const reads = {agent:0,models:0}, latency=[]
  p.on('request',r=>{
    if(r.url()===url+'/api/agent') reads.agent++
    if(r.url()===url+'/api/assistant/models') reads.models++
  })
  for(let i=0;i<12;i++){
    const t=Date.now()
    await p.click('[data-tab=workspace]')
    await p.waitForSelector('.aw[aria-busy=false] .aw-empty')
    latency.push(Date.now()-t)
    assert.equal(await p.locator('.aw').count(),1)
    await p.click('[data-tab=agent]')
    await log.waitFor()
    assert.equal(await p.locator('.aw').count(),0)
  }
  assert.deepEqual(reads,{agent:12,models:12})
  console.log('诊断 v1、长回复、重入 12 次，读取数',reads,'点击至空状态 ms',JSON.stringify(latency))
},true)
