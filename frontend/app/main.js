import { $, empty, esc } from '../shared/ui.js'
import { pageSize, s, selectDay } from '../shared/state.js'
import { add, monthStart } from '../shared/dates.js'
import { dialog } from '../shared/forms.js'
import { api, startSession, records } from '../shared/api.js'
import { templates } from '../pages/home/overview.js'
import { chooser, editor, saveRecord } from '../pages/records/editor.js'
import { search } from '../pages/records/list.js'
import { writer, writingSession } from '../pages/notebook/writer.js'
import { autoFetchModelChoices, saveSettings, settingsAction, tests } from '../pages/settings/channels.js'
import { closeBinding, error, modal, show, toast } from './dialog.js'
import { go, navigate, render } from './navigation.js'
import { bookAction, canLeave, changeMonth, dirty, edited, financialForm, ledgerAction, ledgerSubmit, openMoney } from '../pages/ledger/ledger.js'

let editing, writing
let modelFetchTimer

async function init(code) {
  Object.assign(s, await startSession(code))
  modal.close()
  await navigate(location.hash.slice(1))
}
async function update(path, body, msg) {
  await api(path, body)
  if (s.page === 'ledger' && path === 'save' && ['expense', 'income'].includes(body.kind)) {
    selectDay(body.date)
    s.offset = 0
    changeMonth()
  }
  if (path === 'assistant' && ['model-service', 'model-service-clear'].includes(body.action)) {
    delete s.modelServiceDraft
    s.modelChoices = []
  }
  if (path === 'settings' && body.kind) delete tests[body.kind]
  modal.close()
  if (path === 'settings') Object.assign(s, await api('info'))
  await render()
  toast(msg)
}

function rememberModelServiceDraft(event) {
  const form = event.target.form
  if (form?.id !== 'model-service') return
  s.modelServiceDraft = {
    provider: form.elements.provider.value,
    baseUrl: form.elements.baseUrl.value,
    model: form.elements.model.value,
  }
  if (['provider', 'baseUrl', 'apiKey'].includes(event.target.name)) {
    s.modelChoices = []
    $('#model-choice')?.replaceChildren(new Option('请选择模型', ''))
  }
}
document.addEventListener('input', rememberModelServiceDraft)
document.addEventListener('change', (event) => {
  const form = event.target.form
  if (form?.id === 'model-service' && event.target.id === 'model-choice') {
    form.elements.model.value = event.target.value
    rememberModelServiceDraft(event)
    return
  }
  rememberModelServiceDraft(event)
  if (form?.id !== 'model-service' || !['provider', 'baseUrl', 'apiKey'].includes(event.target.name)) return
  clearTimeout(modelFetchTimer)
  modelFetchTimer = setTimeout(() => autoFetchModelChoices(form), 350)
})

function openEditor(k, r = {}) {
  if (['expense','income'].includes(k)) return openMoney(k, r, render)
  editing = { kind: k, ...r }
  if (k === 'note') {
    show(writer(r))
    writing = writingSession($('#writer'), r, async (message) => {
      writing = null
      modal.close()
      if (message) toast(message)
      try {
        await render()
      } catch (e) {
        if (e.message === 'PAIR') throw e
        toast((message ? message + '，' : '') + '列表刷新失败，请重新加载页面')
      }
    })
    return
  }
  show(editor(k, r))
}
async function action(act) {
  if (bookAction(act)) return ledgerAction(act)
  const [cmd, arg] = act.split(':')
  const r = s.rows.find((x) => x.id === +arg)
  switch (cmd) {
    case 'retry-book':
      return render()
    case 'quick-money':
      return openMoney('', null, render)
    case 'go':
      document.body.classList.remove('open')
      return go(arg)
    case 'menu':
      document.body.classList.toggle('open')
      break
    case 'new':
      if (arg === 'choose') return show(chooser())
      return openEditor(arg, arg === 'task' ? { title: $('#quick input')?.value || '' } : {})
    case 'edit':
      return openEditor(r.kind, r)
    case 'close':
      if (!canLeave()) return
      if (writing) return writing.close()
      if (!modal.querySelector('#pairing')) modal.close()
      break
    case 'font':
      return writing.font(arg)
    case 'focus-mode':
      return writing.focus()
    case 'save-note':
      return writing.persist(false)
    case 'discard-note':
      return writing.persist(true, true)
    case 'remove':
      if (confirm(r.kind === 'habit' ? '确定删除习惯及其全部打卡历史？' : '确定删除这条记录？'))
        return update('delete', { id: r.id }, '记录已删除')
      break
    case 'mark':
      return update(
        'check',
        { id: r.id, date: s.day, done: !r.done },
        r.done ? '已撤销' : r.kind === 'habit' ? '打卡成功' : '已完成',
      )
    case 'drink':
      return update('save', { kind: 'water', title: '喝水', amount: 250, date: s.day }, '已记录 250 mL')
    case 'template':
      return update('save', { kind: 'habit', date: s.day, title: templates[+arg] }, '已添加每日习惯')
    case 'jump':
      return show(
        dialog(
          '跳转到指定日期',
          `<label>日期<input type="date" name="date" value="${s.day}" min="1900-01-01" max="9998-12-31" required></label>`,
          'jump',
          '查看',
        ),
      )
    case 'today':
      return action('day:' + s.today)
    case 'day':
      if (arg < '1900-01-01' || arg > '9998-12-31') return toast('日期超出范围')
      if (s.page === 'ledger') {
        changeMonth()
        s.offset = 0
      }
      selectDay(arg)
      return render()
    case 'ledger-chat':
      s.openChat = true
      return go('assistant')
    case 'prev':
    case 'next': {
      const n = cmd === 'prev' ? -1 : 1
      const byMonth = s.page === 'calendar' || s.page === 'ledger'
      const next = byMonth ? monthStart(add(s.month, n < 0 ? -1 : 32)) : add(s.day, n)
      return action('day:' + (s.page === 'ledger' && next === monthStart(s.today) ? s.today : next))
    }
    case 'more':
    case 'back':
      s.offset += cmd === 'more' ? pageSize : -pageSize
      window.scrollTo(0, 0)
      return render()
    case 'span':
      s.span = +arg
      return render()
    case 'chart':
      s.chart = arg
      return render()
    case 'search':
      return show(search())
    case 'alerts': {
      const rows = (await records(s.today)).filter((r) => r.remind && !r.done)
      if (modal.open) return
      show(
        dialog(
          '今日提醒',
          rows.map((r) => `<div class="row"><b>${r.time}</b>${esc(r.title)}</div>`).join('') ||
            empty('calendar', '今天没有待发送的事项') + `<p>新建待办、习惯、用药或倒数日时可以开启通知。</p>`,
        ),
      )
      break
    }
    default:
      return settingsAction(cmd, arg, update)
  }
}

