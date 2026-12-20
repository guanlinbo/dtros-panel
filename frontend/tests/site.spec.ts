import { test, expect } from '@playwright/test'

test('公开站点从 Go API 获取内容，帮助搜索和状态复查可用', async ({ page }) => {
  const issues: string[] = []
  page.on('pageerror', (e) => issues.push(e.message))
  page.on('console', (msg) => {
    if (msg.type() === 'error') issues.push(msg.text())
  })
  const paths = [
    '/',
    '/pricing',
    '/status',
    '/help',
    '/downloads',
    '/announcements',
    '/contact',
    '/terms',
    '/privacy',
    '/refund',
  ]
  for (const path of paths) {
    const api =
      path === '/pricing'
        ? '/api/v1/plans'
        : path === '/announcements'
          ? '/api/v1/announcements'
          : path === '/status'
            ? '/health/live'
            : '/api/v1/site'
    const got = page.waitForResponse((r) => new URL(r.url()).pathname === api)
    await page.goto(path)
    expect((await got).status()).toBe(200)
    await expect(page.locator('#st-main h1')).toBeVisible()
    await expect(page.locator('.st-loading')).toHaveCount(0)
    if (path === '/status') {
      const checked = page.waitForResponse((r) => r.url().endsWith('/health/ready'))
      await page.getByRole('button', { name: '重新检测' }).click()
      expect((await checked).status()).toBe(200)
      await expect(page.locator('.st-row .st-dot-up')).toHaveCount(2)
    }
    if (path === '/help') {
      const search = page.getByRole('searchbox')
      await search.fill('missing-' + Date.now())
      await expect(page.locator('.st-notice')).toBeVisible()
      await search.fill('')
      const article = page.locator('.st-list a').first()
      const title = await article.locator('strong').innerText()
      await article.click()
      await expect(page.locator('.st-reading h1')).toHaveText(title)
      await expect(page.locator('.st-copy')).toBeVisible()
    }
    if (path === '/announcements') {
      const item = page.locator('.st-list a').first()
      if (await item.isVisible()) {
        const title = await item.locator('strong').innerText()
        await item.click()
        await expect(page.locator('.st-reading h1')).toHaveText(title)
      } else {
        await expect(page.locator('.st-notice')).toContainText('暂无公告')
        await page.goto('/announcements/00000000-0000-0000-0000-000000000000')
        await expect(page.locator('.st-notice')).toContainText('未找到')
      }
    }
    if (path === '/pricing') {
      const plans = page.locator('.st-plan')
      if (await plans.count()) {
        await plans.first().getByRole('checkbox').check()
        await expect(page.locator('.st-compare')).toBeVisible()
        await page.getByRole('button', { name: '清空' }).click()
        await expect(page.locator('.st-compare')).toHaveCount(0)
      } else await expect(page.locator('.st-notice')).toContainText('没有可选套餐')
    }
  }
  expect(issues).toEqual([])
})

test('三语、主题、响应式布局和键盘导航', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'light' })
  await page.goto('/')
  await expect(page.locator('.st-intro h1')).toContainText('你的网络')
  await page.getByRole('button', { name: '切换到深色' }).click()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
  for (const locale of ['zh-CN', 'zh-TW', 'en']) {
    await page.locator('.st-icon select').selectOption(locale)
    await expect(page.locator('html')).toHaveAttribute('lang', locale)
    for (const width of [1440, 1024, 768, 390, 320]) {
      await page.setViewportSize({ width, height: 860 })
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
      ).toBeTruthy()
    }
  }
  await expect(page.locator('.st-intro h1')).toContainText('Your network')
  await page.getByRole('button', { name: 'Menu' }).click()
  await expect(page.locator('#st-nav')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('#st-nav')).toBeHidden()
  await page.reload()
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
  await page.getByRole('button', { name: 'Light mode' }).click()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
})
