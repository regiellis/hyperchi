// The studio page, laid out as a design tool: layers and styles on the left,
// a canvas of live frames in the middle with the agent's prompt docked under
// it, and the design of the selected layer on the right. The frames share
// this page's origin (the studio proxies the app), so the page reads their
// documents and stylesheets directly.
import { appPath, cssPath, layerName, styleName, human, toHex, matchedRules, applyTheme, measure, deviceHeight, pageHeight, pinUnits, pinViewport } from '/__studio/lib.js'
import { icon } from '/__studio/icons.js'
import { renderDesign, openPopover, closePopover, sideEdits, sideValue, chooseStyle } from '/__studio/design.js'
import { canvasNavigation, layerMover } from '/__studio/canvas.js'

const $ = (id) => document.getElementById(id)
const el = (tag, props = {}, ...children) => {
  const node = Object.assign(document.createElement(tag), props)
  node.append(...children)
  return node
}
const VIEWPORTS = [
  { name: 'Desktop', width: 1280, icon: 'desktop' },
  { name: 'Tablet', width: 768, icon: 'tablet' },
  { name: 'Phone', width: 390, icon: 'phone' },
]
const state = {
  info: null,
  url: '/',
  theme: '',
  scope: ':root',
  mode: 'select',
  widths: new Set([1280, 390]),
  frames: new Map(), // width -> { iframe, hover, pick, place }
  selected: null, // { path, width }
  selection: null,
  style: null, // { rule, info }: the style the Design panel is editing
  editing: false, // text is being edited on the canvas
  dragLabel: '', // what a handle being dragged is setting
  open: new Set(), // expanded layer paths
  images: [],
  busy: false,
}
const navigation = canvasNavigation($('canvas'), $('canvas-world'), {
  mode: () => state.mode,
  setMode,
  editing: () => state.editing,
  onZoom: (zoom) => {
    const value = Math.round(zoom * 100) + '%'
    if ($('zoom-value').textContent !== value) $('zoom-value').textContent = value
    for (const frame of state.frames.values()) if (frame.place) frame.place(frame.hover, null)
    placeSelections()
  },
  clearSelection: () => { if (state.selected) clearSelection() },
})
const staleMoveDocuments = new WeakSet()
let movingLayer = false

