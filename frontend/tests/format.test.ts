import { test } from 'node:test'
import assert from 'node:assert/strict'
import { fixedMoney, safeNext, scaled } from '../src/format.ts'
test('金额在大整数及零、三位小数货币中保留精度', () => {
  assert.equal(fixedMoney('9223372036854775807', 'USD', 'en'), '$92,233,720,368,547,758.07')
  assert.match(fixedMoney('700', 'JPY', 'en'), /700$/)
  assert.match(fixedMoney('-415', 'KWD', 'en'), /0\.415$/)
  assert.equal(scaled('1024', 1024, ['B', 'KiB'], 'en'), '1 KiB')
})
test('登录后仅返回同一权限域的本地地址', () => {
  for (const url of [
    '//evil.test',
    '/app/../../admin',
    '/admin',
    '/app\\example',
    'https://example.test',
  ])
    assert.equal(safeNext(url), '/app')
  assert.equal(safeNext('/app/shop?plan=x'), '/app/shop?plan=x')
  assert.equal(safeNext('/pay/1', true), '/admin')
})
