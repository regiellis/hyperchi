import { defineConfig } from 'vite'

// static/css is plain CSS that the Go server serves, so Vite never sees it
// change. This reloads the page when a stylesheet there is saved.
const reloadOnStaticCSS = {
  name: 'reload-on-static-css',
  configureServer(server) {
    server.watcher.add('static/css')
    server.watcher.on('change', (file) => {
      if (file.replaceAll('\\', '/').includes('static/css/')) {
        server.ws.send({ type: 'full-reload' })
      }
    })
  },
}

// Vite bundles the JS and builds src/tailwind.css for the Go backend (no
// proxy). Hit the Go server at :8080; it loads both from this dev server when
// development=true.
export default defineConfig({
  plugins: [reloadOnStaticCSS],
  server: {
    host: '0.0.0.0',
    port: 3000,
    cors: true,
    origin: 'http://localhost:3000',
  },
  build: {
    outDir: 'dist',
    assetsDir: 'assets',
    rollupOptions: {
      input: {
        main: './src/main.js',
        tailwind: './src/tailwind.css',
      },
      output: {
        entryFileNames: 'assets/[name].js',
        chunkFileNames: 'assets/[name].js',
        assetFileNames: 'assets/[name].[ext]',
      },
      onwarn(warning, warn) {
        if (warning.code === 'EVAL' && warning.id && warning.id.includes('htmx')) {
          return
        }
        warn(warning)
      },
    },
  },
  css: { postcss: './postcss.config.js' },
  base: '/',
})
