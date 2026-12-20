import { test, expect } from '@playwright/test'

test('管理员页面、真实数据读取、会话恢复与布局', async ({ page }) => {
  const {
    DTROS_E2E_ADMIN_EMAIL: email,
    DTROS_E2E_ADMIN_PASSWORD: password,
    DTROS_E2E_ADMIN_OTP: otp,
  } = process.env
  test.skip(!email || !password || !otp, '仅在隔离环境使用一次性测试管理员')
  const problems: string[] = []
  page.on('pageerror', (e) => problems.push('page ' + e.name))
  page.on('console', (msg) => {
    if (msg.type() === 'error')
      problems.push('console error ' + new URL(page.url()).pathname + ' ' + msg.text().slice(0, 90))
  })
  page.on('response', (r) => {
    if (r.status() >= 400) problems.push(r.status() + ' ' + new URL(r.url()).pathname)
  })
  await page.goto('/admin/users')
  await expect(page).toHaveURL(/\/admin\/login/)
  await page.locator('[name="email"]').fill(email!)
  await page.locator('[name="password"]').fill(password!)
  await page.locator('[name="otp"]').fill(otp!)
  await page.locator('form button.primary').click()
  await expect(page).toHaveURL(/\/admin\/users$/)
  await page.reload()
  await expect(page.locator('main .adm h1')).toBeVisible()
  for (const tab of [
    '',
    '/users',
    '/subscriptions',
    '/plans',
    '/nodes',
    '/routing',
    '/finance',
    '/reports',
    '/marketing',
    '/tickets',
    '/content',
    '/roles',
    '/operations',
    '/site',
  ]) {
    await test.step('查看 /admin' + tab, async () => {
      await page.locator('.w-side a[href="/admin' + tab + '"]').click()
      await expect(page).toHaveURL(new RegExp('/admin' + tab + '$'))
      await expect(page.locator('main h1').first()).toBeVisible()
      await expect(page.locator('main .adm-pulse')).toHaveCount(0)
      await expect(page.locator('main [role="alert"]')).toHaveCount(0)
      if (tab === '/plans') {
        await page.getByRole('button', { name: '新增套餐' }).click()
        await expect(page.locator('dialog[open] [name="price"]')).toBeVisible()
        await page.locator('dialog[open] select').first().selectOption('trial')
        await expect(page.locator('dialog[open] [name="price"]')).toHaveCount(0)
        await page.keyboard.press('Escape')
      }
    })
  }
  await page.locator('.w-side a[href="/admin"]').click()
  await expect(page.locator('.adm-dashboard')).toBeVisible()
  await expect(page.locator('.adm-pulse')).toHaveCount(0)
  for (const [width, height, theme] of [
    [1440, 960, 'light'],
    [820, 1024, 'light'],
    [390, 844, 'dark'],
  ] as const) {
    await page.setViewportSize({ width, height })
    await page.evaluate((v) => localStorage.setItem('theme', v), theme)
    await page.reload()
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
    await expect(page.locator('.adm-dashboard')).toBeVisible()
    await expect(page.locator('.adm-pulse')).toHaveCount(0)
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1),
    ).toBeTruthy()
    if (process.env.DTROS_E2E_SCREENSHOTS === '1')
      await page.screenshot({ path: '../.local/admin-' + width + '.png', fullPage: true })
  }
  expect(problems).toEqual([])
})
