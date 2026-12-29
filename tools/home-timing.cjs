// 传入 artifacts 下的内嵌单程序，对相同合成数据测量 #quick 可用及全部首页卡片就绪时刻。
const review = require('./review04-fixture.cjs')
review(async ({p,api,instance,url,browser})=>{
  const {today} = await api('info')
  for (let i=0;i<100;i++) await api('tasks',{instance,title:'工作台计时样本 '+i,dueDate:today})
  const time = async page => {
    await page.addInitScript(() => {
      const observe = new MutationObserver(()=>{
        if (!document.querySelector('#quick-title')) return
        window.captureAt ??= performance.now()
        const content = [...document.querySelectorAll('.home-content')]
        if (content.some(c=>c.textContent.includes('读取中') || c.hasAttribute('aria-busy'))) return
        window.readyAt = performance.now()
        observe.disconnect()
      })
      observe.observe(document,{subtree:true,childList:true,attributes:true})
    })
  }
  const sample = async page => {
    await page.waitForFunction(()=>window.readyAt)
    return page.evaluate(()=>{
      if (document.querySelector('.home-content [data-home-refresh]')) throw Error('卡片未就绪')
      return [Math.round(captureAt),Math.round(readyAt)]
    })
  }
  const cold=[],warm=[]
  for(let i=0;i<5;i++){
    const tab=await browser.newPage({serviceWorkers:'block',viewport:{width:1366,height:850}})
    await time(tab)
    await tab.goto(url+'/#home')
    cold.push(await sample(tab))
    await tab.close()
  }
  await time(p)
  await p.goto(url+'/#home')
  await sample(p)
  for(let i=0;i<15;i++){
    await p.reload()
    warm.push(await sample(p))
  }
  function median(list,index){
    return list.map(v=>v[index]).sort((a,b)=>a-b)[Math.floor(list.length/2)]
  }
  for(const [name,values] of Object.entries({cold,warm}))
    console.log(name,JSON.stringify(values),'P50(ms)',median(values,0),median(values,1))
})

