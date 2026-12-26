import { esc, icon } from '../../shared/ui.js'
import { download } from '../../shared/api.js'
import { toast } from '../../app/dialog.js'
import { fileSize, contentPath, copy } from './viewer.js'
import { markdownFile } from './uploads.js'

const layout = `<section class="kb-manager">
 <header><h2>附件管理</h2><button data-kb="shelf">${icon('arrow-left', 16)}返回知识库</button></header>
 <div class="kb-totals"></div>
 <form role="search">
 <input type="search" aria-label="文件名" maxlength="200" placeholder="搜索文件名">
 <select aria-label="附件类型" name="type">
 <option value="">全部类型</option><option value="images">图片</option><option value="files">其他文件</option>
 <option value="unused">未引用</option><option value="eligible">可清理</option>
 ${'pdf txt md markdown doc docx xls xlsx zip jpg jpeg png gif webp'
   .split(' ')
   .map((x) => `<option value="${x}">${x.toUpperCase()}</option>`)
   .join('')}
 </select>
 <select aria-label="排序方式" name="sort"><option value="">最新上传</option><option value="oldest">最早上传</option><option value="largest">从大到小</option><option value="smallest">从小到大</option></select>
 <button class="primary">搜索</button></form>
 <div class="kb-result" aria-live="polite"></div></section>`

function row(a) {
  const state = a.pending
    ? '删除待重试'
    : !a.orphan
      ? '有引用'
      : a.eligible
        ? '可清理'
        : '保护至 ' + new Date(a.until).toLocaleString('zh-CN')
  return `<li data-id="${a.id}">
 <label><input type="checkbox" aria-label="选择 ${esc(a.name)}" ${a.eligible ? '' : 'disabled'}></label>
 <div><bdi>${esc(a.name)}</bdi><small>${a.ext.toUpperCase()} · ${fileSize(a.size)} · ${new Date(a.createdAt).toLocaleString('zh-CN')}</small><small>${state}</small></div>
 <nav aria-label="${esc(a.name)} 的操作">${a.orphan ? '' : '<button data-manage="refs">查看引用</button>'}
 ${a.pending ? '' : '<button data-manage="download">下载</button><button data-manage="copy">复制引用</button>'}
 ${a.eligible ? '<button data-manage="delete">' + (a.pending ? '重试删除' : '删除') + '</button>' : ''}</nav></li>`
}

