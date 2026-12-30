import { esc } from '../../shared/ui.js'
import { requestId } from '../tasks/drafts.js'
import { collection } from './collection.js'

const periods = { daily:'每天', weekly:'每周一', monthly:'每月 1 日' }
const states = { sent:'已发送', failed:'失败', unknown:'结果未知，未自动重发', sending:'发送中',
  skipped:'未满足条件', expired:'已过期', cancelled:'已取消' }
const channel = r => r.channel === 'wechat' ? '微信' : '站内'
const button = (action,text,style='line') => '<button type="button" class="'+style+'" data-rule="'+action+'">'+text+'</button>'
const check = (name,label,checked=false) =>
  '<label class="nc-check"><input type="checkbox" name="'+name+'" '+(checked?'checked':'')+'>'+label+'</label>'

export function mountRules(root,instance) {
  root.innerHTML = `<div class="nc-row"><h2>定时通知</h2><div class="nc-actions">${button('refresh','刷新')}
    ${button('new','新建规则','primary')}</div></div>
    <p role="status"></p><div class="nc-edit"></div><div class="nc-list"></div>`
  const list = root.querySelector('.nc-list'), editor = root.querySelector('.nc-edit')
  const feedback = root.querySelector('[role=status]')
  const create = root.querySelector('[data-rule=new]')
  const editButton = id => Array.from(list.querySelectorAll('[data-id]'))
    .find(row => row.dataset.id === id)?.querySelector('[data-rule=edit]')
  function revealFeedback() {
    if (!feedback.textContent || !feedback.isConnected) return
    const actions = editor.querySelector('.nc-actions')
    if (!actions) return feedback.scrollIntoView({block:'nearest'})
    const bottom = document.querySelector('#bottom')?.getBoundingClientRect()
    if (feedback.getBoundingClientRect().top < 0 ||
        actions.getBoundingClientRect().bottom > (bottom?.height ? bottom.top : innerHeight))
      feedback.scrollIntoView({block:'center'})
  }
  let data, draft, token, dirty = false, historyId = ''
  const template = id => data.templates.find(t => t.id === id)
  const title = id => esc(template(id)?.title || id)
  const store = collection(root,'automation',instance,(result,body) => {
    if (body?.action === 'test') {
      store.status('本机预览（未外发、未保存） · '+result.preview)
      return
    }
    data = result
    const target = body?.rule?.id || body?.requestId
    if (body) {
      finish()
      store.status(body.action === 'delete' ? '规则已删除，历史已保留。' : '规则已保存')
    }
    paint()
    if (body) (editButton(target) || create).focus()
  })
  function history() {
    const records = data.history.filter(h => !historyId || h.ruleId === historyId)
    return `<details class="nc-history" ${historyId?'open':''}><summary>执行历史 · ${historyId?'本规则，':''}最近 100 条内共 ${records.length} 条</summary>
      ${historyId?button('all','显示全部规则历史'):''}
      ${records.map(h => `<article><strong>${title(h.template)} · ${esc(states[h.state] || h.state)}</strong>
      <p>${esc(new Date(h.at*1000).toLocaleString('zh-CN'))} · ${channel(h)} · 周期 ${esc(h.cycle)} · 尝试 ${h.attempts} 次${h.nextAt ? ' · 最早重试 '+esc(new Date(h.nextAt*1000).toLocaleString('zh-CN')) : ''}</p>
      <p>${esc([h.message,h.error].filter(Boolean).join(' · '))}</p></article>`).join('') || '<p>暂无执行记录</p>'}</details>`
  }
  function paint() {
    const recent = new Map()
    for (const entry of data.history) {
      const prior = recent.get(entry.ruleId)
      if (!prior || entry.at > prior.at) recent.set(entry.ruleId, entry)
    }
    list.innerHTML = (data.rules.map(r => {
      const latest = recent.get(r.id)
      return `<article data-id="${esc(r.id)}"><div class="nc-row"><h3>${title(r.template)}</h3>
        <span class="nc-tag" data-state="${r.enabled ? r.needsAuthorization ? 'unknown' : 'enabled' : 'disabled'}">${r.enabled ? r.needsAuthorization ? '待重新授权' : '已启用' : '已停用'}</span></div>
        <p>${periods[template(r.template).period]} ${esc(r.time)} · ${esc(r.zone)} · ${channel(r)}</p>
        ${latest?.error && (latest.state === 'failed' || latest.state === 'unknown') ? '<p class="nc-error">最近异常 · '+esc(latest.error)+'</p>' : ''}
        <div class="nc-actions nc-rule-actions">${button('edit','编辑')}${button('toggle',r.enabled?'停用':'启用')}
        ${button('test','测试预览')}${button('history','历史')}${button('delete','删除','line nc-danger')}</div></article>`
    }).join('') || '<p class="nc-empty">尚未创建规则。选择模板，先预览再启用。</p>') + history()
  }
  function finish() {
    editor.before(feedback)
    draft = null
    dirty = false
    editor.replaceChildren()
    list.hidden = false
    root.querySelector('[data-rule=new]').disabled = false
    root.querySelector('[data-rule=refresh]').disabled = false
  }
  function edit(rule) {
    draft = rule || {id:'',version:0,template:'morning',time:'08:00',zone:data.zone,channel:'local'}
    token = requestId()
    list.hidden = true
    store.status('')
    root.querySelector('[data-rule=new]').disabled = true
    root.querySelector('[data-rule=refresh]').disabled = true
    const field = (key,label,type,props='') => `<label>${label}<input name="${key}" type="${type}"
      value="${esc(draft[key] ?? '')}" ${props}></label>`
    editor.innerHTML = `<form><fieldset><legend>${rule ? '编辑规则' : '新建规则'}</legend>
      <div class="nc-grid"><label>业务模板<select name="template">${data.templates.map(t =>
        '<option value="'+esc(t.id)+'">'+esc(t.title)+'</option>').join('')}</select></label>
      <label>通知渠道<select name="channel"><option value="local">站内</option><option value="wechat">微信</option></select></label></div>
      <p class="nc-condition"></p>
      <div class="nc-grid">${field('time','触发时间','time','required')}${field('zone','个人时区（如 Asia/Shanghai）','text','required maxlength="80"')}
      ${field('threshold','提前天数（0 为当天）','number','min="0" max="365"')}
      </div><div class="nc-grid">${field('start','生效日期（可选）','date')}${field('end','截止日期（含，可选）','date')}
      ${field('quietStart','免打扰开始','time')}${field('quietEnd','免打扰结束','time')}</div>
      <p>每条规则每周期最多一次。免打扰请成对填写，支持跨夜，命中时跳过该次通知。</p>
      ${check('enabled','启用此规则',draft.enabled)}
      <div class="nc-permission"><p>${data.wechatReady ? '请核对当前绑定身份与模块授权。' : '请先绑定微信，启用助手与微信提醒，授权提醒及相应业务。'}
        <a href="#settings/wechat">微信设置</a></p>
        ${check('authorize','同意向当前绑定的微信主动发送本规则通知')}
        ${check('sensitive','另行允许推送本规则涉及的财务或健康摘要')}</div>
      <div class="nc-actions"><button class="primary" type="submit">保存规则</button>
        ${button('preview','测试预览')}${button('cancel','取消')}</div></fieldset></form>`
    const form = editor.querySelector('form'), f = form.elements
    form.querySelector('.nc-actions').before(feedback)
    f.template.value = draft.template
    f.channel.value = draft.channel
    f.threshold.value ||= '0'
    function update() {
      const t = template(f.template.value)
      editor.querySelector('.nc-condition').textContent = periods[t.period]+' · '+t.condition
      f.threshold.disabled = f.threshold.parentElement.hidden = !['subscription','countdown'].includes(t.id)
      f.threshold.required = !f.threshold.disabled
      editor.querySelector('.nc-permission').hidden = f.channel.value !== 'wechat'
      f.sensitive.parentElement.hidden = !['drink','monthly','subscription'].includes(t.id)
    }
    update()
    form.oninput = e => {
      dirty = true
      store.status('')
      if (e.target === f.template || e.target === f.channel) {
        f.authorize.checked = f.sensitive.checked = false
        update()
      }
    }
    form.onsubmit = e => { e.preventDefault(); e.stopPropagation(); submit(false) }
    form.onkeydown = e => {
      if (e.key !== 'Escape' || e.isComposing || e.defaultPrevented || store.busy()) return
      e.stopPropagation()
      form.querySelector('[data-rule=cancel]').click()
    }
    f.template.focus()
  }
  async function submit(test) {
    const form = editor.querySelector('form')
    if (store.busy() || !form.reportValidity()) return
    const f = form.elements
    const rule = {id:draft.id,version:draft.version,enabled:f.enabled.checked,threshold:f.threshold.disabled?0:+f.threshold.value}
    for (const key of ['time','template','zone','channel','quietStart','quietEnd','start','end']) rule[key] = f[key].value.trim()
    const push = rule.channel === 'wechat' && rule.enabled
    rule.sensitive = push && !f.sensitive.parentElement.hidden && f.sensitive.checked
    if (!test && push && (!f.authorize.checked || !f.sensitive.parentElement.hidden && !rule.sensitive)) {
      store.status('请明确勾选本规则所需的微信推送授权。',true)
      return revealFeedback()
    }
    const fields = form.querySelector('fieldset')
    fields.disabled = true
    try {
      await store.run({action:test?'test':'save',rule,authorizeWechat:push && f.authorize.checked,
        wechatRevision:push ? data.wechatRevision : undefined,requestId:token})
    } finally {
      fields.disabled = false
      if (form.isConnected) revealFeedback()
      if (form.isConnected && document.activeElement === document.body)
        form.querySelector(test ? '[data-rule=preview]' : '[type=submit]').focus({preventScroll:true})
    }
  }
  const refresh = () => { if (!draft && !store.busy()) return store.run() }
  root.onclick = async e => {
    const action = e.target.closest('[data-rule]')?.dataset.rule
    if (!action || store.busy()) return
    if (action === 'refresh') return refresh()
    if (!data) return store.status('请先刷新并读取规则模板。',true)
    if (action === 'cancel') {
      if (!dirty || confirm('放弃未保存的规则修改？')) {
        const id = draft.id
        finish()
        store.status('')
        const opener = editButton(id) || create
        opener.focus()
      }
      return
    }
    if (action === 'preview') return submit(true)
    if (action === 'new') return edit()
    const rule = data.rules.find(r => r.id === e.target.closest('[data-id]')?.dataset.id)
    if (action === 'history' || action === 'all') {
      historyId = rule?.id || ''
      paint()
      const details = list.querySelector('details')
      details.open = true
      details.querySelector('summary').focus()
      return
    }
    if (!rule) return
    if (action === 'test') {
      await store.run({action,rule})
      return revealFeedback()
    }
    if (action === 'edit') return edit(rule)
    if (action === 'toggle') {
      if (!rule.enabled && rule.channel === 'wechat') {
        edit({...rule,enabled:true})
        dirty = true
        return store.status('请核对微信授权后保存。')
      }
      return store.run({action:'save',rule:{...rule,enabled:!rule.enabled}})
    }
    if (action === 'delete' && !confirm('删除这条自动化规则？保留历史，已发出的通知无法撤回。')) return
    await store.run({action,rule})
  }
  return {ready:refresh(),refresh,changed:() => dirty || store.busy(),close:store.close}
}
