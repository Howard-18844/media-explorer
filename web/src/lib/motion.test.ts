import { expect, it } from 'vitest'
import { fly, look, shot } from './motion'

it('shows a wide picture in a square box: centred, scaled to its height, sides cut', () => {
  const s = shot(400, 300, { left: 100, top: 50, width: 150, height: 150, radius: 10 })
  expect(s.transform).toBe('translate(-25.00px, -25.00px) scale(0.5000)')
  expect(s.clipPath).toBe('inset(0.00px 50.00px 0.00px 50.00px round 20.00px)')
})
it('shows the part that was chosen, in the same place as object-position', () => {
  const box = { left: 100, top: 50, width: 150, height: 150, radius: 0 }
  // 200 x 150 on screen, 50 too wide: all of it is cut on the right, or on the left.
  expect(shot(400, 300, box, { x: 0, y: 0.5 })).toEqual({ transform: 'translate(0.00px, -25.00px) scale(0.5000)', clipPath: 'inset(0.00px 100.00px 0.00px 0.00px round 0.00px)' })
  expect(shot(400, 300, box, { x: 1, y: 0.5 }).transform).toBe('translate(-50.00px, -25.00px) scale(0.5000)')
  // Tall: the top.
  expect(shot(100, 200, { ...box, width: 100, height: 100 }, { x: 0.5, y: 0 })).toEqual({ transform: 'translate(100.00px, 50.00px) scale(1.0000)', clipPath: 'inset(0.00px 0.00px 100.00px 0.00px round 0.00px)' })
})
it('cuts nothing when the shapes match', () => {
  expect(shot(400, 300, { left: 0, top: 0, width: 400, height: 300, radius: 0 })).toEqual({ transform: 'translate(0.00px, 0.00px) scale(1.0000)', clipPath: 'inset(0.00px 0.00px 0.00px 0.00px round 0.00px)' })
})
it('does nothing without a cover or a way to animate', () => {
  expect(look(null)).toBeNull()
  const to = document.createElement('div')
  fly({ box: { left: 0, top: 0, width: 10, height: 10, radius: 0 }, src: 'x', ratio: 1 }, to)
  expect(to.style.visibility).toBe('')
})
