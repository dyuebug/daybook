const assert = require('node:assert/strict')
const path = require('node:path')

module.exports = async function sourceTest(browser,url,shots,name,test) {
  const p=await browser.newPage({viewport:{width:1440,height:900}})
  p.setDefaultTimeout(8000)
  const errors=[]
  p.on('pageerror',e=>errors.push(e.message))
  const el=selector=>p.locator(selector)
  const api=async (endpoint,data,headers={})=>{
    const res=await p.request.fetch(url+'/api/'+endpoint,{method:data?'POST':'GET',
      headers:{'X-Daybook':'1',Origin:url,...headers},data})
    assert.equal(res.status(),200,endpoint+' '+(await res.text()).slice(0,200))
    return res.json()
  }
  const snap=async label=>{
    const {width,height}=p.viewportSize()
    await p.screenshot({path:path.join(shots,name+'-'+width+'x'+height+'-'+label+'.png'),animations:'disabled'})
    assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),'页面横向溢出')
  }
  const ready=()=>el('.cw-stage[aria-busy=false] [data-cw-scroll]').waitFor()
  const layer=async (key,enabled=true)=>{
    const box=el('[data-cw-layer="'+key+'"]')
    if (!await box.isVisible()) await el('.cw-bar [data-cw=left]').click()
    await box.setChecked(enabled)
    await ready()
    if (await el('.cw-mask').isVisible()) await p.keyboard.press('Escape')
  }
  const calendar=async(day,mode='day')=>{
    await p.goto(url+'/#calendar/'+mode+'/'+day)
    await el('[data-cw-view]').waitFor()
    await p.waitForFunction(m=>document.querySelector('[data-cw-view]')?.value===m,mode)
    await ready()
  }
  const mobile=async()=>{
    await p.setViewportSize({width:360,height:800})
    // 等 matchMedia 回调收起桌面栏，再按手机布局操作。
    await p.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve()))))
  }
  try {
    const info=await api('info')
    await test({p,url,el,api,info,instance:info.instance,calendar,ready,snap,layer,mobile})
    assert.deepEqual(errors,[])
    console.log('Calendar '+name+' PASS',shots)
  } catch(e) {
    console.error(p.url(),errors,await el('body').innerText().then(t=>t.slice(-450)))
    await snap('failure').catch(()=>{})
    throw e
  } finally {await p.close()}
}
