import { esc, icon } from '../../shared/ui.js'
import { download } from '../../shared/api.js'
import { button, query } from './tree.js'
import { fileSize } from './viewer.js'
import { instanceDrafts } from './drafts.js'

const stamp = (ms) => new Date(ms).toLocaleString('zh-CN', { hour12: false })
const kind = { manual: '手动', auto: '自动', safety: '恢复前保护' }
const fields = {
  books: '知识库',
  folders: '目录',
  documents: '文档',
  notes: '快速笔记',
  versions: '历史版本',
  files: '附件',
  trash: '删除批次及笔记',
}
const action = (key, text, cls = '') => `<button type="button" data-backup="${key}" class="${cls}">${text}</button>`

function row(m) {
  return `<li data-archive="${esc(m.id)}"><div><b>${esc(m.note || kind[m.type] || '无法识别的备份')}</b>
 <small>${stamp(m.createdAt)} · ${esc(kind[m.type] || '损坏')} · ${fileSize(m.size)}</small>
 ${m.invalid ? '' : `<small>${m.counts.documents} 篇文档 · ${m.counts.notes} 条笔记 · ${m.counts.files} 个附件</small>`}</div>
 <div>${m.invalid ? '' : action('preview', '预览恢复') + action('download', '下载')}${action('delete', '删除', 'kb-bk-danger')}</div></li>`
}

