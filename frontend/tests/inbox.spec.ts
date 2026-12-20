import { test, expect } from '@playwright/test'
import { register, local } from './account'

// 仅在本地专用库、Mailpit 和临时管理员同时可用时运行。没有站内模板才创建。
test('两条客服回复的搜索、详情、单条与全部已读', async ({ page, request, baseURL }) => {
  const {
    DTROS_E2E_ADMIN_EMAIL: email,
    DTROS_E2E_ADMIN_PASSWORD: password,
    DTROS_E2E_ADMIN_OTP: otp,
    DTROS_E2E_TEMPLATE_OTP: templateCode,
    DTROS_MAILPIT: mailpit,
  } = process.env
  test.skip(!email || !password || !otp || !templateCode || !mailpit, '需要隔离环境的客服账号与模板配置')
  if (!baseURL || !mailpit || !local(mailpit) || !local(baseURL)) throw Error('Local endpoints required')
  page.setDefaultTimeout(12000)
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.name))
  page.on('console', (msg) => {
    if (msg.type() === 'error') errors.push('console')
  })
  page.on('dialog', (d) => d.accept())
  const admin = await request.post('/api/v1/admin/auth/login', {
    data: { email, password, otp, device: 'Test' },
  })
  expect(admin.status()).toBe(200)
  const adminToken = (await admin.json()).data.access_token as string
  const headers = { Authorization: 'Bearer ' + adminToken }
  try {
    const templates = await request.get('/api/v1/admin/notification-templates', { headers })
    expect(templates.status()).toBe(200)
    const rows = (await templates.json()).data as { event: string; channel: string; locale: string }[]
    if (
      !rows.some((x) => x.channel === 'inbox' && x.event === 'ticket.replied' && x.locale === 'zh-CN')
    ) {
      const saved = await request.put('/api/v1/admin/notification-templates', {
        headers,
        data: {
          event: 'ticket.replied',
          channel: 'inbox',
          locale: 'zh-CN',
          subject: '工单有新回复',
          body: '您的工单「{{.subject}}」收到客服回复，请打开工单查看。',
          otp: templateCode,
        },
      })
      expect(saved.status()).toBe(200)
    }
    const user = await register(page, request, mailpit)
    await page.locator('[name=email]').fill(user.email)
    await page.locator('[name=password]').fill(user.password)
    await page.locator('form button.primary').click()
    await expect(page).toHaveURL(/\/app$/)
    await page.goto('/app/tickets/new')
    await page.getByLabel('主题', { exact: true }).fill('客户端配置咨询')
    await page.getByLabel('详细说明').fill('如何导入订阅？')
    await page.getByRole('button', { name: '提交工单' }).click()
    await expect(page).toHaveURL(/\/app\/tickets\/[a-f0-9-]{36}$/)
    const path = '/api/v1/admin/tickets/' + new URL(page.url()).pathname.split('/').at(-1) + '/messages'
    for (const body of ['在订阅详情中选择客户端。', '也可以复制订阅地址手动添加。']) {
      const reply = await request.post(path, { headers, data: { body } })
      expect(reply.status()).toBe(200)
    }
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/app/messages')
    const main = page.locator('.m-inbox')
    const items = main.locator('.inbox-item')
    const button = (name: string) => page.locator('main').getByRole('button', { name, exact: true })
    await expect(items).toHaveCount(2)
    await button('未读').click()
    await main.locator('input[type=search]').fill('不存在的主题')
    await expect(items).toHaveCount(0)
    await main.locator('input[type=search]').fill('客服回复')
    await expect(items).toHaveCount(2)
    await items.first().click()
    await page.locator('dialog[open]').getByRole('button', { name: '标为已读' }).click()
    await expect(items).toHaveCount(1)
    await button('全部已读').click()
    await expect(items).toHaveCount(0)
    await page.reload()
    await button('已读').click()
    await expect(items).toHaveCount(2)
    await expect(button('全部已读')).toBeDisabled()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    if (process.env.DTROS_E2E_SCREENSHOTS === '1')
      await page.screenshot({ path: '../.local/inbox.png', fullPage: true })
    await button('系统公告').click()
    await expect(button('仅看置顶')).toBeVisible()
    expect(errors).toEqual([])
  } finally {
    await request.post('/api/v1/admin/auth/logout', { headers })
  }
})
