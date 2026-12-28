// 每个实例单独读取。只有事务提交后才向页面确认本地保存成功。
let opening
function openDB() {
  if (!opening) opening = new Promise((resolve,reject)=>{
    const req = indexedDB.open('daybook-habit',1)
    req.onupgradeneeded = ()=>{
      req.result.createObjectStore('cards',{keyPath:'instance'})
      const pending = req.result.createObjectStore('outbox',{keyPath:'seq',autoIncrement:true})
      pending.createIndex('instance','body.instance')
      pending.createIndex('operation',['body.instance','body.requestId'],{unique:true})
    }
    req.onerror = ()=>reject(req.error)
    req.onsuccess = ()=>{
      const db = req.result
      db.onversionchange = ()=>{ db.close(); opening=null }
      db.onclose = ()=>{ opening=null }
      resolve(db)
    }
  }).catch(e=>{ opening=null; throw e })
  return opening
}

async function transaction(name,mode,run) {
  const db = await openDB()
  return new Promise((resolve,reject)=>{
    const tx = db.transaction(name,mode)
    let value
    tx.oncomplete = ()=>resolve(value)
    tx.onabort = ()=>reject(tx.error || Error('本地保存失败'))
    run(tx.objectStore(name),v=>{ value=v })
  })
}

export const readCards = instance=>transaction('cards','readonly',(store,done)=>{
  store.get(instance).onsuccess = e=>done(e.target.result)
})
export const saveCards = snapshot=>transaction('cards','readwrite',store=>store.put(snapshot))
// 只访问过健康页也能离线记心情。事务内合并，保留习惯页的日期和快捷卡片。
export const saveMoodShortcut = (instance,moodMetric)=>transaction('cards','readwrite',store=>{
  store.get(instance).onsuccess = e=>{
    const snapshot=e.target.result || {instance,cards:[]}
    if (snapshot.moodMetric!==moodMetric) store.put({...snapshot,moodMetric})
  }
})
export const pendingRecords = instance=>transaction('outbox','readonly',(store,done)=>{
  store.index('instance').getAll(instance).onsuccess = e=>done(e.target.result)
})

export function enqueueRecord(path,body,label) {
  return transaction('outbox','readwrite',(store,done)=>{
    store.index('instance').getAll(body.instance).onsuccess = e=>{
      const rows = e.target.result
      const existing = rows.find(r=>r.body.requestId===body.requestId)
      if (existing) {
        if (existing.path!==path || JSON.stringify(existing.body)!==JSON.stringify(body)) return done(null)
        return done({...existing,waiting:rows.some(r=>r.key===existing.key && r.seq<existing.seq)})
      }
      const habit = path==='health' ? body.habitId : body.id
      const key = habit ? 'habit:'+habit : body.id ? 'health:'+body.id : 'new:'+body.requestId
      const previous = rows.filter(r=>r.key===key).at(-1)
      // 仅在首次生成原包时串接同一习惯的连续增量。重试绝不改版本。
      const packet = {...body}
      if (previous) {
        if (!habit || previous.state!=='pending' || previous.path!==path ||
            previous.body.action!==body.action || !['drink','create','check'].includes(body.action)) return done(null)
        const field = path==='health' ? 'habitVersion' : 'version'
        if (body[field]!==previous.baseVersion) return done(null)
        packet[field] = previous.body[field]+1
      }
      const row = {path,body:packet,label,key,baseVersion:body.habitVersion ?? body.version,created:Date.now(),state:'pending'}
      store.add(row).onsuccess = result=>done({...row,seq:result.target.result,waiting:!!previous})
    }
  })
}

// 仅更新仍存在的行，避免另一标签已确认的记录被迟到的失败响应复活。
export function settleRecord(row,state) {
  return transaction('outbox','readwrite',store=>{
    if (!state) {
      store.get(row.seq).onsuccess = e=>{
        if (e.target.result?.body.requestId===row.body.requestId) store.delete(row.seq)
      }
      return
    }
    store.index('instance').getAll(row.body.instance).onsuccess = e=>{
      const rows=e.target.result
      if (!rows.some(r=>r.seq===row.seq && r.state==='pending' && r.body.requestId===row.body.requestId)) return
      // 连带阻止后续预估版本，即使放弃冲突行也不能误中外部写入的新版本。
      for (const r of rows) {
        if (r.key===row.key && r.seq>=row.seq) store.put({...r,state:r.seq===row.seq?state:'blocked'})
      }
    }
  })
}

// 即使没有 Web Locks，也只允许一个标签处理所核对的那一版。后续操作仍逐笔阻塞。
export function resolveRecord(row,replacement) {
  return transaction('outbox','readwrite',(store,done)=>{
    store.index('instance').getAll(row.body.instance).onsuccess = e=>{
      const rows=e.target.result
      const current=rows.find(r=>r.seq===row.seq)
      if (!current || current.body.requestId!==row.body.requestId ||
          current.state!==row.state || current.state==='pending') return done(false)
      if (!replacement) store.delete(row.seq)
      else {
        if (rows.some(r=>r.key===current.key && r.seq<current.seq)) return done(false)
        const field=current.path==='health'?'habitVersion':'version'
        const body={...current.body,[field]:replacement.version,requestId:replacement.requestId}
        store.put({...current,body,state:'pending',baseVersion:replacement.version})
      }
      done(true)
    }
  })
}