async function submit(form, submitter) {
  if (financialForm(form)) return ledgerSubmit(form, submitter)
  const v = Object.fromEntries(new FormData(form))
  switch (form.id) {
    case 'writer':
      return writing.persist(true)
    case 'jump':
      modal.close()
      return action('day:' + v.date)
    case 'pairing':
      return init(v.code)
    case 'quick':
      await update('save', { title: v.title, kind: 'task', date: s.day }, '待办已添加')
      $('#quick input').focus()
      break
    case 'find':
      modal.close()
      s.q = v.q
      return go('search')
    case 'editor':
      return saveRecord(editing, v, update)
    default:
      return saveSettings(form, v, update)
  }
}

modal.addEventListener('change', (e) => {
  if (editing?.kind !== 'med' || !e.target.checked) return
  if (e.target.name === 'done') modal.querySelector('[name=remind]').checked = false
  if (e.target.name === 'remind') modal.querySelector('[name=done]').checked = false
})

async function run(button, handle) {
  if (button?.disabled) return
  if (button) button.disabled = true
  try {
    await handle()
  } catch (err) {
    error(err)
  } finally {
    if (button) button.disabled = false
  }
}
modal.addEventListener('input', edited)
modal.addEventListener('change', edited)
document.addEventListener('submit', (e) => {
  e.preventDefault()
  run(e.submitter, () => submit(e.target, e.submitter))
})
document.addEventListener('click', (e) => {
  if (!e.target.closest('.book-more')) $('.book-more[open]')?.removeAttribute('open')
  const button = e.target.closest('[data-act]')
  // 写作页自行管理保存按钮和字号上下限。
  if (button) run(button.closest('#writer') ? null : button, () => action(button.dataset.act))
})
document.addEventListener('keydown', (e) => {
  if (s.page === 'ledger' && !modal.open && !e.isComposing && e.key === 'n' && !e.ctrlKey && !e.altKey && !e.metaKey && !e.target.matches('input,select,textarea')) {
    e.preventDefault()
    run(null, () => action('quick-money'))
  }
  if (modal.open && modal.querySelector('#editor[data-trade]') && (e.ctrlKey || e.metaKey) && e.key === 'Enter') {
    e.preventDefault()
    if (!e.isComposing && !e.repeat) modal.querySelector('#editor .primary').click()
  }
  if (writing && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    if (!e.isComposing && !e.repeat) writing.persist(false).catch(error)
    return
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    if (!modal.open) show(search())
  }
  if (e.key === 'Escape') {
    document.body.classList.remove('open')
    $('.book-more[open]')?.removeAttribute('open')
  }
})
window.addEventListener('hashchange', (event) => {
  if (!canLeave()) return history.replaceState(null, '', event.oldURL)
  if (modal.open && financialForm(modal.querySelector('form'))) modal.close()
  closeBinding()
  navigate(location.hash.slice(1)).catch(error)
})
modal.addEventListener('cancel', (e) => {
  if (!canLeave()) e.preventDefault()
  if (writing) {
    e.preventDefault()
    Promise.resolve(writing.escape()).catch(error)
  }
  if (modal.querySelector('#pairing')) e.preventDefault()
})
window.addEventListener('beforeunload', (e) => {
  if (!writing?.changed() && !dirty()) return
  e.preventDefault()
  e.returnValue = true
})
async function refresh() {
  if (document.hidden || modal.open || !s.today || $('input:focus, textarea:focus, select:focus, .book input:checked, .book form[data-dirty]') || $('#quick input')?.value) return
  const info = await api('info')
  if (s.day === s.today && info.today !== s.today) selectDay(info.today)
  Object.assign(s, info)
  await render()
}
window.addEventListener('focus', () => refresh().catch(error))
setInterval(() => refresh().catch(error), 60000)
init().catch(error)
