import { show, modal } from '../../app/dialog.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { dialog, field, check } from '../../shared/forms.js'
import { download } from '../../shared/api.js'
import { base64 } from '../../shared/images.js'
import {
  activeAccounts,
  byId,
  categoryName,
  exportRows,
  finance,
  itemOptions,
  requestId,
  select,
  types,
} from './api.js'

const fields = {
  date: '日期',
  time: '时间',
  type: '类型',
  amount: '金额',
  account: '账户',
  toAccount: '转入账户',
  category: '分类',
  title: '事项',
  merchant: '商户',
  note: '备注',
  tags: '标签',
  fee: '手续费',
  party: '借贷对象',
  dueDate: '到期日期',
  stats: '计入统计',
  budget: '计入预算',
}
const fileData = new WeakMap()
function settingsForm(ctx) {
  const s = ctx.base.settings
  const accounts = itemOptions(activeAccounts(ctx.base))
  const content =
    select('defaultAccountId', '默认支出账户', s.defaultAccountId, accounts) +
    select('incomeAccountId', '默认收入账户', s.incomeAccountId, accounts) +
    select('defaultType', '默认记账类型', s.defaultType, [
      ['expense', '支出'],
      ['income', '收入'],
      ['transfer', '转账'],
    ]) +
    select('precision', '人民币金额显示精度', s.precision, [
      [0, '整数'],
      [1, '一位小数'],
      [2, '两位小数'],
    ]) +
    '<div class="pair">' +
    field('monthStart', '账期起始日', s.monthStart, 'number', 'min="1" max="31" required') +
    select('weekStart', '每周起始日', s.weekStart, [
      [1, '周一'],
      [2, '周二'],
      [3, '周三'],
      [4, '周四'],
      [5, '周五'],
      [6, '周六'],
      [7, '周日'],
    ]) +
    '</div>' +
    field(
      'timezone',
      '账本时区（如 Local、Asia/Shanghai）',
      s.timezone || 'Local',
      'text',
      'required maxlength="64"',
    ) +
    '<div class="pair">' +
    field('incomeColor', '收入颜色', s.incomeColor, 'color') +
    field('expenseColor', '支出颜色', s.expenseColor, 'color') +
    '</div>' +
    check('privacy', '隐藏金额', s.privacy) +
    check('reminders', '启用记账提醒', s.reminders) +
    check('budgetAlerts', '启用预算提醒', s.budgetAlerts) +
    check('allowModel', '允许模型参与记账解析与分类', s.allowModel) +
    '<small>启用后，输入的记账内容可能发送至已配置的模型服务。财务助手仍需逐次勾选授权。关闭后仍可使用本地分析、规则解析和手动记账。</small>'
  show(dialog('记账设置', content, 'data-settings'))
}

