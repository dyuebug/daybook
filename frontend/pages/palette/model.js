import { esc } from '../../shared/ui.js'
import { allowed, entry, groups } from '../../app/nav-layout.js'
import { findSettings } from '../settings/catalog.js'
import { linkSources } from '../links/entries.js'

export const sources = {
  task: ['待办','circle-check-big'], event: ['日程','calendar-days'], note: ['备忘录','notebook-pen'],
  document: ['知识库文档','file-text'], annotation: ['知识库笔记','book-open'],
  countdown: ['倒数日','calendar-clock'], settings: ['设置项','settings'], finance: ['财务','wallet'],
  ...linkSources,
}
export const creates = {
  task:['待办','circle-check-big','/t'], event:['日程','calendar-days'], note:['备忘录','notebook-pen','/n'],
  water:['饮水','glass-water','/w'], health:['健康记录','heart-pulse'], habit:['习惯','target'],
  expense:['支出','arrow-up-right','/e'], income:['收入','arrow-down-left'],
  countdown:['倒数日','calendar-clock'], knowledge:['知识库速记','book-open'], focus:['专注','timer','/f'],
  ...linkSources,
}
export function parseShortcut(value) {
  const match = /^\/([tnwef])(?:\s+([\s\S]*))?$/i.exec(value.trim())
  if (!match) return
  const kind = Object.keys(creates).find(key => creates[key][2] === '/' + match[1].toLowerCase())
  return { kind, text:(match[2] || '').trim() }
}
export function commands(local) {
  const actions = [
    ['search','进入全局搜索','search'], ['recent','打开最近文档','book-open'],
    ['theme','切换主题 · 深色 / 浅色','moon'], ['system','主题跟随系统','sun'],
    ['legacy','搜索记录 · 旧版','search'],
  ]
  const create = Object.entries(creates).map(([key,[name,glyph,shortcut]]) =>
    ['create:'+key, key==='focus'?'开始专注':key==='expense'?'记一笔支出 · 财务记账':'新增'+name,glyph,shortcut])
  const pages = groups.flatMap(([, , keys]) => keys.filter(k => allowed(k,local)).map(k =>
    ['go:'+k,'打开'+entry(k)[0],entry(k)[1]]))
  return [...actions,...create,...pages].map(([id,title,glyph,hint]) => ({id,title,glyph,hint}))
}
export function highlight(value, text) {
  const q = text.trim()
  if (!q) return esc(value)
  const pattern = new RegExp(q.replace(/[.*+?^${}()|[\]\\]/g,'\\$&'),'giu')
  let start = 0, html = ''
  const raw = String(value ?? '')
  for (const match of raw.matchAll(pattern)) {
    html += esc(raw.slice(start,match.index)) + '<mark>' + esc(match[0]) + '</mark>'
    start = match.index + match[0].length
  }
  return html + esc(raw.slice(start))
}
export function settingItems(q,local,instance) {
  return findSettings(q,local).map(({id,label,key,title}) => ({
    source:'settings', sourceId:key+'/'+id, instance, title:label, summary:title, date:'',
    route:'settings/'+key, capabilities:{open:true}, key, id,
  }))
}
export function selection(source,local,dated) {
  if (source === 'finance') return local ? [source] : []
  const all = Object.keys(sources).filter(k => k !== 'finance' && (!dated || k !== 'settings'))
  return all.filter(k => !source || source === k)
}
export const remember = (items,id,max=8) => [id,...items.filter(x => x !== id)].slice(0,max)
