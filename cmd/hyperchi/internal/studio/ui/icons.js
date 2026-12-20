// The studio's icons: 16px line icons on one grid, one stroke weight, drawn
// with the current text color. Each entry is one SVG path.
const PATHS = {
  // tools and frames
  desktop: 'M2 3h12v8H2z M6 13.5h4 M8 11v2.5',
  tablet: 'M4 2h8v12H4z M7.25 11.75h1.5',
  phone: 'M5 1.5h6v13H5z M7.25 12.25h1.5',
  select: 'M3.5 2l9 6-4.25 1.1-1.7 4.4z',
  hand: 'M5.25 8V4.75a1 1 0 0 1 2 0v2.5-4a1 1 0 0 1 2 0v4-2.5a1 1 0 0 1 2 0v3-1a1 1 0 0 1 2 0V10c0 2.75-1.4 4-4 4H8c-1.8 0-2.5-.7-3.5-2.25L3 9.5a1 1 0 0 1 1.4-1.4l.85.65',
  preview: 'M5 2.75l8 5.25-8 5.25z',
  undo: 'M6.5 4L3 7.5l3.5 3.5 M3 7.5h6.5a3.5 3.5 0 0 1 3.5 3.5v1',
  sidebar: 'M2 3h12v10H2z M6 3v10',
  inspector: 'M2 3h12v10H2z M10 3v10',
  frame: 'M2.5 4.5V2.5h2 M11.5 2.5h2v2 M13.5 11.5v2h-2 M4.5 13.5h-2v-2 M5 5h6v6H5z',
  text: 'M3 5V3h10v2 M8 3v10 M5.5 13h5',
  image: 'M2.5 3h11v10h-11z M2.5 11l3.25-3 2.25 2 2.5-3 3 3 M6 6h.15',
  // layer actions
  up: 'M8 13V3 M4.5 6.5 8 3l3.5 3.5',
  down: 'M8 3v10 M4.5 9.5 8 13l3.5-3.5',
  duplicate: 'M5.5 5.5h8v8h-8z M10.5 5.5v-3h-8v8h3',
  trash: 'M3 4.5h10 M6.5 4.5V3h3v1.5 M4.5 4.5l.6 8.5h5.8l.6-8.5 M6.75 7v3.5 M9.25 7v3.5',
  plus: 'M8 3v10 M3 8h10',
  // direction
  row: 'M2.5 8h11 M10 4.5 13.5 8 10 11.5',
  column: 'M8 2.5v11 M4.5 10 8 13.5 11.5 10',
  // distribute along the main axis
  'flex-start': 'M2.5 2.5v11 M5 5h2.5v6H5z M9.5 5H12v6H9.5z',
  center: 'M8 2v12 M3.5 5H6v6H3.5z M10 5h2.5v6H10z',
  'flex-end': 'M13.5 2.5v11 M4 5h2.5v6H4z M8.5 5H11v6H8.5z',
  'space-between': 'M2.5 2.5v11 M13.5 2.5v11 M4.5 5H7v6H4.5z M9 5h2.5v6H9z',
  // align on the cross axis
  'align-flex-start': 'M2.5 2.5h11 M4.5 4.5H7v5H4.5z M9 4.5h2.5v8H9z',
  'align-center': 'M2 8h12 M4.5 5.5H7v5H4.5z M9 4h2.5v8H9z',
  'align-flex-end': 'M2.5 13.5h11 M4.5 6.5H7v5H4.5z M9 3.5h2.5v8H9z',
  'align-stretch': 'M2.5 2.5h11 M2.5 13.5h11 M4.5 4.5H7v7H4.5z M9 4.5h2.5v7H9z',
  // text alignment
  left: 'M2.5 4h11 M2.5 8h7 M2.5 12h9.5',
  'text-center': 'M2.5 4h11 M4.5 8h7 M3.25 12h9.5',
  right: 'M2.5 4h11 M6.5 8h7 M4 12h9.5',
  justify: 'M2.5 4h11 M2.5 8h11 M2.5 12h11',
}

const NS = 'http://www.w3.org/2000/svg'

/** An icon by name, as an SVG element. */
export function icon(name) {
  const svg = document.createElementNS(NS, 'svg')
  svg.setAttribute('viewBox', '0 0 16 16')
  svg.setAttribute('aria-hidden', 'true')
  svg.classList.add('ic')
  const path = document.createElementNS(NS, 'path')
  path.setAttribute('d', PATHS[name] || '')
  svg.append(path)
  return svg
}
