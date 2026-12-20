import { defineConfig } from '@playwright/test'
export default defineConfig({
  testDir: 'tests',
  testMatch: '**/*.spec.ts',
  timeout: 120000,
  workers: 1,
  retries: 0,
  use: {
    baseURL: process.env.DTROS_WEB_URL || 'http://127.0.0.1:5177',
    channel: process.platform === 'win32' ? 'chrome' : undefined,
    locale: 'zh-CN',
    trace: 'off',
    video: 'off',
    screenshot: 'off',
  },
})
