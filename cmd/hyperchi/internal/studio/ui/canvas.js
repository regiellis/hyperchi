// A single transform maps workspace coordinates to the clipped canvas.
// Pan and zoom never change the layout or viewport size of a live frame.
export function canvasNavigation(canvas, world, { mode, setMode, editing, onZoom, clearSelection }) {
  let view = { x: 0, y: 0, zoom: 0.6 }
  let drawnZoom
  let viewport
  let space = false
  let drag
  const hand = () => space || mode() === 'pan'
  const sync = () => {
    canvas.toggleAttribute('data-hand', hand())
    canvas.toggleAttribute('data-panning', !!drag)
  }
  const releaseSpace = () => { space = false; sync() }

  function draw() {
    const { x, y, zoom } = view
    world.style.transform = `translate(${x}px, ${y}px) scale(${zoom})`
    const grid = Math.max(12, 32 * zoom)
    canvas.style.backgroundPosition = `${x % grid}px ${y % grid}px`
    if (zoom !== drawnZoom) {
      drawnZoom = zoom
      canvas.style.backgroundSize = `${grid}px ${grid}px`
      world.style.setProperty('--label-scale', 1 / zoom)
      onZoom(zoom)
    }
  }

  function panBy(dx, dy) {
    view.x += dx
    view.y += dy
    draw()
  }

  function zoomBy(factor, point) {
    const bounds = canvas.getBoundingClientRect()
    const old = view.zoom
    const zoom = Math.min(3, Math.max(0.08, old * factor))
    const x = point ? point.x - bounds.left : bounds.width / 2
    const y = point ? point.y - bounds.top : bounds.height / 2
    view = { x: x - (x - view.x) * zoom / old, y: y - (y - view.y) * zoom / old, zoom }
    draw()
  }

  function fit(maxZoom = 3) {
    const width = canvas.clientWidth, content = world.offsetWidth
    if (!content || !width) return
    const margin = Math.min(44, width * 0.08)
    const zoom = Math.min(maxZoom, Math.max(0.08, (width - 2 * margin) / content))
    view = { x: (width - zoom * content) / 2, y: 80, zoom }
    viewport = { width, height: canvas.clientHeight }
    draw()
  }

  // Resize around the current center when a panel opens or closes.
  new ResizeObserver(() => {
    const next = { width: canvas.clientWidth, height: canvas.clientHeight }
    if (!viewport) { viewport = next; return }
    panBy((next.width - viewport.width) / 2, (next.height - viewport.height) / 2)
    viewport = next
  }).observe(canvas)

  function wire(surface, capture, point, blank) {
    surface.addEventListener('keydown', (e) => {
      if (e.ctrlKey || e.metaKey || e.altKey || editing() ||
          e.target.closest?.('input, textarea, select, button, [contenteditable]')) return
      if (mode() === 'use') {
        if (e.key === 'Escape') setMode('select')
        return
      }
      const shortcut = {
        KeyV: () => setMode('select'), KeyH: () => setMode('pan'), KeyP: () => setMode('use'),
        Digit0: () => fit(), ArrowLeft: () => panBy(48, 0), ArrowRight: () => panBy(-48, 0),
        ArrowUp: () => panBy(0, 48), ArrowDown: () => panBy(0, -48),
        Space: () => { space = true; sync() },
        Escape: clearSelection,
      }[e.code]
      if (!shortcut) return
      e.preventDefault()
      shortcut()
    }, true)
    surface.addEventListener('keyup', (e) => {
      if (e.code === 'Space' && space) { e.preventDefault(); releaseSpace() }
    }, true)
    const wheel = (e) => {
      if ((mode() === 'use' && e.defaultPrevented) || editing()) return
      const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? canvas.clientHeight : 1
      const dx = e.deltaX * unit, dy = e.deltaY * unit
      if (!dx && !dy) return
      const zooming = e.ctrlKey || e.metaKey
      const horizontal = e.shiftKey && !dx
      if (!zooming && mode() === 'use' && previewCanScroll(e, horizontal ? dy : dx, horizontal ? 0 : dy)) return
      e.preventDefault()
      if (zooming) zoomBy(Math.exp(-Math.max(-240, Math.min(240, dy)) * 0.002), point(e))
      else panBy(-(horizontal ? dy : dx), horizontal ? 0 : -dy)
    }
    surface.addEventListener('wheel', (e) => {
      if (mode() !== 'use') wheel(e)
    }, { capture: true, passive: false })
    surface.addEventListener('wheel', (e) => {
      if (mode() === 'use') wheel(e)
    }, { passive: false })
    surface.addEventListener('auxclick', (e) => {
      if (e.button === 1 && mode() !== 'use') e.preventDefault()
    }, true)
    surface.addEventListener('pointerdown', (e) => {
      const onBlank = blank?.(e) && mode() === 'select'
      const primary = e.button === 0 && (hand() || onBlank)
      if (drag || editing() || !(primary || e.button === 1 && mode() !== 'use')) return
      e.preventDefault()
      capture.setPointerCapture(e.pointerId)
      if (surface === canvas && primary) canvas.focus({ preventScroll: true })
      const start = point(e)
      const { x, y } = view
      let moved = false
      const move = (event) => {
        if (event.pointerId !== e.pointerId) return
        const at = point(event)
        const dx = at.x - start.x, dy = at.y - start.y
        if (!moved && Math.hypot(dx, dy) < 3) return
        moved = true
        view.x = x + dx
        view.y = y + dy
        draw()
      }
      const end = (event) => {
        if (event.pointerId === e.pointerId && onBlank && !moved) clearSelection()
      }
      const finish = () => {
        capture.removeEventListener('pointermove', move)
        capture.removeEventListener('pointerup', end)
        capture.removeEventListener('lostpointercapture', finish)
        drag = null
        sync()
      }
      drag = { capture, finish }
      capture.addEventListener('pointermove', move)
      capture.addEventListener('pointerup', end)
      capture.addEventListener('lostpointercapture', finish)
      sync()
    }, true)
  }

  wire(canvas, canvas, (e) => ({ x: e.clientX, y: e.clientY }), (e) => !e.target.closest('.frame'))
  document.addEventListener('keyup', (e) => { if (e.code === 'Space') releaseSpace() })
  window.addEventListener('blur', () => { if (!document.hasFocus()) releaseSpace() })
  return {
    get zoom() { return view.zoom },
    fit,
    zoomBy,
    reveal(frame, target) {
      const board = canvas.getBoundingClientRect(), box = frame.iframe.getBoundingClientRect()
      const rect = target.getBoundingClientRect()
      panBy(board.left + board.width / 2 - box.left - (rect.left + rect.width / 2) * view.zoom,
        board.top + board.height / 2 - box.top - (rect.top + Math.min(rect.height, 160) / 2) * view.zoom)
    },
    sync: releaseSpace,
    frame(frame, doc) {
      wire(doc, doc.documentElement, (e) => {
        const rect = frame.iframe.getBoundingClientRect()
        const scale = rect.width / frame.width
        return { x: rect.left + e.clientX * scale, y: rect.top + e.clientY * scale }
      })
      // The frame can hold keyboard focus while its pointer events go to the hand tool.
      doc.defaultView.addEventListener('pagehide', () => {
        if (drag?.capture === doc.documentElement) drag.finish()
        releaseSpace()
      })
    },
  }
}

