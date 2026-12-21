import { test } from 'node:test'
import assert from 'node:assert/strict'
import { clientScheme, clients, deviceID, importAddress } from './imports.ts'

test('各客户端使用相同的手动订阅地址，名称与 URL 只编码一次', () => {
  const name = '计划 A #1 + B & C'
  for (const { format } of clients) {
    if (format === 'links') {
      assert.equal(clientScheme(format, 'https://panel.example.test/x', name), '')
      continue
    }
    const address = importAddress('https://panel.example.test:4433', format, 'test_-token')
    assert.equal(
      address,
      'https://panel.example.test:4433/api/v1/subscription/import/' + format + '/test_-token',
    )
    const parsed = new URL(clientScheme(format, address, name))
    assert.equal(parsed.searchParams.get('url'), address)
    assert.equal(parsed.protocol, format + ':')
    assert.equal(decodeURIComponent(parsed.hash.slice(1)), format === 'sing-box' ? name : '')
    assert.equal(
      parsed.host + parsed.pathname,
      format === 'sing-box'
        ? 'import-remote-profile'
        : format === 'clash'
          ? 'install-config'
          : '/install-config',
    )
  }
})
test('拒绝异常令牌，避免注入路径、查询参数或片段', () => {
  for (const value of ['', '../feed', '?x=1', 'a&url=https://example.org', 'test#1', 'a%2fb'])
    assert.throws(() => importAddress('https://panel.example.test', 'clash', value))
})
test('每个订阅的本机标识独立且可复用', () => {
  const values = new Map<string, string>()
  const storage = {
    getItem: (k: string) => values.get(k) ?? null,
    setItem: (k: string, v: string) => values.set(k, v),
  }
  const first = deviceID(storage, 'first')
  assert.equal(first, deviceID(storage, 'first'))
  assert.match(first, /^[0-9a-f]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/)
  assert.notEqual(first, deviceID(storage, 'second'))
  assert.equal(values.size, 2)
})
