import { esc } from '../../shared/ui.js'
import { fileSize } from './viewer.js'

export const sections = {
  overview: '概览',
  trend: '创建与编辑趋势',
  calendar: '每日笔记',
  books: '知识库分布',
  tags: '标签排行',
  cited: '引用排行',
  recent: '最近更新',
  untagged: '无标签文档',
  unreferenced: '无引用文档',
  isolated: '孤立文档',
  blank: '空白文档',
  broken: '失效内部链接',
  sameTitle: '同名文档',
  sameBody: '相同内容文档',
  attachments: '无引用附件',
  stale: '长期未更新',
  archived: '已归档知识库',
}
const metrics = {
  documents: '文档',
  characters: '总字数',
  books: '知识库',
  folders: '目录',
  tags: '标签',
  links: '文档引用',
  notes: '快速笔记',
  attachments: '附件',
  bytes: '附件占用',
  isolated: '孤立文档',
  untagged: '无标签文档',
}
export function overview(data) {
  const cards = Object.entries(metrics).map(([key, label]) => {
    const value =
      key === 'bytes'
        ? fileSize(data.bytes)
        : key === 'characters' && data.pending
          ? '计算中'
          : data[key].toLocaleString('zh-CN')
    const part = {
      documents: 'recent',
      books: 'books',
      tags: 'tags',
      links: 'cited',
      isolated: 'isolated',
      untagged: 'untagged',
    }[key]
    const inner = `<small>${label}${part ? ' ↗' : ''}</small><b>${value}</b>`
    return part ? `<button data-part="${part}">${inner}</button>` : `<div>${inner}</div>`
  })
  return `<div class="kb-s-totals">${cards.join('')}</div>
    <p>只统计当前可访问的内容，包含已归档知识库。总字数按 Markdown 正文的非空白字符计算。文档引用按有效引用出现次数计算，排除自引。</p>
    <h3>从这里开始整理</h3>
    <button data-part="untagged">为 ${data.untagged} 篇文档加标签 →</button>
    <button data-part="isolated">为 ${data.isolated} 篇孤立文档建立关联 →</button>`
}

export function trend(data) {
  const max = Math.max(1, ...data.days.flatMap((d) => [d.created, d.edited]))
  const bar = (count, cls) =>
    count == null
      ? '<span>—</span>'
      : `<span><i class="${cls}" style="width:${(100 * count) / max}%"></i><b>${count}</b></span>`
  return `<p>仅统计当前可访问文档。编辑事件从 ${esc(new Date(data.since).toLocaleString('zh-CN'))} 开始记录，首日可能不完整。此前的未知次数以 — 表示。${data.incomplete ? '采集期间存在缺失，请谨慎解读。' : ''}</p>
    <div class="kb-s-trend"><strong>日期</strong><strong>创建篇数</strong><strong>编辑次数</strong>
    ${data.days
      .slice()
      .reverse()
      .map((d) => `<time>${esc(d.date)}</time>${bar(d.created, 'created')}${bar(d.edited, 'edited')}`)
      .join('')}</div>`
}

export function calendar(data, month) {
  const first = new Date(month + '-01T12:00:00')
  const last = new Date(first.getFullYear(), first.getMonth() + 1, 0).getDate()
  const cells = Array.from({ length: (first.getDay() + 6) % 7 }, () => '<span></span>')
  for (let i = 1; i <= last; i++) {
    const index = data.findIndex((d) => Number(d.date.slice(-2)) === i)
    cells.push(
      index < 0
        ? `<span>${i}</span>`
        : `<button data-i="${index}" data-op="open" title="${esc(data[index].title)}" aria-label="${i}日，打开${esc(data[index].title)}">${i}</button>`,
    )
  }
  return `<p>本月已记录 ${data.length} 天，点击高亮日期打开已有笔记。</p>
    <div class="kb-s-calendar">${Array.from('一二三四五六日', (day) => '<b>' + day + '</b>').join('')}${cells.join('')}</div>`
}

const hints = {
  sameBody: '按非空正文的原始字节摘要分组，空格与换行也参与比较。请打开文档核对。',
  sameTitle: '按完整标题分组，区分大小写。编号末八位用于区分同名文档。',
  isolated: '没有与其他可见文档互相连接的入链或出链。',
  unreferenced: '没有其他可见文档引用它。要增加入链，请在来源文档中建立关联。',
  attachments: '仅列出无引用附件。保留期、草稿风险与删除确认请在附件管理中核对。',
  broken: '目标不存在或已删除。修复仅更新所选位置，保留原有显示名和章节，请核对目标章节。',
  archived: '归档只改变首页分组，仍可访问、编辑和检索。',
  blank: '正文为空或只有空白字符。',
  tags: '按关联的可见文档数量排名。',
  cited: '按其他可见文档的有效引用次数排名。',
}
export function listing(part, page, offset) {
  const book = part === 'books' || part === 'archived'
  const rank = book || part === 'tags' || part === 'cited'
  const rows = page.items.map((d, i) => {
    const action = (op, title) => `<button data-op="${op}">${title}</button>`
    const meta =
      part === 'attachments'
        ? fileSize(d.size) + ' · ' + esc(d.mime)
        : (book || part === 'tags' ? '' : esc(d.book) + ' · ' + esc(d.id.slice(-8)) + ' · ') +
          new Date(d.updatedAt).toLocaleDateString('zh-CN')
    const ops =
      part === 'attachments'
        ? action('files', '管理附件')
        : book
          ? action('open', '打开') + action('archive', d.archived ? '取消归档' : '归档')
          : part === 'tags'
            ? action('graph', '标签图谱')
            : action('open', '查看') +
              action('tags', '添加标签') +
              action('move', '移动') +
              (part === 'broken'
                ? action('repair', '修复链接')
                : part === 'unreferenced'
                  ? action('incoming', '添加入链')
                  : action('link', '建立关联'))
    return `<li data-i="${i}"><div><strong>${rank ? offset + i + 1 + '. ' : ''}${esc(d.title)}</strong>
      ${rank ? `<b>${d.count} ${part === 'cited' ? '次' : '篇'}</b>` : part.startsWith('same') ? `<b>共 ${d.count} 篇</b>` : ''}
      <small>${meta}${d.archived ? ' · 已归档' : ''}${d.group ? ' · 同组 ' + esc(d.group.slice(-8)) : ''}</small>
      ${part === 'broken' ? `<code>第 ${d.line} 行 · ${esc(d.raw)}</code>` : ''}</div>
      <div>${ops}</div></li>`
  })
  return `${hints[part] ? '<p>' + hints[part] + '</p>' : ''}<ul>${rows.join('')}</ul>
    ${rows.length ? '' : '<p>本页暂无符合条件的记录。</p>'}
    ${
      offset || page.more
        ? `<footer><button data-op="prev" ${offset ? '' : 'disabled'}>上一页</button>
    第 ${1 + offset / 20} 页 <button data-op="next" ${page.more ? '' : 'disabled'}>下一页</button></footer>`
        : ''
    }`
}
