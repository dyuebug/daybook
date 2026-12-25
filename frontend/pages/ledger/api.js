import { api, download } from '../../shared/api.js'
import { esc, icon } from '../../shared/ui.js'
import { s } from '../../shared/state.js'
import { cents, divide } from './periods.js'

export const finance = (path, body) => api('finance/' + path, body)
export const requestId = () =>
  crypto.randomUUID?.() ||
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) => n.toString(16).padStart(2, '0')).join('')
export const exportRows = (filters, format) =>
  download('finance/export?' + new URLSearchParams({ ...filters, format }), '日序账单.' + format)
export const types = {
  expense: '支出',
  income: '收入',
  transfer: '转账',
  refund: '退款',
  borrow: '借入',
  lend: '借出',
  repay: '还款',
  collect: '收回借款',
  adjustment: '校准',
}

export const byId = (rows, id) => rows.find((item) => item.id === +id)
export const enabledCategories = (base, direction) =>
  base.categories.filter(
    (c) =>
      c.enabled &&
      (!direction || c.direction === direction) &&
      (!c.parentId || byId(base.categories, c.parentId)?.enabled),
  )
export const activeAccounts = (base) => base.accounts.filter((a) => !a.archived && a.kind !== 'history')
export function categoryName(base, id) {
  const c = byId(base.categories, id)
  return c ? (c.parentId ? (byId(base.categories, c.parentId)?.name ?? '') + ' / ' : '') + c.name : ''
}

const group = new Intl.NumberFormat('zh-CN')
export function currency(value, settings = {}) {
  if (settings.privacy) return '••••'
  const precision = [0, 1, 2].includes(settings.precision) ? settings.precision : 2
  const amount = typeof value === 'bigint' ? value : cents(value)
  const scaled = divide(amount, 10n ** BigInt(2 - precision))
  const abs = scaled < 0n ? -scaled : scaled
  const unit = 10n ** BigInt(precision)
  return (
    (scaled < 0n ? '−¥' : '¥') +
    group.format(abs / unit) +
    (precision ? '.' + String(abs % unit).padStart(precision, '0') : '')
  )
}

// 首页、全局日历和统计仍使用兼容投影，金额在计算前统一还原为分。
export const projectedTotal = (rows) => rows.reduce((sum, r) => sum + cents(r.amount), 0n)
export const projectedPrivacy = () =>
  !s.local && sessionStorage.getItem('ledger-private') !== null
    ? sessionStorage.getItem('ledger-private') === '1'
    : s.ledgerPrivacy
export const projectedMoney = (value) =>
  currency(value, { privacy: projectedPrivacy(), precision: s.ledgerPrecision })

export const select = (name, title, value, options, attrs = '') =>
  `<label>${title}<select name="${name}" ${attrs}>${options
    .map(
      ([key, label]) =>
        `<option value="${esc(key)}" ${String(key) === String(value) ? 'selected' : ''}>${esc(label)}</option>`,
    )
    .join('')}</select></label>`

export const itemOptions = (rows) => rows.map((item) => [item.id, item.name])
export const catOptions = (base, rows) => rows.map((item) => [item.id, categoryName(base, item.id)])
export const colors = (value, fallback = '#12654e') => (/^#[a-f0-9]{6}$/i.test(value) ? value : fallback)
const graphics = {
  wallet: '钱包',
  banknote: '现金',
  'credit-card': '信用卡',
  landmark: '银行',
  smartphone: '手机',
  tag: '标签',
  utensils: '餐饮',
  coffee: '咖啡',
  car: '交通',
  'shopping-bag': '购物',
  house: '住房',
  'gamepad-2': '娱乐',
  pill: '医疗',
  'book-open': '学习',
  gift: '礼物',
  dumbbell: '运动',
  target: '目标',
  leaf: '其他',
}
const defaults = {
  __proto__: null,
  cash: 'banknote',
  bank: 'landmark',
  wechat: 'smartphone',
  alipay: 'smartphone',
  credit: 'credit-card',
  人情: 'gift',
  通讯: 'smartphone',
}
function graphic(item, fallback) {
  if (Object.hasOwn(graphics, item?.icon)) return item.icon
  return (
    Object.keys(graphics).find((k) => graphics[k] === item?.name) ||
    defaults[item?.kind] ||
    defaults[item?.name] ||
    fallback
  )
}
export function iconField(item, fallback = 'wallet') {
  return (
    '<div class="pair">' +
    select('icon', '图标', graphic(item, fallback), Object.entries(graphics)) +
    '<label>颜色<input type="color" name="color" value="' +
    colors(item.color) +
    '"></label></div>'
  )
}
export function symbol(item, fallback = 'wallet') {
  const name = graphic(item, fallback)
  return `<span class="symbol" style="--accent:${colors(item?.color)};--tint:${colors(item?.color)}14">${icon(name)}</span>`
}
