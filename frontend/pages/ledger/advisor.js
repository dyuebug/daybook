import { btn, esc, icon } from '../../shared/ui.js'
import { cents } from './periods.js'
import { finance } from './api.js'

const examples = [
  ['查看收支', 'wallet', '近30天收入和支出是多少？', '本月餐饮花了多少？', '微信零钱余额和本月流水', '本月钱都花在哪了？'],
  ['总结与对比', 'chart-no-axes-combined', '上个月的财务总结', '今年的财务总结', '本月收支同比和环比'],
  ['消费习惯', 'repeat-2', '有哪些固定支出？', '本月有异常消费吗？'],
  ['计划与预测', 'target', '今年储蓄目标30000元，完成了多少？', '本月预算执行情况', '预测下个月的支出', '我的储蓄目标进度如何？'],
]

function topics() {
  return examples.map(([name, symbol, ...questions], group) => `
    <div><h3>${icon(symbol, 17)}${name}</h3>
      ${questions.map((q, i) => btn('advisor:sample:' + group + ':' + i, esc(q) + icon('arrow-up-right', 15))).join('')}
    </div>`).join('')
}

function permission(ctx) {
  if (!ctx.local) return '<small>配对设备仅使用本地查询。</small>'
  if (!ctx.base.settings.allowModel) {
    return `<small>本次仅在本机分析。${btn('book:settings', '管理模型授权')}</small>`
  }
  return `<label class="toggle"><input type="checkbox" name="useModel" autocomplete="off">
    <span>本次允许使用已配置的模型<small>仅发送问题关键词、查询范围类型和汇总结论，不发送原文、金额或账单明细。</small></span></label>`
}

export function view(ctx) {
  if (ctx.privacy) return `<section class="advisor-privacy">
    ${icon('eye-off', 24)}<h2>财务助手</h2>
    <p>隐私模式已隐藏查询和分析结果。</p>
    ${btn('book-private', '显示金额并使用财务助手', 'soft')}</section>`
  return `<div class="advisor">
    <section class="advisor-search">
      <div class="section-title">${icon('sparkle', 21)}<h2>财务助手</h2>
        <small>${icon('shield-check', 16)}只读查询</small></div>
      <form id="advisor-query" autocomplete="off">
        <div class="advisor-field">
          <input type="text" name="question" aria-label="财务问题" maxlength="300" required spellcheck="false"
            placeholder="例如，本月餐饮花了多少？" enterkeyhint="search">
          <button type="submit" class="primary">${icon('search', 17)}查询</button>
        </div>
        ${permission(ctx)}
      </form>
    </section>
    <div id="advisor-result" aria-live="polite"></div>
    <section class="advisor-topics">
      <div class="section-title"><h2>常用问题</h2><small>选择问题后可修改日期、账户或目标金额</small></div>
      <div class="advisor-groups">${topics()}</div>
    </section>
  </div>`
}

// 跳转条件由固定报表生成，页面只调用已有的只读明细或账单筛选入口。
function drill(filter) {
  if (filter.id) return 'entries:detail:' + encodeURIComponent(filter.id)
  return 'advisor:filter:' + encodeURIComponent(JSON.stringify(filter))
}

function metric(item, ctx) {
  const value = item.money ? ctx.money(item.value) : esc(item.value)
  const body = `<span>${esc(item.label)}${item.filter ? icon('arrow-up-right', 15) : ''}</span><b>${value}</b>`
  return item.filter ? btn(drill(item.filter), body) : `<div>${body}</div>`
}

function table(result, ctx) {
  if (!result.rows?.length) return ''
  const clickable = result.rows.some((row) => row.filter)
  const headings = result.columns.map((label) => `<th scope="col">${esc(label)}</th>`).join('')
  const content = result.rows.map(({ cells, filter }) => {
    const columns = cells.map((cell, i) => {
      const money = result.moneyColumns?.includes(i) && /^-?\d+(\.\d{1,2})?$/.test(cell)
      return `<td data-label="${esc(result.columns[i])}" class="${money ? 'advisor-amount' : ''}">${money ? ctx.money(cell) : esc(cell)}</td>`
    }).join('')
    const link = filter ? btn(drill(filter), '明细' + icon('chevron-right', 14)) : ''
    return `<tr>${columns}${clickable ? '<td class="advisor-link">' + link + '</td>' : ''}</tr>`
  }).join('')
  return `<div class="advisor-table${clickable ? ' has-details' : ''}" tabindex="0" role="region" aria-label="数据明细">
    <table><thead><tr>${headings}${clickable ? '<th scope="col">账单</th>' : ''}</tr></thead>
    <tbody>${content}</tbody></table></div>`
}

