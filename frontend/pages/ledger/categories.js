import { show, modal } from '../../app/dialog.js'
import { btn, empty, esc, icon } from '../../shared/ui.js'
import { dialog, field, check } from '../../shared/forms.js'
import {
  activeAccounts,
  byId,
  catOptions,
  categoryName,
  enabledCategories,
  finance,
  iconField,
  itemOptions,
  select,
  symbol,
} from './api.js'

const formId = 'categories-category'
function categoryForm(ctx, item = {}) {
  const direction = item.direction || 'expense'
  const hasChildren = item.id && ctx.base.categories.some((c) => c.parentId === item.id)
  const parents = (dir) =>
    enabledCategories(ctx.base, dir).filter((c) => !c.parentId && c.id !== item.id && !hasChildren)
  const parentSelect = (dir) =>
    select('parentId', '上级分类', item.parentId || 0, [[0, '一级分类'], ...itemOptions(parents(dir))])
  const content =
    field('name', '分类名称', item.name || '', 'text', 'required autofocus maxlength="50"') +
    select(
      'direction',
      '收支方向',
      direction,
      [
        ['expense', '支出'],
        ['income', '收入'],
      ].filter(([d]) => !item.id || d === direction),
    ) +
    parentSelect(direction) +
    iconField(item, 'tag') +
    field('sortOrder', '排序', item.sortOrder || 0, 'number') +
    check('enabled', '启用此分类', item.enabled !== false)
  show(dialog(item.id ? '编辑分类' : '新增分类', content, formId), () => {
    const f = modal.querySelector('#' + formId)
    f.dataset.id = item.id || 0
    f.elements.direction.onchange = (e) => {
      f.elements.parentId.closest('label').outerHTML = parentSelect(e.target.value)
    }
  })
}
function categoriesView(ctx) {
  return ['expense', 'income']
    .map((direction) => {
      const rows = ctx.base.categories
        .filter((c) => c.direction === direction)
        .sort((a, b) => a.sortOrder - b.sortOrder || a.name.localeCompare(b.name, 'zh-CN'))
      return `<section class="ledger-category-group"><div class="section-title"><h3>${direction === 'expense' ? '支出分类' : '收入分类'} · ${rows.length}</h3>${btn('categories:new:' + direction, '新增分类', 'soft')}</div>
      ${
        rows.length
          ? rows
              .filter((c) => !c.parentId)
              .map((parent) => {
                const children = rows.filter((c) => c.parentId === parent.id)
                return `<article class="fp-panel"><div class="section-title"><h4>${symbol(parent, 'tag')}${esc(parent.name)}${parent.enabled ? '' : ' · 停用'}</h4><div class="fp-tools">${parent.enabled ? btn('categories:child:' + parent.id, icon('plus'), 'plain', '新增子分类') : ''}${btn('categories:edit:' + parent.id, icon('square-pen', 16), 'plain', '编辑')}${btn('categories:merge:' + parent.id, '合并', 'line')}</div></div>
       ${children.length ? `<div class="ledger-subcategories">${children.map((c) => `<div><span>${symbol(c, 'tag')} ${esc(c.name)}${c.enabled ? '' : ' · 停用'}</span><span>${btn('categories:edit:' + c.id, icon('square-pen', 14), 'plain', '编辑')}${btn('categories:merge:' + c.id, '合并', 'plain')}</span></div>`).join('')}</div>` : '<small>暂无二级分类</small>'}</article>`
              })
              .join('')
          : empty('ledger', '此方向还没有分类')
      }
    </section>`
    })
    .join('')
}
function rulesView(ctx) {
  const rows = ctx.base.rules || []
  const list = rows
    .map(
      (r) =>
        `<article class="fp-panel"><div class="section-title"><h3>“${esc(r.keyword)}” ${r.enabled ? '' : '· 停用'}</h3><div>${btn('categories:rule-edit:' + r.id, icon('square-pen', 16), 'plain', '编辑规则')}${btn('categories:rule-delete:' + r.id, icon('trash-2', 16), 'plain', '删除规则')}</div></div><small>${r.direction === 'income' ? '收入' : '支出'} → ${esc(categoryName(ctx.base, r.categoryId) || '分类已停用')}${r.accountId ? ' · ' + esc(byId(ctx.base.accounts, r.accountId)?.name || '账户') : ''} · 优先级 ${r.priority}</small></article>`,
    )
    .join('')
  return `<section><div class="section-title"><h2>自动分类规则</h2>${btn('categories:rule-new', '新增规则', 'primary')}</div><p>按关键词匹配交易事项或商户，可指定分类和默认账户。Agent 记账也会使用这些规则。</p>${list || empty('ledger', '暂时没有规则，可从分类或账单中添加')}</section>`
}
export function view(ctx) {
  return ctx.page === 'rules'
    ? rulesView(ctx)
    : `<section><div class="section-title"><h2>分类管理</h2>${btn('categories:new:expense', '新增支出分类', 'primary')}</div><p>已有流水的分类建议停用或合并，历史账单将保留。</p>${categoriesView(ctx)}</section>`
}
function ruleForm(ctx, item = {}) {
  const direction = item.direction || 'expense'
  const selectCategory = (dir) =>
    select(
      'categoryId',
      '目标分类',
      item.categoryId || '',
      [['', '请选择分类'], ...catOptions(ctx.base, enabledCategories(ctx.base, dir))],
      'required',
    )
  const content =
    field('keyword', '匹配关键词', item.keyword || '', 'text', 'required autofocus maxlength="50"') +
    select('direction', '方向', direction, [
      ['expense', '支出'],
      ['income', '收入'],
    ]) +
    selectCategory(direction) +
    select('accountId', '指定账户（可选）', item.accountId || 0, [
      [0, '沿用默认账户'],
      ...itemOptions(activeAccounts(ctx.base)),
    ]) +
    field('priority', '优先级', item.priority ?? 0, 'number') +
    check('enabled', '启用规则', item.enabled !== false)
  show(dialog(item.id ? '编辑自动分类规则' : '新增自动分类规则', content, 'categories-rule'), () => {
    const form = modal.querySelector('form')
    form.dataset.id = item.id || 0
    form.elements.direction.onchange = (e) => {
      form.elements.categoryId.closest('label').outerHTML = selectCategory(e.target.value)
    }
  })
}
export async function action(act, ctx) {
  const [cmd, arg] = act.split(':')
  if (cmd === 'new') return categoryForm(ctx, { direction: arg })
  if (cmd === 'child')
    return categoryForm(ctx, { direction: byId(ctx.base.categories, arg).direction, parentId: +arg })
  if (cmd === 'edit') return categoryForm(ctx, byId(ctx.base.categories, arg))
  if (cmd === 'merge') {
    const source = byId(ctx.base.categories, arg)
    const children = ctx.base.categories.some((c) => c.parentId === source.id)
    const candidates = enabledCategories(ctx.base, source.direction).filter(
      (c) => c.id !== source.id && c.parentId !== source.id && !(children && c.parentId),
    )
    if (!candidates.length) throw new Error('没有可合并到的分类')
    const content = select(
      'targetId',
      '合并到',
      '',
      [['', '请选择目标'], ...catOptions(ctx.base, candidates)],
      'required',
    )
    show(dialog('合并「' + esc(source.name) + '」', content, 'categories-merge'), () => {
      modal.querySelector('#categories-merge').dataset.id = source.id
    })
    return
  }
  if (cmd === 'rule-new') return ruleForm(ctx)
  if (cmd === 'rule-edit') return ruleForm(ctx, byId(ctx.base.rules, arg))
  if (cmd === 'rule-delete') {
    const r = byId(ctx.base.rules, arg)
    if (confirm(`删除“${r.keyword}”自动分类规则？`)) {
      await finance('rule/delete', { id: r.id })
      return ctx.saved('规则已删除')
    }
    return
  }
}
export async function submit(form, ctx) {
  const v = Object.fromEntries(new FormData(form)),
    el = form.elements
  if (form.id === 'categories-merge') {
    if (
      !confirm(
        '相关账单、子分类、预算、模板、周期任务和规则都将改为使用「' +
          categoryName(ctx.base, v.targetId) +
          '」，源分类将移除。确定合并？',
      )
    )
      return
    await finance('category/merge', { id: +form.dataset.id, targetId: +v.targetId })
    return ctx.saved('分类已合并，相关账单已更新')
  }
  if (form.id === 'categories-rule') {
    await finance('rule/save', {
      id: +form.dataset.id,
      keyword: v.keyword,
      direction: v.direction,
      categoryId: +v.categoryId,
      accountId: +v.accountId,
      priority: +(v.priority || 0),
      enabled: el.enabled.checked,
    })
    return ctx.saved('自动分类规则已保存')
  }
  await finance('category/save', {
    id: +form.dataset.id,
    name: v.name,
    direction: v.direction,
    parentId: +v.parentId,
    icon: v.icon,
    color: v.color,
    sortOrder: +(v.sortOrder || 0),
    enabled: el.enabled.checked,
  })
  return ctx.saved('分类已保存')
}
