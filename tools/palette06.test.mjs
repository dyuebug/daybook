import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parseShortcut, commands, highlight, remember, selection, sources, settingItems } from '../frontend/pages/palette/model.js'

test('本地语法仅识别独立命令，保留中文、未填参数及原始金额文本', () => {
  for (const [key,kind,text] of [['t','task','提交项目方案'],['n','note','快递放在物业'],['w','water','300'],['e','expense','25 午餐'],['f','focus','25']]) {
    assert.deepEqual(parseShortcut('/'+key),{kind,text:''})
    assert.deepEqual(parseShortcut(' /'+key.toUpperCase()+'  '+text+' '),{kind,text})
  }
  for (const invalid of ['/','/todo','/e25','/x 300','正文 /w 100']) assert.equal(parseShortcut(invalid),undefined)
})
test('关键字按字面高亮并转义所有动态内容',()=>{
  assert.equal(highlight('<A>.*[]<>.*[]','.*[]'),'&lt;A&gt;<mark>.*[]</mark>&lt;&gt;<mark>.*[]</mark>')
  assert.equal(highlight('中A&a','a'),'中<mark>A</mark>&amp;<mark>a</mark>')
  assert.equal(highlight('<script>','<script>'),'<mark>&lt;script&gt;</mark>')
})
test('财务必须本机单选，按日期查全部时不查设置，共享设置沿用目录权限',()=>{
  assert.deepEqual(selection('finance',false,false),[])
  assert.deepEqual(selection('finance',true,false),['finance'])
  assert.ok(!selection('',true,false).includes('finance'))
  assert.ok(!selection('',false,true).includes('settings'))
  assert.deepEqual(settingItems('饮水目标',false,'a'),[])
  const [item]=settingItems('饮水目标',true,'a')
  assert.equal(item.sourceId,'preferences/goal')
  assert.equal(item.instance,'a')
  assert.equal(item.capabilities.open,true)
})
test('命令可用性、唯一性、图标资源与最近列表上限',()=>{
  const icons=readFileSync(new URL('../frontend/icons.svg',import.meta.url),'utf8')
  const all=commands(true)
  assert.equal(new Set(all.map(c=>c.id)).size,all.length)
  assert.ok(all.some(c=>c.id==='go:assistant'))
  assert.ok(!commands(false).some(c=>c.id==='go:assistant'))
  for(const name of [...all.map(c=>c.glyph),...Object.values(sources).map(c=>c[1]),'pin','x']) assert.ok(icons.includes('id="'+name+'"'),name)
  assert.deepEqual(remember(['a','b','c'],'b',2),['b','a'])
})
