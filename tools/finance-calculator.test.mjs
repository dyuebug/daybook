import test from 'node:test'
import assert from 'node:assert/strict'
import { calculate } from '../frontend/pages/ledger/calculator.js'

test('四则运算保留中间精度，最终结果以分为单位四舍五入', () => {
  for (const [input, expected] of [
    ['.1+.2', '0.30'],
    ['1÷3×3', '1.00'],
    ['1.01/2', '0.51'],
    ['5 + (10 - 3.12) * 2', '18.76'],
    ['(2-3)/(1-3)', '0.50'],
    ['1000000000', '1000000000.00'],
  ])
    assert.equal(calculate(input), expected, input)
})

test('禁止无效、过小、过大或无法计算的金额', () => {
  for (const input of [
    '0',
    '1-2',
    '1/0',
    '1/(1-1)',
    '1/1000',
    '1.001',
    '1e3',
    '1+',
    '(1',
    '2 3',
    '2.2.3',
    '',
    '2'.repeat(101),
    '1000000000.01',
  ]) {
    assert.throws(() => calculate(input), Error, input)
  }
})
