import { esc, icon } from '../../shared/ui.js'
import { s } from '../../shared/state.js'
import { linkSources } from './entries.js'

export const labels = Object.fromEntries(Object.entries(linkSources).map(([k,[name]])=>[k,name]))
Object.assign(labels,{task:'待办',note:'备忘录',event:'日程',document:'知识文档',transaction:'账单',budget:'预算',saving:'储蓄目标',habit:'习惯',focus:'专注'})
export const states = {planned:'筹备中',active:'进行中',paused:'已暂停',done:'已完成'}
export const inboxTypes = {idea:'临时想法',quick:'快速记录',material:'未分类资料',notes:'待整理笔记',wechat:'微信收集'}
export const modes = {manual:'手动更新',tasks:'已完成任务数',projects:'已完成项目数',habits:'周期内各习惯达标天数之和',savings:'截至今日的净储蓄总额',milestones:'已完成里程碑数'}
const templates = {
  工作项目:['明确交付范围','评审方案','交付与复盘'],
  个人学习:['整理学习资料','完成练习','检验学习成果'],
  家庭装修:['确认预算','施工验收','搬家入住'],
  旅行计划:['确定行程','预订交通与住宿','整理出行清单'],
  软件开发:['确定需求','开发与测试','发布验收'],
}
export const options = (map,value) => Object.entries(map).map(([k,text])=>
  `<option value="${esc(k)}"${value===k?' selected':''}>${esc(text)}</option>`).join('')
export const button = (op,text,cls='line') => `<button type="button" data-op="${esc(op)}" class="${cls}">${text}</button>`

export function readError(err) {
  if (err.name==='TimeoutError') return '读取超时，请重试。'
  if (err instanceof TypeError && /fetch|network/i.test(err.message)) return '无法连接服务，请检查网络后重试。'
  return err.message==='PAIR'?'请重新配对。':err.message
}

// 原生模态保留下层表单与选区。所有异步更新受同一生命周期控制。
export function layer(title, html, owner) {
  const d = document.createElement('dialog')
  d.className='lk lk-dialog'
  d.setAttribute('aria-label',title)
  d.innerHTML=`<header><h2>${esc(title)}</h2><button type="button" aria-label="关闭" class="line" data-dismiss>${icon('x')}</button></header>${html}<output role="alert"></output>`
  document.body.append(d)
  const ctrl=new AbortController(), {signal}=ctrl
  const find=selector=>d.querySelector(selector)
  const error=e=>{
    const output=find('output')
    output.setAttribute('role',ui.busy?'status':'alert')
    output.textContent=e.message || String(e)
  }
  const close=()=>{ctrl.abort();d.close();d.remove()}
  const ui={d,find,signal,error,close,dirty:false,busy:false}
  function cancel(e) {
    e.preventDefault()
    if (!ui.busy && (!ui.dirty || confirm('有未保存的更改或待核对的请求，确定关闭吗？'))) close()
  }
  d.addEventListener('submit',e=>e.stopPropagation())
  d.addEventListener('keydown',e=>e.stopPropagation())
  d.oncancel=cancel
  find('[data-dismiss]').onclick=cancel
  owner?.addEventListener('abort',close,{once:true,signal})
  window.addEventListener('daybook:unpair',close,{signal})
  window.addEventListener('beforeunload',e=>{
    if (ui.dirty || ui.busy) { e.preventDefault(); e.returnValue=true }
  },{signal})
  d.showModal()
  return ui
}

function milestone(m={}) {
  return `<div class="lk-step"><input type="checkbox" aria-label="完成里程碑" ${m.done?'checked':''}>
    <input aria-label="里程碑名称" maxlength="200" required value="${esc(m.title)}" placeholder="里程碑名称">
    <input type="date" aria-label="里程碑日期" value="${esc(m.date)}">
    <button type="button" class="line" data-remove aria-label="移除里程碑">${icon('x',16)}</button></div>`
}
function goalFields(i) {
  const category={quantity:'数量',milestone:'里程碑'}
  if (i.category==='money' || (!i.ref && s.local)) category.money='金额（元 · 仅本机）'
  const number=(n)=>i.category==='money'?(n/100).toFixed(2):n
  return `<div class="lk-pair">
    <label>目标类型<select name="category" ${i.ref&&i.category==='money'?'disabled':''}>${options(category,i.category)}</select></label>
    <label>周期<select name="period">${options({year:'年度',quarter:'季度',month:'月度',custom:'自定义'},i.period)}</select></label>
    <label>进度来源<select name="mode"></select></label>
    <label>目标值<input name="total" type="number" required value="${number(i.total||1)}"></label>
    <label>当前值<input name="current" type="number" required min="0" value="${number(i.current||0)}"></label>
    </div><small data-hint></small>`
}
function setupGoal(form,i) {
  const {category,period,mode,total,current,start,end}=form.elements
  function dates() {
    const n={year:12,quarter:3,month:1}[period.value]
    end.readOnly=!!n
    if (!n||!start.value) return
    const [year,month]=start.value.split('-').map(Number)
    const first=Math.floor((month-1)/n)*n
    start.value=new Date(Date.UTC(year,first,1)).toISOString().slice(0,10)
    end.value=new Date(Date.UTC(year,first+n,0)).toISOString().slice(0,10)
  }
  function fields() {
    current.disabled=mode.value!=='manual'
    total.disabled=category.value==='milestone'
    for (const el of [current,total]) {
      el.parentElement.hidden=el.disabled
      el.step=category.value==='money'?'0.01':'1'
    }
    total.min=total.step
    const steps=form.querySelector('[data-steps]')
    steps.hidden=!total.disabled
    steps.querySelectorAll('input').forEach(el=>el.disabled=steps.hidden)
    form.querySelector('[data-hint]').textContent={
      tasks:'按当前完成状态计数，含周期外完成的关联任务。', projects:'只统计状态为已完成的关联项目。',
      habits:'每项习惯每天最多计一次。健康记录已合入习惯，周期最长十年。',
      savings:'仅本机可见。按关联储蓄目标的累计净额计算，含周期前存入。',manual:category.value==='money'?'保存时会核对本机财务隐私设置。':'编辑当前值即可更新进度。',
      milestones:'目标值由下方里程碑数量决定。'
    }[mode.value]
  }
  function source() {
    const choices={quantity:['manual','tasks','projects','habits'],money:['manual','savings'],milestone:['milestones']}
    mode.innerHTML=options(Object.fromEntries(choices[category.value].map(k=>[k,modes[k]])),i.mode)
    fields()
  }
  // 周期对齐不能丢失用户选定的月份，例如年度切到季度。
  let anchor=start.value
  period.onchange=()=>{start.value=anchor;dates()}
  start.onchange=()=>{anchor=start.value;dates()}
  category.onchange=source
  mode.onchange=fields
  dates()
  source()
}

