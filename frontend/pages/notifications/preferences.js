import { api } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { esc } from '../../shared/ui.js'
import { listMemory, saveList } from '../../shared/preferences.js'
import { requestId } from '../tasks/drafts.js'
import { select } from '../ledger/api.js'

const kinds = {
  drink: '默认饮水容量', account: '常用账户', list: '默认清单', meeting: '会议默认时长',
  habit: '常用习惯别名', work: '工作时间', project: '常用项目简称',
}
const help = {
  drink: '快速记录饮水时预填。手动输入的容量优先。',
  account: '仅预选快速记账的账户，分类、金额和保存仍需手动确认。',
  list: '与设置中心共用。仅对当前浏览器和数据实例有效，禁用后回到收集箱。',
  meeting: '快速新增日程取消“全天”后预填结束时间，不改变日历设置。',
  habit: '已授权的微信习惯打卡优先匹配真实名称，找不到时才使用别名。别名不含数字或空格。',
  work: '快速新增定时日程时按工作起点预填，超出工作结束时间请手动填写。限同日。',
  project: '简称不含空格。在快速新增面板输入“/t #简称 事项”，预填为“[项目全称] 事项”。仅展开标题，不创建项目。',
}
const splitKey = key => key.includes(':') ? [key.split(':')[0], key.slice(key.indexOf(':') + 1)] : [key, '']
function preferenceLabel(key) {
  const [kind, alias] = splitKey(key)
  return kinds[kind] + (alias ? ' · '+alias : '')
}
const named = (choices, value) => choices?.find(item => String(item.id) === value)?.name || '目标不可用'
function describe(kind, value, data) {
  switch (kind) {
    case 'drink': return value + ' mL'
    case 'meeting': return value + ' 分钟'
    case 'habit': return named(data.habits, value) + ' #' + value
    case 'account': return '账户 #' + value + '（编辑时查看）'
    case 'list': return data.lists ? named(data.lists, value) : '清单 #' + value
    default: return value
  }
}
function editor(kind, alias, value, choices) {
  const input = (name, label, type, attrs, v) => '<label>' + label + '<input required name="' + name +
    '" type="' + type + '" ' + attrs + ' value="' + esc(v || '') + '"></label>'
  const key = 'maxlength="24"'
  switch (kind) {
    case 'drink': return input('value','容量（mL）','number','min="1" max="1000000"',value)
    case 'meeting': return input('value','时长（分钟）','number','min="1" max="1440"',value)
    case 'work': {
      const [start,end] = value.split('-')
      return input('value','开始','time','',start) + input('end','结束','time','',end)
    }
    case 'project': return input('alias','简称','text',key,alias) + input('value','项目全称','text','maxlength="60"',value)
    default: {
      const label = {habit:'习惯',account:'账户',list:'清单'}[kind]
      const options = choices.map(row => [row.id, row.name + ' #' + row.id])
      return (kind==='habit' ? input('alias','别名','text',key,alias) : '') +
        select('value',label,value,[['','请选择'], ...options],'required')
    }
  }
}

