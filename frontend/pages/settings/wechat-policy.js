import { radio, switchField } from '../../shared/controls.js'
import { esc, icon } from '../../shared/ui.js'

const grants = {
  drink: '饮水记录', health: '体重记录', habit: '习惯打卡', task: '待办管理',
  note: '备忘录', finance: '财务记账', calendar: '日历', focus: '专注',
  countdown: '倒数日', reminder: '设置提醒', model: '模型处理', attachment: '导入附件',
  project: '项目数量', goal: '目标数量', tag: '全局标签数量', inbox: '收集箱',
}
const modes = {
  cautious: ['谨慎', '写入前逐项核对计划。'],
  balanced: ['均衡', '可直接记录单条饮水或备忘录。'],
  convenient: ['便捷', '单条饮水、备忘录、体重、习惯、专注和无提醒的新待办可直接执行。'],
}
const states = {
  received: '已接收', processing: '处理中', waiting_input: '待补充', waiting_confirmation: '待确认',
  executing: '执行中', succeeded: '已完成', failed: '失败', partial: '部分完成',
  unknown: '结果待核对', cancelled: '已取消', expired: '已过期', forbidden: '未授权', denied: '已拒绝',
}

const time = at => new Date(at * 1000).toLocaleString('zh-CN', { hour12:false })
function records(items, pending = false) {
  return `<ul class="wechat-log">${items.map(row => `<li>
    <span>${esc(states[row.state] || '状态待核对')}${row.planId ? ' · ' + esc(row.planId.slice(-8)) : ''}</span>
    <small>${esc(time(row.at))}${pending && row.expiresAt ? ' · 有效至 ' + esc(time(row.expiresAt)) : ''}</small>
    ${row.error ? `<span class="wechat-error">${esc(row.error)}</span>` : ''}
  </li>`).join('')}</ul>`
}

export function policyMarkup({ policy:p, bound, history, pending }) {
  if (!bound) return '<p>绑定后可设置业务授权、执行模式与免打扰。新绑定默认关闭业务操作。</p>'
  if (!p || !Object.hasOwn(modes, p.mode) || !p.grants) return '<p role="alert">未读取到微信业务授权，请核对服务版本。</p>'
  const errors = (history || []).filter(row => row.error || ['failed','unknown','partial','denied','forbidden'].includes(row.state))
  return `<form id="wechat-policy" aria-label="微信业务授权" autocomplete="off">
    <div class="wechat-heading"><h3 id="wechat-access">业务授权</h3>${switchField('enabled','启用微信助手',p.enabled)}</div>
    <div class="wechat-guide"><span data-access-note></span>
      <button type="button" class="line" data-review hidden>核对并保存 ↓</button>
    </div>
    <div class="wechat-grants">${Object.entries(grants).map(([name,label]) =>
      switchField(name, label, p.grants[name] === true)).join('')}</div>
    <p>发送「查询项目」「查询目标」「查询全局标签」「查询收集箱」仅返回未归档数量，排除金额目标。发送「收集：内容」需确认后才写入收集箱。</p>
    <p>模型处理会将本地未识别的本轮指令发送给配置的服务。附件仅在便捷模式下直接导入 TXT、MD，识别 PNG、JPEG 还需模型授权。</p>
    <div class="wechat-heading"><h3 id="wechat-mode">执行模式</h3>
      <div class="pref-options" role="radiogroup" aria-labelledby="wechat-mode">
        ${Object.entries(modes).map(([key,[text]]) => radio('mode',key,text)).join('')}
      </div>
    </div>
    <p><span data-mode-note></span>财务入账、设置提醒、复合写入和模型提议的写入均需确认。</p>
    ${switchField('mask','脱敏回复与提醒，隐藏体重、账户、商户和分类，保留金额供核对',p.mask)}
    <div class="wechat-heading"><h3 id="wechat-session">会话与消息</h3>${switchField('quiet','主动提醒免打扰',p.quiet)}</div>
    <div class="wechat-fields" data-quiet>
      <label>开始时间（服务端）<input name="quietStart" type="time" required value="${esc(p.quietStart)}"></label>
      <label>结束时间（服务端）<input name="quietEnd" type="time" required value="${esc(p.quietEnd)}"></label>
    </div>
    <div class="wechat-fields">
      <label>会话有效期（分钟）<input name="sessionMinutes" type="number" min="5" max="1440" required value="${esc(p.sessionMinutes)}"></label>
      <label>消息记录保留（天）<input name="retentionDays" type="number" min="1" max="90" required value="${esc(p.retentionDays)}"></label>
    </div>
    <p>历史最多显示 100 条状态。到期计划和回执在后续业务消息到达时清理，去重摘要长期保留。保存会结束旧会话，未确认计划将失效。</p>
    <div class="chips">
      <button type="submit" class="primary" disabled>${icon('save',16)}保存授权设置</button>
      <button type="button" class="line" data-connection="end-session"${p.enabled ? '' : ' disabled'}>结束会话</button>
      <button type="button" class="danger" data-connection="revoke">撤销全部授权</button>
    </div>
    <output role="status" tabindex="-1"></output>
  </form>
  <h3 id="wechat-pending">待确认计划</h3>${pending?.length ? records(pending, true) : '<p>暂无待处理计划</p>'}
  <details data-log="errors"><summary>错误记录（${errors.length}）</summary>
    ${errors.length ? records(errors) : '<p>暂无错误记录</p>'}</details>
  <details data-log="history"><summary>执行历史（${history?.length || 0}）</summary>
    ${history?.length ? records(history) : '<p>暂无执行记录</p>'}</details>`
}

