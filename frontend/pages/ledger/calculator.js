import { decimal } from './periods.js'

// 用有理数保留四则运算的中间精度，只在最终换算为分时四舍五入。
const invalid = () => {
  throw new Error('请输入有效金额或四则运算，每个金额最多两位小数')
}

export function calculate(input) {
  const text = String(input).trim().replaceAll('×', '*').replaceAll('÷', '/')
  if (!text || text.length > 100) invalid()
  let pos = 0
  function peek() {
    while (text[pos] === ' ') pos++
    return text[pos]
  }
  function atom() {
    if (peek() === '(') {
      pos++
      const value = sum()
      if (peek() !== ')') invalid()
      pos++
      return value
    }
    const number = text.slice(pos).match(/^(?:\d+(?:\.\d{1,2})?|\.\d{1,2})/)?.[0]
    if (!number) invalid()
    pos += number.length
    const [yuan, jiao = ''] = number.split('.')
    return [BigInt(yuan + jiao.padEnd(2, '0')), 100n]
  }
  function product() {
    let [a, b] = atom()
    while (peek() === '*' || peek() === '/') {
      const divide = text[pos++] === '/'
      const [c, d] = atom()
      if (divide && c === 0n) throw new Error('除数不能为零')
      a *= divide ? d : c
      b *= divide ? c : d
    }
    return [a, b]
  }
  function sum() {
    let [a, b] = product()
    while (peek() === '+' || peek() === '-') {
      const plus = text[pos++] === '+'
      const [c, d] = product()
      a = a * d + (plus ? 1n : -1n) * b * c
      b *= d
    }
    return [a, b]
  }
  const [a, b] = sum()
  if (peek() !== undefined) invalid()
  if (a * b <= 0n) throw new Error('金额必须大于零')
  const cents = (a * 200n + b) / (2n * b)
  if (!cents) throw new Error('金额不能低于一分钱')
  if (cents > 100_000_000_000n) throw new Error('金额不能超过 10 亿元')
  return decimal(cents)
}