async function api(path, body) {
  const res = await fetch('/__studio/api/' + path, body === undefined ? {} : {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw Object.assign(new Error(data.error || res.statusText), { changes: data.changes })
  return data
}

let toastTimer
function toast(text) {
  $('toast').textContent = text
  $('toast').hidden = false
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => { $('toast').hidden = true }, 4500)
}

// Canvas

function buildFrames() {
  refreshIssues()
  const world = $('canvas-world')
  world.replaceChildren()
  state.frames.clear()
  if (state.selected && !state.widths.has(state.selected.width)) {
    state.selected.width = VIEWPORTS.find(({ width }) => state.widths.has(width)).width
    state.style = null
  }
  for (const vp of VIEWPORTS) {
    if (!state.widths.has(vp.width)) continue
    const iframe = el('iframe', { title: vp.name + ' frame' })
    iframe.style.width = vp.width + 'px'
    iframe.style.height = deviceHeight(vp.width) + 'px'
    const box = el('div', { className: 'frame-box' }, iframe)
    const label = el('p', { className: 'frame-label' }, icon(vp.icon), el('strong', { textContent: vp.name }),
      el('span', { textContent: vp.width + ' px' }))
    world.append(el('div', { className: 'frame' }, label, box))
    const frame = { iframe, width: vp.width }
    state.frames.set(vp.width, frame)
    iframe.addEventListener('load', () => onFrameLoad(frame))
    loadFrame(frame, state.url)
  }
}

function loadFrame(frame, page) {
  frame.page = appPath(page) || '/'
  if (state.mode === 'use') {
    const theme = state.info.themes.find(t => t.name === state.theme)
    const args = new URLSearchParams({ editor: location.origin, page: frame.page })
    if (theme) args.set('theme', JSON.stringify(theme))
    frame.iframe.setAttribute('sandbox', 'allow-scripts allow-same-origin allow-forms')
    frame.iframe.src = state.info.liveOrigin + '/__studio/live.html#' + args
  } else {
    frame.iframe.setAttribute('sandbox', 'allow-same-origin')
    frame.iframe.src = frame.page
  }
}

window.addEventListener('message', event => {
  if (state.mode !== 'use' || event.origin !== state.info?.liveOrigin || event.data?.type !== 'hyperchi-live') return
  const frame = [...state.frames.values()].find(f => f.iframe.contentWindow === event.source)
  if (!frame) return
  if (event.data.escape === true) { setMode('select'); return }
  const page = appPath(event.data.page), height = event.data.height
  if (!page || !Number.isInteger(height) || height < 400 || height > 12000) return
  const moved = page !== frame.page
  frame.page = page
  frame.iframe.style.height = height + 'px'
  if (moved) { state.url = page; $('url').value = page; reportCanvas() }
})

const firstFrame = () => state.frames.values().next().value
const frameDoc = (f) => { try { return f.iframe.contentDocument } catch { return null } }

function onFrameLoad(frame) {
  if (state.mode === 'use') return
  refreshIssues()
  const doc = frameDoc(frame)
  if (!doc || !doc.documentElement) return
  const win = frame.iframe.contentWindow
  applyTheme(doc, state.info.themes, state.theme)
  const frameChrome = doc.createElement('style')
  frameChrome.media = state.mode === 'use' ? 'not all' : 'all'
  frameChrome.textContent = ':root { scrollbar-color: transparent transparent !important; }'
  doc.head.append(frameChrome)
  frame.chrome = frameChrome

  pinViewport(doc, frame.width)
  const fit = () => {
    const h = pageHeight(frame.iframe, deviceHeight(frame.width))
    if (Math.abs(parseFloat(frame.iframe.style.height) - h) > 2) {
      frame.iframe.style.height = h + 'px'
    }
  }
  fit()
  new win.ResizeObserver(fit).observe(doc.body)

  // Two outlines drawn inside the frame: what the pointer is over, and what
  // is selected, each with a name tag. They never take pointer events.
  const outline = (color, solid) => {
    const node = doc.createElement('div')
    node.setAttribute('data-studio', '')
    node.style.cssText = `position:absolute;z-index:2147483647;pointer-events:none;display:none;box-sizing:border-box;border:${solid ? 2 : 1}px solid ${color}`
    const tag = doc.createElement('span')
    tag.style.cssText = `position:absolute;left:-${solid ? 2 : 1}px;bottom:100%;padding:1px 6px;background:${color};color:#fff;font:500 11px/1.5 system-ui,sans-serif;white-space:nowrap;border-radius:6px 6px 0 0`
    tag.append(doc.createElement('span'))
    node.append(tag)
    doc.documentElement.append(node)
    return node
  }
  frame.hover = outline('rgba(29,78,216,0.6)', false)
  frame.pick = outline('#1d4ed8', true)
  const moveTarget = () => {
    if (state.mode !== 'select' || state.editing || movingLayer ||
        frame.width !== state.selected?.width || staleMoveDocuments.has(doc)) return null
    const target = doc.querySelector(state.selected.path)
    return target?.hasAttribute('data-hc-src') && target !== doc.body ? target : null
  }
  const grip = layerMover(frame, doc, { target: moveTarget, move: moveLayer, layerName })
  frame.pick.firstChild.append(grip)
  frame.place = (node, target) => {
    if (!target || !target.isConnected || state.mode !== 'select') { node.style.display = 'none'; return }
    const r = target.getBoundingClientRect()
    Object.assign(node.style, { display: 'block', left: r.left + win.scrollX + 'px', top: r.top + win.scrollY + 'px', width: r.width + 'px', height: r.height + 'px' })
    const inside = r.top * navigation.zoom < 20
    Object.assign(node.firstChild.style, {
      bottom: inside ? 'auto' : '100%',
      top: inside ? '0' : 'auto',
      transform: `scale(${1 / navigation.zoom})`,
      transformOrigin: inside ? 'left top' : 'left bottom',
    })
    if (node !== frame.pick) { node.firstChild.firstChild.textContent = layerName(target); return }
    node.firstChild.firstChild.textContent = state.dragLabel || `${layerName(target)}  ${Math.round(r.width)} \u00d7 ${Math.round(r.height)}`
    grip.style.display = target === moveTarget() ? 'inline-block' : 'none'
    placeHandles(frame, target, r)
  }
  addHandles(frame, doc, win)
  navigation.frame(frame, doc)

  doc.addEventListener('mousemove', (e) => {
    if (state.mode !== 'select' || state.editing) return
    frame.place(frame.hover, e.target.closest('[data-studio]') ? null : e.target)
  }, true)
  doc.addEventListener('mouseleave', () => frame.place(frame.hover, null))
  doc.addEventListener('click', (e) => {
    if (state.mode !== 'select' || state.editing) return
    e.preventDefault()
    e.stopPropagation()
    if (!e.target.closest('[data-studio]')) select(frame, e.target)
  }, true)
  doc.addEventListener('dblclick', (e) => {
    if (state.mode !== 'select' || state.editing || e.target.closest('[data-studio]')) return
    e.preventDefault()
    e.stopPropagation()
    editText(frame, e.target, e)
  }, true)

  const path = appPath(win.location.pathname + win.location.search + win.location.hash)
  if (!path) return
  frame.page = path
  if (frame === firstFrame()) {
    if (path !== state.url) { state.url = path; $('url').value = path }
    renderLayers()
  }
  if (state.selected) {
    const again = doc.querySelector(state.selected.path)
    frame.place(frame.pick, again)
    if (again && frame.width === state.selected.width) inspect(frame, again)
  }
  reportCanvas()
}

let issueScan
function refreshIssues() {
  if ($('panel-issues').hidden) return
  cancelAnimationFrame(issueScan)
  issueScan = requestAnimationFrame(() => {
    const groups = []
    for (const { name, width } of VIEWPORTS) {
      const frame = state.frames.get(width)
      if (!frame) continue
      const doc = frameDoc(frame)
      const group = el('section', { className: 'issue-group' }, el('h3', { textContent: name + ' · ' + width + ' px' }))
      groups.push(group)
      if (!doc?.body || !frame.place) { group.append(el('p', { textContent: 'Frame unavailable.' })); continue }
      const { issues } = measure(doc.defaultView)
      if (!issues.length) group.append(el('p', { textContent: 'No issues found.' }))
      for (const issue of issues) {
        const row = el(issue.selector ? 'button' : 'p', { textContent: issue.message })
        if (issue.source) row.append(el('small', { textContent: issue.source }))
        if (issue.selector) row.addEventListener('click', () => {
          const target = frameDoc(frame)?.querySelector(issue.selector)
          if (!target) { refreshIssues(); return }
          setMode('select')
          select(frame, target).catch(err => toast(err.message))
          navigation.reveal(frame, target)
        })
        group.append(row)
      }
    }
    $('issues').replaceChildren(...groups)
  })
}

function review(title, nodes) {
  $('review-title').textContent = title
  $('review-body').replaceChildren(...nodes)
  if (!$('review').open) $('review').showModal()
}

async function undo() {
  try { await api('undo', {}) } catch (err) {
    if (!err.changes) { toast(err.message); return }
    const nodes = [el('p', { textContent: 'Undo paused. Minus lines are on disk. Plus lines show the proposed restoration.' })]
    for (const [file, diff] of Object.entries(err.changes)) {
      nodes.push(el('h3', { textContent: file }), el('pre', { textContent: diff }))
    }
    review('Review Undo conflict', nodes)
  }
}

async function sharePreview() {
  const button = $('share')
  button.disabled = true
  button.textContent = 'Rendering…'
  try {
    const frame = state.frames.get(state.selected?.width) || firstFrame()
    if (!frame?.page) throw new Error('Select an app frame to share.')
    const data = await api('share', { url: frame.page, width: frame.width, theme: state.theme })
    const input = el('input', { value: data.url, readOnly: true, ariaLabel: 'One-use pairing link' })
    input.addEventListener('focus', () => input.select())
    review('Share this snapshot', [el('p', { textContent: 'Open this link once on the receiving device. Access expires at ' + new Date(data.expires).toLocaleTimeString() + '.' }),
      input, el('p', { textContent: 'Verify the preview certificate’s SHA-256 fingerprint on that device.' }),
      el('code', { textContent: data.fingerprint })])
  } catch (err) { toast(err.message) }
  finally { button.disabled = false; button.textContent = 'Share preview' }
}

function reportCanvas(selection) {
  if (selection !== undefined) state.selection = selection
  const first = firstFrame()
  api('canvas', { url: state.url, width: state.selected ? state.selected.width : first ? first.width : 1280, theme: state.theme, selection: state.selection || null })
    .catch((err) => toast(err.message))
}

async function select(frame, target) {
  const path = cssPath(target)
  if (state.selected?.path !== path || state.selected.width !== frame.width) state.style = null
  state.selected = { path, width: frame.width }
  placeSelections()
  for (let n = target.parentElement; n && n.localName !== 'html'; n = n.parentElement) state.open.add(cssPath(n))
  renderLayers()
  await inspect(frame, target)
}

function placeSelections() {
  for (const f of state.frames.values()) {
    const doc = frameDoc(f)
    if (doc && f.place) f.place(f.pick, state.selected && doc.querySelector(state.selected.path))
  }
}

function clearSelection() {
  state.selected = null
  state.style = null
  closePopover()
  placeSelections()
  $('design').replaceChildren()
  $('code').replaceChildren()
  $('design-empty').hidden = false
  $('code-empty').hidden = false
  reportCanvas(null)
  renderChips()
  renderLayers()
}

// Layers

const SKIP = new Set(['script', 'style', 'template', 'noscript', 'br', 'link', 'meta'])

function renderLayers() {
  const root = $('layers')
  const first = firstFrame()
  const doc = first && frameDoc(first)
  root.replaceChildren()
  if (!doc || !doc.body) return
  const walk = (node, depth) => {
    const kids = node.localName === 'svg' ? [] : [...node.children].filter((c) => !SKIP.has(c.localName) && !c.hasAttribute('data-studio'))
    const path = cssPath(node)
    const open = depth < 2 || state.open.has(path)
    const row = el('div', { className: 'layer', role: 'treeitem' })
    row.style.paddingLeft = 6 + depth * 12 + 'px'
    row.setAttribute('aria-selected', String(!!state.selected && state.selected.path === path))
    const caret = el('button', { type: 'button', className: 'caret', textContent: kids.length ? (open ? '▾' : '▸') : '' })
    caret.setAttribute('aria-label', open ? 'Collapse' : 'Expand')
    caret.disabled = !kids.length
    caret.addEventListener('click', (e) => {
      e.stopPropagation()
      if (open && depth >= 2) state.open.delete(path)
      else if (!open) state.open.add(path)
      else return
      renderLayers()
    })
    const text = !kids.length && !node.classList.length ? (node.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 28) : ''
    const glyph = /^(img|svg|picture|video)$/.test(node.localName) ? 'image'
      : /^(p|span|h[1-6])$/.test(node.localName) ? 'text' : 'frame'
    row.append(caret, icon(glyph), el('span', { className: 'layer-name', textContent: text || layerName(node) }))
    if (!text && !node.classList.length && node.localName !== 'body') row.classList.add('plain')
    const each = (fn) => { for (const f of state.frames.values()) { const d = frameDoc(f); if (d && f.place) fn(f, d.querySelector(path)) } }
    row.addEventListener('mouseenter', () => each((f, target) => f.place(f.hover, target)))
    row.addEventListener('mouseleave', () => each((f) => f.place(f.hover, null)))
    row.addEventListener('click', () => { const target = doc.querySelector(path); if (target) select(first, target) })
    row.querySelector('.layer-name').addEventListener('dblclick', (e) => { e.stopPropagation(); renameLayer(row, node) })
    // Drag a row onto another: its top or bottom edge places the layer before
    // or after, its middle moves the layer inside.
    if (node.localName !== 'body') {
      row.draggable = true
      row.addEventListener('dragstart', (e) => {
        state.dragPath = path
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData('text/plain', layerName(node))
        row.classList.add('dragging')
      })
      row.addEventListener('dragend', () => { state.dragPath = null; state.dropWhere = null; clearDrop() })
    }
    row.addEventListener('dragover', (e) => {
      const dragged = state.dragPath && doc.querySelector(state.dragPath)
      if (!dragged || dragged === node || dragged.contains(node)) {
        state.dropWhere = null
        clearDrop()
        return
      }
      e.preventDefault()
      e.dataTransfer.dropEffect = 'move'
      const box = row.getBoundingClientRect()
      const y = (e.clientY - box.top) / box.height
      const where = node.localName === 'body' ? 'inside' : y < 0.28 ? 'before' : y > 0.72 ? 'after' : 'inside'
      clearDrop()
      row.classList.add('drop-' + where)
      state.dropWhere = where
    })
    row.addEventListener('drop', (e) => {
      e.preventDefault()
      const from = state.dragPath, where = state.dropWhere
      state.dragPath = null
      state.dropWhere = null
      clearDrop()
      const source = from && doc.querySelector(from)
      if (source && where) moveLayer(first, source, node, where)
    })
    if (row.getAttribute('aria-selected') === 'true' && node.localName !== 'body') {
      const actions = el('span', { className: 'layer-actions' })
      for (const [op, name, title] of [['up', 'up', 'Move up'], ['down', 'down', 'Move down'], ['duplicate', 'duplicate', 'Duplicate'], ['delete', 'trash', 'Delete']]) {
        const b = el('button', { type: 'button', title }, icon(name))
        b.setAttribute('aria-label', title)
        b.addEventListener('click', (e) => { e.stopPropagation(); structure(op) })
        actions.append(b)
      }
      row.append(actions)
    }
    root.append(row)
    if (open) for (const kid of kids) walk(kid, depth + 1)
  }
  walk(doc.body, 0)
  const current = root.querySelector('[aria-selected="true"]')
  if (current) current.scrollIntoView({ block: 'nearest' })
}

// Design + code

let inspection = 0
async function inspect(frame, target) {
  const version = ++inspection
  const rules = matchedRules(target)
  const r = target.getBoundingClientRect()
  const selection = {
    path: cssPath(target), tag: target.localName, id: target.id, classes: [...target.classList],
    text: (target.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 160),
    html: target.outerHTML.slice(0, 1600),
    source: (target.closest('[data-hc-src]') || target).getAttribute('data-hc-src') || '',
    box: { width: Math.round(r.width), height: Math.round(r.height) },
    rules: rules.map(({ href, selector, context, nth }) => ({ href, selector, context, nth })),
  }
  reportCanvas(selection)
  let described
  try { described = await api('inspect', { selection }) } catch (err) { toast(err.message); return }
  if (version !== inspection || !target.isConnected ||
      state.selected?.path !== selection.path || state.selected.width !== frame.width) return
  renderSelection(target, rules, described)
  renderChips()
}

// Previews are rules in a style element the studio adds to each frame: they
// show a value while it is being chosen and are dropped when the file reloads.
const previews = new Map()
function preview(rule, prop, value) {
  const id = rule.context.join('|') + '||' + rule.selector + '||' + prop
  if (value.trim() === '' || /[{};]/.test(value)) previews.delete(id)
  else previews.set(id, rule.context.reduceRight((css, ctx) => `${ctx} { ${css} }`, `${rule.selector} { ${prop}: ${value} !important }`))
  paintPreviews()
}
function paintPreviews() {
  for (const f of state.frames.values()) {
    const doc = frameDoc(f)
    if (!doc || !doc.head) continue
    let style = doc.querySelector('style[data-studio]')
    if (!style) { style = doc.createElement('style'); style.setAttribute('data-studio', ''); doc.head.append(style) }
    style.textContent = pinUnits([...previews.values()].join('\n'), f.width, deviceHeight(f.width))
    if (state.selected && f.place) f.place(f.pick, doc.querySelector(state.selected.path))
  }
}

function renderSelection(target, rules, described) {
  $('design-empty').hidden = true
  $('code-empty').hidden = true
  const design = $('design')
  const focused = design.contains(document.activeElement) ? document.activeElement.dataset.key : null
  design.replaceChildren()
  // Last rule in the cascade first: it is the one that wins.
  const pairs = rules.map((rule, i) => ({ rule, info: described.rules[i] })).reverse()
  const rootStyle = target.ownerDocument.defaultView.getComputedStyle(target.ownerDocument.documentElement)
  renderDesign(design, {
    target, pairs, preview,
    onStyle: (rule, info, reach) => { state.style = { rule, info, reach } },
    ownStyle: (name) => ownStyle(target, name),
    tokens: state.info.sheets.flatMap((sheet) => sheet.tokens.filter((t) => t.scope === ':root')),
    resolve: (name) => rootStyle.getPropertyValue(name).trim(),
    commit: (rule, info, declarations) => writeStyles([{ file: info.file, selector: rule.selector, context: rule.context, nth: rule.nth, declarations }]),
    rerender: () => renderSelection(target, rules, described),
  })
  if (focused) {
    const again = [...design.querySelectorAll('[data-key]')].find((n) => n.dataset.key === focused)
    if (again) again.focus()
  }
  // The handles belong to the style the panel just chose: draw them now.
  for (const f of state.frames.values()) {
    const doc = frameDoc(f)
    if (doc && f.place && state.selected) f.place(f.pick, doc.querySelector(state.selected.path))
  }
  renderCode(target, pairs, described)
}

// The Code tab: where the layer comes from, and the CSS behind the design
// panel, for when the exact declaration matters.
function renderCode(target, pairs, described) {
  const root = $('code')
  root.replaceChildren()
  root.append(el('h3', { className: 'section-title', textContent: 'Template' }))
  if (described.source) {
    root.append(el('p', { className: 'mono source', textContent: `${described.source.file}:${described.source.line}` }),
      el('pre', { className: 'snippet', textContent: described.source.lines.join('\n') }))
  } else {
    for (const hit of (described.templates || []).slice(0, 3)) root.append(el('p', { className: 'mono source maybe', textContent: `${hit.file}:${hit.line} ?` }))
    if (!target.ownerDocument.querySelector('[data-hc-src]')) {
      root.append(el('p', { className: 'note', textContent: 'Start the app with HYPERCHI_STUDIO=1 to see the exact template line of each layer.' }))
    }
  }
  root.append(el('h3', { className: 'section-title', textContent: 'CSS rules' }))
  if (!pairs.length) root.append(el('p', { className: 'note', textContent: 'No rule in the project’s stylesheets matches this layer.' }))
  for (const { rule, info } of pairs) {
    const box = el('div', { className: 'rule' + (rule.active ? '' : ' inactive') })
    if (rule.context.length) box.append(el('p', { className: 'rule-context', textContent: rule.context.join(' ') }))
    box.append(el('p', { className: 'rule-head' }, el('code', { textContent: info.selector }), el('span', { textContent: info.file ? `${info.file.split('/').pop()}:${info.line}` : 'not in a project file' })))
    if (info.file) {
      const edit = (prop, value) => writeStyles([{ file: info.file, selector: rule.selector, context: rule.context, nth: rule.nth, declarations: [{ prop, value }] }])
      for (const d of info.declarations) {
        const input = el('input', { value: d.value, spellcheck: false })
        input.setAttribute('list', 'token-values')
        input.setAttribute('aria-label', d.prop)
        input.addEventListener('change', () => edit(d.prop, input.value))
        const remove = el('button', { type: 'button', textContent: '×', title: 'Remove ' + d.prop })
        remove.addEventListener('click', () => edit(d.prop, null))
        box.append(el('div', { className: 'decl' }, el('input', { className: 'prop', value: d.prop, readOnly: true, tabIndex: -1 }), input, remove))
      }
      const prop = el('input', { placeholder: 'property', spellcheck: false })
      const value = el('input', { placeholder: 'value', spellcheck: false })
      value.setAttribute('list', 'token-values')
      value.addEventListener('change', () => { if (prop.value.trim() && value.value.trim()) edit(prop.value.trim(), value.value.trim()) })
      box.append(el('div', { className: 'decl' }, prop, value, el('span')))
    }
    root.append(box)
  }
}

async function writeStyles(edits) {
  try { showIssues(await api('styles', { edits })) } catch (err) { toast(err.message) }
}

function showIssues(result) {
  if (result.issues && result.issues.length) toast(result.issues.map((i) => i.message).join(' · '))
}

// Styles (tokens)

function scopes() {
  const set = new Set([':root'])
  for (const sheet of state.info.sheets) for (const t of sheet.tokens) set.add(t.scope)
  return [...set]
}

// A scope as a designer names it: the base values, or a theme.
function scopeName(scope) {
  if (scope === ':root') return state.info.themes.length ? 'Base' : 'Tokens'
  const theme = state.info.themes.find((t) => t.scope === scope)
  return theme ? human(theme.name) : scope
}

const GROUPS = [
  ['color', 'Colors'], ['font', 'Typography'], ['radius', 'Corner radius'], ['length', 'Sizes'],
  ['number', 'Numbers'], ['time', 'Motion'], ['easing', 'Motion curves'], ['shadow', 'Shadows'], ['alias', 'Aliases'], ['other', 'Other'],
]
const isRadius = (t) => t.type === 'length' && /^--(?:radius|r)(?:-|$)/.test(t.name)
const groupOf = (t) => (isRadius(t) ? 'radius' : t.type)

function renderTokens() {
  const bar = $('scopes')
  bar.replaceChildren()
  if (!scopes().includes(state.scope)) state.scope = ':root'
  for (const scope of scopes()) {
    const b = el('button', { type: 'button', textContent: scopeName(scope), title: scope })
    b.setAttribute('aria-pressed', String(scope === state.scope))
    b.addEventListener('click', () => { state.scope = scope; renderTokens() })
    bar.append(b)
  }
  bar.hidden = scopes().length < 2

  for (const type of ['color', 'length', 'font', 'number', 'shadow']) {
    const list = $('tokens-' + type)
    list.replaceChildren()
    for (const sheet of state.info.sheets) {
      for (const t of sheet.tokens) if (t.scope === ':root' && t.type === type) list.append(el('option', { value: `var(${t.name})`, label: t.value }))
    }
  }
  const values = $('token-values')
  values.replaceChildren()

  const root = $('tokens')
  root.replaceChildren()
  const first = firstFrame()
  const doc = first && frameDoc(first)
  const resolved = doc && doc.documentElement ? doc.defaultView.getComputedStyle(doc.documentElement) : null
  for (const sheet of state.info.sheets) {
    const base = sheet.tokens.filter((t) => t.scope === ':root')
    const here = new Map(sheet.tokens.filter((t) => t.scope === state.scope).map((t) => [t.name, t]))
    if (!base.length && !here.size) continue
    if (state.info.sheets.length > 1) root.append(el('p', { className: 'sheet-name', textContent: sheet.file.split('/').pop() }))
    for (const t of base) values.append(el('option', { value: `var(${t.name})` }))
    for (const [group, title] of GROUPS) {
      const list = base.filter((t) => groupOf(t) === group)
      if (!list.length) continue
      const box = el('div', { className: 'token-group ' + group }, el('h3', { className: 'section-title', textContent: title }))
      for (const t of list) box.append(tokenRow(sheet.file, here.get(t.name) || t, state.scope !== ':root' && !here.has(t.name), group, resolved))
      root.append(box)
    }
  }
}

const HEX = /^#(?:[0-9a-f]{3}|[0-9a-f]{6})$/i
const longHex = (v) => (v.length === 4 ? '#' + [...v.slice(1)].map((c) => c + c).join('') : v)

function tokenRow(file, token, inherited, group, resolved) {
  const previewToken = (v) => {
    for (const f of state.frames.values()) {
      const root = frameDoc(f) && frameDoc(f).documentElement
      if (root && scopeActive()) root.style.setProperty(token.name, pinUnits(v, f.width, deviceHeight(f.width)))
    }
  }
  const commit = async (v) => {
    if (v.trim() === token.value && !inherited) return
    try { showIssues(await api('tokens', { edits: [{ name: token.name, value: v.trim(), scope: state.scope, file }] })) } catch (err) { toast(err.message); previewToken(token.value) }
  }
  const name = el('span', { className: 'token-name', textContent: human(token.name), title: token.name })
  const row = el('div', { className: 'token' + (inherited ? ' inherited' : ''), title: inherited ? `Not set in ${scopeName(state.scope)}; showing the base value. Editing adds it here.` : '' })

  if (group === 'color') {
    const live = resolved ? resolved.getPropertyValue(token.name).trim() : token.value
    const swatch = el('i', { className: 'chip-color' })
    swatch.style.background = scopeActive() ? live || token.value : token.value
    const button = el('button', { type: 'button', className: 'token-row' }, swatch, name, el('span', { className: 'token-value', textContent: HEX.test(token.value) ? token.value.toUpperCase() : toHex(token.value) }))
    button.addEventListener('click', () => {
      let saved = false
      const text = el('input', { value: token.value, spellcheck: false })
      text.setAttribute('aria-label', token.name + ' value')
      const panel = el('div', { className: 'color-pop' }, el('p', { className: 'pop-title', textContent: human(token.name) }))
      const done = (v) => { saved = true; closePopover(); commit(v) }
      text.addEventListener('input', () => previewToken(text.value))
      text.addEventListener('keydown', (e) => { if (e.key === 'Enter') done(text.value) })
      const rowEl = el('div', { className: 'pop-row' }, text)
      if (HEX.test(token.value)) {
        const picker = el('input', { type: 'color', value: longHex(token.value) })
        picker.setAttribute('aria-label', token.name + ' picker')
        picker.addEventListener('input', () => { text.value = picker.value; previewToken(picker.value) })
        picker.addEventListener('change', () => done(picker.value))
        rowEl.prepend(picker)
      }
      const save = el('button', { type: 'button', className: 'primary', textContent: 'Save' })
      save.addEventListener('click', () => done(text.value))
      rowEl.append(save)
      panel.append(rowEl, el('p', { className: 'pop-caption', textContent: token.name }))
      openPopover(button, panel, () => { if (!saved) previewToken(token.value) })
      text.focus()
    })
    row.append(button)
    return row
  }

  const input = el('input', { type: 'text', value: token.value, spellcheck: false })
  input.setAttribute('aria-label', token.name)
  input.addEventListener('input', () => previewToken(input.value))
  input.addEventListener('change', () => commit(input.value))
  let sample = el('i', { className: 'chip-blank' })
  if (group === 'font') {
    sample = el('i', { className: 'chip-font', textContent: 'Ag' })
    sample.style.fontFamily = token.value
  } else if (group === 'radius') {
    sample = el('i', { className: 'chip-radius' })
    sample.style.borderTopLeftRadius = token.value
  }
  row.append(el('div', { className: 'token-row' }, sample, name, input))
  return row
}

// A token previews only when its scope is the theme on the canvas.
function scopeActive() {
  if (state.scope === ':root') return true
  const theme = state.info.themes.find((t) => t.scope === state.scope)
  return theme ? theme.name === state.theme : true
}

// Refresh

async function loadState() {
  state.info = await api('state')
  $('project').textContent = state.info.project
  document.title = state.info.project + ' · HyperChi Studio'
  renderTokens()
}

function refreshStyles() {
  const stamp = Date.now()
  for (const f of state.frames.values()) {
    const doc = frameDoc(f)
    if (!doc) continue
    doc.documentElement.removeAttribute('style')
    for (const link of doc.querySelectorAll('link[rel~="stylesheet"]')) {
      const url = new URL(link.href)
      if (url.origin !== location.origin) continue
      url.searchParams.set('studio', stamp)
      const next = link.cloneNode()
      next.href = url.href
      next.addEventListener('load', () => {
        link.remove()
        pinViewport(doc, f.width)
        refreshIssues()
        previews.clear()
        paintPreviews()
        if (f === firstFrame()) renderTokens()
        if (state.selected) {
          const again = doc.querySelector(state.selected.path)
          f.place(f.pick, again)
          if (again && f.width === state.selected.width) inspect(f, again)
        }
      })
      link.after(next)
    }
  }
}

let reloadTimer
function onChanged({ files, quiet }) {
  loadState().catch((err) => toast(err.message))
  refreshIssues()
  if (state.mode === 'use') {
    for (const frame of state.frames.values()) loadFrame(frame, frame.page)
    return
  }
  if (quiet) return // the page already shows this change
  if (files.some((f) => !f.endsWith('.css'))) {
    clearTimeout(reloadTimer)
    reloadTimer = setTimeout(() => { for (const f of state.frames.values()) f.iframe.contentWindow.location.reload() }, 900)
  } else {
    refreshStyles()
  }
}

// Agent

function addMessage(kind, text) {
  $('log').hidden = false
  const node = el('div', { className: 'msg ' + kind })
  if (kind === 'agent') {
    for (const [i, part] of text.split(/`([^`\n]+)`/).entries()) node.append(i % 2 ? el('code', { textContent: part }) : part)
  } else {
    node.textContent = text
  }
  const list = $('messages')
  list.append(node)
  list.scrollTop = list.scrollHeight
  return node
}

// What the agent is doing, in the words of the work, not the tool.
const ACTIVITY = {
  get_context: 'Looking at the page', get_guidelines: 'Reading the design guidelines', set_tokens: 'Changing styles',
  set_styles: 'Changing the design', check_layout: 'Measuring the layout', screenshot: 'Taking a look',
  finish: 'Checking the result', Read: 'Reading', Edit: 'Editing', Write: 'Writing', Glob: 'Finding files', Grep: 'Searching',
  shell: 'Running a command', edit: 'Editing',
}

let working
function setBusy(busy) {
  state.busy = busy
  $('send').hidden = busy
  $('stop').hidden = !busy
  if (!busy && working) { working.remove(); working = null }
}

function onAgent(ev) {
  if (working) { working.remove(); working = null }
  switch (ev.kind) {
    case 'start': setBusy(true); break
    case 'text': addMessage('agent', ev.text); break
    case 'tool': addMessage('tool', (ACTIVITY[ev.name] || ev.name) + (ev.detail ? '  ' + ev.detail : '')); break
    case 'done':
      setBusy(false)
      addMessage('status ' + (ev.ok ? 'ok' : 'fail'), ev.ok ? `Done${ev.seconds ? ` in ${ev.seconds}s` : ''}` : (ev.text || 'The agent stopped with an error.'))
      return
  }
  if (state.busy) working = addMessage('status working', 'Working')
}

function renderChips() {
  const chips = $('chips')
  chips.replaceChildren()
  if (state.selected) {
    const first = firstFrame()
    const target = first && frameDoc(first) && frameDoc(first).querySelector(state.selected.path)
    const drop = el('button', { type: 'button', textContent: '×', title: 'Clear the selection' })
    drop.addEventListener('click', clearSelection)
    chips.append(el('span', { className: 'chip' }, target ? layerName(target) : 'Selection', drop))
  }
  state.images.forEach((src, i) => {
    const drop = el('button', { type: 'button', textContent: '×', title: 'Remove the image' })
    drop.addEventListener('click', () => { state.images.splice(i, 1); renderChips() })
    chips.append(el('span', { className: 'chip' }, el('img', { src, alt: '' }), 'Image', drop))
  })
}

function addImages(files) {
  for (const file of files) {
    if (!file.type.startsWith('image/')) continue
    const reader = new FileReader()
    reader.addEventListener('load', () => { state.images.push(reader.result); renderChips() })
    reader.readAsDataURL(file)
  }
}

let fresh = false
async function send(e) {
  e.preventDefault()
  const message = $('message').value.trim()
  if (!message || state.busy) return
  addMessage('user', message)
  setBusy(true)
  working = addMessage('status working', 'Starting ' + $('agent').selectedOptions[0].textContent)
  try {
    await api('chat', { agent: $('agent').value, message, images: state.images, fresh })
    $('message').value = ''
    $('message').style.height = ''
    state.images = []
    fresh = false
    renderChips()
  } catch (err) {
    setBusy(false)
    addMessage('status fail', err.message)
  }
}

// Wiring

function tabs(names) {
  for (const name of names) {
    $('tab-' + name).addEventListener('click', () => {
      for (const n of names) {
        $('tab-' + n).setAttribute('aria-selected', String(n === name))
        $('panel-' + n).hidden = n !== name
      }
    })
  }
}

function setMode(mode) {
  const switchOrigin = (state.mode === 'use') !== (mode === 'use')
  state.mode = mode
  for (const name of ['select', 'pan', 'use']) $('mode-' + name).setAttribute('aria-pressed', String(mode === name))
  navigation.sync()
  if (switchOrigin) { clearSelection(); buildFrames(); return }
  for (const frame of state.frames.values()) {
    if (frame.chrome) frame.chrome.media = mode === 'use' ? 'not all' : 'all'
    if (frame.place) frame.place(frame.hover, null)
  }
  placeSelections()
}

function showBilling() {
  const agent = state.info.agents.find((a) => a.id === $('agent').value)
  $('billing').textContent = agent ? (agent.available ? `${agent.name}, billed to ${agent.billing}` : `The ${agent.id} command is not installed on this machine.`) : ''
}

function setTheme(name) {
  refreshIssues()
  state.theme = name
  for (const b of $('themes').children) b.setAttribute('aria-pressed', String(b.dataset.theme === name))
  for (const f of state.frames.values()) {
    if (state.mode === 'use') loadFrame(f, f.page)
    else { const d = frameDoc(f); if (d) applyTheme(d, state.info.themes, name) }
  }
  const theme = state.info.themes.find((t) => t.name === name)
  state.scope = theme ? theme.scope : ':root'
  renderTokens()
  reportCanvas()
}

function wirePanels() {
  const compact = matchMedia('(max-width: 860px)')
  const setPanel = (side, shown) => {
    const button = $('toggle-' + side)
    button.setAttribute('aria-expanded', String(shown))
    $('work').toggleAttribute('data-hide-' + side, !shown)
    $('pane-' + side).hidden = !shown
  }
  for (const [side, name] of [['left', 'sidebar'], ['right', 'inspector']]) {
    const button = $('toggle-' + side)
    button.prepend(icon(name))
    setPanel(side, !compact.matches)
    button.addEventListener('click', () => {
      const show = button.getAttribute('aria-expanded') === 'false'
      if (show && compact.matches) setPanel(side === 'left' ? 'right' : 'left', false)
      setPanel(side, show)
    })
  }
}

async function start() {
  await loadState()
  for (const vp of VIEWPORTS) {
    const b = el('button', { type: 'button', title: `${vp.name} frame, ${vp.width}px` }, icon(vp.icon), el('span', { className: 'sr', textContent: vp.name }))
    b.setAttribute('aria-pressed', String(state.widths.has(vp.width)))
    b.addEventListener('click', () => {
      if (state.widths.has(vp.width) && state.widths.size > 1) state.widths.delete(vp.width)
      else state.widths.add(vp.width)
      b.setAttribute('aria-pressed', String(state.widths.has(vp.width)))
      buildFrames()
    })
    $('viewports').append(b)
  }
  const themeNames = [{ name: '', label: state.info.themes.some((t) => /dark/i.test(t.name)) ? 'Light' : 'Default' }, ...state.info.themes.map((t) => ({ name: t.name, label: human(t.name) }))]
  for (const t of themeNames) {
    const b = el('button', { type: 'button', textContent: t.label })
    b.dataset.theme = t.name
    b.setAttribute('aria-pressed', String(t.name === ''))
    b.addEventListener('click', () => setTheme(t.name))
    $('themes').append(b)
  }
  $('themes').hidden = state.info.themes.length === 0
  for (const a of state.info.agents) $('agent').append(el('option', { value: a.id, textContent: a.name, disabled: !a.available }))
  $('agent').value = state.info.agent
  $('agent').addEventListener('change', showBilling)
  showBilling()

  $('address').addEventListener('submit', (e) => {
    e.preventDefault()
    let url = $('url').value.trim() || '/'
    if (!url.startsWith('/')) url = '/' + url
    const page = appPath(url)
    if (!page) { toast('Choose a path in the app.'); return }
    state.url = page
    clearSelection()
    for (const f of state.frames.values()) loadFrame(f, page)
  })
  $('zoom-out').addEventListener('click', () => navigation.zoomBy(1 / 1.25))
  $('zoom-in').addEventListener('click', () => navigation.zoomBy(1.25))
  $('zoom-fit').addEventListener('click', () => navigation.fit())
  for (const [mode, glyph] of [['select', 'select'], ['pan', 'hand'], ['use', 'preview']]) {
    const tool = $('mode-' + mode)
    tool.prepend(icon(glyph))
    tool.addEventListener('click', () => setMode(mode))
  }
  $('undo').prepend(icon('undo'))
  wirePanels()
  tabs(['layers', 'styles', 'issues'])
  $('tab-issues').addEventListener('click', refreshIssues)
  $('run-checks').addEventListener('click', refreshIssues)
  $('share').hidden = !state.info.sharing
  $('share').addEventListener('click', sharePreview)
  $('insert').addEventListener('click', () => (state.selected ? openInsert($('insert')) : toast('Select a layer to insert after.')))
  tabs(['design', 'code'])
  $('undo').addEventListener('click', undo)
  document.addEventListener('keydown', (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key === 'z' && !/^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName)) {
      e.preventDefault()
      if (!$('review').open) undo()
    }
    if (e.key === 'Escape' && state.selected && document.activeElement === document.body) clearSelection()
  })

  $('composer').addEventListener('submit', send)
  const message = $('message')
  message.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey) send(e) })
  message.addEventListener('input', () => { message.style.height = 'auto'; message.style.height = Math.min(message.scrollHeight, 140) + 'px' })
  message.addEventListener('paste', (e) => addImages(e.clipboardData.files))
  $('attach').addEventListener('change', (e) => { addImages(e.target.files); e.target.value = '' })
  $('stop').addEventListener('click', () => api('stop', {}).catch((err) => toast(err.message)))
  $('fresh').addEventListener('click', () => { fresh = true; $('messages').replaceChildren(); $('log').hidden = true })
  $('log-close').addEventListener('click', () => { $('log').hidden = true })
  message.addEventListener('focus', () => { if ($('messages').children.length) $('log').hidden = false })

  const events = new EventSource('/__studio/api/events')
  events.addEventListener('changed', (e) => onChanged(JSON.parse(e.data)))
  events.addEventListener('agent', (e) => onAgent(JSON.parse(e.data)))
  buildFrames()
  navigation.fit(0.75)
}


// Handles on the selection: drag an edge or the corner to size the layer,
// drag a bar inside an edge to change that side's padding. They write to the
// style the Design panel is editing.
function addHandles(frame, doc, win) {
  const make = (kind, cursor, css) => {
    const h = doc.createElement('i')
    h.dataset.kind = kind
    h.style.cssText = `position:absolute;pointer-events:auto;touch-action:none;cursor:${cursor};${css}`
    frame.pick.append(h)
    return h
  }
  const knob = 'width:9px;height:9px;background:#fff;border:1.5px solid #1d4ed8;border-radius:6px;'
  const bar = 'background:#1d4ed8;opacity:0.5;border-radius:6px;'
  // Margin sits outside the layer, so its bars are hollow where padding's are solid.
  const rail = 'background:#fff;border:1.5px solid #1d4ed8;box-sizing:border-box;border-radius:6px;'
  frame.handles = {
    width: make('width', 'ew-resize', knob + 'right:-6px;top:calc(50% - 5px)'),
    height: make('height', 'ns-resize', knob + 'bottom:-6px;left:calc(50% - 5px)'),
    size: make('size', 'nwse-resize', knob + 'right:-6px;bottom:-6px'),
    top: make('pad-top', 'ns-resize', bar + 'width:20px;height:4px;left:calc(50% - 10px)'),
    bottom: make('pad-bottom', 'ns-resize', bar + 'width:20px;height:4px;left:calc(50% - 10px)'),
    left: make('pad-left', 'ew-resize', bar + 'width:4px;height:20px;top:calc(50% - 10px)'),
    right: make('pad-right', 'ew-resize', bar + 'width:4px;height:20px;top:calc(50% - 10px)'),
    marginTop: make('mar-top', 'ns-resize', rail + 'width:20px;height:4px;left:calc(50% - 10px)'),
    marginBottom: make('mar-bottom', 'ns-resize', rail + 'width:20px;height:4px;left:calc(50% - 10px)'),
    marginLeft: make('mar-left', 'ew-resize', rail + 'width:4px;height:20px;top:calc(50% - 10px)'),
    marginRight: make('mar-right', 'ew-resize', rail + 'width:4px;height:20px;top:calc(50% - 10px)'),
    gap: make('gap', 'ew-resize', 'background:#1d4ed8;border-radius:6px;box-shadow:0 0 0 2px #fff;'),
  }
  const rem = () => parseFloat(win.getComputedStyle(doc.documentElement).fontSize) || 16
  // Snap to an eighth of a rem, as a design scale does; Alt gives exact pixels,
  // and a style already written in pixels stays in pixels.
  const measure = (px, exact, declared) => {
    px = Math.max(0, px)
    if (exact || /px$/.test(declared)) return Math.round(px) + 'px'
    const value = Math.round(px / rem() / 0.125) * 0.125
    return value === 0 ? '0' : value + 'rem'
  }
  const opposite = { top: 'bottom', bottom: 'top', left: 'right', right: 'left' }
  const names = { width: 'Width', height: 'Height', gap: 'Gap' }

  frame.pick.addEventListener('pointerdown', (e) => {
    const kind = e.target.dataset && e.target.dataset.kind
    const target = state.selected && doc.querySelector(state.selected.path)
    if (!kind || !target || !state.style) return
    e.preventDefault()
    e.stopPropagation()
    const { rule, info } = state.style
    const declared = new Map(info.declarations.map((d) => [d.prop, d.value]))
    const cs = win.getComputedStyle(target), r = target.getBoundingClientRect()
    const from = { x: e.clientX, y: e.clientY, width: r.width, height: r.height }
    for (const side of ['top', 'right', 'bottom', 'left']) {
      from[side] = parseFloat(cs.getPropertyValue('padding-' + side)) || 0
      from['m' + side] = parseFloat(cs.getPropertyValue('margin-' + side)) || 0
    }
    const column = e.target.dataset.axis === 'y'
    from.gap = parseFloat(column ? cs.rowGap : cs.columnGap) || 0
    let edits = new Map()
    try { e.target.setPointerCapture(e.pointerId) } catch { /* the pointer is already gone; the drag ends on its own */ }
    const move = (ev) => {
      const dx = ev.clientX - from.x, dy = ev.clientY - from.y
      edits = new Map()
      if (kind === 'width' || kind === 'size') edits.set('width', measure(from.width + dx, ev.altKey, declared.get('width') || ''))
      if (kind === 'height' || kind === 'size') edits.set('height', measure(from.height + dy, ev.altKey, declared.get('height') || ''))
      if (kind.startsWith('pad-')) {
        const side = kind.slice(4)
        const delta = side === 'top' ? dy : side === 'bottom' ? -dy : side === 'left' ? dx : -dx
        const value = measure(from[side] + delta, ev.altKey, sideValue(info, 'padding', side))
        edits.set('padding-' + side, value)
        if (ev.shiftKey) edits.set('padding-' + opposite[side], value)
      }
      if (kind.startsWith('mar-')) {
        // Margin grows as its bar is pulled away from the layer.
        const side = kind.slice(4)
        const delta = side === 'top' ? -dy : side === 'bottom' ? dy : side === 'left' ? -dx : dx
        const value = measure(from['m' + side] + delta, ev.altKey, sideValue(info, 'margin', side))
        edits.set('margin-' + side, value)
        if (ev.shiftKey) edits.set('margin-' + opposite[side], value)
      }
      if (kind === 'gap') edits.set('gap', measure(from.gap + (column ? dy : dx), ev.altKey, declared.get('gap') || ''))
      const label = (prop) => names[prop] || human(prop.replace('-', ' '))
      state.dragLabel = [...edits].map(([prop, value]) => `${label(prop)} ${value}`).join('   ') +
        (state.style.reach > 1 ? `   \u00b7 all ${state.style.reach} ${styleName(rule.selector)} layers` : '')
      for (const [prop, value] of edits) preview(rule, prop, value)
    }
    const up = () => {
      e.target.removeEventListener('pointermove', move)
      e.target.removeEventListener('pointerup', up)
      e.target.removeEventListener('pointercancel', up)
      state.dragLabel = ''
      const padding = {}, margin = {}, declarations = []
      for (const [prop, value] of edits) {
        if (prop.startsWith('padding-')) padding[prop.slice(8)] = value
        else if (prop.startsWith('margin-')) margin[prop.slice(7)] = value
        else declarations.push({ prop, value })
      }
      declarations.push(...sideEdits(info, 'padding', padding), ...sideEdits(info, 'margin', margin))
      if (declarations.length) writeStyles([{ file: info.file, selector: rule.selector, context: rule.context, nth: rule.nth, declarations }])
      else paintPreviews()
    }
    e.target.addEventListener('pointermove', move)
    e.target.addEventListener('pointerup', up)
    e.target.addEventListener('pointercancel', up)
  })
}

// Put each handle where it belongs on the selection: sizing knobs on the
// edges, padding bars in the middle of each side's padding.
function placeHandles(frame, target, r) {
  if (!frame.handles) return
  const cs = target.ownerDocument.defaultView.getComputedStyle(target)
  // Sizing knobs fit on almost anything; padding bars need room inside.
  const active = state.mode === 'select' && !!state.style && frame.width === state.selected?.width
  const roomy = r.width >= 40 && r.height >= 24
  const sides = ['top', 'right', 'bottom', 'left']
  for (const [name, h] of Object.entries(frame.handles)) {
    if (name === 'gap') continue
    const margin = name.startsWith('margin')
    const side = margin ? name.slice(6).toLowerCase() : name
    const bar = sides.includes(side)
    const shown = active && (bar ? roomy : r.width > 12 && r.height > 12)
    h.style.display = shown ? 'block' : 'none'
    if (!shown || !bar) continue
    if (margin) {
      // Outside the edge, in the middle of the margin, and never under the knobs.
      const m = parseFloat(cs.getPropertyValue('margin-' + side)) || 0
      h.style[side] = -Math.max(12, m / 2 + 2) + 'px'
    } else {
      const pad = parseFloat(cs.getPropertyValue('padding-' + side)) || 0
      h.style[side] = Math.max(1, pad / 2 - 2) + 'px'
    }
  }
  // The gap handle sits in the first gap of a flex or grid layer.
  const gap = frame.handles.gap
  const kids = [...target.children].filter((c) => !c.hasAttribute('data-studio') && c.getBoundingClientRect().width > 0)
  const boxed = /flex|grid/.test(cs.display) && kids.length > 1
  gap.style.display = active && boxed ? 'block' : 'none'
  if (active && boxed) {
    const a = kids[0].getBoundingClientRect(), b = kids[1].getBoundingClientRect()
    const column = b.top >= a.bottom - 1
    gap.dataset.axis = column ? 'y' : 'x'
    gap.style.cursor = column ? 'ns-resize' : 'ew-resize'
    Object.assign(gap.style, column
      ? { width: '20px', height: '4px', left: a.left - r.left + a.width / 2 - 10 + 'px', top: (a.bottom + b.top) / 2 - r.top - 2 + 'px' }
      : { width: '4px', height: '20px', left: (a.right + b.left) / 2 - r.left - 2 + 'px', top: a.top - r.top + a.height / 2 - 10 + 'px' })
  }
}

// Edit text where it stands: the whole of a layer that holds only text, or
// the run of text under the pointer in a layer that also holds other layers.
// The server checks the template agrees that the text is static.
function editText(frame, target, event) {
  const doc = target.ownerDocument
  if (!templateEditReady(doc)) return
  const host = target.closest('[data-hc-src]')
  if (!host || host !== target) {
    toast(doc.querySelector('[data-hc-src]') ? 'This layer cannot be edited as text here.' : 'Start the app with HYPERCHI_STUDIO=1 to edit text on the canvas.')
    return
  }
  // What becomes editable: the layer itself, or a wrapper put around one run.
  let editable = target
  let run = null
  if (target.children.length) {
    const range = doc.caretRangeFromPoint ? doc.caretRangeFromPoint(event.clientX, event.clientY) : null
    run = range && range.startContainer.nodeType === 3 && range.startContainer.parentNode === target ? range.startContainer : null
    if (!run || !run.data.trim()) {
      toast('Double-click the text itself. This spot holds another layer, not text.')
      return
    }
    editable = doc.createElement('span')
    editable.setAttribute('data-studio-edit', '')
    run.replaceWith(editable)
    editable.append(run)
  } else if (!target.textContent.trim()) {
    toast('This layer has no text to edit.')
    return
  }
  const squeeze = (s) => s.trim().replace(/\s+/g, ' ')
  const old = editable.textContent
  const path = cssPath(target)
  let cancelled = false
  state.editing = true
  for (const f of state.frames.values()) if (f.place) { f.place(f.hover, null); f.place(f.pick, null) }
  editable.setAttribute('contenteditable', 'plaintext-only')
  editable.style.outline = '2px solid #1d4ed8'
  editable.style.outlineOffset = '2px'
  editable.focus()
  doc.getSelection().selectAllChildren(editable)
  const key = (e) => {
    if (e.key === 'Enter') { e.preventDefault(); editable.blur() }
    if (e.key === 'Escape') { cancelled = true; editable.blur() }
    e.stopPropagation()
  }
  // Put back plain text: a run goes back to being a text node of its layer.
  const settle = (text) => {
    editable.removeAttribute('contenteditable')
    editable.style.outline = ''
    editable.style.outlineOffset = ''
    if (run) editable.replaceWith(doc.createTextNode(text))
    else editable.textContent = text
  }
  const done = async () => {
    editable.removeEventListener('keydown', key)
    state.editing = false
    const typed = editable.textContent
    const text = squeeze(typed)
    if (cancelled || !text || text === squeeze(old)) { settle(old); return }
    // A run keeps the spaces that separate it from the layers beside it.
    const lead = /^\s*/.exec(old)[0], trail = /\s*$/.exec(old)[0]
    try {
      const res = await api('text', { source: target.getAttribute('data-hc-src'), tag: target.localName, old, text })
      settle(run ? lead + text + trail : text)
      for (const f of state.frames.values()) {
        if (f === frame) continue
        const twin = frameDoc(f) && frameDoc(f).querySelector(path)
        if (twin && !run) twin.textContent = text
        else if (run) setTimeout(() => f.iframe.contentWindow.location.reload(), 600)
      }
      renderLayers()
      toast(`Saved to ${res.file}:${res.line}.`)
    } catch (err) {
      settle(old)
      toast(err.message)
    }
  }
  editable.addEventListener('keydown', key)
  editable.addEventListener('blur', done, { once: true })
}

// Give the selected layer a class of its own, and a style to go with it.
async function ownStyle(target, name) {
  if (!templateEditReady(target.ownerDocument)) return false
  if (!target.hasAttribute('data-hc-src')) {
    toast('Start the app with HYPERCHI_STUDIO=1 to give a layer its own style.')
    return false
  }
  try {
    await api('own-style', { source: target.getAttribute('data-hc-src'), tag: target.localName, classes: [...target.classList], name })
    chooseStyle('.' + name)
    toast(`Created the style ${human(name)}. It appears here once the app has reloaded the template.`)
    return true
  } catch (err) {
    toast(err.message)
    return false
  }
}

// Move, duplicate, delete, insert, or rename the selected layer in its
// template. The server refuses whatever it cannot do safely and says why.
async function structure(op, extra = {}) {
  const first = firstFrame()
  const doc = first && frameDoc(first)
  const target = doc && state.selected && doc.querySelector(state.selected.path)
  if (!target) { toast('Select a layer first.'); return false }
  if (!templateEditReady(doc)) return false
  if (!target.hasAttribute('data-hc-src')) {
    toast('Start the app with HYPERCHI_STUDIO=1 to change the page\u2019s structure.')
    return false
  }
  try {
    await api('structure', { op, source: target.getAttribute('data-hc-src'), tag: target.localName, classes: [...target.classList], ...extra })
  } catch (err) {
    toast(err.message)
    return false
  }
  // Show the result at once; the frames reload from the app a moment later.
  const path = state.selected.path
  if (op === 'delete') { clearSelection(); return true }
  for (const f of state.frames.values()) {
    const node = frameDoc(f) && frameDoc(f).querySelector(path)
    if (!node) continue
    const other = op === 'up' ? node.previousElementSibling : node.nextElementSibling
    if (op === 'up' && other) other.before(node)
    if (op === 'down' && other) other.after(node)
    if (op === 'rename') { if (extra.name) node.dataset.layer = extra.name; else delete node.dataset.layer }
    if (f === first) state.selected.path = cssPath(node)
  }
  renderLayers()
  return true
}

function clearDrop() {
  for (const row of $('layers').querySelectorAll('.drop-before, .drop-after, .drop-inside, .dragging')) {
    row.classList.remove('drop-before', 'drop-after', 'drop-inside', 'dragging')
  }
}

function templateEditReady(doc) {
  if (!movingLayer && !staleMoveDocuments.has(doc)) return true
  toast('Wait for the canvas to reload before editing the template again.')
  return false
}

// Move one layer before, after, or inside another, in the template. The
// server refuses a move that would cross template logic or leave the file.
async function moveLayer(frame, node, dest, where) {
  const doc = frameDoc(frame)
  if (!doc || node.ownerDocument !== doc || !node.isConnected || !dest.isConnected || node.contains(dest)) return
  if (!templateEditReady(doc)) return
  if (!node.hasAttribute('data-hc-src') || !dest.hasAttribute('data-hc-src')) {
    toast(doc.querySelector('[data-hc-src]') ? 'One of these layers cannot be moved here.' : 'Start the app with HYPERCHI_STUDIO=1 to rearrange layers.')
    return
  }
  const ref = (n) => ({ source: n.getAttribute('data-hc-src'), tag: n.localName, classes: [...n.classList] })
  const from = ref(node), to = ref(dest)
  const same = (n, info) => n && n.getAttribute('data-hc-src') === info.source && n.localName === info.tag &&
    n.classList.length === info.classes.length && info.classes.every((name) => n.classList.contains(name))
  const fromPath = cssPath(node), toPath = cssPath(dest)
  const targets = [], documents = []
  for (const f of state.frames.values()) {
    const d = frameDoc(f)
    if (!d) continue
    documents.push(d)
    const n = d.querySelector(fromPath), t = d.querySelector(toPath)
    if (same(n, from) && same(t, to) && !n.contains(t)) targets.push([f, n, t])
  }
  movingLayer = true
  placeSelections()
  try {
    await api('structure', { op: 'move', ...from, position: where, dest: to })
  } catch (err) {
    movingLayer = false
    placeSelections()
    toast(err.message)
    return
  }
  // Show the result at once; the frames reload from the app a moment later.
  for (const d of documents) staleMoveDocuments.add(d)
  movingLayer = false
  for (const [f, n, t] of targets) {
    if (n.ownerDocument !== frameDoc(f) || !n.isConnected || !t.isConnected) continue
    if (where === 'before') t.before(n)
    else if (where === 'after') t.after(n)
    else t.append(n)
  }
  if (state.frames.get(frame.width) === frame && frameDoc(frame) === doc) select(frame, node)
  else placeSelections()
}

function renameLayer(row, node) {
  const name = row.querySelector('.layer-name')
  const input = el('input', { className: 'layer-rename', value: layerName(node), spellcheck: false })
  input.setAttribute('aria-label', 'Layer name')
  row.draggable = false // so the name can be selected, not dragged
  name.replaceWith(input)
  input.focus()
  input.select()
  let done = false
  const finish = async (save) => {
    if (done) return
    done = true
    const first = firstFrame()
    const typed = input.value.trim()
    if (save && typed !== layerName(node)) {
      if (!state.selected || state.selected.path !== cssPath(node)) await select(first, node)
      await structure('rename', { name: typed })
    }
    renderLayers()
  }
  input.addEventListener('click', (e) => e.stopPropagation())
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') finish(true)
    if (e.key === 'Escape') finish(false)
  })
  input.addEventListener('blur', () => finish(true))
}

function openInsert(button) {
  const list = el('div', { className: 'menu' }, el('p', { className: 'pop-title', textContent: 'Insert after the selected layer' }))
  for (const [kind, label] of [['text', 'Text'], ['heading', 'Heading'], ['box', 'Box'], ['button', 'Button']]) {
    const b = el('button', { type: 'button', textContent: label })
    b.addEventListener('click', async () => { closePopover(); await structure('insert', { kind }) })
    list.append(b)
  }
  openPopover(button, list)
}

start().catch((err) => toast(err.message))
