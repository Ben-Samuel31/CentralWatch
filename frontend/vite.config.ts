import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  // Wails serves the packaged app from a custom scheme. Relative asset URLs
  // keep the generated JavaScript and CSS reachable in the desktop build.
  base: './',
  plugins: [vue()],
  clearScreen: false,
  server: { port: 34115, strictPort: true },
  build: { outDir: '../cmd/centralwatch/frontend/dist', emptyOutDir: true },
})
