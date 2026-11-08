import { describe, it, expect } from 'vitest'
import { keysBlocked, setOverlay, overlayOpen } from './overlay'

describe('overlay', () => {
  it('counts open overlays and blocks keys', () => {
    expect(keysBlocked({ target: null } as unknown as Event)).toBe(false)
    setOverlay(true)
    expect(overlayOpen()).toBe(true)
    expect(keysBlocked({ target: null } as unknown as Event)).toBe(true)
    setOverlay(false)
    expect(overlayOpen()).toBe(false)
  })
  it('blocks when target is inside a dialog', () => {
    const t = { closest: (s: string) => (s.includes('dialog') ? {} : null) }
    expect(keysBlocked({ target: t } as unknown as Event)).toBe(true)
  })
})
