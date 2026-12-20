/** Resolve a local app path using the browser's URL rules. */
export function appPath(value) {
  if (typeof value !== 'string' || !value.startsWith('/') || /[\\\t\r\n]/.test(value)) return ''
  try {
    const u = new URL(value, location.origin)
    const path = decodeURIComponent(u.pathname)
    if (u.origin !== location.origin || path.startsWith('//') || /[\\\t\r\n]/.test(path)) return ''
    const normalized = new URL(path, location.origin).pathname
    if (normalized === '/__studio' || normalized.startsWith('/__studio/')) return ''
    return u.pathname + u.search + u.hash
  } catch { return '' }
}

// Shared by the studio page and the headless probe: how an element is named,
// which source rules style it, and what can be measured on a page.

/** A CSS selector that finds el again in the same document. */
export function cssPath(el) {
  const parts = []
  for (let node = el; node && node.nodeType === 1 && node !== node.ownerDocument.documentElement; node = node.parentElement) {
    if (node.id && node.ownerDocument.querySelectorAll('#' + CSS.escape(node.id)).length === 1) {
      parts.unshift('#' + CSS.escape(node.id))
      break
    }
    let part = node.localName
    const siblings = node.parentElement ? [...node.parentElement.children].filter((c) => c.localName === node.localName) : []
    if (siblings.length > 1) part += `:nth-of-type(${siblings.indexOf(node) + 1})`
    parts.unshift(part)
  }
  return parts.join(' > ') || 'html'
}

/** A short human label: tag plus its first two classes. */
export function label(el) {
  const classes = [...el.classList].slice(0, 2).map((c) => '.' + c).join('')
  return el.localName + (el.id ? '#' + el.id : '') + classes
}

const key = (selector, context) => context.join('|') + '||' + selector.replace(/\s+/g, ' ')

/**
 * The rules from the page's linked, same-origin stylesheets that match el,
 * in cascade order. Each carries what the server needs to find the same rule
 * in the file: the sheet's URL, the selector, the enclosing at-rules, and
 * which occurrence it is.
 */
export function matchedRules(el) {
  const win = el.ownerDocument.defaultView
  const out = []
  for (const sheet of el.ownerDocument.styleSheets) {
    if (!sheet.href || new URL(sheet.href).origin !== win.location.origin) continue
    let rules
    try { rules = sheet.cssRules } catch { continue }
    const seen = new Map()
    const walk = (list, context, active) => {
      for (const rule of list) {
        if (rule instanceof win.CSSStyleRule) {
          const k = key(rule.selectorText, context)
          const nth = seen.get(k) || 0
          seen.set(k, nth + 1)
          let hit = false
          try { hit = el.matches(rule.selectorText) } catch { /* a selector this element cannot be tested against */ }
          if (hit) out.push({ href: sheet.href, selector: rule.selectorText, context: [...context], nth, active })
        } else if (rule instanceof win.CSSMediaRule) {
          walk(rule.cssRules, [...context, '@media ' + rule.conditionText], active && win.matchMedia(rule.conditionText).matches)
        } else if (rule instanceof win.CSSSupportsRule) {
          walk(rule.cssRules, [...context, '@supports ' + rule.conditionText], active)
        } else if (win.CSSLayerBlockRule && rule instanceof win.CSSLayerBlockRule) {
          walk(rule.cssRules, [...context, '@layer ' + rule.name], active)
        }
      }
    }
    walk(rules, [], true)
  }
  return out
}

function rgb(value) {
  const m = /^rgba?\(\s*([\d.]+)[,\s]+([\d.]+)[,\s]+([\d.]+)(?:\s*[,/]\s*([\d.]+%?))?\s*\)$/.exec(value)
  if (!m) return null
  let a = m[4] === undefined ? 1 : parseFloat(m[4])
  if (m[4] && m[4].endsWith('%')) a /= 100
  return { r: +m[1], g: +m[2], b: +m[3], a }
}

