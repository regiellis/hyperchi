import './style.css'
import htmx from 'htmx.org'

// Expose htmx globally so the runtime scripts that base.tmpl loads with
// <script> tags (hyperchi-directives.js, hyperchi-view-transitions.js) can
// reference it.
window.htmx = htmx

// Components live here, not in inline <script> tags: production's CSP blocks
// an inline script without the response's nonce, and a boosted navigation
// swaps in pages whose inline scripts never run. hyperchi-directives.js is a classic script in <head>, so HyperChi exists by
// the time this module runs.

// The <html> scope in layouts/base.tmpl.
HyperChi.registerComponent('app', () => ({
  darkMode: false,
  toggleTheme() { this.darkMode = !this.darkMode },
}))

// The counter demo on pages/index.tmpl.
HyperChi.registerComponent('welcome', () => ({ n: 0 }))

// The live examples on pages/docs-directives.tmpl.
HyperChi.registerComponent('dx', () => ({ n: 0, msg: '' }))

HyperChi.start()