function chart({ chart: items, kind, columns }, ctx) {
  if (!items?.length) return ''
  const values = items.map((item) => cents(item.value))
  const high = values.reduce((max, n) => n > max ? n : max, 0n)
  const low = values.reduce((min, n) => n < min ? n : min, 0n)
  if (high === low) return ''
  const scale = (n) => Number(n * 10000n / (high - low)) / 100
  const bars = items.map(({ label, value, money, filter }, i) => {
    const width = Math.abs(scale(values[i]))
    const left = scale(-low) - (values[i] < 0n ? width : 0)
    const bar = `<span>${esc(label)}</span>
      <span class="advisor-track"><i style="left:${left}%;width:${width}%" class="${values[i] < 0n ? 'negative' : ''}"></i></span>
      <b>${money ? ctx.money(value) : esc(value)}</b>`
    return filter ? btn(drill(filter), bar) : `<div>${bar}</div>`
  }).join('')
  const heading = kind === 'forecast' ? '历史账期净支出'
    : columns?.[0] === '分类' ? '分类净支出'
    : kind === 'summary' ? (items[0].filter?.flow === 'income' ? '收入趋势' : '净支出趋势') : ''
  return `${heading ? '<h3>' + heading + '</h3>' : ''}<div class="advisor-chart" style="--zero:${scale(-low)}%">${bars}</div>`
}

function resultMarkup(result, ctx, question) {
  const dates = result.from === result.to ? result.from : [result.from, result.to].filter(Boolean).join(' 至 ')
  const metrics = result.metrics?.map((item) => metric(item, ctx)).join('')
  return `<section class="advisor-answer">
    <div class="section-title"><h2>${esc(result.title || '查询结果')}</h2>
      ${result.estimated ? '<span class="advisor-estimate">估算</span>' : ''}
      <small>${esc(dates)} · ${result.method === 'model' ? '模型辅助 · 本地计算' : '本地计算'}</small></div>
    <small>本次提问 · ${esc(question)}</small>
    ${result.modelNotice ? '<small>' + esc(result.modelNotice) + '</small>' : ''}
    ${result.summary ? '<p>' + esc(result.summary) + '</p>' : ''}
    ${result.explanation ? '<p class="advisor-explanation"><b>模型解读</b>' + esc(result.explanation) + '</p>' : ''}
    ${result.notice ? '<p class="advisor-notice">' + esc(result.notice) + '</p>' : ''}
    ${metrics ? '<div class="advisor-metrics">' + metrics + '</div>' : ''}
    ${chart(result, ctx)}
    ${table(result, ctx)}
    ${result.kind === 'savings' ? btn('book:savings', '查看储蓄目标' + icon('arrow-up-right', 15), 'soft') : ''}
    ${result.basis ? '<small class="advisor-basis"><b>计算依据</b>' + esc(result.basis) + '</small>' : ''}
  </section>`
}

export function action(cmd, ctx) {
  const [op, key, index] = cmd.split(':')
  if (op === 'filter') return ctx.filter(JSON.parse(decodeURIComponent(key)))
  const form = document.querySelector('#advisor-query')
  if (!form || form.dataset.saving || op !== 'sample') return
  const field = form.elements.question
  field.value = examples[key][Number(index) + 2]
  form.dataset.dirty = '1'
  document.querySelector('#advisor-result').replaceChildren()
  field.focus()
  field.select()
  form.scrollIntoView({ block: 'nearest' })
}

export async function submit(form, ctx) {
  const result = document.querySelector('#advisor-result')
  const { question: text, useModel } = form.elements
  const question = text.value.trim()
  if (!question) {
    result.innerHTML = '<section role="alert">请写下想查询的财务问题，或选择下方示例。</section>'
    text.focus()
    return
  }
  const allowed = Boolean(ctx.local && ctx.base.settings.allowModel && useModel?.checked)
  // 避免全局定时刷新清掉正在查看的结果，离开页面后不保留问题。
  form.dataset.dirty = '1'
  if (useModel) {
    useModel.checked = false
    useModel.disabled = true
  }
  text.readOnly = true
  result.setAttribute('aria-busy', 'true')
  result.innerHTML = '<section role="status">正在核对账单并分析…</section>'
  try {
    const response = await finance('advisor', { question, useModel: allowed })
    if (form.isConnected) result.innerHTML = resultMarkup(response, ctx, question)
  } catch (err) {
    if (err.message === 'PAIR') throw err
    result.innerHTML = `<section role="alert">${esc(err.message || '查询失败，请重试')}</section>`
  } finally {
    result.removeAttribute('aria-busy')
    text.readOnly = false
    if (useModel) useModel.disabled = false
  }
}
