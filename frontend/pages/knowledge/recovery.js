import { button, query } from './tree.js'
import { sameDraft } from './autosave.js'

export async function readLatest(request, doc) {
  const remote = await request(query('document', { id: doc.id }))
  if (remote.instanceId !== doc.instanceId || remote.userId !== doc.userId || remote.id !== doc.id)
    throw Object.assign(new Error('服务器身份已变化，请先复制本地内容并重新连接。'), {
      status: 409,
      code: 'SCOPE_CONFLICT',
    })
  return remote
}

const stamp = (value) => new Date(value).toLocaleString('zh-CN', { hour12: false })
const heading = (label) => '<div class="kb-heading"><h2>' + label + '</h2>' + button('cancel', 'x', '关闭') + '</div>'
function preview(panel, row) {
  panel.querySelector('strong').textContent = row.title || '无标题'
  panel.querySelector('pre').textContent = row.body || '（正文为空）'
}

export function recovery({ overlay, drafts, info, request, current, recover, useServer, replace, signal }) {
  let rows = []
  async function scan() {
    const result = await drafts.list()
    if (!result || signal.aborted) return
    rows = result.filter((row) => !sameDraft(current(), row))
    info.hidden = !rows.length
    info.querySelector('span').textContent = '发现 ' + rows.length + ' 份未提交的本地草稿'
  }
  function inspect() {
    if (!rows.length) return
    overlay.show(
      heading('本地草稿') +
        `<div class="kb-recovery">
      <select aria-label="选择草稿"></select><p></p><strong></strong><pre tabindex="0"></pre>
      <div class="actions"><button class="line" data-recovery="discard">放弃草稿</button>
      <button class="primary" data-recovery="recover">恢复草稿</button></div></div>`,
    )
    const panel = overlay.dialog.querySelector('.kb-recovery')
    const select = panel.querySelector('select')
    for (const row of rows) select.add(new Option(stamp(row.updatedAt) + ' · 基于版本 ' + row.revision, select.length))
    const chosen = () => rows[select.selectedIndex]
    function display() {
      const row = chosen()
      preview(panel, row)
      panel.querySelector('p').textContent =
        row.revision === current().revision
          ? '恢复后将进入编辑，停止输入后自动保存。其他标签页的草稿也可能出现在这里。'
          : '服务端已变更。恢复后将暂停自动保存，请核对两个版本或另存副本。'
    }
    display()
    select.onchange = display
    panel.querySelector('[data-recovery=recover]').onclick = () => {
      const row = chosen()
      overlay.close(false, () => recover(row))
    }
    panel.querySelector('[data-recovery=discard]').onclick = async () => {
      if (!confirm('确定放弃所选的本地草稿？此操作无法撤销。')) return
      const row = chosen()
      panel.inert = true
      const removed = await drafts.remove(row)
      panel.inert = false
      if (!panel.isConnected) return
      if (removed === null) {
        panel.querySelector('p').textContent = '本地存储不可用，无法放弃草稿。'
        return
      }
      await scan()
      if (!panel.isConnected) return
      if (!rows.length) return overlay.close()
      inspect()
      if (!removed)
        overlay.dialog.querySelector('.kb-recovery p').textContent = '草稿刚被其他标签页修改，未删除。请重新核对。'
    }
  }
  async function latest() {
    overlay.show(
      heading('服务端最新内容') +
        `<div class="kb-recovery">
      <p role="status">正在读取…</p><strong></strong><pre tabindex="0" hidden></pre>
      <div class="actions" hidden><button class="line" data-recovery="replace">用本地内容替换</button>
      <button class="primary" data-recovery="server">使用服务端版本</button></div></div>`,
    )
    const panel = overlay.dialog.querySelector('.kb-recovery')
    const message = panel.querySelector('p')
    const doc = current()
    try {
      const remote = await readLatest(request, doc)
      if (!panel.isConnected || signal.aborted) return
      message.textContent = '版本 ' + remote.revision + ' · ' + stamp(remote.updatedAt)
      preview(panel, remote)
      panel.querySelector('pre').hidden = false
      panel.querySelector('.actions').hidden = false
      panel.querySelector('[data-recovery=server]').onclick = () => {
        if (confirm('确定放弃当前编辑内容，使用此服务端版本？')) overlay.close(false, () => useServer(remote))
      }
      panel.querySelector('[data-recovery=replace]').onclick = () => {
        if (confirm('确认用当前本地内容替换所查看的服务端版本？若服务端再次变更将停止保存。'))
          overlay.close(false, () => replace(remote))
      }
    } catch (e) {
      message.textContent = e instanceof TypeError ? '连接失败，请恢复网络后重试。' : e.message
    }
  }
  return { scan, inspect, latest }
}