// Keep nested scrollable widgets usable in Preview until they reach an edge.
function previewCanScroll(event, dx, dy) {
  const x = Math.abs(dx) > Math.abs(dy)
  const delta = x ? dx : dy
  return event.composedPath().some((node) => {
    if (node.nodeType !== 1 || !node.ownerDocument.defaultView) return false
    const style = node.ownerDocument.defaultView.getComputedStyle(node)
    if (!/^(auto|scroll)$/.test(x ? style.overflowX : style.overflowY) && node !== node.ownerDocument.scrollingElement) return false
    const offset = x ? node.scrollLeft : node.scrollTop
    const extent = x ? node.scrollWidth - node.clientWidth : node.scrollHeight - node.clientHeight
    return delta < 0 ? offset > 0 : offset < extent - 1
  })
}

// These elements can accept a dropped layer as a child. Other tags still
// offer before/after positions and the server validates the template edit.
const CONTAINERS = new Set(['article', 'aside', 'body', 'div', 'footer', 'header', 'main', 'nav', 'section'])

export function layerMover(frame, doc, { target, move, layerName }) {
  const grip = doc.createElement('span')
  grip.dataset.studioMove = ''
  grip.setAttribute('aria-hidden', 'true')
  grip.title = 'Drag to move this layer'
  grip.textContent = '⠿'
  grip.style.cssText = 'display:inline-block;margin:-1px -6px -1px 0;padding:1px 6px;border-left:1px solid #ffffff66;pointer-events:auto;touch-action:none;cursor:grab;user-select:none'
  const marker = doc.createElement('div')
  marker.setAttribute('data-studio', '')
  marker.setAttribute('aria-hidden', 'true')
  marker.style.cssText = 'position:fixed;z-index:2147483647;pointer-events:none;display:none;box-sizing:border-box;background:#1d4ed8'
  const label = doc.createElement('span')
  label.style.cssText = 'position:absolute;top:0;left:0;padding:2px 6px;background:#1d4ed8;color:#fff;font:500 12px/1.5 system-ui,sans-serif;white-space:nowrap;border-radius:0 0 4px 4px'
  marker.append(label)
  doc.documentElement.append(marker)

  function destination(source, x, y) {
    const dest = doc.elementFromPoint(x, y)?.closest('[data-hc-src]')
    if (!dest || dest === source || source.contains(dest)) return
    const rect = dest.getBoundingClientRect()
    if (!rect.width || !rect.height) return
    const parent = doc.defaultView.getComputedStyle(dest.parentElement)
    const row = parent.display.includes('flex') && parent.flexDirection.startsWith('row')
    const columnReverse = parent.display.includes('flex') && parent.flexDirection === 'column-reverse'
    const reverse = row ? (parent.flexDirection === 'row-reverse') !== (parent.direction === 'rtl') : columnReverse
    const fraction = row ? (x - rect.left) / rect.width : (y - rect.top) / rect.height
    const inside = CONTAINERS.has(dest.localName) && fraction >= 0.25 && fraction <= 0.75
    const leading = fraction < 0.5
    const where = inside || dest === doc.body ? 'inside' : leading !== reverse ? 'before' : 'after'
    return { dest, rect, where, row, leading }
  }

  function paint(drop) {
    marker.style.display = drop ? 'block' : 'none'
    if (!drop) return
    const { dest, rect, where, row, leading } = drop
    const inside = where === 'inside'
    Object.assign(marker.style, {
      left: (inside || !row || leading ? rect.left : rect.right) + 'px',
      top: (inside || row || leading ? rect.top : rect.bottom) + 'px',
      width: (inside || !row ? rect.width : 3) + 'px',
      height: (inside || row ? rect.height : 3) + 'px',
      background: inside ? '#1d4ed81a' : '#1d4ed8',
      border: inside ? '2px solid #1d4ed8' : '0',
    })
    label.textContent = where[0].toUpperCase() + where.slice(1) + ' ' + layerName(dest)
  }

  grip.addEventListener('pointerdown', (e) => {
    const source = target()
    if (e.button !== 0 || !e.isPrimary || !source) return
    e.preventDefault()
    e.stopPropagation()
    grip.setPointerCapture(e.pointerId)
    grip.style.cursor = 'grabbing'
    let cancelled = false
    const scale = frame.iframe.getBoundingClientRect().width / frame.width
    const find = (event) => !cancelled && Math.hypot(event.clientX - e.clientX, event.clientY - e.clientY) * scale >= 4
      ? destination(source, event.clientX, event.clientY) : null
    const next = (event) => { if (event.pointerId === e.pointerId) paint(find(event)) }
    const escape = (event) => {
      if (event.key !== 'Escape') return
      event.stopPropagation()
      cancelled = true
      paint(null)
    }
    const done = (event) => {
      if (event.pointerId !== e.pointerId) return
      const drop = find(event)
      if (drop) move(frame, source, drop.dest, drop.where)
    }
    const clean = () => {
      grip.style.cursor = 'grab'
      paint(null)
      grip.removeEventListener('pointermove', next)
      grip.removeEventListener('pointerup', done)
      doc.removeEventListener('keydown', escape, true)
      document.removeEventListener('keydown', escape, true)
      doc.defaultView?.removeEventListener('pagehide', clean)
    }
    grip.addEventListener('pointermove', next)
    grip.addEventListener('pointerup', done)
    grip.addEventListener('lostpointercapture', clean, { once: true })
    doc.addEventListener('keydown', escape, true)
    document.addEventListener('keydown', escape, true)
    doc.defaultView.addEventListener('pagehide', clean, { once: true })
  })
  return grip
}
