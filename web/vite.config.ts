import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// Dev-прокси: фронт на :5173 ходит в бэкенд на 127.0.0.1:12797.
// Прод-сборка встраивается в Go-бинарник через `npm run build:embed`.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    proxy: {
      '/api': { target: 'http://127.0.0.1:12797', changeOrigin: true },
    },
  },
})
