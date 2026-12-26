import { esc, icon } from '../../shared/ui.js'
import { query } from './tree.js'
import { fileSize } from './viewer.js'

const view = `<section class="kb-import">
<header><h2>导入 Markdown</h2><button type="button" data-kb="shelf">${icon('arrow-left', 16)}返回知识库</button></header>
<p>将本地文档或知识库导出包整理到目录。恢复完整备份请使用「备份与恢复」。</p>
<div class="kb-import-options">
<label class="kb-import-files">选择文件
<input type="file" data-import="files" accept=".md,.markdown,.txt,.zip" multiple>
<small>多个 UTF-8 Markdown、TXT 或一个含本地附件的 ZIP。文件总量上限 256 MiB。</small>
<small data-import="picked"></small></label>
<label>目标知识库<select name="bookId"><option value="">新建知识库（按来源分库）</option></select></label>
<label>目标目录<select name="parentId" disabled><option value="">根目录</option></select></label>
<label>同名处理<select name="strategy">
<option value="rename">自动重命名</option><option value="skip">跳过同名文档</option>
<option value="overwrite">确认后覆盖</option><option value="copy">导入为副本</option>
</select></label>
<button class="primary" type="button" data-import="preview" disabled>解析预览</button>
</div>
<small>默认合并唯一同名目录。覆盖只适用于唯一同名文档，将保留原文历史。副本单独命名，不覆盖已有内容。</small>
<output role="status"></output><progress hidden aria-label="导入进度"></progress>
<button type="button" class="line" data-import="cancel" hidden>取消请求</button>
<div data-import="result"></div>
</section>`
const actions = { create: '新建', merge: '合并目录', rename: '自动改名', copy: '副本', skip: '跳过', overwrite: '覆盖' }
const kinds = { book: '知识库', folder: '目录', document: '文档' }

function report(data, done) {
  const { books, folders, documents, attachments, conflicts, skipped, overwrite, warnings, items } = data
  const rows = items
    .map(
      (item) => `<li><span>${kinds[item.kind]}</span>
 <div><bdi>${esc(item.title)}</bdi><small>${esc(item.path)}</small></div>
 <strong class="${item.conflict ? 'notice' : ''}">${actions[item.action]}</strong></li>`,
    )
    .join('')
  const warning = warnings?.length
    ? `<details open><summary>以下相对链接无法转换，保留原文（最多显示 12 条）</summary>
 ${warnings.map((w) => '<small>' + esc(w) + '</small>').join('')}</details>`
    : ''
  const summary = done ? `已写入 ${documents - skipped} 篇文档` : `解析到 ${documents} 篇文档`
  return `<section class="kb-import-summary"><h3>${summary}</h3>
 <p>新建 ${books} 个知识库 · 涉及 ${folders} 个目录 · ${attachments} 个引用附件</p>
 <p>${conflicts} 处同名 · 跳过 ${skipped} 篇 · 覆盖 ${overwrite} 篇</p>
 ${warning}<ol>${rows}</ol>
 ${
   done
     ? '<button type="button" class="primary" data-import="done">打开知识库</button>'
     : '<button type="button" class="primary" data-import="apply">确认导入</button>'
 }</section>`
}

