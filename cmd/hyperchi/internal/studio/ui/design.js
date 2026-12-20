// The design panel: typed controls for the selected element. Every control
// reads from and writes to one rule in the project's stylesheets, the one
// named at the top of the panel. A control shows what that rule declares;
// when the rule declares nothing, it shows what the browser computed, muted.

import { human, styleName, layerName, toHex } from '/__studio/lib.js'
import { icon } from '/__studio/icons.js'

const el = (tag, props = {}, ...children) => {
  const node = Object.assign(document.createElement(tag), props)
  node.append(...children)
  return node
}

/** Split a value on spaces, keeping var(...) and calc(...) whole. */
export function parts(value) {
  const out = []
  let depth = 0, cur = ''
  for (const ch of value.trim()) {
    if (ch === '(') depth++
    if (ch === ')') depth--
    if (/\s/.test(ch) && depth === 0) { if (cur) out.push(cur); cur = '' } else cur += ch
  }
  if (cur) out.push(cur)
  return out
}

/** A padding or margin shorthand as [top, right, bottom, left]. */
export function expand(value) {
  const p = parts(value)
  if (p.length === 1) return [p[0], p[0], p[0], p[0]]
  if (p.length === 2) return [p[0], p[1], p[0], p[1]]
  if (p.length === 3) return [p[0], p[1], p[2], p[1]]
  return p.slice(0, 4)
}

/** The shortest shorthand for four sides. */
export function collapse([t, r, b, l]) {
  if (r === l) {
    if (t === b) return t === r ? t : `${t} ${r}`
    return `${t} ${r} ${b}`
  }
  return `${t} ${r} ${b} ${l}`
}

/** Step a length or number with the arrow keys: 1px, 0.125rem, 0.05 unitless. */
export function step(value, direction, big) {
  const m = /^(-?\d*\.?\d+)([a-z%]*)$/i.exec(value.trim())
  if (!m) return null
  const unit = m[2]
  const size = (unit === 'rem' || unit === 'em' ? 0.125 : unit === '' ? 0.05 : 1) * (big ? 10 : 1)
  const next = Math.round((parseFloat(m[1]) + direction * size) * 1000) / 1000
  return next + unit
}

/** "var(--accent-fill)" as "accent-fill"; anything else unchanged. */
export function tokenName(value) {
  const m = /^var\(\s*--([A-Za-z0-9_-]+)\s*\)$/.exec(value.trim())
  return m ? m[1] : value
}

const SIDES = ['top', 'right', 'bottom', 'left']

/**
 * The declarations that give sides of padding or margin new values in a
 * style. A side that lives in the shorthand is rewritten there, so the rule
 * keeps one declaration instead of gaining a second that overrides it.
 * changes: { top: '2rem', bottom: '2rem' }; '' removes a longhand.
 */
export function sideEdits(info, name, changes) {
  const declared = new Map(info.declarations.map((d) => [d.prop, d.value]))
  const short = declared.get(name)
  const sides = short ? expand(short) : null
  const out = []
  let rewrite = false
  for (const [side, value] of Object.entries(changes)) {
    const long = `${name}-${side}`
    if (sides && !declared.has(long)) {
      sides[SIDES.indexOf(side)] = value || '0'
      rewrite = true
    } else {
      out.push({ prop: long, value: value === '' ? null : value })
    }
  }
  if (rewrite) out.push({ prop: name, value: collapse(sides) })
  return out
}

/** What a style declares for one side of padding or margin, or ''. */
export function sideValue(info, name, side) {
  const declared = new Map(info.declarations.map((d) => [d.prop, d.value]))
  const long = declared.get(`${name}-${side}`)
  if (long !== undefined) return long
  const short = declared.get(name)
  return short ? expand(short)[SIDES.indexOf(side)] : ''
}
const FLEX = ['flex', 'inline-flex']
const GRID = ['grid', 'inline-grid']
let chosen = '' // the rule being edited, remembered across re-renders
let popover = null

const ruleKey = (rule) => rule.context.join('|') + '||' + rule.selector

/** Make the Design panel edit the style with this selector when it next renders. */
export function chooseStyle(selector) { chosen = '||' + selector }

