import path from 'node:path'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// sonner adds its CSS with a script-made <style>, which the panel's CSP blocks.
// index.css imports the same CSS as a file, so drop that call.
const sonnerCss = {
  name: 'sonner-css',
  transform: (code: string, id: string) => (id.includes('/sonner/dist/index') ? code.replace(/^__insertCSS\(.*\);$/m, '') : undefined),
}

// Each Iconsax icon carries six drawing styles. The panel only uses Linear, so the
// other cases go and tree shaking removes their paths.
const iconsaxLinear = {
  name: 'iconsax-linear',
  transform: (code: string, id: string) => (id.includes('/iconsax-reactjs/dist/esm/') ? code.replace(/case '(?!Linear')\w+':\s*return [^;]*;/g, '') : undefined),
}

// The build goes to ../web, which the Go binary embeds.
export default defineConfig({
  plugins: [sonnerCss, iconsaxLinear, react(), tailwindcss()],
  resolve: { alias: { '@': path.resolve(import.meta.dirname, 'src') } },
  build: { outDir: '../web', emptyOutDir: true, assetsInlineLimit: 0, chunkSizeWarningLimit: 900 },
  server: { proxy: { '/api': { target: 'https://127.0.0.1:9443', secure: false } } },
})
