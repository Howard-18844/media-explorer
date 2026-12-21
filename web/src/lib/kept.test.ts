import { expect, it } from 'vitest'
import { Kept } from './kept'

it('keeps the pages used last', () => {
  const k = new Kept<number>(2)
  k.put('a', 1); k.put('b', 2)
  expect(k.get('a')).toBe(1)
  k.put('c', 3)
  expect(k.get('b')).toBeUndefined()
  expect(k.get('a')).toBe(1)
  k.drop('a')
  expect(k.get('a')).toBeUndefined()
  k.clear()
  expect(k.get('c')).toBeUndefined()
})

it('changes every page it keeps', () => {
  const k = new Kept<number>()
  k.put('a', 1); k.put('b', 2)
  k.update((n) => n * 10)
  expect([k.get('a'), k.get('b')]).toEqual([10, 20])
})
