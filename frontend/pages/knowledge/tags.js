import { esc } from '../../shared/ui.js'
import { button, query } from './tree.js'

const color = (value) => (/^#[0-9a-f]{6}$/i.test(value) ? value : '#12654e')
export const tagDot = (value) => `<i class="kb-tag-dot" style="background:${color(value)}"></i>`

function tagRow(t, documentMode, canMerge) {
  const name = esc(t.name)
  const main = documentMode
    ? `<button data-tag="set" aria-pressed="${t.assigned}">${t.assigned ? '✓ 已添加' : '+ 添加'} ${tagDot(t.color)}${name}</button>`
    : `<button data-tag="view" title="查看关联文档">${tagDot(t.color)}${name}</button>`
  return `<div class="kb-tag-row" data-id="${esc(t.id)}">
    ${main}<small>${t.count} 篇</small>
    ${
      documentMode
        ? ''
        : `<button data-tag="edit" aria-label="编辑标签「${name}」">编辑</button>
      <button data-tag="merge" aria-label="合并标签「${name}」" ${canMerge ? '' : 'disabled'}>合并</button>
      <button data-tag="delete" aria-label="删除标签「${name}」">删除</button>`
    }
  </div>`
}

export function tagPanel({ overlay, request, search, refresh, docId, problem }) {
  overlay.show(`<div class="kb-discovery kb-tag-panel">
    <header><h2>${docId ? '文档标签' : '管理标签'}</h2>${button('cancel', 'x', '关闭标签')}</header>
    <div class="kb-tag-query">
      <input type="search" data-tag="query" autocomplete="off" autofocus maxlength="64" placeholder="搜索或新建标签" aria-label="标签名">
      <input type="color" data-tag="color" value="#12654e" aria-label="新标签颜色">
      <button class="primary" data-tag="create" disabled>${docId ? '新建并添加' : '新建'}</button>
    </div>
    <div class="kb-tag-change" hidden></div>
    <div role="status"></div>
    <div class="kb-discovery-body"></div>
    <footer><small>${docId ? '点击标签即可添加或移除，变更自动保存' : '点击标签名称查看关联文档'}</small><button data-kb="cancel">完成</button></footer>
  </div>`)
  const panel = overlay.dialog.firstElementChild
  const find = (s) => panel.querySelector(s)
  const input = find('[data-tag=query]')
  const create = find('[data-tag=create]')
  const body = find('.kb-discovery-body')
  const status = find('[role=status]')
  const change = find('.kb-tag-change')
  let labels = [],
    action,
    current,
    busy = false,
    ready = false,
    composing = false
  const name = () => input.value.trim()
  const normalized = () => name().toLowerCase()
  const exact = () => labels.find((t) => t.name.toLowerCase() === normalized())
  function render() {
    const matches = labels.filter((t) => t.name.toLowerCase().includes(normalized()))
    if (docId) matches.sort((a, b) => Number(b.assigned) - Number(a.assigned))
    create.disabled = !ready || !name() || !!exact() || composing
    body.innerHTML =
      matches.map((t) => tagRow(t, docId, labels.length > 1)).join('') ||
      (ready ? '<small>' + (name() ? '未找到标签，可以直接新建' : '暂无标签，输入名称即可新建') + '</small>' : '')
  }
  async function load() {
    ready = false
    status.textContent = '正在读取标签…'
    create.disabled = true
    try {
      labels = await request(query('tags', { documentId: docId }))
      ready = true
      status.textContent = ''
    } catch (e) {
      if (e.message === 'PAIR') return problem(e)
      labels = []
      status.innerHTML = esc(e.message) + '<button data-tag="retry">重试</button>'
    }
    render()
  }
  function cancel(restoreFocus = false) {
    const tag = current,
      kind = action
    action = current = null
    change.replaceChildren()
    change.hidden = true
    body.hidden = false
    find('.kb-tag-query').hidden = false
    status.textContent = ''
    if (restoreFocus && tag) focusRow(tag.id, kind)
  }
  function focusRow(id, kind) {
    const row = [...body.children].find((node) => node.dataset.id === id)
    const control = row?.querySelector('[data-tag="' + kind + '"]:enabled')
    ;(control || input).focus()
  }
  function begin(kind, tag) {
    action = kind
    current = tag
    const title = esc(tag.name)
    const edit = `<input type="text" data-tag="name" maxlength="64" value="${title}" aria-label="标签新名称">
      <input type="color" data-tag="new-color" value="${color(tag.color)}" aria-label="修改标签颜色">`
    const merge = `<p>将「${title}」的全部关联转给目标标签，合并后移除原标签。此操作无法撤销。</p>
      <select data-tag="target" aria-label="目标标签">
        <option value="">选择目标标签</option>
        ${labels
          .filter((t) => t.id !== tag.id)
          .map((t) => `<option value="${esc(t.id)}">${esc(t.name)}</option>`)
          .join('')}
      </select>`
    const remove = `<p>删除「${title}」将移除所有关联（含回收站），关联文档仍会保留。此操作无法撤销。</p>`
    change.innerHTML = `${kind === 'edit' ? edit : kind === 'merge' ? merge : remove}
      <button data-tag="cancel">取消</button>
      <button data-tag="confirm" class="primary ${kind === 'delete' ? 'kb-danger' : ''}">${kind === 'edit' ? '保存' : kind === 'delete' ? '确认删除' : '确认合并'}</button>`
    change.hidden = false
    body.hidden = true
    find('.kb-tag-query').hidden = true
    status.textContent = ''
    change.querySelector('input,select,button').focus()
  }
  async function write(kind, tag) {
    let created = false
    if (busy || !ready) return
    const id = tag?.id
    const link = (tagId, enabled) => request('tags/set', { id: docId, tagId, enabled })
    busy = true
    panel.inert = true
    status.textContent = '正在保存…'
    try {
      switch (kind) {
        case 'create': {
          const result = await request('tags/save', { name: name(), color: find('[data-tag=color]').value })
          created = true
          if (docId) await link(result.id, true)
          break
        }
        case 'set':
          await link(id, !tag.assigned)
          break
        case 'delete':
          await request('tags/delete', { id })
          break
        case 'merge': {
          const targetId = find('[data-tag=target]').value
          if (!targetId) throw new Error('请先选择目标标签')
          await request('tags/merge', { id, targetId })
          break
        }
        case 'edit': {
          const value = find('[data-tag=name]').value.trim()
          if (!value) throw new Error('请填写标签名')
          await request('tags/save', { id, name: value, color: find('[data-tag=new-color]').value })
          break
        }
      }
      refresh()
      if (!panel.isConnected) return
      cancel()
      if (kind !== 'set') input.value = ''
      await load()
      if (ready && panel.isConnected) {
        status.textContent = {
          edit: '标签已保存',
          create: docId ? '已创建并添加标签' : '标签已创建',
          set: tag?.assigned ? '已移除标签' : '已添加标签',
          merge: '标签已合并',
          delete: '标签已删除，文档仍保留',
        }[kind]
      }
    } catch (e) {
      if (e.message === 'PAIR') return problem(e)
      if (created) {
        refresh()
        await load()
        if (!ready) return
      }
      status.textContent = (created ? '已创建标签，文档关联尚未确认。请核对后重试。' : '') + e.message
    } finally {
      busy = false
      panel.inert = false
      if (panel.isConnected) {
        if (!change.hidden) change.querySelector('input,select,button').focus()
        else if (kind === 'set' || kind === 'edit') focusRow(id, kind)
        else if (kind === 'create' || !ready) input.focus()
        else find('footer [data-kb=cancel]').focus()
      }
    }
  }
  input.oncompositionstart = () => {
    composing = true
  }
  input.oncompositionend = () => {
    composing = false
    render()
  }
  input.oninput = render
  panel.onkeydown = (e) => {
    if (e.key !== 'Enter' || e.isComposing || composing || e.keyCode === 229 || busy || !ready) return
    if (e.target === input && name()) {
      e.preventDefault()
      const found = exact()
      if (!found) return write('create')
      if (!docId) return search(found.id)
      if (!found.assigned) return write('set', found)
      status.textContent = '该标签已添加'
    }
    if (e.target.dataset.tag === 'name') {
      e.preventDefault()
      write(action, current)
    }
  }
  panel.onclick = (e) => {
    if (busy) return
    const control = e.target.closest('button[data-tag]')
    if (!control) return
    const tag = labels.find((t) => t.id === control.closest('[data-id]')?.dataset.id)
    const kind = control.dataset.tag
    switch (kind) {
      case 'retry':
        return load()
      case 'cancel':
        return cancel(true)
      case 'view':
        return search(tag.id)
      case 'confirm':
        return write(action, current)
      case 'create':
      case 'set':
        return write(kind, tag)
      default:
        return begin(kind, tag)
    }
  }
  load()
}
