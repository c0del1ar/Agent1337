/// <reference types="vitest" />
import {defineConfig} from 'vitest/config'
import react from '@vitejs/plugin-react'
import wails from '@wailsio/runtime/plugins/vite'

// https://vitejs.dev/config/
export default defineConfig({
  server: { host: "127.0.0.1", port: 9245, strictPort: true },
  plugins: [react(), wails("./bindings")],
  build: {
    rollupOptions: {
      output: {
        // react-markdown + remark are the largest dependency and are only
        // needed once a message renders. Keeping them out of the app shell
        // lets the browser cache them across releases instead of
        // re-downloading one monolithic bundle every time.
        manualChunks(id: string) {
          if (id.includes('node_modules/react-markdown') ||
              id.includes('node_modules/remark') ||
              id.includes('node_modules/mdast') ||
              id.includes('node_modules/micromark') ||
              id.includes('node_modules/unified') ||
              id.includes('node_modules/hast') ||
              id.includes('node_modules/unist') ||
              id.includes('node_modules/property-information') ||
              id.includes('node_modules/space-separated-tokens') ||
              id.includes('node_modules/comma-separated-tokens') ||
              id.includes('node_modules/devlop') ||
              id.includes('node_modules/zwitch') ||
              id.includes('node_modules/ccount') ||
              id.includes('node_modules/character-entities') ||
              id.includes('node_modules/decode-named-character-reference') ||
              id.includes('node_modules/longest-streak') ||
              id.includes('node_modules/markdown-table') ||
              id.includes('node_modules/trim-lines') ||
              id.includes('node_modules/parse-entities') ||
              id.includes('node_modules/stringify-entities') ||
              id.includes('node_modules/html-url-attributes') ||
              id.includes('node_modules/inline-style-parser') ||
              id.includes('node_modules/style-to-object') ||
              id.includes('node_modules/style-to-js')) {
            return 'markdown'
          }
          if (id.includes('node_modules/react-resizable-panels')) {
            return 'panels'
          }
          if (id.includes('node_modules/react-dom') ||
              id.includes('node_modules/react/') ||
              id.includes('node_modules/scheduler')) {
            return 'react'
          }
          return undefined
        },
      },
    },
  },
  test: {
    // Diperlukan DesignTokens.test.ts untuk membaca stylesheet sebagai teks.
    css: true,
    globals: true,
    environment: 'jsdom',
    setupFiles: './src/test/setup.ts',
  }
})
