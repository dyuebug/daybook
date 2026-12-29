import { icon } from '../../shared/ui.js'
import { createStore, message } from './store.js'
import { layers } from './layers.js'
import { openLinkedTask } from './notices.js'
import { createFocus } from './focus.js'
import { createHabits } from './habits.js'
import { canLeaveAI } from './pending.js'

export function mountEfficiency(view,page,id,day) {
  const controller = new AbortController()
  const {signal} = controller
  const focus = page === 'focus'
  const insights = page === 'insights'
  document.body.classList.add('tk-page')
  for (const btn of document.querySelectorAll('#side button,#side .brand')) {
    btn.title = btn.textContent.trim()
    btn.setAttribute('aria-label',btn.title)
  }
  view.innerHTML = `<section id="tasks" class="te-page">
    <div class="tk-list">
      <div class="te-heading">
        <button data-act="menu" aria-label="打开导航" class="mobile">${icon('menu')}</button>
        <h1>${insights ? '效率复盘' : focus ? '番茄专注' : '习惯与健康'}</h1>
        <button data-act="go:task">${icon('list-checks',17)}待办</button>
        ${insights ? '<button data-act="go:stats">'+icon('chart-no-axes-combined',17)+'日常统计</button>' :
          `<button data-act="go:${focus?'habit':'focus'}">${icon(focus?'target':'timer',17)}${focus?'习惯':'专注'}</button>`}
      </div>
      <div class="te-loading" role="status"><span>正在读取…</span><button hidden>重试</button></div>
      <div class="te-content" hidden></div>
    </div>
    <div class="tk-shade" hidden></div><div id="task-toast" role="status" hidden></div>
  </section>`
  const root = view.querySelector('#tasks')
  const host = root.querySelector('.te-content')
  const status = root.querySelector('.te-loading')
  const banner = root.querySelector('#task-toast')
  const store = createStore(()=>{},signal)
  const layer = layers(root,signal,()=>{})
  if (insights) root.addEventListener('click',async e=>{
    if (!e.target.closest('[data-ai="review"]')) return
    if (!store.model.instance) return toast('请先加载统计数据，失败时请重试')
    try {
      const {openAI} = await import('./ai.js')
      openAI(root,{store,signal,layer,toast,op:'review',refresh})
    } catch (err) {
      if (!signal.aborted) toast(message(err))
    }
  },{signal})
  let component, timer
  function toast(text) {
    clearTimeout(timer)
    banner.textContent = text
    banner.hidden = false
    timer = setTimeout(()=>{ banner.hidden = true },3200)
  }
  let loading
  function refresh() {
    if (!loading) loading = load().finally(()=>{ loading = null })
    return loading
  }
  async function load() {
    status.querySelector('button').hidden = true
    try {
      if (insights) {
        if (!component) {
          const { createInsights } = await import('../stats/insights.js')
          if (signal.aborted) return
          component = createInsights(host,{store,signal,
            initial:id && day ? {tab:'overview',range:'custom',from:id,to:day} : undefined})
          status.hidden = true
          host.hidden = false
        }
        return component.refresh()
      }
      const links = await store.request('/links')
      if (signal.aborted) return
      const m = store.model
      if (!links.instance || (m.instance && links.instance !== m.instance)) {
        throw Object.assign(new Error('数据目录已切换，请保留输入并重新加载页面'),{status:409})
      }
      m.instance = links.instance
      m.items = new Map(links.items.map(t=>[t.id,t]))
    } catch (err) {
      if (signal.aborted) return
      if (component) {
        toast('关联任务未更新，'+message(err))
        return component.refresh()
      }
      status.querySelector('span').textContent = message(err)
      status.querySelector('button').hidden = false
      return
    }
    if (component) return component.refresh()
    status.hidden = true
    host.hidden = false
    component = (focus ? createFocus : createHabits)(host,{
      store,signal,layer,toast,openTask:taskId=>openLinkedTask(taskId,store.model.instance),
    })
    return component.show(id,day)
  }
  status.querySelector('button').addEventListener('click',refresh,{signal})
  window.addEventListener('beforeunload',e=>{
    if (!component?.pending() && !component?.busy()) return
    e.preventDefault()
    e.returnValue = ''
  },{signal})
  return {
    refresh,
    leave() {
      if (component?.busy()) { toast('正在保存，请稍后再切换'); return false }
      if (!canLeaveAI(root)) return false
      return !component?.pending() || confirm('仍有未保存的修改，放弃并离开？')
    },
    destroy() {
      controller.abort()
      clearTimeout(timer)
      document.body.classList.remove('tk-page')
      view.replaceChildren()
    },
  }
}