// The button that gives a layer a class of its own: it asks for a name, in
// the lowercase-hyphen form a class takes.
function newStyleButton(ctx, title, label = '+') {
  const button = el('button', { type: 'button', className: label === '+' ? 'icon-btn' : '', textContent: label, title })
  button.setAttribute('aria-label', title)
  button.addEventListener('click', () => {
    const suggestion = ctx.target.classList.length ? ctx.target.classList[0] + '-' : ''
    const input = el('input', { value: suggestion, placeholder: 'plan-card', spellcheck: false })
    input.setAttribute('aria-label', 'Style name')
    const create = el('button', { type: 'button', className: 'primary', textContent: 'Create' })
    const go = async () => {
      const name = input.value.trim().toLowerCase().replace(/\s+/g, '-')
      if (!name) return
      create.disabled = true
      if (await ctx.ownStyle(name)) closePopover()
      else create.disabled = false
    }
    create.addEventListener('click', go)
    input.addEventListener('keydown', (e) => { if (e.key === 'Enter') go() })
    openPopover(button, el('div', {}, el('p', { className: 'pop-title', textContent: 'New style' }),
      el('div', { className: 'pop-row' }, input, create),
      el('p', { className: 'pop-caption', textContent: 'Lowercase words joined by hyphens. It becomes a class on this layer.' })))
    input.focus()
    input.setSelectionRange(input.value.length, input.value.length)
  })
  return button
}

export function closePopover() {
  if (!popover) return
  popover.node.remove()
  document.removeEventListener('pointerdown', popover.outside, true)
  document.removeEventListener('keydown', popover.escape, true)
  const { onClose } = popover
  popover = null
  if (onClose) onClose()
}

/** Open a floating panel under anchor. It closes on Escape or a click outside. */
export function openPopover(anchor, node, onClose) {
  closePopover()
  node.classList.add('popover')
  document.body.append(node)
  const a = anchor.getBoundingClientRect()
  const height = node.offsetHeight
  node.style.left = Math.max(8, Math.min(a.left, window.innerWidth - node.offsetWidth - 8)) + 'px'
  node.style.top = (a.bottom + 6 + height > window.innerHeight ? Math.max(8, a.top - height - 6) : a.bottom + 6) + 'px'
  popover = {
    node, onClose,
    outside: (e) => { if (!node.contains(e.target) && !anchor.contains(e.target)) closePopover() },
    escape: (e) => { if (e.key === 'Escape') { e.stopPropagation(); closePopover(); anchor.focus() } },
  }
  document.addEventListener('pointerdown', popover.outside, true)
  document.addEventListener('keydown', popover.escape, true)
}

/**
 * Render the panel into root.
 * ctx: { target, pairs: [{rule, info}], tokens: [{name, type, value}],
 *        resolve(tokenName), preview(rule, prop, value),
 *        commit(rule, info, declarations), rerender() }
 */
