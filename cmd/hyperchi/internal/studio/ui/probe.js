// Loaded by a headless browser. It frames one app page at the asked width and
// theme, then either measures it and writes the result into the document
// (mode=check, read back with --dump-dom) or holds it still for a screenshot
// (mode=shot).
import { measure, applyTheme, appPath, deviceHeight, pageHeight, pinViewport } from '/__studio/lib.js'

const q = new URLSearchParams(location.search)
const width = parseInt(q.get('w'), 10) || 1280
const mode = q.get('mode') || 'check'
const theme = { name: 'probe', class: q.get('tc') || '', attr: q.get('ta') || '', value: q.get('tv') || '' }

const frame = document.createElement('iframe')
frame.setAttribute('sandbox', 'allow-same-origin')
frame.style.width = width + 'px'
frame.style.height = (parseInt(q.get('fh'), 10) || deviceHeight(width)) + 'px'
frame.style.left = -(parseInt(q.get('ox'), 10) || 0) + 'px'
frame.style.top = -(parseInt(q.get('oy'), 10) || 0) + 'px'

function report(result) {
  const pre = document.createElement('pre')
  pre.id = 'studio-result'
  pre.textContent = JSON.stringify(result)
  document.body.append(pre)
}

frame.addEventListener('load', async () => {
  try {
    const win = frame.contentWindow, doc = win.document
    if (theme.class || theme.attr) applyTheme(doc, [theme], 'probe')
    pinViewport(doc, width)
    if (doc.fonts && doc.fonts.ready) await doc.fonts.ready
    await new Promise((r) => setTimeout(r, 350))
    if (!q.get('fh')) frame.style.height = pageHeight(frame, deviceHeight(width)) + 'px'
    if (mode !== 'check') return
    const result = measure(win)
    result.pageHeight = doc.documentElement.scrollHeight
    const sel = q.get('sel')
    if (sel) {
      const el = doc.querySelector(sel)
      if (el) {
        const r = el.getBoundingClientRect()
        result.rect = { x: Math.max(0, Math.floor(r.left + win.scrollX)), y: Math.max(0, Math.floor(r.top + win.scrollY)), w: Math.ceil(r.width), h: Math.ceil(r.height) }
      }
    }
    report(result)
  } catch (err) {
    report({ error: 'probe failed: ' + err.message })
  }
})
const page = appPath(q.get('u') || '/')
if (page) { frame.src = page; document.body.append(frame) }
else report({ error: 'Choose an app path to measure.' })
