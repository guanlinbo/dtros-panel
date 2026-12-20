import { randomBytes } from 'node:crypto'
import { test, expect } from '@playwright/test'

import { register, local } from './account'
// 仅供临时开发环境。测试会创建账户和工单，并使用目录中的公开试用与付费套餐。
test.use({ trace: 'off', video: 'off', screenshot: 'off' })
const inbox = process.env.DTROS_MAILPIT
// 同一来源每分钟限 120 次。隔离的完整流程各自使用一个请求窗口。
let nextStart = 0
test.beforeEach(async () => {
  if (!inbox) return
  const wait = nextStart - Date.now()
  if (wait > 0) await new Promise<void>((resolve) => setTimeout(resolve, wait))
  nextStart = Date.now() + 61000
})
test('临时账户下的试用、工单、订单及窄屏布局', async ({ page, baseURL, request }) => {
  test.skip(!inbox, '需要 DTROS_MAILPIT 指向隔离环境')
  test.setTimeout(155000)
  page.setDefaultTimeout(12000)
  if (!inbox || !baseURL || !local(inbox) || !local(baseURL))
    throw Error('Local test endpoints required')
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.name))
  page.on('console', (m) => {
    if (m.type() === 'error') {
      errors.push('console')
    }
  })
  page.on('dialog', (d) => d.accept())
  const { email, password } = await register(page, request, inbox)
  await page.goto('/app')
  await expect(page).toHaveURL(/\/login\?next=/)
  await page.locator('[name=email]').fill(email)
  await page.locator('[name=password]').fill(password)
  await page.locator('form button.primary').click()
  const main = page.locator('main')
  const button = (name: string) => main.getByRole('button', { name, exact: true })
  const noOverflow = async () =>
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await expect(main.getByRole('heading', { name: /你好/ })).toBeVisible()
  await page.reload()
  await expect(main.getByRole('heading', { name: /你好/ })).toBeVisible()
  expect(
    (await page.context().cookies()).some(
      (c) =>
        c.name === 'dtros_user' &&
        c.httpOnly &&
        c.sameSite === 'Strict' &&
        c.path === '/api/v1/auth/refresh',
    ),
  ).toBe(true)
  await page.locator('.w-side a[href="/app/settings"]').click()
  await page.locator('[name=display_name]').fill('Test member')
  const changed = page.waitForResponse(
    (r) => r.request().method() === 'PATCH' && r.url().endsWith('/user/profile'),
  )
  await button('保存资料').click()
  expect((await changed).ok()).toBe(true)
  await page.reload()
  await expect(page.locator('[name=display_name]')).toHaveValue('Test member')
  await page.locator('.w-side a[href="/app/shop"]').click()
  const trial = main.locator('.m-plan').filter({ hasText: '天试用' }).first()
  await trial.getByText('选择', { exact: true }).click()
  await button('领取试用').click()
  await expect(main.getByText('生成凭证', { exact: true })).toBeVisible()
  await button('暂停').click()
  await button('恢复').click()
  await expect(button('暂停')).toBeVisible()
  const profile = page.waitForResponse((r) => r.url().endsWith('/imports'))
  await button('生成凭证').click()
  const metadata = await profile
  expect(metadata.status()).toBe(200)
  const { data } = (await metadata.json()) as { data: { available: number; token: string } }
  const format = main.getByLabel('订阅格式')
  await expect(format).toBeVisible()
  if (!data.available) await expect(button('一键导入到 Clash Verge Rev')).toBeDisabled()
  const input = main.getByLabel('订阅地址', { exact: true })
  // 截获写入值以核对地址，避免把测试凭证写入操作系统剪贴板。
  await page.evaluate(() => {
    let copied = ''
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: async (text: string) => {
          copied = text
        },
        readText: async () => copied,
      },
    })
  })
  for (const kind of ['clash', 'sing-box', 'surge']) {
    await format.selectOption(kind)
    await button('复制订阅地址').click()
    await expect
      .poll(async () =>
        page.evaluate(async (kind) => {
          const text = await navigator.clipboard.readText()
          return text.startsWith(location.origin + '/api/v1/subscription/import/' + kind + '/')
        }, kind),
      )
      .toBe(true)
    expect((await input.inputValue()).includes(data.token)).toBe(false)
    await button('显示订阅地址').click()
    expect((await input.inputValue()).endsWith('/' + kind + '/' + data.token)).toBe(true)
    await button('隐藏订阅地址').click()
  }
  await page.evaluate(() => navigator.clipboard.writeText(''))
  await button('显示二维码').click()
  await expect(main.locator('.m-import-qr svg')).toBeVisible()
  await button('隐藏二维码').click()
  await page.setViewportSize({ width: 390, height: 844 })
  await noOverflow()
  await expect(page.locator('.global-toast')).toHaveCount(0)
  if (process.env.DTROS_MEMBER_SHOTS)
    await main.locator('.m-import').screenshot({ path: 'test-results/member-import.png' })
  await page.setViewportSize({ width: 1280, height: 900 })
  await noOverflow()
  if (process.env.DTROS_MEMBER_SHOTS)
    await page.screenshot({ path: 'test-results/member-subscription.png', fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.goto('/app/tickets/new')
  await main.getByLabel('主题').fill('Member E2E')
  await main.getByLabel('详细说明').fill('Temporary service test')
  await button('提交工单').click()
  await expect(main.getByText('Temporary service test')).toBeVisible()
  await main.getByLabel('回复', { exact: true }).fill('Additional note')
  await button('发送回复').click()
  await expect(main.getByText('Additional note')).toBeVisible()
  const upload = main.locator('input[type=file]').last()
  await expect(upload).toBeEnabled()
  const attached = page.waitForResponse(
    (r) => r.request().method() === 'POST' && r.url().includes('/attachments?'),
  )
  await upload.setInputFiles({
    name: 'test.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('Temporary attachment'),
  })
  expect((await attached).status()).toBe(200)
  const file = main.getByRole('button', { name: /test\.txt/ })
  await expect(file).toBeVisible()
  const downloaded = page.waitForEvent('download')
  await file.click()
  expect((await downloaded).suggestedFilename()).toBe('test.txt')
  await button('关闭工单').click()
  await expect(main.getByText('已关闭', { exact: true })).toBeVisible()
  await noOverflow()
  if (process.env.DTROS_MEMBER_SHOTS)
    await page.screenshot({ path: 'test-results/member-ticket.png', fullPage: true })
  await page.goto('/app/shop')
  const paid = main
    .locator('.m-plan')
    .filter({ hasNotText: /试用|流量包|售罄/ })
    .first()
  await paid.getByText('选择', { exact: true }).click()
  await button('确认下单').click()
  await expect(main.getByText('订单金额')).toBeVisible()
  await expect(main.getByRole('button', { name: /确认支付/ })).toBeDisabled()
  await noOverflow()
  await button('取消订单').click()
  await expect(main.locator('.badge')).toContainText('已取消')
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.getByRole('button', { name: '退出登录' }).click()
  await expect(page).toHaveURL(/\/login/)
  expect((await page.context().cookies()).some((c) => c.name === 'dtros_user')).toBe(false)
  await page.goto('/app/settings')
  await expect(page).toHaveURL(/\/login\?next=/)
  await page.goto('/admin')
  await expect(page).toHaveURL(/\/admin\/login/)
  expect(errors).toEqual([])
})