export async function importPage({ root, request, signal, problem, visit }) {
  const container = root.querySelector('.kb-content')
  container.innerHTML = view
  const panel = container.firstElementChild
  const el = (q) => panel.querySelector(q)
  const files = el('[data-import=files]'),
    book = el('[name=bookId]'),
    folder = el('[name=parentId]'),
    strategy = el('[name=strategy]')
  const options = el('.kb-import-options'),
    preview = el('[data-import=preview]'),
    output = el('output'),
    result = el('[data-import=result]'),
    progress = el('progress')
  let seq = 0,
    busy = false,
    ready = false,
    plan
  const active = () => panel.isConnected && !signal.aborted
  const controls = () => {
    preview.disabled = busy || !ready || !files.files.length
  }
  function reset() {
    plan = null
    result.replaceChildren()
    output.textContent = ''
    controls()
  }
  function fail(err) {
    if (!active()) return
    if (err.message === 'PAIR') return problem(err)
    output.textContent = err instanceof TypeError ? '连接失败，请检查网络和导入结果后重新预览。' : err.message
    output.classList.add('notice')
  }
  async function directory() {
    const turn = ++seq
    const id = book.value
    ready = !id
    folder.disabled = true
    folder.replaceChildren(new Option('根目录', ''))
    reset()
    if (!id) return
    try {
      const nodes = await request(query('portable/tree', { bookId: id }))
      if (turn !== seq || !active()) return
      const byId = new Map(nodes.map((n) => [n.id, n]))
      const folders = nodes
        .filter((n) => n.kind === 'folder')
        .map((n) => {
          const path = [n.title]
          let parent = n.parentId
          while (byId.has(parent) && path.length < 64) {
            const p = byId.get(parent)
            path.unshift(p.title)
            parent = p.parentId
          }
          return { id: n.id, label: path.join(' / ') }
        })
        .sort((a, b) => a.label.localeCompare(b.label, 'zh-CN'))
      for (const row of folders) folder.add(new Option(row.label, row.id))
      ready = true
      folder.disabled = false
      controls()
    } catch (e) {
      if (turn !== seq || !active()) return
      fail(e)
      const retry = document.createElement('button')
      retry.textContent = '重试读取目录'
      retry.onclick = directory
      result.append(retry)
    }
  }
  function watch(id, operation) {
    let reading = false
    const timer = setInterval(async () => {
      if (reading || !active()) return
      reading = true
      try {
        const { done, total } = await request(query('import/progress', { id }), null, operation)
        if (!operation.aborted && active() && busy && total > 0) {
          progress.max = total
          progress.value = done
          output.textContent = done === total ? '正在提交并更新索引…' : '正在写入文档 ' + done + ' / ' + total
        }
      } catch {
        /* 轮询失败不影响主请求。 */
      } finally {
        reading = false
      }
    }, 500)
    return () => clearInterval(timer)
  }
  async function run(apply = false) {
    if (busy || !ready || !files.files.length || (apply && !plan)) return
    const warn = plan?.overwrite
    if (
      apply &&
      !confirm(
        `将导入 ${plan.documents - plan.skipped} 篇文档和 ${plan.attachments} 个附件。${warn ? '将覆盖 ' + warn + ' 篇同名文档，覆盖前保留原文历史。' : ''}确认继续？`,
      )
    )
      return
    const data = new FormData()
    for (const file of files.files) data.append('file', file)
    data.append('bookId', book.value)
    data.append('parentId', folder.value)
    data.append('strategy', strategy.value)
    const controller = new AbortController()
    const cancel = el('[data-import=cancel]')
    const abort = () => controller.abort()
    signal.addEventListener('abort', abort, { once: true })
    cancel.hidden = false
    cancel.onclick = abort
    let stop
    if (apply) {
      const id = Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-')
      data.append('token', plan.token)
      data.append('confirm', warn ? 'OVERWRITE' : 'IMPORT')
      data.append('jobId', id)
      stop = watch(id, controller.signal)
    }
    busy = options.inert = true
    reset()
    progress.removeAttribute('value')
    progress.hidden = false
    output.classList.remove('notice')
    output.textContent = apply ? '正在上传并复核文件，请勿关闭页面…' : '正在上传并解析，尚未导入…'
    try {
      const res = await request('import/' + (apply ? 'apply' : 'preview'), data, controller.signal)
      stop?.()
      abort()
      cancel.hidden = true
      if (!active()) return
      result.innerHTML = report(res, apply)
      if (apply) {
        files.value = ''
        el('[data-import=picked]').textContent = ''
        output.textContent = '导入完成'
        el('[data-import=done]').onclick = () => visit(res.bookId)
        if (res.books) {
          try {
            const books = await request('books')
            if (active()) fillBooks(books)
          } catch {
            output.textContent = '已成功导入。知识库列表刷新失败，请重新打开本页。'
          }
        }
      } else {
        plan = res
        output.textContent = '请核对下方清单，确认后才会写入。'
        el('[data-import=apply]').onclick = () => run(true)
      }
      output.scrollIntoView({ block: 'start' })
    } catch (e) {
      if (e.name === 'AbortError' && active())
        output.textContent = apply ? '已停止请求，请先核对导入结果再重试。' : '已取消预览，尚未导入。'
      else fail(e)
    } finally {
      stop?.()
      abort()
      cancel.hidden = true
      cancel.onclick = null
      signal.removeEventListener('abort', abort)
      progress.hidden = true
      busy = options.inert = false
      controls()
    }
  }
  function fillBooks(books) {
    const selected = book.value
    book.replaceChildren(new Option('新建知识库（按来源分库）', ''), ...books.map((b) => new Option(b.name, b.id)))
    if (books.some((b) => b.id === selected)) book.value = selected
  }
  files.onchange = () => {
    const list = Array.from(files.files)
    el('[data-import=picked]').textContent = list.length
      ? list.length + ' 个文件 · ' + fileSize(list.reduce((sum, f) => sum + f.size, 0))
      : ''
    reset()
  }
  book.onchange = directory
  folder.onchange = strategy.onchange = reset
  preview.onclick = () => run(false)
  const books = await request('books')
  if (!active()) return
  fillBooks(books)
  ready = true
  controls()
}
