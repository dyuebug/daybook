import { s } from '../../shared/state.js'
import { api } from '../../shared/api.js'
import { esc, icon } from '../../shared/ui.js'

const endpoint = 'assistant/models'
const ollama = 'http://127.0.0.1:11434'
const defaults = {
  id: '', provider: 'ollama', baseUrl: ollama, maxTokens: 1200, contextLimit: 32768,
  timeoutSeconds: 85, temperature: null, stream: false,
}
const button = (action, text, kind = 'line') =>
  `<button type="button" class="${kind}" data-am="${action}">${text}</button>`

function modelRow(m, selected) {
  const protocol = m.provider === 'ollama' ? 'Ollama' : 'OpenAI 兼容'
  return `<div class="am-model" data-id="${esc(m.id)}">
    <div class="am-line">
      <div class="am-info">
        <div class="am-line"><strong>${esc(m.name)}</strong>
          ${selected ? '<span class="am-tag">默认</span>' : ''}
          <span class="am-location" data-remote="${!m.local}">${m.local ? '本机' : '远程'}</span>
        </div>
        ${m.name === m.model ? '' : `<div class="am-id">${esc(m.model)}</div>`}
        <small>${protocol} · ${esc(m.baseUrl)} · ${m.stream ? '流式' : '普通'}输出${m.provider === 'openai' ? (m.apiKeySet ? ' · 已设置密钥' : ' · 无密钥') : ''}</small>
      </div>
      <div class="am-line am-controls">
        ${selected ? '' : button('default', '设为默认', 'soft')}
        ${button('test', '测试连接')}${button('edit', icon('square-pen', 15) + '编辑')}
        ${button('delete', '删除', 'danger')}
      </div>
    </div>
    <output role="status"></output>
  </div>`
}

function formMarkup(m, first) {
  const number = (key, title, min, max, optional = false) =>
    `<label>${title}<input type="number" name="${key}" min="${min}" max="${max}" value="${esc(m[key])}"
      ${optional ? 'step="any" placeholder="模型默认"' : 'required'}></label>`
  return `<form id="model-service" autocomplete="off">
    <div class="am-line"><strong>${m.id ? '编辑模型' : '添加模型'}</strong>
      <small>${first ? '保存首个模型后将自动启用。' : '可先测试当前参数，再保存更改。'}</small></div>
    <div class="am-grid">
      <label>服务名称<input name="name" required maxlength="60" value="${esc(m.name)}" placeholder="如：日程助手"></label>
      <label>服务类型<select name="provider"><option value="ollama">Ollama</option>
        <option value="openai" ${m.provider === 'openai' ? 'selected' : ''}>OpenAI 兼容接口</option></select></label>
      <label>服务地址<input name="baseUrl" type="url" spellcheck="false" maxlength="500" required
        value="${esc(m.baseUrl)}" placeholder="https://example.com/v1">
        <small>远程服务仅支持 HTTPS。请勿在地址中包含密钥。</small></label>
      <div class="am-key" ${m.provider === 'ollama' && !m.apiKeySet ? 'hidden' : ''}>
        <label ${m.provider === 'ollama' ? 'hidden' : ''}>API Key<input name="apiKey" type="password" maxlength="2048" autocomplete="new-password"
          placeholder="${m.apiKeySet ? '已设置，留空保留' : '可选'}"></label>
        ${m.apiKeySet ? '<label class="toggle"><input name="clearApiKey" type="checkbox">清除原密钥</label>' : ''}
      </div>
      <div class="am-picker am-wide">
        <label>模型名称<input name="model" required maxlength="120" spellcheck="false" value="${esc(m.model)}" placeholder="输入模型 ID"></label>
        <label hidden>可用模型<select id="model-choice"></select></label>
        ${button('list', icon('refresh-cw', 15) + '获取模型列表')}
      </div>
    </div>
    <details>
      <summary>高级参数</summary>
      <div class="am-grid">
        ${number('maxTokens', '最大输出 Token', 1, 65536)}${number('contextLimit', '上下文限制', 64, 1048576)}
        ${number('temperature', 'Temperature', 0, 2, true)}${number('timeoutSeconds', '超时（秒）', 1, 90)}
        <label class="toggle am-wide"><input type="checkbox" name="stream" ${m.stream ? 'checked' : ''}>流式接收模型响应</label>
      </div>
    </details>
    <div class="am-line am-actions">
      <button class="primary" type="submit">保存模型服务</button>
      ${button('test', '测试连接')}${button('close', '取消', 'plain')}
    </div>
    <output role="status"></output>
  </form>`
}

