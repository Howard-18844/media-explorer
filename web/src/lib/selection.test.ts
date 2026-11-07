import { describe, it, expect } from 'vitest'
import { click, selectAll, clear, moveFocus, rubberBand, remap, type Sel } from './selection'

const none = { ctrl: false, shift: false }
const ctrl = { ctrl: true, shift: false }
const shift = { ctrl: false, shift: true }
const both = { ctrl: true, shift: true }
const arr = (s: Sel) => [...s.selected].sort((a, b) => a - b)

describe('selection', () => {
  it('click / ctrl / shift', () => {
    let s = click(clear(), 3, none)
    expect(arr(s)).toEqual([3])
    s = click(s, 5, ctrl)
    expect(arr(s)).toEqual([3, 5])
    s = click(s, 8, shift)
    expect(arr(s)).toEqual([5, 6, 7, 8])
    expect(s.anchor).toBe(5)
  })
  it('ctrl+shift adds range to previous', () => {
    let s = click(clear(), 3, none)
    s = click(s, 5, ctrl)
    s = click(s, 1, both)
    expect(arr(s)).toEqual([1, 2, 3, 4, 5])
  })
  it('ctrl-click on selected removes it', () => {
    let s = click(click(clear(), 3, none), 5, ctrl)
    s = click(s, 3, ctrl)
    expect(arr(s)).toEqual([5])
  })
  it('selectAll / clear', () => {
    expect(arr(selectAll(clear(), 4))).toEqual([0, 1, 2, 3])
    expect(clear().selected.size).toBe(0)
  })
  it('moveFocus', () => {
    let s = click(clear(), 2, none)
    s = moveFocus(s, 'ArrowDown', 5, 100, false)
    expect(s.focus).toBe(7)
    expect(arr(s)).toEqual([7])
    expect(moveFocus(click(clear(), 98, none), 'ArrowDown', 5, 100, false).focus).toBe(99)
    expect(moveFocus(click(clear(), 0, none), 'ArrowLeft', 5, 100, false).focus).toBe(0)
    expect(moveFocus(s, 'Home', 5, 100, false).focus).toBe(0)
    expect(moveFocus(s, 'End', 5, 100, false).focus).toBe(99)
  })
  it('shift move extends from anchor', () => {
    let s = click(clear(), 2, none)
    s = moveFocus(s, 'ArrowDown', 5, 100, true)
    expect(arr(s)).toEqual([2, 3, 4, 5, 6, 7])
    expect(s.anchor).toBe(2)
    s = moveFocus(s, 'ArrowUp', 5, 100, true)
    expect(arr(s)).toEqual([2])
  })
  it('rubberBand', () => {
    const s = click(clear(), 9, none)
    expect(arr(rubberBand(s, [1, 2], false))).toEqual([1, 2])
    expect(arr(rubberBand(s, [1, 2], true))).toEqual([1, 2, 9])
  })
  it('selection survives a re-sort via remap', () => {
    const before = ['a', 'b', 'c', 'd']
    const after = ['d', 'c', 'b', 'a']
    let s = click(click(clear(), 1, none), 3, ctrl) // b, d
    s = remap(s, before, after)
    expect(arr(s)).toEqual([0, 2])
    expect(s.focus).toBe(0)
    expect(s.anchor).toBe(0)
  })
  it('remap drops vanished entries', () => {
    const s = remap(click(clear(), 1, none), ['a', 'b'], ['a'])
    expect(s.selected.size).toBe(0)
    expect(s.focus).toBeNull()
  })
})