export function renderDesign(root, ctx) {
  closePopover()
  const candidates = ctx.pairs.filter((p) => p.info.file && p.rule.active)
  if (!candidates.length) {
    root.append(el('div', { className: 'layer-head' }, el('strong', { textContent: layerName(ctx.target) }), el('span', { textContent: ctx.target.localName })),
      el('p', { className: 'empty', textContent: 'This layer has no style of its own yet.' }),
      el('div', { className: 'editing' }, newStyleButton(ctx, 'Create a style for this layer', 'Create a style')))
    return
  }
  const pick = candidates.find((p) => ruleKey(p.rule) === chosen) || candidates.find((p) => /[.#]/.test(p.rule.selector)) || candidates[0]
  chosen = ruleKey(pick.rule)
  const { rule, info } = pick
  const doc = ctx.target.ownerDocument
  const computed = doc.defaultView.getComputedStyle(ctx.target)
  const declared = new Map(info.declarations.map((d) => [d.prop, d.value]))
  const tokens = (type) => ctx.tokens.filter((t) => t.type === type)

  const set = (prop, value) => ctx.commit(rule, info, [{ prop, value: value === '' ? null : value }])
  const live = (prop, value) => ctx.preview(rule, prop, value)

  // ---- which rule the controls write to, and how far that reaches
  // A rule is shown as a named style, the way a design tool names one. The
  // selector itself is on the Code tab and in the option's tooltip.
  const select = el('select', { className: 'rule-pick' })
  select.setAttribute('aria-label', 'Style to edit')
  for (const c of candidates) {
    const where = c.rule.context.length ? `  \u00b7 ${c.rule.context.map((x) => x.replace(/^@media\s*/, '')).join(' ')}` : ''
    select.append(el('option', { value: ruleKey(c.rule), textContent: styleName(c.rule.selector) + where, title: c.rule.selector, selected: c === pick }))
  }
  select.addEventListener('change', () => { chosen = select.value; ctx.rerender() })
  let reach = 1
  try { reach = doc.querySelectorAll(rule.selector).length } catch { /* a selector querySelectorAll cannot run */ }
  if (ctx.onStyle) ctx.onStyle(rule, info, reach)
  root.append(el('div', { className: 'layer-head' }, el('strong', { textContent: layerName(ctx.target) }), el('span', { textContent: ctx.target.localName })),
    el('div', { className: 'editing' }, el('span', { textContent: 'Style' }), select, newStyleButton(ctx, reach > 1 ? 'Give this layer a style of its own' : 'Add another style to this layer')),
    el('p', { className: 'reach', textContent: reach > 1 ? `Shared by ${reach} layers on this page. A change here changes all of them.` : 'Used by this layer only on this page.' }))

  // ---- control builders

  const field = (labelText, node, wide) => el('div', { className: 'ctl' + (wide ? ' wide' : '') }, el('span', { textContent: labelText }), node)

  const arrows = (input, prop, fallback) => input.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return
    const next = step(input.value || fallback, e.key === 'ArrowUp' ? 1 : -1, e.shiftKey)
    if (next === null) return
    e.preventDefault()
    input.value = next
    live(prop, next)
  })

  /** A text input for one property, with token suggestions of a type. */
  const text = (prop, { type, stepping, shown } = {}) => {
    const was = declared.get(prop) ?? ''
    const hint = computed.getPropertyValue(shown || prop)
    const input = el('input', { value: was, placeholder: hint, spellcheck: false })
    input.dataset.key = prop
    input.setAttribute('aria-label', prop)
    if (type) input.setAttribute('list', 'tokens-' + type)
    input.addEventListener('input', () => live(prop, input.value))
    input.addEventListener('change', () => { if (input.value.trim() !== was) set(prop, input.value.trim()) })
    if (stepping) arrows(input, prop, hint)
    return input
  }

  /** A row of buttons, one pressed. Pressing the pressed one removes the declaration. */
  const segment = (prop, options, { shown } = {}) => {
    const was = declared.get(prop) ?? ''
    const hint = computed.getPropertyValue(shown || prop)
    const group = el('div', { className: 'seg', role: 'group' })
    group.setAttribute('aria-label', prop)
    for (const o of options) {
      const b = el('button', { type: 'button', title: `${prop}: ${o.value}` })
      b.append(o.icon ? icon(o.icon) : o.label || o.value)
      b.setAttribute('aria-label', o.value)
      b.setAttribute('aria-pressed', String(o.value === was))
      if (!was && o.value === hint) b.classList.add('computed')
      b.dataset.key = prop + '=' + o.value
      b.addEventListener('click', () => set(prop, o.value === was ? '' : o.value))
      group.append(b)
    }
    if (was && !options.some((o) => o.value === was)) {
      const b = el('button', { type: 'button', textContent: was, title: 'Remove ' + prop })
      b.setAttribute('aria-pressed', 'true')
      b.addEventListener('click', () => set(prop, ''))
      group.append(b)
    }
    return group
  }

  /** A swatch button that opens the color popover. */
  const color = (prop, { shown, alt } = {}) => {
    // A rule that already says background-color keeps saying it.
    const name = alt && !declared.has(prop) && declared.has(alt) ? alt : prop
    const was = declared.get(name) ?? ''
    const hint = computed.getPropertyValue(shown || alt || name)
    const dot = el('i', { className: 'dot' })
    dot.style.background = hint
    const shownName = (v) => (v === tokenName(v) ? toHex(v) : human(tokenName(v)))
    const button = el('button', { type: 'button', className: 'color-btn' + (was ? '' : ' computed') }, dot, el('span', { textContent: was ? shownName(was) : toHex(hint) }))
    button.dataset.key = name
    button.setAttribute('aria-label', `${prop}: ${was || hint}`)
    button.addEventListener('click', () => {
      const panel = el('div', { className: 'color-pop' })
      const grid = el('div', { className: 'swatches' })
      for (const t of tokens('color')) {
        const value = `var(${t.name})`
        const sw = el('button', { type: 'button', title: `${human(t.name)}  ${t.value}` })
        sw.style.background = ctx.resolve(t.name) || t.value
        sw.setAttribute('aria-label', t.name)
        sw.setAttribute('aria-pressed', String(value === was))
        sw.addEventListener('mouseenter', () => { live(name, value); caption.textContent = `${human(t.name)}  ${t.value}` })
        sw.addEventListener('focus', () => { caption.textContent = `${human(t.name)}  ${t.value}` })
        sw.addEventListener('click', () => { picked = true; closePopover(); set(name, value) })
        grid.append(sw)
      }
      const idle = was ? shownName(was) : 'Pick a color style, or type a value.'
      const caption = el('p', { className: 'pop-caption', textContent: idle })
      grid.addEventListener('mouseleave', () => { live(name, ''); caption.textContent = idle })
      const custom = el('input', { value: was, placeholder: hint, spellcheck: false })
      custom.setAttribute('aria-label', 'Custom value')
      custom.addEventListener('input', () => live(name, custom.value))
      custom.addEventListener('keydown', (e) => {
        if (e.key !== 'Enter') return
        picked = true
        closePopover()
        if (custom.value.trim() !== was) set(name, custom.value.trim())
      })
      const clear = el('button', { type: 'button', textContent: 'Remove', disabled: !was })
      clear.addEventListener('click', () => { picked = true; closePopover(); set(name, '') })
      let picked = false
      panel.append(grid, caption, el('div', { className: 'pop-row' }, custom, clear))
      openPopover(button, panel, () => { if (!picked) live(name, '') })
      custom.focus()
    })
    return button
  }

  /** Chips for the tokens of one kind whose name matches, such as the radius scale. */
  const chips = (prop, match) => {
    const was = declared.get(prop) ?? ''
    const row = el('div', { className: 'chips-row' })
    for (const t of tokens('length').filter((t) => match.test(t.name))) {
      const value = `var(${t.name})`
      const b = el('button', { type: 'button', textContent: (t.name.replace(match, '') || t.name).toUpperCase(), title: `${human(t.name)}  ${t.value}` })
      b.setAttribute('aria-pressed', String(value === was))
      b.dataset.key = prop + '=' + value
      b.addEventListener('mouseenter', () => live(prop, value))
      b.addEventListener('mouseleave', () => live(prop, ''))
      b.addEventListener('click', () => set(prop, value === was ? '' : value))
      row.append(b)
    }
    return row
  }

  /** One side of padding or margin inside the box. */
  const side = (name, sideName, sides) => {
    const long = `${name}-${sideName}`
    const i = SIDES.indexOf(sideName)
    const was = declared.get(long) ?? (sides ? sides[i] : '')
    const hint = computed.getPropertyValue(long)
    const input = el('input', { className: 'side ' + sideName, value: was, placeholder: hint === '0px' ? '0' : hint, spellcheck: false, title: `${name} ${sideName}` })
    input.dataset.key = long
    input.setAttribute('list', 'tokens-length')
    input.setAttribute('aria-label', `${name} ${sideName}`)
    input.addEventListener('input', () => live(long, input.value))
    input.addEventListener('change', () => {
      const value = input.value.trim()
      if (value !== was) ctx.commit(rule, info, sideEdits(info, name, { [sideName]: value }))
    })
    arrows(input, long, hint)
    return input
  }

  const box = (name, inner) => {
    const short = declared.get(name)
    const sides = short ? expand(short) : null
    return el('div', { className: 'box ' + name }, el('span', { className: 'box-label', textContent: name }),
      ...SIDES.map((s) => side(name, s, sides)), el('div', { className: 'box-inner' }, inner))
  }

  const section = (title, ...nodes) => root.append(el('h3', { className: 'section-title', textContent: title }), ...nodes)
  const grid = (...nodes) => el('div', { className: 'ctls' }, ...nodes)

  // ---- the sections

  const display = declared.get('display') || computed.display
  const auto = FLEX.includes(display) || GRID.includes(display)
  const layout = [field('Arrange', segment('display', [{ value: 'block', label: 'Stack' }, { value: 'flex', label: 'Flex' }, { value: 'grid', label: 'Grid' }, { value: 'inline-flex', label: 'Inline' }, { value: 'none', label: 'Hide' }]), true)]
  if (FLEX.includes(display)) {
    layout.push(field('Direction', segment('flex-direction', [{ value: 'row', icon: 'row' }, { value: 'column', icon: 'column' }])))
  }
  if (auto) {
    layout.push(field('Gap', text('gap', { type: 'length', stepping: true })),
      field('Distribute', segment('justify-content', [{ value: 'flex-start', icon: 'flex-start' }, { value: 'center', icon: 'center' }, { value: 'flex-end', icon: 'flex-end' }, { value: 'space-between', icon: 'space-between' }]), true),
      field('Align', segment('align-items', [{ value: 'flex-start', icon: 'align-flex-start' }, { value: 'center', icon: 'align-center' }, { value: 'flex-end', icon: 'align-flex-end' }, { value: 'stretch', icon: 'align-stretch' }]), true))
  }
  if (GRID.includes(display)) layout.push(field('Columns', text('grid-template-columns'), true))
  section(auto ? 'Auto layout' : 'Layout', grid(...layout))

  const r = ctx.target.getBoundingClientRect()
  section('Spacing', box('margin', box('padding', el('span', { className: 'box-core', textContent: `${Math.round(r.width)} × ${Math.round(r.height)}` }))))

  section('Size', grid(
    field('Width', text('width', { type: 'length', stepping: true })),
    field('Height', text('height', { type: 'length', stepping: true })),
    field('Max width', text('max-width', { type: 'length', stepping: true })),
    field('Min height', text('min-height', { type: 'length', stepping: true }))))

  const fontWas = declared.get('font-family') ?? ''
  const font = el('select')
  font.dataset.key = 'font-family'
  font.setAttribute('aria-label', 'font-family')
  font.append(el('option', { value: '', textContent: fontWas ? '(remove)' : computed.fontFamily.split(',')[0].replace(/["']/g, '') }))
  for (const t of tokens('font')) {
    const value = `var(${t.name})`
    font.append(el('option', { value, textContent: `${t.value.split(',')[0].replace(/["']/g, '')}  \u00b7 ${human(t.name)}`, selected: value === fontWas }))
  }
  if (fontWas && !tokens('font').some((t) => `var(${t.name})` === fontWas)) font.append(el('option', { value: fontWas, textContent: fontWas, selected: true }))
  font.addEventListener('change', () => set('font-family', font.value))

  const size = text('font-size', { type: 'length', stepping: true })
  const nudge = (direction) => {
    const b = el('button', { type: 'button', textContent: direction > 0 ? '+' : '−', title: direction > 0 ? 'Larger' : 'Smaller' })
    b.addEventListener('click', () => {
      const next = step(size.value || computed.fontSize, direction, false)
      if (next !== null) set('font-size', next)
    })
    return b
  }
  section('Typography', grid(
    field('Font', font, true),
    field('Size', el('div', { className: 'stepper' }, nudge(-1), size, nudge(1))),
    field('Color', color('color')),
    field('Weight', segment('font-weight', [{ value: '400', label: 'Regular' }, { value: '500', label: 'Medium' }, { value: '600', label: 'Semi' }, { value: '700', label: 'Bold' }]), true),
    field('Line height', text('line-height', { stepping: true })),
    field('Letter spacing', text('letter-spacing', { type: 'length', stepping: true })),
    field('Align', segment('text-align', [{ value: 'left', icon: 'left' }, { value: 'center', icon: 'text-center' }, { value: 'right', icon: 'right' }, { value: 'justify', icon: 'justify' }]), true)))

  const opacityWas = declared.get('opacity') ?? ''
  const opacity = el('input', { type: 'range', min: 0, max: 1, step: 0.05, value: opacityWas || computed.opacity })
  opacity.dataset.key = 'opacity'
  opacity.setAttribute('aria-label', 'opacity')
  opacity.addEventListener('input', () => live('opacity', opacity.value))
  opacity.addEventListener('change', () => set('opacity', opacity.value === '1' ? '' : opacity.value))

  section('Fill', grid(field('Color', color('background', { alt: 'background-color' }), true)))
  section('Stroke', grid(
    field('Color', color('border-color', { shown: 'border-top-color' })),
    field('Weight', text('border-width', { type: 'length', stepping: true, shown: 'border-top-width' })),
    field('Style', segment('border-style', [{ value: 'none', label: 'None' }, { value: 'solid', label: 'Solid' }, { value: 'dashed', label: 'Dashed' }], { shown: 'border-top-style' }), true)))
  section('Corners', grid(field('Radius', el('div', { className: 'stack' }, chips('border-radius', /^--(?:radius|r)-/), text('border-radius', { type: 'length', stepping: true })), true)))
  section('Effects', grid(
    field('Opacity', opacity, true),
    field('Shadow', text('box-shadow', { type: 'shadow' }), true)))
}