export async function backups({ root, request, signal, problem, overlay }) {
  const panel = document.createElement('div')
  panel.className = 'kb-backups'
  root.querySelector('.kb-content').replaceChildren(panel)
  const find = (s) => panel.querySelector(s)
  const active = () => !signal.aborted && panel.isConnected
  let busy = false,
    items = []
  async function refresh(message = '') {
    const { items: list, policy: p, local } = await request('backups')
    if (!active()) return
    items = list
    panel.innerHTML = `<div class="kb-bk-intro"><h2>知识库备份</h2><p>包含全部知识库、历史版本、快速笔记、附件和回收站。下载的 ZIP 未加密，请妥善保管。仅阅读或分享请使用 Markdown 导出。</p></div>
  <div class="kb-bk-create"><input name="note" maxlength="200" placeholder="备份备注（可选）" aria-label="备份备注">${action('create', icon('plus', 16) + '立即备份', 'primary')}
  ${action('upload', icon('upload', 16) + '从文件恢复', 'line')}<input type="file" hidden accept=".zip" aria-label="选择备份"></div>
  <output role="status">${esc(message)}</output>
  <section><h3>备份列表 <small>${items.length}</small></h3>
  ${items.length ? '<ul>' + items.map(row).join('') + '</ul>' : '<p>暂无备份。建议在迁移数据前创建并下载一份备份。</p>'}</section>
  <section><h3>自动备份</h3>
  <p>仅在 Go 服务运行时执行。保留数量只适用于自动备份，手动及恢复前备份需自行删除。</p>
  <div class="kb-bk-plan"><label><input name="enabled" type="checkbox" ${p.enabled ? 'checked' : ''}> 启用</label>
  <label>每 <input name="hours" type="number" required min="1" max="720" value="${p.hours}"> 小时</label>
  <label>保留 <input name="keep" type="number" required min="1" max="365" value="${p.keep}"> 份</label>
  ${action('policy', '保存计划', 'line')}</div>
  <small>${p.last ? '上次成功时间 ' + stamp(p.last) : '尚无自动备份'} ${esc(p.failure || '')}</small></section>
  ${local ? `<section><h3>本机整项目快照</h3><p>独立保存整个 SQLite 数据库和知识库附件，包含其他业务及敏感配置。仅写入服务器数据目录，不提供网页下载或在线整库恢复。</p>${action('project', '创建本机快照', 'line')}</section>` : ''}`
    find('[type=file]').onchange = (e) => {
      const file = e.target.files[0]
      e.target.value = ''
      if (file) run(() => preview(file), '正在校验文件和临时数据库…')
    }
  }
  async function run(fn, message) {
    if (busy || !active()) return
    busy = true
    const status = find('output')
    status.textContent = message
    panel.inert = true
    try {
      await fn()
      if (status.isConnected) status.textContent = ''
    } catch (e) {
      status.textContent = ''
      if (active()) problem(e)
    } finally {
      busy = false
      panel.inert = false
    }
  }
  function payload(source, extra = {}) {
    if (typeof source === 'string') return { id: source, ...extra }
    const form = new FormData()
    form.append('file', source)
    for (const [k, v] of Object.entries(extra)) form.append(k, v)
    return form
  }
  async function preview(source) {
    const { backup: m, current, token, scope } = await request('backups/preview', payload(source))
    const drafts = await instanceDrafts(scope).catch(() => null)
    if (!active()) return
    overlay.show(`<div class="kb-bk-preview">
  <div class="kb-heading"><h2>恢复知识库</h2>${button('cancel', 'x', '关闭')}</div>
  <p>${stamp(m.createdAt)} · 格式 v${m.version} · 数据结构 ${m.schema} · 已通过校验</p>
  <table><thead><tr><th>范围</th><th>当前</th><th>恢复后</th></tr></thead>
  <tbody>${Object.entries(fields)
    .map(([k, label]) => `<tr><th>${label}</th><td>${current[k]}</td><td>${m.counts[k]}</td></tr>`)
    .join('')}</tbody></table>
  <p>将替换所有知识库内容。其他业务数据保持不变。系统会先创建安全备份。请关闭其他编辑页面，保存或复制未同步草稿。恢复后旧草稿将隔离，旧页面必须刷新。</p>
  ${drafts === null ? '<p>无法检查浏览器草稿，请先手动核对。</p>' : drafts.length ? action('drafts', '另存本机 ' + drafts.length + ' 份未同步草稿（明文 JSON）', 'line') : ''}
  <label>输入「恢复知识库」确认<input name="confirm" autocomplete="off"></label>
  <output role="alert"></output><div class="actions">${button('cancel', 'x', '取消', '', true)}${action('restore', '确认恢复', 'primary')}</div></div>`)
    const box = overlay.dialog.firstElementChild
    const ok = box.querySelector('[data-backup=restore]')
    const saveDrafts = box.querySelector('[data-backup=drafts]')
    if (saveDrafts)
      saveDrafts.onclick = () => {
        const link = document.createElement('a')
        link.href = URL.createObjectURL(new Blob([JSON.stringify(drafts, null, 2)], { type: 'application/json' }))
        link.download = '知识库本地草稿.json'
        link.click()
        setTimeout(() => URL.revokeObjectURL(link.href), 60000)
      }
    const confirm = box.querySelector('input')
    ok.disabled = true
    confirm.oninput = () => {
      ok.disabled = confirm.value !== '恢复知识库'
    }
    ok.onclick = async () => {
      if (ok.disabled || busy) return
      busy = box.inert = true
      box.querySelector('output').textContent = '正在创建安全备份并恢复，请勿关闭页面…'
      try {
        await request('backups/restore', payload(source, { token, confirm: confirm.value }))
        // 不清空 IndexedDB，避免误删未同步草稿。
        try {
          for (const key of Object.keys(localStorage))
            if (/^daybook\.kb\.(expanded\.|progress\.|search)/.test(key)) localStorage.removeItem(key)
          sessionStorage.setItem('daybook.kb.restored', '1')
        } catch {}
        location.reload()
      } catch (e) {
        if (active()) problem(e)
      } finally {
        busy = box.inert = false
      }
    }
  }
  async function act(key, m) {
    switch (key) {
      case 'create':
        await request('backups/create', { note: find('[name=note]').value })
        return refresh('备份已创建并通过完整性校验')
      case 'policy': {
        const hours = find('[name=hours]'),
          keep = find('[name=keep]')
        if (!hours.checkValidity() || !keep.checkValidity()) throw new Error('请输入 1–720 小时和 1–365 份的整数')
        await request('backups/policy', {
          enabled: find('[name=enabled]').checked,
          hours: +hours.value,
          keep: +keep.value,
        })
        return refresh('备份计划已保存')
      }
      case 'preview':
        return preview(m.id)
      case 'download':
        return download(query('knowledge/backups/download', { id: m.id }), m.id)
      case 'delete':
        if (!confirm('永久删除 ' + stamp(m.createdAt) + ' 的备份文件？此操作无法撤销。')) return
        await request('backups/delete', { id: m.id, confirm: '删除备份' })
        return refresh('已删除备份文件')
      case 'project': {
        if (!confirm('确认创建整项目本机快照？包含敏感配置，请仅保存在受保护的位置。')) return
        const result = await request('backups/project', { confirm: '项目快照' })
        return refresh('已保存到数据目录下的 ' + result.directory)
      }
    }
  }
  panel.onclick = (e) => {
    const target = e.target.closest('[data-backup]')
    if (!target || busy) return
    const key = target.dataset.backup
    if (key === 'upload') return find('[type=file]').click()
    const item = items.find((m) => m.id === target.closest('[data-archive]')?.dataset.archive)
    run(() => act(key, item), key === 'preview' ? '正在验证备份…' : '正在处理，请稍候…')
  }
  let restored = false
  try {
    restored = sessionStorage.getItem('daybook.kb.restored') === '1'
    sessionStorage.removeItem('daybook.kb.restored')
  } catch {}
  await refresh(restored ? '知识库已恢复。恢复前的数据可在备份列表中找到。' : '')
}
