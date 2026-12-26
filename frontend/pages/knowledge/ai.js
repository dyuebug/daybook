import { api } from '../../shared/api.js'
import { s } from '../../shared/state.js'
import { esc, icon } from '../../shared/ui.js'
import { form } from './forms.js'

const providers = { openai: 'OpenAI 兼容', ollama: 'Ollama' }
const defaults = {
  id: '', provider: 'openai', maxTokens: 1024, contextLimit: 8192, temperature: 0.7, timeoutSeconds: 90, stream: true,
}

function modelRow(m, state) {
  const chosen = state.defaultId === m.id
  return `<li data-model="${esc(m.id)}">
    <div class="kb-ai-line"><strong>${esc(m.name)}</strong>${chosen ? '<span>默认</span>' : ''}
      <small>${m.local ? '本机' : '远程'} · ${providers[m.provider]} · ${esc(m.model)}</small></div>
    <small>${esc(m.baseUrl)} · ${m.stream ? '流式' : '普通'}输出 · ${m.apiKeySet ? '已设置密钥' : '无密钥'}</small>
    <div class="kb-ai-line" role="group" aria-label="${esc(m.name)} 的模型操作">
      <button data-ai="test" class="line" ${state.enabled ? '' : 'disabled'}>测试连接</button>
      <button data-ai="cancel" class="line" hidden>取消测试</button>
      ${chosen ? '' : '<button data-ai="default">设为默认</button>'}
      <button data-ai="edit">编辑</button>
      <button data-ai="delete">删除</button>
    </div>
    <output role="status"></output>
  </li>`
}

function render(panel, state, message = '') {
  const { enabled, models, assistant } = state
  panel.innerHTML = `<section>
    <div class="kb-ai-line"><h2>知识库 AI</h2>
      <button data-ai="enable" class="line" role="switch" aria-label="启用知识库 AI"
        aria-checked="${enabled}" ${!enabled && !models.length ? 'disabled' : ''}>
        ${enabled ? '已启用 · 关闭' : '已关闭 · 启用'}</button></div>
    <p>${enabled ? '仅在你主动调用时发送输入内容。' : '添加模型并启用后，才能测试连接。'}不会自动发送知识库文档。测试只发送「OK」，远程服务可能收费。</p>
  </section>
  <output role="status">${esc(message)}</output>
  <section>
    <div class="kb-ai-line"><h2>模型配置</h2>
      <button data-ai="new" class="primary">${icon('plus', 16)}添加模型</button></div>
    ${models.length ? '<ul>' + models.map((m) => modelRow(m, state)).join('') + '</ul>' : '<p>还没有模型。可以添加本机 Ollama 或兼容 OpenAI 的服务。</p>'}
    ${assistant ? `<div class="kb-ai-line kb-ai-import">
      <div><b>日序助手的模型</b><small>${assistant.local ? '本机' : '远程'} · ${esc(assistant.model)} · ${esc(assistant.baseUrl)}</small></div>
      <button data-ai="import" class="line">复制助手配置</button></div>` : ''}
  </section>
  <small>本机表示回环地址，服务仍可能转发请求。名称含 cloud 的模型按远程处理。密钥由后端保管，Windows 使用当前账户加密，其他系统依赖数据目录权限，请妥善保护。</small>`
}

