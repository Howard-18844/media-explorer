import { describe, expect, it } from 'vitest'
import { clicks, firstClick } from './clicks.svelte'

describe('single click', () => {
  it('is off until chosen, and remembered', () => {
    expect(clicks.single).toBe(false)
    clicks.set(true)
    expect(localStorage.getItem('me.singleClick')).toBe('1')
    clicks.set(false)
  })
  it('takes a double click as one', () => {
    expect(firstClick({ detail: 1 }, 1000)).toBe(true)
    expect(firstClick({ detail: 2 }, 1200)).toBe(false)
    expect(firstClick({ detail: 1 }, 1300)).toBe(false) // on a new page the browser counts from one
    expect(firstClick({ detail: 1 }, 2000)).toBe(true)
  })
})
