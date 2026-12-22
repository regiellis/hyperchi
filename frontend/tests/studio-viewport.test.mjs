import test from 'node:test'
import assert from 'node:assert/strict'
import { deviceHeight, pinUnits } from '../../cmd/hyperchi/internal/studio/ui/lib.js'

test('viewport-height units become the pixels of a device window', () => {
  const pin = (css) => pinUnits(css, 1280, 800)
  assert.equal(pin('min-height: 100svh'), 'min-height: 800px')
  assert.equal(pin('height: calc(50vh - 20px); inset: -10dvh 0 .5lvh'), 'height: calc(400px - 20px); inset: -80px 0 4px')
  assert.equal(pin('--scene: clamp(34rem, 100svh, max(54rem, 62vw))'), '--scene: clamp(34rem, 800px, max(54rem, 62vw))')
  assert.equal(pin('width: 50vmin; height: 10vmax; block-size: 5vb'), 'width: 400px; height: 128px; block-size: 40px')
})

test('text, addresses, and names that look like units are left alone', () => {
  for (const css of ['content: "100vh"', "content: 'a 50vh'", 'background: url(/img/100vh.png)', 'width: 50vw', 'color: var(--h-100vh)', 'animation: rise-10vh 1s', 'color: #1vh']) {
    assert.equal(pinUnits(css, 1280, 800), css)
  }
})

test('each canvas width has a window height', () => {
  assert.deepEqual([390, 768, 1280].map(deviceHeight), [844, 1024, 800])
})
