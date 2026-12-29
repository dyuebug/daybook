import test from 'node:test'
import assert from 'node:assert/strict'
import { category, findSettings } from '../frontend/pages/settings/catalog.js'
import { viewDays } from '../frontend/pages/calendar/range.js'
import { period } from '../frontend/pages/tasks/calendar-time.js'
import { general, saveGeneral, startup, rememberPage, saveList, defaultList, displayTime } from '../frontend/shared/preferences.js'

test('设置目录按角色过滤、拒绝多余路径，搜索只返回静态条目', () => {
  for (const key of ['wechat','ai','system']) {
    assert.equal(category('settings/'+key, true),key)
    assert.equal(category('settings/'+key, false),'overview')
  }
  assert.equal(category('settings/data',false),'data')
  assert.equal(findSettings('数据库',false).length,0)
  assert.equal(findSettings('知识库备份',false)[0].key,'data')
  assert.equal(category('settings', false),'index')
  assert.equal(category('settings/devices/extra', true),'overview')
  for (const word of ['密钥','QQ','饮水目标','ICS','后台作业']) {
    assert.deepEqual(findSettings(word,false),[])
    assert.ok(findSettings(word,true).length)
  }
  assert.equal(findSettings('日期 格式',true)[0].id,'date')
  assert.deepEqual(findSettings('<script>',true),[])
})

test('偏好白名单、实例隔离、归档回退及存储异常', t => {
  const map = new Map([['daybook.general.v1','{']])
  const original = Object.getOwnPropertyDescriptor(globalThis,'localStorage')
  const storage = { getItem:k => map.get(k) ?? null, setItem:(k,v) => map.set(k,v) }
  Object.defineProperty(globalThis,'localStorage',{ value:storage, configurable:true })
  t.after(() => {
    if (original) Object.defineProperty(globalThis,'localStorage',original)
    else delete globalThis.localStorage
  })
  saveGeneral({ start:'knowledge/secret', time:'12', week:'sun' })
  assert.equal(startup('a'),'home')
  assert.equal(displayTime('00:24'),'上午 12:24')
  assert.equal(displayTime('12:24'),'下午 12:24')
  assert.equal(viewDays('month','2026-12-12')[0],'2026-11-29')
  assert.equal(period('month','2026-12-12')[0],'2026-11-30')
  rememberPage('task/inbox','a')
  rememberPage('knowledge/secret','a')
  saveGeneral({ start:'recent' })
  assert.equal(startup('a'),'task/inbox')
  assert.equal(startup('b'),'home')
  saveList('a',2)
  assert.equal(defaultList('a',[{id:2}]),2)
  assert.equal(defaultList('b',[{id:2}]),1)
  assert.equal(defaultList('a',[{id:2,archivedAt:5}]),1)
  storage.setItem = () => { throw Error('存储拒绝') }
  assert.throws(() => saveGeneral(), /存储拒绝/)
  assert.equal(general.week,'sun')
})