function mappingForm(ctx, result, payload) {
  const mapping = result.mapping || {},
    headers = result.headers || []
  const options = [['', '不导入'], ...headers.map((x) => [x, x])]
  const rows = result.rows || []
  const bad = rows.filter((r) => r.error || r.duplicate).length
  const summary = (skip) =>
    `共 ${rows.length} 条 · 可导入 ${rows.length - skip} 条 · 预计跳过 ${skip} 条。调整映射后请更新预览。`
  const content =
    '<div class="fp-pair">' +
    Object.entries(fields)
      .map(([key, label]) => select('m_' + key, label, mapping[key] || '', options))
      .join('') +
    '</div>' +
    '<p data-import-summary>' + summary(bad) + '</p>' +
    '<div class="ledger-import-preview">' +
    rows
      .map(({ error, duplicate, subscription, conflict, transaction: t }, i) => {
        const account = byId(ctx.base.accounts, t.accountId)?.name
        const info = [t.date, types[t.type], t.title, categoryName(ctx.base, t.categoryId), account].filter(
          Boolean,
        )
        const amount = /^-?\d+(\.\d{1,2})?$/.test(t.amount) ? ctx.money(t.amount) : '金额无效'
        return (
          '<div class="' +
          (error || duplicate ? 'bad' : '') +
          '"><b>' +
          (i + 2) +
          ' · ' +
          esc(info.join(' · ')) +
          '</b><span>' +
          amount +
          '</span><small>' +
          esc(error || subscription || (duplicate ? '疑似重复' : '可导入')) +
          (conflict ? '<label><input type="checkbox" data-separate="' + (i + 2) + '">确认是另一笔支出，仍然导入</label>' : '') +
          '</small></div>'
        )
      })
      .join('') +
    '</div>'
  show(dialog('导入预览', content, 'data-import-map', '确认导入', btn('data:refresh', '更新预览', 'line')), () => {
    const form = modal.querySelector('form')
    fileData.set(form, payload)
    const validate = (valid) => {
      form.dataset.valid = valid ? '1' : '0'
      form.querySelector('.primary').disabled = !valid
    }
    validate(bad !== rows.length)
    form.onchange = (event) => {
      if (event.target.name.startsWith('m_')) {
        form.dataset.remap = '1'
        return validate(false)
      }
      if (!event.target.dataset.separate) return
      const overrides = [...form.querySelectorAll('[data-separate]:checked')]
      payload.separate = Object.fromEntries(overrides.map((el) => [el.dataset.separate, true]))
      const skip = bad - overrides.length
      form.querySelector('[data-import-summary]').textContent = summary(skip)
      event.target.closest('div').classList.toggle('bad', !event.target.checked)
      if (!form.dataset.remap) validate(skip !== rows.length)
    }
  })
}
async function preview(form, ctx, payload) {
  const result = await finance('import/preview', payload)
  if (modal.open && form.isConnected) mappingForm(ctx, result, payload)
}
function settingsView(ctx) {
  const s = ctx.base.settings
  const shortcut = (key, label) => btn('book:' + key, label, 'line')
  return (
    '<section><div class="section-title"><h2>记账设置</h2>' +
    (ctx.local ? btn('data:settings', '编辑设置', 'primary') : '仅电脑端可修改') +
    '</div>' +
    '<p>默认支出账户 ' +
    esc(byId(ctx.base.accounts, s.defaultAccountId)?.name) +
    ' · 默认收入账户 ' +
    esc(byId(ctx.base.accounts, s.incomeAccountId)?.name) +
    '<br>人民币 · 显示 ' +
    s.precision +
    ' 位小数 · 每月 ' +
    s.monthStart +
    ' 日开始 · ' +
    esc(s.timezone) +
    '<br>模型解析与分类' +
    (s.allowModel ? '已授权' : '未授权') +
    '</p>' +
    '<div class="book-actions">' +
    shortcut('accounts', '账户管理') +
    shortcut('categories', '分类管理') +
    shortcut('rules', '自动分类') +
    shortcut('templates', '记账模板') +
    shortcut('data', '备份与导入') +
    shortcut('trash', '回收站') +
    '</div></section>'
  )
}
export function view(ctx) {
  if (ctx.page === 'settings') return settingsView(ctx)
  if (!ctx.local) return '<section><h2>数据管理</h2><p>请在电脑端管理导入、导出和备份。</p></section>'
  const batches = ctx.base.batches
    .map(
      (b) =>
        '<div class="book-day"><b>' +
        esc(b.name) +
        '</b><small>' +
        esc(b.date) +
        ' · ' +
        b.count +
        ' 条</small>' +
        (b.undone ? '已撤销' : btn('data:undo:' + b.id, '撤销导入', 'line')) +
        '</div>',
    )
    .join('')
  return (
    '<section><div class="section-title"><h2>数据管理</h2>' +
    btn('book:trash', '回收站', 'line') +
    '</div>' +
    '<div class="fp-grid"><article class="fp-panel"><h3>导出账单</h3><p>下载所有有效流水，或在账单明细页按日期、账户、分类筛选后导出。</p><div class="book-actions">' +
    btn('data:export:csv', '全部 CSV', 'line') +
    btn('data:export:xlsx', '全部 Excel', 'line') +
    btn('book:transactions', '筛选导出', 'soft') +
    '</div></article>' +
    '<article class="fp-panel"><h3>导入账单</h3><p>支持 CSV 与 XLSX。请核对账户、分类和重复行后再导入。</p><div class="book-actions">' +
    btn('data:template', '下载 CSV 模板', 'line') +
    btn('data:import', '选择文件', 'primary') +
    '</div></article>' +
    '<article class="fp-panel"><h3>完整备份</h3><p>备份含账户、分类、规则、账单、设置与附件，请妥善保管。</p>' +
    btn('data:backup', icon('download', 16) + '下载完整备份', 'soft') +
    '</article>' +
    '<article class="fp-panel"><h3>恢复备份</h3><p>恢复会覆盖当前个人账本。建议先下载当前备份。</p>' +
    btn('data:restore', '从备份恢复', 'line') +
    '</article></div></section>' +
    '<section><h2>导入历史</h2>' +
    (batches || '<p>暂无导入批次</p>') +
    '</section>'
  )
}
export async function action(act, ctx) {
  const [cmd, arg] = act.split(':')
  switch (cmd) {
    case 'settings':
      return settingsForm(ctx)
    case 'export':
      return exportRows({}, arg)
    case 'backup':
      return download('finance/backup', '日序个人账本备份.zip')
    case 'restore':
      return show(
        dialog(
          '恢复个人账本',
          '<label>备份文件（ZIP，最大 64 MB）<input name="file" type="file" accept=".zip" required></label>' +
            '<p>当前账户、账单、附件、分类、规则、预算、借贷、周期、订阅、储蓄、模板、导入历史和记账设置均将替换。恢复后需重新授权财务模型。其他日序数据不受影响。</p>',
          'data-restore',
          '确认覆盖并恢复',
        ),
      )
    case 'import':
      return show(
        dialog(
          '导入账单',
          '<label>选择 CSV / XLSX 文件<input name="file" type="file" accept=".csv,.xlsx" required></label>' +
            '<small>文件最大 8 MB，不超过 10,000 条。日期使用 YYYY-MM-DD，类型可填支出、收入、转账、借入或借出，分类可用一级/二级。退款和还款需在账本内关联原交易。</small>',
          'data-import',
          '预览并映射',
        ),
      )
    case 'refresh': {
      const form = modal.querySelector('form')
      const values = Object.fromEntries(new FormData(form))
      const mapping = Object.fromEntries(Object.keys(fields).map((k) => [k, values['m_' + k]]))
      return preview(form, ctx, { ...fileData.get(form), mapping, separate: {} })
    }
    case 'undo':
      if (!confirm('将此批次导入的账单移入回收站并同步更新余额、预算和统计，确定继续？')) return
      await finance('import/undo', { id: +arg })
      return ctx.saved('已撤销此批次')
    case 'template': {
      const link = document.createElement('a')
      link.href = URL.createObjectURL(
        new Blob(['\ufeff' + Object.values(fields).join(',') + '\r\n'], { type: 'text/csv;charset=utf-8' }),
      )
      link.download = '日序账单导入模板.csv'
      link.click()
      setTimeout(() => URL.revokeObjectURL(link.href), 60000)
    }
  }
}

