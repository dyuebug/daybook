import { esc, icon } from '../../shared/ui.js'
import { actions, presets, tagCandidates } from './ai-writing.js'
import { compareLines } from './history.js'

const button = (key, label, extra = '') => `<button type="button" data-ai="${key}" ${extra}>${label}</button>`

export function writerLayout(selected) {
  return `<div class="kb-writer" role="region" aria-label="AI 文档助手">
    <div class="kb-writer-head">${icon('brain', 21)}<h2>AI 文档助手</h2>
      ${button('close', icon('x'), 'aria-label="关闭文档助手"')}</div>
    <div class="kb-writer-scroll">
      <details data-ai="summary" hidden><summary></summary><pre></pre></details>
      <div data-ai="disabled" hidden>知识库 AI 尚未启用。${button('settings', '前往 AI 设置', 'class="line"')}</div>
      <fieldset data-ai="controls" disabled>
        <div class="kb-writer-row">
          <label>使用模型<select data-ai="model"></select></label>
          <label>发送范围<select data-ai="scope"><option value="full">全文（正文）</option>
            <option value="selection" ${selected ? 'selected' : 'disabled'}>选区</option></select></label>
          <label>操作<select data-ai="action">${actions.map(a => `<option value="${a.id}">${esc(a.label)}</option>`).join('')}</select></label>
        </div>
        <details class="kb-writer-preview"><summary data-ai="target"></summary><pre data-ai="prompt"></pre></details>
        <label data-ai="hint">补充要求<textarea data-ai="instruction" rows="2" maxlength="16384" placeholder="可选，例如保留术语、翻译为英语"></textarea></label>
        <details data-ai="library"><summary>常用指令 · 系统预设与我的模板</summary>
          <div class="kb-writer-row">
            <label>使用模板<select data-ai="template"></select></label>
            <label>模板名称<input data-ai="template-name" maxlength="80" placeholder="输入自定义名称"></label>
          </div>
          <div class="kb-writer-actions">
            ${button('save-template', '保存为模板', 'class="line"')}
            ${button('delete-template', '删除模板', 'hidden')}
            <small>保存上方指令，不含正文</small>
          </div>
        </details>
      </fieldset>
      <div class="kb-writer-actions">
        ${button('generate', '开始生成', 'class="primary" disabled')}
        ${button('stop', '停止生成', 'class="line" hidden')}
        <small data-ai="budget"></small>
      </div>
      <div data-ai="notice" role="status">正在读取模型与文档信息…</div>
      <div data-ai="output" hidden>
        <div class="kb-writer-actions"><strong>生成结果</strong><small data-ai="origin"></small>
          ${button('diff', '对比原文', 'aria-pressed="false" hidden')}</div>
        <pre data-ai="result" tabindex="0"></pre>
        <div data-ai="changes" class="kb-history-content" hidden></div>
        <div data-ai="review" hidden>
          <div data-ai="suggestions" hidden>
            <div data-ai="candidates"></div>
            <div class="kb-writer-actions">${button('all-tags', '全选')}${button('accept-tags', '确认添加标签', 'class="primary"')}</div>
          </div>
          <div class="kb-writer-actions">
            ${button('save-summary', '保存独立摘要', 'class="primary" hidden')}
            ${button('use-title', '用作标题', 'class="primary" hidden')}
            ${button('replace', '替换选区', 'class="line"')}${button('below', '插入选区下方')}
            ${button('insert', '插入光标处')}${button('append', '追加到末尾')}
            ${button('new', '创建为新文档')}${button('copy', '复制')}${button('discard', '放弃结果')}
          </div>
        </div>
      </div>
    </div>
  </div>`
}

export function showSummary(find, summary, doc, dirty) {
  const box = find('summary')
  box.hidden = !summary
  if (!summary) return
  const stale = dirty || summary.revision !== doc.revision
  box.querySelector('summary').textContent = [
    stale ? '文档摘要 · 可能已过期' : '文档摘要', '版本 ' + summary.revision,
    summary.model, new Date(summary.generatedAt).toLocaleString('zh-CN'),
  ].join(' · ')
  box.querySelector('pre').textContent = summary.content
}

export function toggleDiff(find, original, result) {
  const box = find('changes')
  box.hidden = !box.hidden
  find('result').hidden = !box.hidden
  find('diff').setAttribute('aria-pressed', String(!box.hidden))
  if (box.hidden) return
  const { chunks, grouped } = compareLines(original, result)
  box.textContent = chunks.length ? (grouped ? '按段对比  ' : '') + '− 原文　+ 生成结果' : '与原文一致'
  for (const chunk of chunks) {
    const row = document.createElement('div')
    row.className = 'kb-history-' + chunk.kind
    row.textContent = chunk.text
    box.append(row)
  }
}

export function showCandidates(find, text, tags) {
  const names = tagCandidates(text, tags.map(t => t.name))
  find('candidates').replaceChildren()
  for (const name of names) {
    const row = document.createElement('div')
    const existing = tags.find(t => t.name === name)
    row.innerHTML = `<input type="checkbox" aria-label="选择标签"><input maxlength="64" aria-label="编辑标签名称"><small></small>`
    const [check, field, status] = row.children
    check.setAttribute('aria-label', '选择 ' + name)
    field.value = name
    status.textContent = existing?.assigned ? '已添加' : existing ? '已有' : '新标签'
    field.oninput = () => { status.textContent = '已编辑' }
    find('candidates').append(row)
  }
  if (!names.length) find('candidates').textContent = '未识别到可用标签，请重新生成。'
  find('suggestions').hidden = false
  find('accept-tags').disabled = find('all-tags').disabled = !names.length
}

export function templatesPanel(find, initial, request, update) {
  let templates = initial || []
  const select = find('template')
  const name = find('template-name')
  const instruction = find('instruction')
  function render(id = '') {
    const options = (items, group) => items.map((item, i) =>
      `<option value="${group}${esc(item.id || i)}">${esc(item.name)}</option>`).join('')
    select.innerHTML = `<option value="">新建自定义模板</option>
      <optgroup label="系统预设">${options(presets, 'preset-')}</optgroup>
      <optgroup label="我的模板">${options(templates, 'mine-')}</optgroup>`
    if (id) select.value = 'mine-' + id
    choose()
  }
  const current = () => templates.find(t => 'mine-' + t.id === select.value)
  function choose() {
    const mine = current()
    const preset = presets.find((_, i) => 'preset-' + i === select.value)
    const item = mine || preset
    name.value = mine?.name || ''
    find('delete-template').hidden = !mine
    find('save-template').textContent = mine ? '更新模板' : '保存为模板'
    if (item) {
      find('action').value = 'custom'
      instruction.value = item.content
    }
    update()
  }
  select.onchange = choose
  render()
  return async function write(remove) {
    const id = current()?.id
    if (remove && (!id || !confirm('确认删除这个自定义模板？'))) return
    const content = instruction.value.trim()
    if (!remove && (!name.value.trim() || !content)) throw new Error('请填写模板名称和上方指令')
    if (!remove && new TextEncoder().encode(content).length > 16384) throw new Error('模板指令不能超过 16 KiB')
    const result = await request('ai/template', remove ? { id, remove } : { id, name: name.value.trim(), content })
    templates = templates.filter(t => t.id !== id)
    if (!remove) templates.push(result)
    render(remove ? '' : result.id)
    return remove ? '模板已删除' : '模板已保存'
  }
}
