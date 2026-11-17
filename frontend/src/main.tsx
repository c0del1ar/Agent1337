import React from 'react'
import { createRoot } from 'react-dom/client'
// Self-hosted variable fonts — production CSP is font-src 'self' (no CDN).
import '@fontsource-variable/inter/wght.css'
import '@fontsource-variable/jetbrains-mono/wght.css'
import '@fontsource-variable/space-grotesk/wght.css'
// Urutan muat adalah lapisan, bukan daftar: base → shell → compositor →
// premium. Selector yang muncul di lebih dari satu file biasanya memang
// override yang disengaja (premium adalah skin di atas shell), jadi file
// berikutnya harus menang. Jangan mengubah urutan ini tanpa memeriksa
// tampilan; menukarnya membuat override premium kalah oleh shell.
import './design/tokens.css'
import './design/base.css'
import './app/shell.css'
import './app/compositor.css'
import './app/premium.css'
import App from './App'

/** ErrorBoundary: render error harus terlihat, bukan layar kosong. */
class ErrorBoundary extends React.Component<
  { children: React.ReactNode },
  { error: Error | null }
> {
  constructor(props: { children: React.ReactNode }) {
    super(props)
    this.state = { error: null }
  }

  static getDerivedStateFromError(error: Error) {
    return { error }
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    console.error('render error:', error, info)
  }

  render() {
    if (this.state.error) {
      return (
        <div style={{ padding: 24, fontFamily: 'monospace', whiteSpace: 'pre-wrap' }}>
          <h2 style={{ marginBottom: 12 }}>Render error</h2>
          <p style={{ marginBottom: 12 }}>
            Ada kesalahan di UI. Detail berikut untuk debugging:
          </p>
          <pre style={{ fontSize: 12, lineHeight: 1.5 }}>{String(this.state.error?.stack || this.state.error)}</pre>
        </div>
      )
    }
    return this.props.children
  }
}

const container = document.getElementById('root')

const root = createRoot(container!)

root.render(
    <React.StrictMode>
        <ErrorBoundary>
            <App/>
        </ErrorBoundary>
    </React.StrictMode>
)
