// This wrapper shares the app's live origin. Send only bounded display data
// to the editor. The editor independently validates each source and message.
import { appPath, applyTheme, deviceHeight, pageHeight, pinViewport } from '/__studio/lib.js'

const args = new URLSearchParams(location.hash.slice(1))
const editor = args.get('editor')
const frame = document.createElement('iframe')
frame.title = 'Running app'
const send = data => parent.postMessage({ type: 'hyperchi-live', ...data }, editor)
let observer
let lastPage = '', lastHeight = 0
function report() {
  const doc = frame.contentDocument
  if (!doc?.body) return
  const page = appPath(doc.location.pathname + doc.location.search + doc.location.hash)
  if (!page) return
  const height = pageHeight(frame, deviceHeight(innerWidth))
  if (page !== lastPage || height !== lastHeight) {
    lastPage = page
    lastHeight = height
    send({ page, height })
  }
}
frame.addEventListener('load', () => {
  observer?.disconnect()
  const doc = frame.contentDocument
  if (!doc?.body) return
  const theme = args.get('theme')
  if (theme) {
    const selected = JSON.parse(theme)
    applyTheme(doc, [selected], selected.name)
  }
  const pin = () => pinViewport(doc, innerWidth)
  pin()
  observer = new ResizeObserver(report)
  observer.observe(doc.body)
  doc.addEventListener('keydown', event => {
    if (event.key === 'Escape') send({ escape: true })
  }, true)
  doc.defaultView.addEventListener('popstate', report)
  doc.defaultView.navigation?.addEventListener('currententrychange', report)
  doc.addEventListener('htmx:afterSettle', () => { pin(); report() })
  report()
})
frame.src = appPath(args.get('page')) || '/'
document.body.append(frame)