function readForm(form, selected, action) {
  const fields = form.elements
  if (!fields.baseUrl.reportValidity()) return
  if (action !== 'list' && !form.reportValidity()) return
  const model = {
    id: selected.id, provider: fields.provider.value, name: fields.name.value.trim(),
    model: fields.model.value.trim(), baseUrl: fields.baseUrl.value.trim().replace(/\/+$/, ''),
    maxTokens: Number(fields.maxTokens.value), contextLimit: Number(fields.contextLimit.value),
    temperature: fields.temperature.value === '' ? null : Number(fields.temperature.value),
    timeoutSeconds: Number(fields.timeoutSeconds.value), stream: fields.stream.checked,
    apiKey: fields.provider.value === 'openai' ? fields.apiKey.value.trim() : '',
    clearApiKey: !!fields.clearApiKey?.checked,
  }
  const changed = model.provider !== selected.provider || model.baseUrl !== selected.baseUrl?.replace(/\/+$/, '')
  if (selected.apiKeySet && changed && !model.apiKey && !model.clearApiKey)
    throw new Error('更换地址或服务类型时，请重新输入密钥或勾选清除原密钥。')
  if (action !== 'list' && model.maxTokens + 16 >= model.contextLimit) {
    form.querySelector('details').open = true
    throw new Error('上下文限制必须大于最大输出加 16。')
  }
  return model
}

function confirmTarget(action, m) {
  const host = new URL(m.baseUrl).hostname
  const loopback = host === 'localhost' || host === '[::1]' || /^127(\.\d+){3}$/.test(host)
  if (m.local ?? (loopback && !/cloud/i.test(m.model))) return false
  const description = {
    list: '将请求可用模型列表，使用配置的密钥认证。不会发送个人记录。',
    test: '将发送测试文字「OK」、模型名称和参数，使用配置的密钥认证。不会发送个人记录。可能产生费用。',
    save: '保存后，作为启用的默认模型时，助手可能发送对话、任务、学习资料、图片和记账相关内容。',
    default: '设为默认后，启用的助手可能发送对话、任务、学习资料、图片和记账相关内容。',
    enable: '启用后，助手可能发送对话、任务、学习资料、图片和记账相关内容。',
  }
  return confirm(`远程服务 ${m.baseUrl}\n${description[action]}\n是否继续？`) ? true : null
}

function report(out, text, failed = false) {
  out.classList.toggle('am-failed', failed)
  out.textContent = text
}

function lastFailure(issue) {
  const operation = {
    get: '读取', save: '保存', default: '切换默认模型', enable: '启停',
    list: '获取模型列表', test: '连接测试', delete: '删除',
  }[issue?.operation]
  if (!operation || !issue.at) return '暂无记录'
  const when = new Date(issue.at * 1000).toLocaleString('zh-CN')
  return esc(when + ' · ' + operation + ' · HTTP ' + issue.status)
}

function bindForm(form) {
  const { provider, baseUrl, apiKey, clearApiKey, model } = form.elements
  const choice = form.querySelector('#model-choice')
  const keyBox = form.querySelector('.am-key')
  const resetList = () => {
    choice.replaceChildren()
    choice.parentElement.hidden = true
  }
  provider.onchange = () => {
    const local = provider.value === 'ollama'
    keyBox.hidden = local && !clearApiKey
    apiKey.parentElement.hidden = local
    apiKey.value = ''
    if (local && !baseUrl.value) baseUrl.value = ollama
    if (!local && baseUrl.value === ollama) baseUrl.value = ''
    resetList()
  }
  if (clearApiKey) {
    clearApiKey.onchange = () => {
      apiKey.value = ''
      apiKey.disabled = clearApiKey.checked
      resetList()
    }
  }
  choice.onchange = () => {
    if (choice.value) model.value = choice.value
  }
  form.oninput = (event) => {
    report(form.querySelector('output'), '')
    if (event.target === baseUrl) apiKey.value = ''
    if ([baseUrl, apiKey].includes(event.target)) resetList()
    if (event.target === model) choice.value = model.value
  }
  form.addEventListener('invalid', (event) => {
    const details = event.target.closest('details')
    if (details) details.open = true
  }, true)
}

function showChoices(form, names) {
  const choice = form.querySelector('#model-choice')
  choice.replaceChildren(new Option('请选择模型', ''))
  for (const name of names) choice.add(new Option(name, name))
  choice.value = names.includes(form.elements.model.value) ? form.elements.model.value : ''
  choice.parentElement.hidden = false
}

