import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
const target = process.env.DTROS_PROXY || 'http://127.0.0.1:8080'
const proxy = { '/api/': target, '/panel/': target, '/health/': target }
export default defineConfig({
  plugins: [react()],
  server: { proxy, fs: { allow: ['.', '../web/rules.js'] } },
  preview: { proxy },
  build: { sourcemap: false },
})
