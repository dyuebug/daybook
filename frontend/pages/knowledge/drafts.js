let connection
function database() {
  if (connection) return connection
  connection = new Promise((resolve, reject) => {
    const open = indexedDB.open('daybook-knowledge', 1)
    let blocked = false
    open.onupgradeneeded = () => {
      const store = open.result.createObjectStore('drafts', { keyPath: ['instanceId', 'userId', 'docId', 'writer'] })
      store.createIndex('document', ['instanceId', 'userId', 'docId'])
    }
    open.onblocked = () => {
      blocked = true
      reject(new Error('本地数据库升级受阻'))
    }
    open.onerror = () => reject(open.error)
    open.onsuccess = () => {
      const db = open.result
      if (blocked) return db.close()
      db.onversionchange = () => {
        connection = undefined
        db.close()
      }
      db.onclose = () => {
        connection = undefined
      }
      resolve(db)
    }
  }).catch((error) => {
    connection = undefined
    throw error
  })
  return connection
}

// 只在事务提交后确认写入。读令牌与删除必须在同一读写事务中完成。
async function transaction(mode, run) {
  const db = await database()
  return new Promise((resolve, reject) => {
    const tx = db.transaction('drafts', mode)
    let result
    tx.oncomplete = () => resolve(result)
    tx.onabort = () => reject(tx.error || new Error('草稿事务未完成'))
    run(tx.objectStore('drafts'), (value) => {
      result = value
    })
  })
}

// 恢复前只检查当前实例及所有者，其他服务的草稿不得出现在下载文件内。
export function instanceDrafts({ instanceId, userId }) {
  return transaction('readonly', (store, done) => {
    const range = IDBKeyRange.bound([instanceId, userId], [instanceId, userId, []], false, true)
    const read = store.getAll(range)
    read.onsuccess = () => done(read.result)
  })
}

export function draftStore({ instanceId, userId, id: docId, bookId, parentId }, report) {
  const scope = [instanceId, userId, docId]
  const writer = Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-')
  let sequence = 0,
    current,
    writing,
    next,
    failed
  async function safe(mode, run) {
    try {
      if (!instanceId || !userId) throw new Error('缺少草稿身份')
      return await transaction(mode, run)
    } catch {
      report('本地草稿存储失败，离开前请确认已保存到服务器或复制内容。')
      return null
    }
  }
  const list = () =>
    safe('readonly', (store, done) => {
      const read = store.index('document').getAll(scope)
      read.onsuccess = () =>
        done(read.result.filter((row) => row.writer !== writer).sort((a, b) => b.updatedAt - a.updatedAt))
    })
  function remove(row) {
    return safe('readwrite', (store, done) => {
      const key = [...scope, row.writer]
      const read = store.get(key)
      read.onsuccess = () => {
        // 本会话可能合并了中间写入。其他会话只能移除实际查看过的那一版。
        if (
          read.result &&
          (row.writer === writer ? read.result.sequence > row.sequence : read.result.sequence !== row.sequence)
        )
          return done(false)
        if (read.result) store.delete(key)
        done(true)
      }
    })
  }
  // 同一编辑器独占 writer。写入较慢时合并中间输入，始终保留最后一项。
  async function drain() {
    while (next) {
      const row = next
      next = null
      if (row.clear) await remove(row)
      else {
        const result = await safe('readwrite', (store) => store.put(row))
        failed = result === null ? row : null
      }
    }
    writing = null
  }
  function enqueue(row) {
    next = row
    if (!writing) writing = drain()
    return writing
  }
  function put({ title, body, revision, offline = false }) {
    if (
      current &&
      current !== failed &&
      current.title === title &&
      current.body === body &&
      current.offline === offline &&
      current.revision === revision
    )
      return writing
    current = { instanceId, userId, docId, writer, sequence: ++sequence, updatedAt: Date.now(), title, body, revision, bookId, parentId, offline }
    return enqueue(current)
  }
  function clear() {
    if (!current) return writing
    const row = current
    current = null
    return enqueue({ ...row, clear: true })
  }
  return {
    list,
    put,
    clear,
    remove,
    get copyKey() {
      return writer + '-' + sequence
    },
    // 只有用户确认离开后才允许跨文档重连同步，避免提交另一个标签页正在输入的文字。
    enqueueOffline() {
      if (current?.offline && !failed) return enqueue({ ...current, queued: true })
    },
    get busy() {
      return !!writing
    },
  }
}