export function readPolicy(form) {
  const f = form.elements
  return {
    enabled:f.enabled.checked, mode:f.mode.value, mask:f.mask.checked, quiet:f.quiet.checked,
    quietStart:f.quietStart.value, quietEnd:f.quietEnd.value,
    sessionMinutes:f.sessionMinutes.valueAsNumber, retentionDays:f.retentionDays.valueAsNumber,
    grants:Object.fromEntries(Object.keys(grants).map(k => [k, f[k].checked])),
  }
}

// 服务允许省略未授予的权限。保存回执中新增、丢失任何授权都不能显示成功。
export function matchesPolicy(a, b) {
  return !!b?.grants && Object.keys(a).every(k => k === 'grants' || a[k] === b[k]) &&
    Object.keys(grants).every(k => a.grants[k] === (b.grants[k] ?? false)) &&
    !Object.keys(b.grants).some(k => !Object.hasOwn(grants, k) && b.grants[k])
}

export function updatePolicy(form, saved) {
  // 关闭免打扰时使用上次保存的时段，避免隐藏的空时间导致保存失败。
  if (!form.elements.quiet.checked) {
    for (const key of ['quietStart','quietEnd']) {
      if (!form.elements[key].value || !form.elements[key].validity.valid) form.elements[key].value = saved[key]
    }
  }
  const current = readPolicy(form)
  const dirty = !matchesPolicy(current, saved)
  const count = Object.values(current.grants).filter(Boolean).length
  const scope = !current.enabled ? '助手关闭，所选权限暂不生效' : count ? `已选 ${count} 项权限` : '尚未选择权限'
  form.querySelector('[data-access-note]').textContent = scope + (dirty ? ' · 未保存' : ' · 修改后需保存')
  form.querySelector('[data-review]').hidden = !dirty
  form.querySelector('[type=submit]').disabled = !dirty
  form.querySelector('[data-mode-note]').textContent = modes[current.mode][1]
  form.querySelector('[data-quiet]').hidden = !current.quiet
  form.elements.quietEnd.setCustomValidity(current.quiet && current.quietStart === current.quietEnd ? '请设置不同的开始和结束时间。' : '')
  for (const key of ['quietStart','quietEnd']) form.elements[key].disabled = !current.quiet
  return dirty
}