export async function submit(form, ctx) {
  const values = Object.fromEntries(new FormData(form))
  if (form.id === 'data-settings') {
    const payload = { ...ctx.base.settings, ...values }
    for (const key of ['defaultAccountId', 'incomeAccountId', 'precision', 'monthStart', 'weekStart'])
      payload[key] = +values[key]
    for (const key of ['privacy', 'allowModel', 'reminders', 'budgetAlerts']) payload[key] = !!values[key]
    await finance('settings', payload)
    return ctx.saved('记账设置已保存')
  }
  if (form.id === 'data-import-map') {
    if (form.dataset.valid !== '1') throw new Error('请先更新预览，并确认存在可导入的账单')
    if (!confirm('确定导入预览中的有效账单？重复和错误行将跳过。')) return
    const committed = await finance('import/commit', fileData.get(form))
    return ctx.saved('导入完成，新增 ' + committed.count + ' 条，跳过 ' + committed.skipped + ' 条')
  }
  const file = values.file
  const restore = form.id === 'data-restore'
  if (!file?.size || !(restore ? /\.zip$/i : /\.(csv|xlsx)$/i).test(file.name))
    throw new Error('文件为空或格式错误')
  if (file.size > (restore ? 64 : 8) * 1024 * 1024) throw new Error('文件超出大小限制')
  const data = base64(new Uint8Array(await file.arrayBuffer()))
  if (!restore) return preview(form, ctx, { name: file.name, data, requestId: requestId(), mapping: {} })
  if (!confirm('恢复会覆盖当前个人账本，操作无法撤销。确认已备份并继续？')) return
  await finance('restore-backup', { data, confirm: true })
  return ctx.saved('账本已从备份恢复')
}
