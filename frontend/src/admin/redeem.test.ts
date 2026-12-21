import assert from 'node:assert/strict'
import test from 'node:test'
import { redeemCSV, gib } from './redeem.ts'

test('兑换码 CSV 带 BOM、转义引号并阻止公式注入', () => {
  const csv = redeemCSV(
    { id: 'b1', name: '=HYPERLINK("x")', kind: 'balance', amount: '500', currency: 'USD' },
    ['AAAAA-BBBBB-CCCCC-DDDDD'],
  )
  assert.ok(csv.startsWith('\ufeff"batch_id"'))
  assert.match(csv, /"'=HYPERLINK\(""x""\)"/)
  assert.match(csv, /"AAAAA-BBBBB-CCCCC-DDDDD"\r\n$/)
  assert.equal(csv.split('\r\n').length, 3)
})

test('GiB 换算为 Byte 整数，不经过浮点', () => {
  assert.equal(gib('1'), '1073741824')
  assert.equal(gib('0.5'), '536870912')
  assert.equal(gib('100'), '107374182400')
  for (const v of ['0', '-1', '1e3', '', '0.0001', 'abc']) assert.equal(gib(v), '')
})