export function mountPreferences(root, instance) {
  const controller = new AbortController()
  const { signal } = controller
  const active = () => !signal.aborted && root.isConnected && instance === s.instance && s.local
  async function request(path,body) {
    const ctl = new AbortController()
    const abort = () => ctl.abort()
    signal.addEventListener('abort',abort,{once:true})
    const timer = setTimeout(abort,15000)
    try { return await api(path,body,undefined,ctl.signal,undefined,instance) }
    catch (e) { if (ctl.signal.aborted) throw Error('读取超时，请重试。'); throw e }
    finally { clearTimeout(timer); signal.removeEventListener('abort',abort) }
  }
  let data, list, listError, kind, editing, serial = 0, dirty = false, saving = false, loading = false, pending
  root.innerHTML = '<div class="personal-prefs"><h3>个人偏好</h3>' +
    '<p>只保存你确认的结构化偏好，不收集聊天记录。除默认清单外保存于本机数据库。修改后将启用该项。</p>' +
    '<form autocomplete="off" hidden><fieldset>' + select('kind','偏好类型','drink',Object.entries(kinds)) +
    '<div data-editor></div><button type="submit" class="primary">确认保存</button></fieldset><small></small></form>' +
    '<output role="status"></output><div class="pp-actions"><button class="line" data-action="retry" hidden>原请求重试</button>' +
    '<button class="line" data-action="reload">重新读取</button><button class="plain" data-action="clear" disabled>清空个人偏好</button></div>' +
    '<div data-entries></div></div>'
  const pane = root.querySelector('.personal-prefs')
  const form = pane.querySelector('form')
  const type = form.elements.kind
  const fields = form.querySelector('[data-editor]')
  const submit = form.querySelector('[type=submit]')
  const output = pane.querySelector('output')
  const entries = pane.querySelector('[data-entries]')
  const status = (message, error=false) => {
    output.textContent = message
    output.classList.toggle('pp-error',error)
  }
  function controls() {
    const blocked = loading || saving || !!pending
    form.querySelector('fieldset').disabled = blocked
    for (const b of entries.querySelectorAll('button')) b.disabled = blocked
    pane.querySelector('[data-action=clear]').disabled = blocked || !data || !entries.querySelector('[data-key]')
    pane.querySelector('[data-action=reload]').disabled = saving || loading
    pane.querySelector('[data-action=retry]').hidden = !pending || saving || loading
  }
  function render() {
    const items = {...data.items}
    if (list) items.list = list
    entries.innerHTML = Object.entries(items).map(([key,{value,enabled}]) => {
      const [k] = splitKey(key)
      return '<div class="pp-row" data-key="'+esc(key)+'"><div><strong>'+esc(preferenceLabel(key))+
        '</strong> <small>'+(enabled ? '已启用' : '已禁用')+'</small><div>'+esc(describe(k,value,data))+'</div></div>'+
        '<div class="pp-actions"><button class="line" data-action="edit">编辑</button>'+
        '<button class="line" data-action="toggle">'+(enabled ? '禁用' : '启用')+'</button>'+
        '<button class="plain" data-action="delete">删除</button></div></div>'
    }).join('') || '<p>暂无已确认的个人偏好。</p>'
    if (listError) entries.insertAdjacentHTML('beforeend','<p class="pp-error">浏览器存储不可用，无法核对默认清单。</p>')
    controls()
  }
  async function edit(key, focus=false) {
    const seq = ++serial
    const [k, alias] = splitKey(key)
    editing = alias ? key : ''
    kind = type.value = k
    dirty = false
    const item = k==='list' ? list : data.items[key]
    form.querySelector('small').textContent = help[k]
    fields.textContent = ''
    submit.disabled = true
    let choices
    try {
      if (k==='habit') choices = data.habits || []
      if (k==='account' || k==='list') {
        if (k==='list' && listError) throw Error('请允许浏览器存储后重新读取。')
        fields.textContent = '正在读取可用选项…'
        if (k==='account') {
          if (s.ledgerPrivacy) throw Error('财务隐私保护已开启，请先在账本确认展示范围。')
          choices = (await request('finance/choices')).accounts || []
        } else {
          const result = await request('tasks?limit=1')
          if (result.instance !== instance) throw Error('请核对数据实例后刷新。')
          choices = data.lists = result.lists.filter(row => !row.archivedAt)
        }
      }
      if (!active() || seq !== serial) return
      if (choices && !choices.length) throw Error('没有可用选项，请先在对应模块添加。')
      fields.innerHTML = editor(k, alias, item?.value || '', choices)
      submit.disabled = false
      if (focus) fields.querySelector('input,select')?.focus()
    } catch (e) {
      if (active() && seq === serial) fields.textContent = e.message || '读取失败，请重试。'
    }
  }
  function readList() {
    list = null
    listError = false
    try { list = listMemory(instance) } catch { listError = true }
  }
  async function load() {
    const seq = ++serial
    loading = true
    controls()
    status('正在读取…')
    try {
      const result = await request('preferences')
      if (!active() || seq !== serial) return
      if (result.instance !== instance || !Number.isSafeInteger(result.version) || !result.items)
        throw Error('偏好响应无效，请核对实例后重新读取。')
      data = result
      pending = null
      readList()
      form.hidden = false
      render()
      edit('drink')
      status('')
    } catch (e) {
      if (active() && seq === serial) status('读取失败，请重试。'+e.message,true)
    } finally {
      loading = false
      if (active()) controls()
    }
  }
  function writeList(action, value) {
    const current = listMemory(instance)
    if (current?.value !== list?.value || current?.enabled !== list?.enabled) throw Error('默认清单已更新，请重新读取。')
    if (action==='save') saveList(instance,value)
    else if (action==='toggle') saveList(instance,current.value,!current.enabled)
    else saveList(instance,null)
    readList()
  }
  async function change(action,key,value,previousKey) {
    if (!active() || saving || loading) return
    saving = true
    controls()
    status('保存中…')
    let partial = false
    try {
      if (key==='list') writeList(action,value)
      else {
        pending ??= {instance, version:data.version, action, key, value, previousKey, requestId:requestId(), confirm:true}
        const result = await request('preferences',pending)
        if (!active()) return
        const item = result.items?.[key]
        if (result.instance !== instance || result.version !== data.version+1 || !result.items ||
            (action==='save' && (!item?.enabled || item.value !== value || (pending.previousKey && result.items[pending.previousKey]))) ||
            (action==='toggle' && (!item || item.enabled === data.items[key].enabled || item.value !== data.items[key].value)) ||
            (action==='delete' && item) || (action==='clear' && Object.keys(result.items).length)) throw Error('回执无效')
        data.items = result.items
        data.version = result.version
        pending = null
        if (action==='clear') {
          try { writeList('clear') } catch { partial = true; readList() }
        }
      }
      render()
      edit('drink')
      if (action==='clear') {
        status(partial ? '本机偏好已清空，浏览器默认清单未清除，请重新核对。' : '个人偏好已清空',partial)
      } else {
        const current = key==='list' ? list : data.items[key]
        const result = action==='delete' ? '已删除' : action==='save' ? '已保存并启用' : current.enabled ? '已启用' : '已禁用'
        status('个人偏好已更新 · '+preferenceLabel(key)+' · '+result)
      }
    } catch (e) {
      if (!active()) return
      if (e.status && e.status < 500 && e.status !== 408) pending = null
      status(pending ? '写入结果未知，请原请求重试或重新读取核对。' : e.message,true)
    } finally {
      saving = false
      if (active()) controls()
    }
  }
  const discard = () => !dirty || confirm('放弃本次未保存的偏好输入？')
  type.onchange = () => {
    if (!discard()) { type.value = kind; return }
    status('')
    edit(type.value)
  }
  fields.oninput = () => { dirty = true; status('') }
  form.onsubmit = event => {
    event.preventDefault()
    if (pending || saving || submit.disabled) return
    const v = new FormData(form)
    const alias = v.get('alias')?.trim()
    if (v.has('alias') && (!alias || /\s/u.test(alias) || kind==='habit' && /\p{Nd}/u.test(alias))) {
      form.elements.alias.focus()
      return status(kind==='habit' ? '请填写不含空格或数字的习惯别名。' : '请填写不含空格的项目简称。',true)
    }
    const key = kind + (alias ? ':'+alias : '')
    const value = v.get('value').trim() + (kind==='work' ? '-'+v.get('end') : '')
    if (kind==='project' && !value) return status('请填写项目全称。',true)
    if (kind==='work' && v.get('value') >= v.get('end')) return status('结束时间必须晚于开始时间。',true)
    const previousKey = editing && editing !== key ? editing : undefined
    if (previousKey && data.items[key]) return status('已存在同名偏好，请使用其他名称。',true)
    if (v.has('alias') && !editing && data.items[key] && !confirm('已存在同名偏好，确认替换并启用？')) return
    change('save',key,value,previousKey)
  }
  pane.onclick = event => {
    const action = event.target.closest('[data-action]')?.dataset.action
    if (!action || saving || loading) return
    if (action==='retry' && pending) return change(pending.action,pending.key,pending.value)
    if (action==='reload') {
      if (discard()) load()
      return
    }
    if (pending || !discard()) return
    const key = event.target.closest('[data-key]')?.dataset.key
    if (action==='edit') { status(''); return edit(key,true) }
    if (action==='delete' && !confirm('删除这条偏好？原业务数据将保留。')) return
    if (action==='clear' && !confirm('清空本机全部个人偏好及本浏览器的默认清单？不会删除业务数据或修改其他设置。')) return
    change(action,key)
  }
  const ready = active() ? load() : status('请在本机管理个人偏好。')
  return {
    ready,
    changed: () => dirty || saving || !!pending,
    close() { controller.abort(); pane.onclick = form.onsubmit = type.onchange = fields.oninput = null },
  }
}