function luminance({ r, g, b }) {
  const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4 }
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b)
}

/** The opaque color behind el, or null when an image or gradient is in the way. */
function backdrop(el, win) {
  let base = { r: 255, g: 255, b: 255, a: 1 }
  const layers = []
  for (let node = el; node; node = node.parentElement) {
    const style = win.getComputedStyle(node)
    if (style.backgroundImage !== 'none') return null
    const c = rgb(style.backgroundColor)
    if (!c) return null
    if (c.a > 0) layers.push(c)
    if (c.a === 1) break
  }
  for (const c of layers.reverse()) {
    base = { r: c.r * c.a + base.r * (1 - c.a), g: c.g * c.a + base.g * (1 - c.a), b: c.b * c.a + base.b * (1 - c.a), a: 1 }
  }
  return base
}

/**
 * Measure a loaded page. Every issue is a fact about the rendered page:
 * sideways scrolling, clipped text, low contrast, small touch targets,
 * images that failed or lack alt text.
 */
export function measure(win) {
  const doc = win.document
  const issues = []
  const add = (severity, code, message, el) => issues.push({ severity, code, message: el ? `${message} (${cssPath(el)})` : message, selector: el ? cssPath(el) : '', source: el?.getAttribute('data-hc-src') || '' })
  const width = win.innerWidth
  const visible = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && win.getComputedStyle(el).visibility !== 'hidden' }

  if (doc.documentElement.scrollWidth > width + 1) {
    const culprits = [...doc.body.querySelectorAll('*')].filter((el) => visible(el) && el.getBoundingClientRect().right > width + 1)
    const outer = culprits.filter((el) => !culprits.includes(el.parentElement)).slice(0, 4)
    add('error', 'overflow-x', `the page scrolls sideways at ${width}px: content is ${doc.documentElement.scrollWidth}px wide`)
    for (const el of outer) add('error', 'overflow-x', `extends to ${Math.round(el.getBoundingClientRect().right)}px, past the ${width}px viewport`, el)
  }

  let clipped = 0, contrast = 0, targets = 0
  for (const el of doc.body.querySelectorAll('*')) {
    if (!visible(el)) continue
    const style = win.getComputedStyle(el)
    const ownText = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim())
    if (ownText && clipped < 5 && el.scrollWidth > el.clientWidth + 1 && style.overflowX !== 'visible' && style.overflowX !== 'auto' && style.overflowX !== 'scroll' && style.textOverflow !== 'ellipsis') {
      clipped++
      add('warning', 'clipped-text', `text is cut off: ${el.scrollWidth}px of content in a ${el.clientWidth}px box`, el)
    }
    if (ownText && contrast < 8) {
      const fg = rgb(style.color), bg = backdrop(el, win)
      if (fg && bg && fg.a > 0.5) {
        const l1 = luminance(fg), l2 = luminance(bg)
        const ratio = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05)
        const size = parseFloat(style.fontSize), bold = parseInt(style.fontWeight, 10) >= 700
        const need = size >= 24 || (size >= 18.66 && bold) ? 3 : 4.5
        if (ratio < need - 0.05) {
          contrast++
          add('warning', 'contrast', `text contrast is ${ratio.toFixed(2)}:1, below ${need}:1 (${style.color} on rgb(${Math.round(bg.r)}, ${Math.round(bg.g)}, ${Math.round(bg.b)}))`, el)
        }
      }
    }
    if (width <= 480 && targets < 6 && el.matches('a[href], button, input:not([type=hidden]), select, textarea, [role=button]')) {
      const r = el.getBoundingClientRect()
      if (r.height < 40 && style.display !== 'inline') {
        targets++
        add('warning', 'small-target', `touch target is ${Math.round(r.height)}px tall; aim for 44px`, el)
      }
    }
  }
  for (const img of doc.images) {
    if (img.complete && img.naturalWidth === 0) add('error', 'broken-image', `image failed to load: ${img.getAttribute('src')}`, img)
    else if (!img.hasAttribute('alt')) add('warning', 'missing-alt', 'image has no alt attribute', img)
  }
  return { pageHeight: doc.documentElement.scrollHeight, issues }
}