function editModel(overlay, save, m = defaults) {
  const number = (key, title, min, max, step = 1) =>
    `<label>${title}<input type="number" name="${key}" required min="${min}" max="${max}" step="${step}" value="${esc(m[key])}"></label>`
  const fields = `<div class="kb-ai-grid">
    <label>服务名称<input name="name" autofocus required maxlength="60" value="${esc(m.name)}"></label>
    <label>服务类型<select name="provider">${Object.entries(providers).map(([id, label]) =>
      `<option value="${id}" ${m.provider === id ? 'selected' : ''}>${label}</option>`).join('')}</select></label>
    </div>
    <label>API Base URL<input name="baseUrl" type="url" required maxlength="500" spellcheck="false" value="${esc(m.baseUrl)}"></label>
    <small>远程地址需使用 HTTPS。本机可用 HTTP。请勿在地址中包含密钥。</small>
    <label>模型名称<input name="model" required maxlength="120" spellcheck="false" value="${esc(m.model)}"></label>
    <label>API Key<input name="apiKey" type="password" autocomplete="new-password" maxlength="2048"
      placeholder="${m.apiKeySet ? '已设置，留空保留原密钥' : '可选'}"></label>
    ${m.apiKeySet ? '<label class="toggle"><input type="checkbox" name="clearApiKey">清除原密钥</label><small>更换服务地址或类型时，请重新输入或清除原密钥。</small>' : ''}
    <div class="kb-ai-grid">
      ${number('maxTokens', '最大输出 Token', 1, 65536)}
      ${number('contextLimit', '上下文限制', 64, 1048576)}
      ${number('temperature', 'Temperature', 0, 2, 'any')}
      ${number('timeoutSeconds', '超时（秒）', 1, 300)}
    </div>
    <small>上下文需容纳输入、最大输出和 16 个预留 Token。输入按 UTF-8 字节数估算。</small>
    <label class="toggle"><input name="stream" type="checkbox" ${m.stream ? 'checked' : ''}>流式输出</label>`
  overlay.show(form(m.id ? '编辑模型' : '添加模型', fields, '保存模型'))
  const editor = overlay.dialog.querySelector('form')
  if (!editor) return
  editor.className = 'kb-ai-form'
  editor.autocomplete = 'off'
  const { provider, baseUrl, clearApiKey, apiKey } = editor.elements
  function hint() {
    baseUrl.placeholder = provider.value === 'ollama' ? 'http://127.0.0.1:11434' : 'https://example.com/v1'
  }
  provider.onchange = hint
  hint()
  if (clearApiKey) {
    clearApiKey.onchange = () => {
      apiKey.disabled = clearApiKey.checked
      apiKey.value = ''
    }
  }
  editor.onsubmit = (event) => {
    event.preventDefault()
    event.stopPropagation()
    const model = Object.fromEntries(new FormData(editor))
    model.id = m.id
    model.stream = editor.elements.stream.checked
    model.clearApiKey = !!clearApiKey?.checked
    for (const key of ['name', 'model', 'baseUrl']) model[key] = model[key].trim()
    for (const key of ['maxTokens', 'contextLimit', 'temperature', 'timeoutSeconds']) model[key] = Number(model[key])
    const changed = m.provider !== model.provider || m.baseUrl !== model.baseUrl.replace(/\/+$/, '')
    const status = editor.querySelector('output')
    if (model.contextLimit <= model.maxTokens + 16) {
      status.textContent = '上下文限制必须大于最大输出加 16。'
      return
    }
    if (m.apiKeySet && changed && !model.apiKey?.trim() && !model.clearApiKey) {
      status.textContent = '请为新服务输入密钥或勾选清除原密钥。'
      return
    }
    save({ action: 'save', model }, editor)
  }
}