// 只接受和提交动作一致的最新配置，避免异常响应清空编辑中的参数。
function matchesSettings(result, data, previous) {
  if (!Array.isArray(result?.models) || !Number.isSafeInteger(result.revision) ||
    typeof result.enabled !== 'boolean' || typeof result.defaultId !== 'string') return false
  const ids = new Set(result.models.map(m => m?.id))
  if (ids.size !== result.models.length || result.models.some(m => !m?.id || !m.name || !m.model || !m.baseUrl)) return false
  if (ids.size ? !ids.has(result.defaultId) : result.defaultId || result.enabled) return false
  if (!data) return true
  if (result.revision !== data.revision + 1) return false
  const old = previous.models
  if (data.action === 'enable') return result.enabled === data.enabled && result.defaultId === previous.defaultId
  if (data.action === 'default') return result.defaultId === data.id
  if (data.action === 'delete') return !ids.has(data.id) && ids.size === old.length - 1
  const edit = data.model
  const saved = result.models.find(m => edit.id ? m.id === edit.id : !old.some(p => p.id === m.id))
  if (!saved || ids.size !== old.length + (edit.id ? 0 : 1)) return false
  const hadKey = old.find(m => m.id === edit.id)?.apiKeySet
  if (saved.apiKeySet !== !!(edit.apiKey || (hadKey && !edit.clearApiKey))) return false
  return ['name', 'model', 'provider', 'baseUrl', 'maxTokens', 'contextLimit', 'temperature', 'timeoutSeconds', 'stream']
    .every(key => saved[key] === edit[key])
}