test('登录和订阅设备独立改名且撤销后不能再用', async ({ page, baseURL, request }) => {
  test.skip(!inbox, '需要临时邮箱和试用套餐')
  if (!inbox || !baseURL || !local(inbox) || !local(baseURL)) throw Error('Local endpoints required')
  page.setDefaultTimeout(12000)
  page.on('dialog', (d) => d.accept())
  const { email, password } = await register(page, request, inbox)
  await page.locator('[name=email]').fill(email)
  await page.locator('[name=password]').fill(password)
  await page.locator('form button.primary').click()
  await expect(page).toHaveURL(/\/app$/)
  await page.goto('/app/settings')
  const rename = async (selector: string, name: string) => {
    const card = page.locator(selector).first()
    await card.getByRole('button', { name: '重命名' }).click()
    await page.locator('dialog[open] input[name=device_label]').fill(name)
    await page.getByRole('button', { name: '保存名称' }).click()
    await expect(card.locator('.device-name')).toHaveText(name)
    await page.reload()
    await expect(card.locator('.device-name')).toHaveText(name)
  }
  await rename('.device-sessions .device-entry[data-current=true]', '测试浏览器')
  await page.goto('/app/shop')
  await page
    .locator('.m-plan')
    .filter({ hasText: '天试用' })
    .first()
    .getByText('选择', { exact: true })
    .click()
  await page.getByRole('button', { name: '领取试用' }).click()
  const keyResponse = page.waitForResponse((r) => r.url().endsWith('/key'))
  await page.getByRole('button', { name: '生成凭证' }).click()
  const response = await keyResponse
  expect(response.status()).toBe(200)
  const payload = (await response.json()) as { data: { key: string } }
  const headers = {
    'X-Subscription-Key': payload.data.key,
    'X-Device-ID': randomBytes(16).toString('hex'),
  }
  const feed = () => request.get('/api/v1/subscription/feed?format=json', { headers })
  expect((await feed()).status()).toBe(200)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/app/devices')
  await rename('.device-authorizations .device-entry[data-revoked=false]', '订阅设备 A')
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.getByRole('button', { name: '解绑' }).click()
  await expect(page.locator('.device-authorizations .device-entry[data-revoked=true]')).toHaveCount(1)
  expect((await feed()).status()).toBe(401)
})