export function editor(i, owner, save) {
  const {kind}=i, project=kind==='project',goal=kind==='goal'
  const title=(i.ref?'编辑':'新建')+labels[kind]
  const today=s.today
  const ui=layer(title,`<form autocomplete="off"><div class="lk-fields">
    <label>名称<input autofocus required name="title" maxlength="200" value="${esc(i.title)}"></label>
    ${kind==='tag'?'':`<label>${kind==='inbox'?'正文':'描述'}<textarea name="description" rows="3" maxlength="20000">${esc(i.description)}</textarea></label>`}
    ${kind==='inbox'?`<label>分类<select name="category" ${i.category==='wechat'?'disabled':''}>${options(i.category==='wechat'?inboxTypes:Object.fromEntries(Object.entries(inboxTypes).slice(0,4)),i.category||'quick')}</select></label>`:''}
    ${project?`<div class="lk-pair"><label>图标<input name="icon" maxlength="12" placeholder="如 📁" value="${esc(i.icon)}"></label>
      <label>负责人或个人备注<input name="owner" maxlength="300" value="${esc(i.owner)}"></label></div>`:''}
    ${kind!=='inbox'?`<div class="${kind==='tag'?'':'lk-pair'}"><label>颜色<input type="color" name="color" value="${esc(i.color||'#26765c')}"></label>
      ${kind!=='tag'?`<label>状态<select name="status">${options(states,i.status||'active')}</select></label>`:''}</div>`:''}
    ${goal?goalFields(i):''}
    ${project||goal?`<div class="lk-pair">${['start','end'].map((key,n)=>`<label>${n?'结束':'开始'}日期<input type="date" name="${key}" ${goal?'required':''} value="${esc(i[key]||(goal?today:''))}"></label>`).join('')}</div>
    <div data-steps><strong>里程碑</strong>
    ${project&&!i.ref?`<label>从模板选取<select data-template><option value="">空白项目</option>${options(Object.fromEntries(Object.keys(templates).map(k=>[k,k])))}</select></label><div data-suggestions></div>`:''}
    <div data-steps-list>${(i.milestones||[]).map(milestone).join('')}</div>${button('add','添加里程碑')}</div>`:''}
    </div><footer><button type="submit" class="primary">保存</button></footer></form>`,owner)
  const {find}=ui,form=find('form'),fields=form.elements
  if (goal) setupGoal(form,i)
  const steps=find('[data-steps-list]')
  const template=find('[data-template]')
  if (template) template.onchange=()=>{
    find('[data-suggestions]').innerHTML=(templates[template.value]||[]).map(t=>
      `<label class="lk-check"><input type="checkbox" value="${esc(t)}">${esc(t)}</label>`).join('')
  }
  form.oninput=()=>{ui.dirty=true}
  form.onclick=e=>{
    if (e.target.closest('[data-op=add]')) {
      steps.insertAdjacentHTML('beforeend',milestone())
      steps.lastElementChild.children[1].focus()
      ui.dirty=true
    }
    if (e.target.closest('[data-remove]')) {
      const step=e.target.closest('.lk-step')
      const next=step.nextElementSibling||step.previousElementSibling
      step.remove()
      const focus=next?.querySelector('[aria-label="里程碑名称"]')||find('[data-op=add]')
      focus.focus()
      ui.dirty=true
    }
  }
  let composing=false
  form.oncompositionstart=()=>{composing=true}
  form.oncompositionend=()=>{composing=false}
  form.onsubmit=async e=>{
    e.preventDefault()
    if (ui.busy||composing) return
    const item=Object.fromEntries(new FormData(form))
    item.kind=kind
    if (fields.category) item.category=fields.category.value
    if (goal) {
      const scale=item.category==='money'?100:1
      item.total=Math.round(Number(item.total||0)*scale)
      item.current=Math.round(Number(item.current||0)*scale)
    }
    if (project||item.category==='milestone') {
      item.milestones=[...steps.children].map(({children:[done,name,date]})=>({title:name.value,date:date.value,done:done.checked}))
      for (const el of form.querySelectorAll('[data-suggestions] input:checked')) item.milestones.push({title:el.value})
    }
    await save(ui,{action:i.ref?'edit':'create',item,ref:i.ref})
  }
  return ui
}