// 重新加载设置和离开页面都应终止当前测试。连接测试有独立超时，不受普通读写请求的 30 秒限制。
export function aiSettings() {
  let testing
  return async ({ root, request, overlay, signal, problem }) => {
    testing?.abort()
    testing = null
    const panel = document.createElement('div')
    panel.className = 'kb-ai'
    root.querySelector('.kb-content').replaceChildren(panel)
    if (!s.local) {
      panel.textContent = '请在服务所在电脑上管理知识库 AI。'
      return
    }
    const active = () => panel.isConnected && !signal.aborted
    panel.innerHTML = '<p role="status">正在读取模型配置…</p>'
    let state = await request('ai/settings')
    if (!active()) return
    render(panel, state)

    async function save(change, editor) {
      if (panel.inert || !active()) return
      panel.inert = true
      if (editor) editor.inert = true
      const status = (editor || panel).querySelector('output')
      delete status.dataset.error
      status.textContent = '正在保存…'
      try {
        const result = await request('ai/settings', { ...change, revision: state.revision })
        if (!active()) return
        state = result
        if (editor?.isConnected) overlay.close()
        render(panel, state, '已保存')
      } catch (e) {
        if (!active()) return
        if (e.message === 'PAIR') return problem(e)
        const output = editor?.isConnected ? status : panel.querySelector('output')
        output.dataset.error = 'true'
        output.textContent = e instanceof TypeError ? '连接失败，请刷新页面核对保存结果。' : e.message
      } finally {
        panel.inert = false
        if (editor) editor.inert = false
      }
    }

    async function test(m, row) {
      if (!state.enabled || testing) return
      if (!m.local && !confirm(`将向远程服务 ${m.baseUrl} 发送模型名称、生成参数和测试文字「OK」，使用已配置的密钥认证。不会发送文档。服务可能收费，继续测试？`)) return
      const attempt = new AbortController()
      testing = attempt
      const cancel = () => attempt.abort()
      signal.addEventListener('abort', cancel, { once: true })
      const timer = setTimeout(() => attempt.abort('timeout'), (m.timeoutSeconds + 5) * 1000)
      const output = row.querySelector('output')
      const button = row.querySelector('[data-ai=test]')
      const stop = row.querySelector('[data-ai=cancel]')
      const focused = document.activeElement === button
      for (const item of panel.querySelectorAll('button')) item.disabled = item !== stop
      button.hidden = true
      stop.hidden = false
      if (focused) stop.focus({ preventScroll: true })
      delete output.dataset.error
      output.textContent = '正在测试连接…'
      try {
        const data = { id: m.id, revision: state.revision, confirmRemote: !m.local }
        const result = await api('knowledge/ai/test', data, undefined, attempt.signal)
        if (!active() || attempt.signal.aborted) return
        const usage = result.usage
        output.textContent = '连接成功 · ' + result.text +
          (usage ? `\n用量 · 输入 ${usage.promptTokens}，输出 ${usage.completionTokens} Token` : '')
      } catch (e) {
        if (!active()) return
        if (e.message === 'PAIR') return problem(e)
        if (!attempt.signal.aborted || attempt.signal.reason === 'timeout') output.dataset.error = 'true'
        if (attempt.signal.aborted)
          output.textContent = attempt.signal.reason === 'timeout' ? '测试超时，请重试。' : '测试已取消'
        else output.textContent = e instanceof TypeError ? '测试连接中断，请重试。' : e.message
      } finally {
        clearTimeout(timer)
        signal.removeEventListener('abort', cancel)
        if (testing === attempt) testing = null
        const restore = document.activeElement === stop
        stop.hidden = true
        button.hidden = false
        for (const item of panel.querySelectorAll('button')) item.disabled = false
        if (active() && restore) button.focus({ preventScroll: true })
      }
    }

    panel.onclick = (event) => {
      const key = event.target.closest('[data-ai]')?.dataset.ai
      if (!key || panel.inert) return
      if (key === 'cancel') return testing?.abort()
      if (testing) return
      const row = event.target.closest('[data-model]')
      const model = state.models.find((m) => m.id === row?.dataset.model)
      switch (key) {
        case 'new':
        case 'edit':
          return editModel(overlay, save, model)
        case 'enable':
          return save({ action: key, enabled: !state.enabled })
        case 'import':
          if (confirm('复制日序助手当前的模型服务和密钥？复制后两处配置分别管理。')) return save({ action: key })
          break
        case 'delete': {
          const impact = state.enabled && state.defaultId === model.id ? '删除默认模型将关闭知识库 AI。' : ''
          if (confirm(`删除「${model.name}」及其知识库密钥？${impact}不会删除模型文件。`))
            return save({ action: key, id: model.id })
          break
        }
        case 'default':
          return save({ action: key, id: model.id })
        case 'test':
          return test(model, row)
      }
    }
  }
}
