import { describe, expect, it } from 'vitest'
import { aheadLine } from './ahead'

describe('aheadLine', () => {
  const a = { on: true, stage: 'large' as const, left: 1, all: 1000, full: false }
  it('says how far it is', () => {
    expect(aheadLine(a)).toBe('Sharp previews: 99% checked')
    expect(aheadLine({ ...a, stage: 'seek', all: 0 })).toBe('Seek bar pictures: in progress')
    expect(aheadLine({ ...a, stage: '' })).toBe('All pictures are ready.')
    expect(aheadLine({ ...a, full: true })).toContain('Paused')
    expect(aheadLine({ ...a, on: false })).toBe('')
  })
})
