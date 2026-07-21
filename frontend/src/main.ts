import { createApp } from 'vue'
import App from './App.vue'
import './styles.css'

function showStartupError(error: unknown) {
  const message = error instanceof Error ? error.message : String(error)
  const target = document.querySelector('#app')
  if (!target) return
  target.innerHTML = `<main style="min-height:100vh;display:grid;place-items:center;padding:24px;font:16px system-ui;color:#e5e7eb;background:#111827"><section style="max-width:620px;padding:32px;border:1px solid #374151;border-radius:16px;background:#1f2937"><p style="color:#5eead4;font-weight:700;letter-spacing:.08em">CENTRALWATCH</p><h1 style="margin:8px 0 12px">The app could not start</h1><p>Restart CentralWatch. If this continues, share the detail below so it can be fixed without guessing.</p><pre style="white-space:pre-wrap;padding:12px;background:#111827;border-radius:8px;color:#fca5a5">${message.replace(/</g, '&lt;')}</pre></section></main>`
}

try {
  const app = createApp(App)
  // Vue may still be patching its initial DOM when an error handler runs.
  // Defer replacing #app until that patch finishes; replacing it synchronously
  // detaches Vue's insertion anchor and creates a misleading insertBefore error.
  app.config.errorHandler = (error) => window.setTimeout(() => showStartupError(error), 0)
  app.mount('#app')
} catch (error) {
  showStartupError(error)
}