/** Put a theme on a document's root element, or take every theme off. */
export function applyTheme(doc, themes, name) {
  const root = doc.documentElement
  for (const t of themes) {
    if (t.class) root.classList.toggle(t.class, t.name === name)
    if (t.attr) {
      if (t.name === name) root.setAttribute(t.attr, t.value)
      else if (root.getAttribute(t.attr) === t.value) root.removeAttribute(t.attr)
    }
  }
}

const TAG_NAMES = {
  a: 'Link', button: 'Button', img: 'Image', picture: 'Image', svg: 'Icon', p: 'Paragraph', span: 'Text',
  h1: 'Heading 1', h2: 'Heading 2', h3: 'Heading 3', h4: 'Heading 4', ul: 'List', ol: 'List', li: 'List item',
  nav: 'Navigation', header: 'Header', footer: 'Footer', main: 'Main', section: 'Section', article: 'Article',
  aside: 'Sidebar', form: 'Form', input: 'Input', textarea: 'Text area', select: 'Select', label: 'Label',
  table: 'Table', tr: 'Row', td: 'Cell', th: 'Header cell', pre: 'Code block', code: 'Code', div: 'Group',
  body: 'Page', strong: 'Bold text', em: 'Emphasis', hr: 'Divider', details: 'Disclosure', summary: 'Summary',
}

/** "topic-card" or "--accent-fill" as "Topic card" and "Accent fill". */
export function human(name) {
  const words = name.replace(/^-+/, '').split(/[-_]+/).filter(Boolean).map((w) => SHORT[w] || w).join(' ')
  return words ? words[0].toUpperCase() + words.slice(1) : name
}

// Abbreviations people write in class names, spelled out for a layer list.
const SHORT = { btn: 'button', nav: 'navigation', img: 'image', bg: 'background', col: 'column', cta: 'call to action', desc: 'description', hdr: 'header', ftr: 'footer' }

/** What a designer would call an element: the name it was given, else its class as words, else what it is. */
export function layerName(el) {
  if (el.dataset && el.dataset.layer) return el.dataset.layer
  if (el.classList.length) return human(el.classList[el.classList.length > 1 && el.classList[0].length <= 3 ? 1 : 0])
  if (el.id) return human(el.id)
  return TAG_NAMES[el.localName] || el.localName
}

/** A selector as a style name: ".btn.btn-accent" as "Btn accent", "h1, h2" as "Heading 1, Heading 2". */
export function styleName(selector) {
  return selector.split(',').map((part) => {
    const last = part.trim().split(/[\s>+~]+/).pop() || part
    const cls = [...last.matchAll(/\.(-?[A-Za-z_][\w-]*)/g)].map((m) => m[1])
    if (cls.length) return human(cls[cls.length - 1])
    const tag = /^[a-z][a-z0-9]*/i.exec(last)
    if (tag) return TAG_NAMES[tag[0].toLowerCase()] || tag[0]
    return last === '*' ? 'Everything' : last
  }).filter((v, i, all) => all.indexOf(v) === i).slice(0, 3).join(', ')
}

/** "rgb(15, 23, 42)" as "#0F172A"; anything else unchanged. */
export function toHex(value) {
  const m = /^rgba?\(\s*(\d+)[,\s]+(\d+)[,\s]+(\d+)(?:\s*[,/]\s*([\d.]+))?\s*\)$/.exec(value.trim())
  if (!m) return value
  if (m[4] !== undefined && parseFloat(m[4]) === 0) return 'None'
  const hex = '#' + [m[1], m[2], m[3]].map((n) => (+n).toString(16).padStart(2, '0')).join('').toUpperCase()
  return m[4] !== undefined && parseFloat(m[4]) < 1 ? `${hex} ${Math.round(parseFloat(m[4]) * 100)}%` : hex
}