// 表单和请求只存在于本次页面生命周期内。测试、列表读取均由用户发起。
export function mountModels(panel) {
  const instance = s.instance
  let state, editing, active
  const dispose = new AbortController()

  function render(message = '') {
    const { enabled, models, defaultId } = state
    const chosen = models.find((m) => m.id === defaultId)
    panel.innerHTML = `<div class="am-line am-title">
      <h2>Agent 助手模型服务</h2>
      ${chosen ? `<button type="button" data-am="enable" role="switch" aria-label="启用助手模型服务" aria-checked="${enabled}">
        <span></span>${enabled ? '已启用' : '已关闭'}</button>` : ''}
      ${button('new', icon('plus', 16) + '添加模型', 'primary')}
    </div>
    <p>日程与学习问答、图片识别及记账辅助共用默认模型。图片识别需模型支持视觉输入。
      启用后，相关对话、记录和资料可能发送至所选服务。密钥保存在本机，不会回显。</p>
    <small class="am-history">本次服务启动以来，模型设置最近错误 · ${lastFailure(state.lastError)}</small>
    <output role="status">${esc(message)}</output>
    <div class="am-list">${chosen ? modelRow(chosen, true) : '<small>还没有模型，保存首个模型后将自动启用。</small>'}
      ${models.filter((m) => m.id !== defaultId).map((m) => modelRow(m, false)).join('')}</div>`
    editing = null
  }

  function edit(m = defaults) {
    editing = m
    const row = [...panel.querySelectorAll('.am-model')].find((item) => item.dataset.id === m.id)
    const anchor = row || panel.querySelector('.am-list')
    anchor.insertAdjacentHTML(row ? 'afterend' : 'beforebegin', formMarkup(m, !state.models.length))
    const form = panel.querySelector('form')
    bindForm(form)
    for (const item of panel.querySelectorAll('.am-title button, .am-model')) item.inert = true
    if (state.models.length) {
      form.elements.name.focus({ preventScroll: true })
      form.scrollIntoView({ block: 'nearest' })
    }
  }

  async function request(action, data, box) {
    const controller = new AbortController()
    active = controller
    const out = box.querySelector('output')
    const check = action === 'test' || action === 'list'
    const trigger = check && box.querySelector(`[data-am="${action}"]`)
    const timer = setTimeout(() => controller.abort('timeout'), action === 'test' ? 95000 : 30000)
    panel.setAttribute('aria-busy', 'true')
    const controls = [...panel.querySelectorAll('button:not(:disabled), input:not(:disabled), select:not(:disabled)')]
    for (const control of controls) control.disabled = true
    panel.querySelector('[data-am=reload]')?.remove()
    const progress = { load: '正在加载模型…', list: '正在获取模型列表…', test: '正在测试连接…' }
    report(out, progress[action] || '正在保存…')
    if (check) {
      trigger.hidden = true
      trigger.insertAdjacentHTML('afterend', button('cancel', action === 'test' ? '取消测试' : '取消获取'))
    }
    try {
      const result = await api(endpoint, data, undefined, controller.signal)
      if (dispose.signal.aborted || !panel.isConnected || active !== controller) return
      if (action === 'list') {
        if (!Array.isArray(result?.models) || result.models.some(name => typeof name !== 'string'))
          throw new Error('模型列表回执不完整，请检查服务。')
        showChoices(box, result.models)
        report(out, `已获取 ${result.models.length} 个模型，请选择或手动输入。`)
      } else if (action === 'test') {
        if (typeof result?.text !== 'string' || !result.text.trim())
          throw new Error('模型测试未返回文字，请检查服务。')
        const usage = result.usage
        report(out, '连接成功 · ' + result.text + (usage ? `\n用量 · 输入 ${usage.promptTokens}，输出 ${usage.completionTokens} Token` : ''))
      } else {
        if (!instance || s.instance !== instance || result?.instance !== instance || !matchesSettings(result, data, state))
          throw new Error('模型配置回执不完整，请重新加载。')
        state = result
        render(action === 'load' ? '' : '已保存')
        if (action === 'load' && !state.models.length) edit()
      }
    } catch (err) {
      if (dispose.signal.aborted || !panel.isConnected || active !== controller) return
      const unknown = data && !check && (!err.status || err.status >= 500)
      if (unknown) {
        report(out, '未确认保存结果。请保留当前输入，先重新加载核对配置，再决定是否重试。', true)
      } else if (controller.signal.aborted) {
        const message = controller.signal.reason === 'timeout' ? '请求超时，请重试。' : action === 'list' ? '已取消获取' : '已取消测试'
        report(out, message, true)
      } else {
        report(out, err instanceof TypeError ? '连接失败，请检查服务后重试。' : err.message, true)
      }
      if (action === 'load' || err.status === 409 || unknown) out.insertAdjacentHTML('afterend', button('reload', '重新加载'))
    } finally {
      clearTimeout(timer)
      if (active === controller) {
        active = null
        panel.removeAttribute('aria-busy')
        panel.querySelector('[data-am=cancel]')?.remove()
        for (const control of controls) control.disabled = false
        if (trigger) trigger.hidden = false
        if (action === 'list' && !box.querySelector('#model-choice').parentElement.hidden)
          box.querySelector('#model-choice').focus()
        else if (out.isConnected && action !== 'load') out.scrollIntoView({ block: 'nearest' })
      }
    }
  }

  function run(action, box) {
    const form = box.matches('form')
    const m = form ? readForm(box, editing, action) : state.models.find((m) => m.id === (box.dataset.id || state.defaultId))
    if (!m) return
    const data = { instance, revision: state.revision, action }
    if (form) data.model = m
    else if (action === 'enable') data.enabled = !state.enabled
    else data.id = m.id
    if (action === 'delete') {
      const impact = m.id === state.defaultId && state.enabled ? '删除默认模型将关闭助手模型服务。' : ''
      if (!confirm(`删除「${m.name}」及其密钥？${impact}`)) return
    } else if (data.enabled !== false) {
      data.confirmRemote = confirmTarget(action, m)
      if (data.confirmRemote === null) return
    }
    return request(action, data, box)
  }

  function load() {
    panel.innerHTML = '<h2>Agent 助手模型服务</h2><output role="status"></output>'
    request('load', undefined, panel)
  }

  function changed() {
    const form = panel.querySelector('#model-service')
    if (!form) return false
    return [...form.querySelectorAll('input, select[name=provider]')].some(field => {
      if (field.type === 'checkbox') return field.checked !== field.defaultChecked
      if (field.tagName === 'SELECT') return field.value !== (field.querySelector('[selected]') || field.options[0]).value
      return field.value !== field.defaultValue
    })
  }

  function handle(action, element) {
    if (action === 'cancel') return active?.abort()
    if (active) return
    if (action === 'reload') {
      if (changed() && !confirm('重新加载会放弃尚未保存的模型参数，确定继续？')) return
      return load()
    }
    if (action === 'new') return edit()
    if (action === 'close') return render()
    const box = element.closest('form, .am-model') || panel
    if (action === 'edit') return edit(state.models.find((m) => m.id === box.dataset.id))
    try {
      run(action, box)
    } catch (error) {
      const out = box.querySelector('output')
      report(out, error.message, true)
      out.scrollIntoView({ block: 'nearest' })
    }
  }

  panel.onclick = (event) => {
    const trigger = event.target.closest('[data-am]')
    if (trigger) handle(trigger.dataset.am, trigger)
  }
  panel.onsubmit = (event) => {
    event.preventDefault()
    event.stopPropagation()
    handle('save', event.target)
  }
  function clear() {
    active?.abort()
    const key = panel.querySelector('[name=apiKey]')
    if (key) key.value = ''
  }
  window.addEventListener('pagehide', clear, { signal: dispose.signal })
  load()
  return {
    panel,
    changed,
    editing: () => !!(editing || active),
    close() {
      dispose.abort()
      clear()
      panel.onclick = panel.onsubmit = null
    },
  }
}
