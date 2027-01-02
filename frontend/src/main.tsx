import React from 'react'
import { installDesktopNavigation } from './lib/wails/navigation'
import { hasNativeChannel } from './lib/wails/transport'
import { createRoot } from 'react-dom/client'
// Self-hosted variable fonts — production CSP is font-src 'self' (no CDN).
import '@fontsource-variable/inter/wght.css'
import '@fontsource-variable/jetbrains-mono/wght.css'
import '@fontsource-variable/space-grotesk/wght.css'
// Load order is the cascade contract (DESIGN/history/visual/CSS_CONSOLIDATION.md):
// tokens -> base -> legacy shell -> legacy compositor -> legacy premium ->
// Phantom Purple component-scoped layer. `phantom.css` contains only
// area-scoped rules (pp-* / migrated component roots) and token references;
// never add bare global overrides there. test/StyleLayers.test.ts guards it.
import './design/tokens.css'
import './design/base.css'
import './app/shell.css'
import './app/compositor.css'
import './app/premium.css'
import './app/phantom.css'
import './app/settings.css'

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

async function start() {
  if (import.meta.env.PROD || hasNativeChannel()) {
    const { installNativeDesktop } = await import("./lib/wails/native");
    installNativeDesktop();
    const detachNavigation = installDesktopNavigation(document);
    import.meta.hot?.dispose(detachNavigation);
  }
  const { default: App } = await import("./App");
  createRoot(container!).render(
    <React.StrictMode>
      <ErrorBoundary>
        <App />
      </ErrorBoundary>
    </React.StrictMode>,
  );
}

void start().catch(() => {
  const alert = document.createElement("p");
  alert.role = "alert";
  alert.textContent = "Agent1337 could not start. Please reopen the application.";
  container!.replaceChildren(alert);
});
