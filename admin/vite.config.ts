import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwind from '@tailwindcss/vite'

export default defineConfig({
  base: '/admin/',
  plugins: [react(), tailwind()],
  build: { assetsInlineLimit: 0 },
  server: {
    fs: { allow: ['.', '../backend/assets'] },
    proxy: {
      '/admin/api': 'http://127.0.0.1:8080',
      '/t': 'http://127.0.0.1:8080',
    },
  },
})
