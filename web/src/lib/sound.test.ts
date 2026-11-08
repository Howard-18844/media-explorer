import { describe, it, expect } from 'vitest'
import { createSound } from './sound'

describe('sound', () => {
  it('unmute only when enabled and activated', () => {
    expect(createSound({ hasBeenActive: () => false }).shouldUnmute({ hoverSound: true })).toBe(false)
    expect(createSound({ hasBeenActive: () => true }).shouldUnmute({ hoverSound: true })).toBe(true)
    expect(createSound({ hasBeenActive: () => true }).shouldUnmute({ hoverSound: false })).toBe(false)
  })
  it('hint once', () => {
    const s = createSound({ hasBeenActive: () => false })
    expect(s.needsHint({ hoverSound: true })).toBe(true)
    s.markHintShown()
    expect(s.needsHint({ hoverSound: true })).toBe(false)
  })
  it('no hint when off or already active', () => {
    expect(createSound({ hasBeenActive: () => false }).needsHint({ hoverSound: false })).toBe(false)
    expect(createSound({ hasBeenActive: () => true }).needsHint({ hoverSound: true })).toBe(false)
  })
})
