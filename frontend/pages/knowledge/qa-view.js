import { esc, icon } from '../../shared/ui.js'

export const scopeNames = {
  document: '当前文档',
  folder: '当前目录',
  book: '当前知识库',
  books: '指定知识库',
  tags: '指定标签',
  all: '全部获准知识库',
}
const time = (t) => new Date(t).toLocaleString('zh-CN', { dateStyle: 'short', timeStyle: 'short' })
export const option = (id, name) => `<option value="${esc(id)}">${esc(name)}</option>`
export const modelName = (m) => (m.local ? '本机' : '远程') + ' · ' + m.name + ' / ' + m.model
export const action = (key, text, glyph = '', cls = '') =>
  `<button type="button" data-qa="${key}" class="${cls}">${glyph ? icon(glyph, 16) : ''}${text}</button>`
export const choices = (items, ids) =>
  items
    .map(
      (item) =>
        `<label><input type="checkbox" value="${esc(item.id)}" ${ids.includes(item.id) ? 'checked' : ''}>${esc(item.name)}</label>`,
    )
    .join('')

export function shell(panel) {
  return `<div class="qa-main">
    <div class="qa-nav">
      ${action('sessions', '会话', 'panel-left')}${action('new', '新建', 'plus')}
      <span></span>${action('policy', '权限', 'settings')}
      ${panel ? action('close', '关闭', 'x') : '<button data-kb="ai">AI 设置</button>'}
    </div>
    <div class="qa-options">
      <select data-qa="model" aria-label="模型"></select>
      <select data-qa="mode" aria-label="问答模式">${option('strict', '严格知识库')}${option('mixed', '结合通用知识')}</select>
      <select data-qa="scope" aria-label="检索范围">${Object.entries(scopeNames)
        .filter(([k]) => panel || ['books', 'tags', 'all'].includes(k))
        .map(([k, v]) => option(k, v))
        .join('')}</select>
      ${action('choose', '选择')}
    </div>
    <div class="qa-log" role="log" aria-label="消息列表"></div>
    <div class="qa-footer">
      <div data-qa="notice" role="status"></div>
      <div class="qa-input"><textarea rows="2" data-qa="question" aria-label="输入问题" placeholder="向知识库提问…" maxlength="8192"></textarea>
      ${action('send', '发送', '', 'primary')}${action('stop', '停止')}</div>
      <small data-qa="hint"></small>
    </div>
  </div>
  <div class="qa-shade" data-qa="dismiss"></div>
  <div class="qa-history" role="region" aria-label="历史会话">
    <div class="qa-head"><b>历史会话</b>${action('dismiss', '收起', 'panel-left')}</div>
    <div class="qa-list"></div>
    <div class="qa-privacy"><label><input type="checkbox" data-qa="history">保存新会话</label>
    <small>开启会保存问答和原文片段，随知识库备份保留。删除原文后需单独删除会话。切换会新建对话。</small></div>
  </div>
  <div class="qa-evidence" role="region" aria-label="检索来源">
    <div class="qa-head"><b>检索来源</b>${action('dismiss', '关闭', 'x')}</div>
    <div class="qa-docs"></div>
  </div>`
}

export function sessions(rows, current) {
  return (
    rows
      .map(
        (
          r,
        ) => `<div data-id="${esc(r.id)}" role="group" aria-label="${esc(r.name)}" class="qa-item ${r.id === current ? 'qa-active' : ''}">
    <button type="button" data-qa="session" aria-current="${r.id === current}"><bdi>${esc(r.name)}</bdi><small>${time(r.updatedAt)}</small></button>
    ${action('rename', '重命名')}${action('delete', '删除')}</div>`,
      )
      .join('') || '<small>暂无历史会话</small>'
  )
}

export function sources(rows, preview = false) {
  return (
    rows
      .map(
        (r, i) => `<div class="qa-snippet">
    ${preview ? '<b>' : '<button type="button" data-qa="source" data-index="' + i + '">'}
    [${i + 1}] ${esc(r.title)}${preview ? '</b>' : '</button>'}
    <small>${preview ? '' : esc(r.bookName) + ' · '}${esc(r.section || '正文')}</small>
    ${preview ? '' : '<small>' + time(r.updatedAt) + ' · r' + esc(r.revision) + '</small>'}
    ${r.stale ? '<strong>来源已变更或已删除</strong>' : ''}
    <div>${esc(r.text)}</div></div>`,
      )
      .join('') || '<small>本次未检索到可用片段</small>'
  )
}

// 只把服务器结果中的有效编号变为按钮。不解析 Markdown、HTML 或模型返回的 URL。
export function answerHTML(text, count) {
  return esc(text).replace(/\[([1-9]\d*)\]/g, (ref, n) =>
    Number(n) <= count ? `<button type="button" data-qa="citation" data-index="${n - 1}">${ref}</button>` : ref,
  )
}

export function message(turn, i, panel) {
  const stale = turn.sources.some((s) => s.stale)
  return `<div class="qa-turn" data-turn="${i}"><div class="qa-query">${esc(turn.question)}</div>
    <small>${esc(turn.model)} · ${turn.mode === 'mixed' ? '混合' : '严格'} · ${scopeNames[turn.scope.kind]} · ${time(turn.createdAt)}</small>
    <div data-qa="answer">${answerHTML(turn.answer, turn.sources.length)}</div>
    ${turn.warning ? '<small>' + esc(turn.warning) + '</small>' : ''}
    ${stale ? '<strong>部分来源可能已经变化，请核对快照。</strong>' : ''}
    <div class="qa-buttons">${action('sources', '来源 ' + turn.sources.length, 'book-open')}${action('copy', '复制', 'copy')}
    ${action('retry', '重新生成', 'refresh-cw')}${action('save', '存为文档', 'file-plus')}${panel ? action('insert', '插入当前文档') : ''}</div></div>`
}

export function welcome(enabled, doc) {
  return `<div class="qa-welcome">${icon('brain', 34)}<h2>${enabled ? '想从资料中了解什么？' : '先启用知识库 AI'}</h2>
    <p>${enabled ? '严格模式只依据检索片段回答，点击编号可回到原文。' : '在 AI 设置里添加模型并开启服务，即可提问。'}</p>
    ${doc ? '<small>当前文档 · ' + esc(doc.title) + '</small>' : ''}
    ${enabled ? '' : '<button data-kb="ai" class="primary">打开 AI 设置</button>'}</div>`
}
