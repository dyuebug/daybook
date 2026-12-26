import { draftStore, instanceDrafts } from './drafts.js'
import { readLatest } from './recovery.js'
import { content, same, sameDraft, validate } from './autosave.js'
import { checkOwner, saveCache } from './offline-store.js'

export async function documentDrafts(scope) {
  checkOwner(scope)
  const drafts = await instanceDrafts(scope)
  checkOwner(scope)
  return drafts.filter((d) => !d.docId.startsWith('note:')).sort((a, b) => b.updatedAt - a.updatedAt)
}

export async function discard(row) {
  checkOwner(row)
  const store = draftStore({ ...row, id: row.docId }, () => {})
  if (!(await store.remove(row))) throw new Error('草稿已变化或本地存储不可用，请重新核对。')
}

export const copyTitle = (title) =>
  Array.from(title.trim() || '无标题')
    .slice(0, 195)
    .join('') + '（副本）'
export async function copyDraft(request, row, bookId) {
  checkOwner(row)
  const data = { title: copyTitle(row.title), body: row.body }
  validate(data)
  const result = await request('documents/create', {
    ...data,
    bookId,
    instanceId: row.instanceId,
    userId: row.userId,
    requestId: row.writer + '-' + row.sequence,
  })
  checkOwner(result)
  if (!same(data, result)) throw new Error('副本未确认，请核对目标。')
  await discard(row)
  return result
}

// 页面关闭后留下的文本只能按确切草稿序号、文档和版本提交。返回 404 时绝不自动新建。
export async function syncDraft(request, row, confirmed) {
  const expected = { ...row, id: row.docId }
  checkOwner(row)
  const remote = await readLatest(request, expected)
  const rows = await documentDrafts(row)
  if (!rows.some((r) => r.docId === row.docId && r.writer === row.writer && r.sequence === row.sequence))
    throw new Error('草稿已经变化，请重新加载。')
  let result = remote
  if (!sameDraft(remote, row)) {
    if (remote.revision !== (confirmed ?? row.revision)) throw new Error('版本冲突，请对照两个版本后选择。')
    const data = content(remote, row.title, row.body.replace(/\r\n?/g, '\n'))
    validate(data)
    result = await request('documents/save', {
      id: row.docId,
      instanceId: row.instanceId,
      userId: row.userId,
      revision: remote.revision,
      ...data,
    })
  }
  checkOwner(result)
  if (result.id !== row.docId || !sameDraft(result, row)) throw new Error('未能确认服务端内容，已保留草稿。')
  await discard(row)
  try {
    const book = await request('book?id=' + encodeURIComponent(result.bookId))
    await saveCache(result, book)
  } catch {
    /* 正文已经确认，缓存失败不应重复提交。 */
  }
  return result
}

export async function resumeDrafts(scope, request, signal, exclude) {
  const rows = await documentDrafts(scope)
  const counts = new Map()
  for (const r of rows) counts.set(r.docId, 1 + (counts.get(r.docId) || 0))
  let saved = 0
  for (const row of rows) {
    if (signal.aborted) break
    if (!row.offline || !row.queued || row.docId === exclude || counts.get(row.docId) !== 1) continue
    try {
      await syncDraft(request, row)
      saved++
    } catch (e) {
      if (e.message === 'PAIR' || e.code === 'SCOPE_CONFLICT' || e instanceof TypeError) break
    }
  }
  return saved
}