export function attachmentManager(root, request, overlay, signal, problem, filter) {
  const content = root.querySelector('.kb-content')
  content.innerHTML = layout
  const find = (selector) => content.querySelector(selector)
  const form = find('form'),
    result = find('.kb-result'),
    totals = find('.kb-totals')
  if (filter === 'unused') form.elements.type.value = 'unused'
  let offset = 0,
    seq = 0,
    files = [],
    busy = false
  function selection() {
    return files.filter((a) => find('[data-id="' + a.id + '"] input')?.checked)
  }
  function update() {
    const n = selection().length
    const remove = find('[data-manage=batch]')
    remove.disabled = !n
    remove.textContent = '删除所选（' + n + '）'
    const all = find('[data-all]')
    all.checked = !!n && n === files.filter((a) => a.eligible).length
    all.indeterminate = !!n && !all.checked
  }
  async function refresh() {
    const id = ++seq
    const params = new URLSearchParams({
      q: find('input[type=search]').value,
      type: form.elements.type.value,
      sort: form.elements.sort.value,
      offset,
    })
    result.textContent = '正在读取附件…'
    try {
      const data = await request('attachments?' + params)
      if (signal.aborted || id !== seq) return
      if (offset && offset >= data.count) {
        offset = 0
        return refresh()
      }
      files = data.items
      totals.innerHTML = [
        ['全部附件', data.total],
        ['占用空间', fileSize(data.bytes)],
        ['图片', data.images],
        ['其他文件', data.total - data.images],
        ['未引用', data.unused],
      ]
        .map(([label, n]) => `<div>${label}<strong>${n}</strong></div>`)
        .join('')
      const narrowed = !!(params.get('q') || params.get('type'))
      result.innerHTML = `<p>上传或解除引用后保护 7 天。回收站和历史版本中的引用也会保留。</p>
   <div ${files.length ? '' : 'hidden'}><label><input type="checkbox" data-all ${files.some((a) => a.eligible) ? '' : 'disabled'}>全选本页可清理项</label>
   <button data-manage="batch"></button></div>
   <ul>${files.map(row).join('')}</ul>
   ${files.length ? '' : '<p class="kb-status">' + (narrowed ? '暂无符合条件的附件 <button data-manage="reset">清除筛选</button>' : '还没有附件。编辑文档或快速笔记时可插入图片和文件。') + '</p>'}
   <footer ${files.length ? '' : 'hidden'}><button data-manage="prev" ${offset ? '' : 'disabled'}>上一页</button>
   共 ${data.count} 项 · 第 ${offset / 20 + 1} 页<button data-manage="next" ${offset + files.length >= data.count ? 'disabled' : ''}>下一页</button></footer>`
      update()
    } catch (e) {
      if (signal.aborted || id !== seq) return
      result.innerHTML = '附件读取失败 <button data-manage="retry">重试</button>'
      problem(e)
    }
  }
  function confirmRemoval(items) {
    if (!items.length || busy) return
    const size = fileSize(items.reduce((sum, item) => sum + item.size, 0))
    overlay.show(`<section class="kb-file-dialog"><h3>永久删除 ${items.length} 个附件（${size}）？</h3>
   <p>删除后无法恢复。请先确认其他设备和浏览器没有尚未提交的离线草稿。</p>
   <ol>${items.map((a) => `<li>${esc(a.name)} · ${fileSize(a.size)}<small>${esc(a.path)}</small></li>`).join('')}</ol>
   <button data-kb="cancel">取消</button><button class="primary kb-danger" data-confirm>确认永久删除</button></section>`)
    const button = overlay.dialog.querySelector('[data-confirm]')
    button.onclick = async () => {
      if (busy) return
      busy = button.disabled = true
      try {
        await request('attachments/delete', { ids: items.map((a) => a.id), confirm: true })
        if (!signal.aborted) toast('已删除 ' + items.length + ' 个附件')
      } catch (e) {
        problem(e)
      } finally {
        busy = false
        if (!signal.aborted) {
          if (button.isConnected) overlay.close()
          refresh()
        }
      }
    }
  }
  async function refs(a) {
    overlay.show('<section class="kb-file-dialog">正在查找引用…</section>')
    const box = overlay.dialog.firstElementChild
    try {
      const rows = await request('attachments/refs?id=' + a.id)
      if (!box.isConnected) return
      box.innerHTML = `<h3>${esc(a.name)}</h3><p>共 ${rows.length} 处引用</p><ol>${rows
        .map(
          (r) => `<li>
    <bdi>${esc(r.book)} / ${esc(r.title)}</bdi><small>${r.template ? '模板' : r.revision ? '历史版本 ' + r.revision : '当前正文'} · 第 ${r.lines.join('、')} 行</small>
    ${r.deleted ? '已删除，保留引用' : '<button data-open="' + (r.template ? 'templates' : r.note ? 'notes' : esc(r.bookId)) + '/' + esc(r.id) + '">' + (r.template ? '打开模板' : r.note ? '打开笔记' : '打开文档') + '</button>'}</li>`,
        )
        .join('')}</ol><button data-kb="cancel">关闭</button>`
      box.onclick = (e) => {
        const path = e.target.dataset.open
        if (path) overlay.close(true, () => (location.hash = '#knowledge/' + path))
      }
    } catch (e) {
      if (box.isConnected) {
        box.innerHTML = '读取失败 <button data-kb="cancel">关闭</button>'
        problem(e)
      }
    }
  }
  form.onsubmit = (e) => {
    e.preventDefault()
    offset = 0
    refresh()
  }
  form.onchange = (e) => {
    if (e.target.tagName === 'SELECT') {
      offset = 0
      refresh()
    }
  }
  result.onchange = (e) => {
    if (e.target.hasAttribute('data-all'))
      for (const input of result.querySelectorAll('li input:enabled')) input.checked = e.target.checked
    update()
  }
  result.onclick = (e) => {
    const button = e.target.closest('[data-manage]')
    if (!button || busy) return
    const a = files.find((x) => x.id === button.closest('li')?.dataset.id)
    switch (button.dataset.manage) {
      case 'reset':
        form.reset()
        offset = 0
        form.querySelector('input').focus()
        break
      case 'prev':
        offset -= 20
        break
      case 'next':
        offset += 20
        break
      case 'delete':
        return confirmRemoval([a])
      case 'batch':
        return confirmRemoval(selection())
      case 'refs':
        return refs(a)
      case 'copy':
        return copy(markdownFile(a))
      case 'download':
        return download(contentPath(a.id), a.name, signal).catch(problem)
    }
    refresh()
  }
  return { refresh }
}
