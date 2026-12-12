import { writeFileSync } from 'node:fs'
import path from 'node:path'

import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// The core Go server embeds the build (outDir) and, in dev, proxies browser traffic here.
// EXTROVERT_CORE_URL lets this dev server forward API calls back to core.
const coreUrl = process.env.EXTROVERT_CORE_URL ?? 'http://localhost:8080'
const outDir = path.resolve(import.meta.dirname, '../core/web/dist')

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    // emptyOutDir deletes the tracked .gitkeep that lets `go build` embed an unbuilt dist.
    { name: 'keep-gitkeep', closeBundle: () => writeFileSync(path.join(outDir, '.gitkeep'), '') },
  ],
  resolve: { alias: { '@': path.resolve(import.meta.dirname, './src') } },
  build: { outDir, emptyOutDir: true },
  server: {
    host: true,
    port: Number(process.env.EXTROVERT_UI_PORT ?? 5173),
    strictPort: true,
    proxy: { '/api': coreUrl },
    // The browser only reaches core's published port; core proxies this path to Vite.
    hmr: { path: '/__vite_hmr', clientPort: Number(process.env.EXTROVERT_PUBLIC_PORT ?? 8080) },
  },
})
