import { expect, it } from 'vitest'
import type { Entry } from './api'
import { rowPicture } from './rowPicture'

const e = (p: Partial<Entry>) => ({ kind: 'dir', name: 'x', path: 'M/x', id: 1, size: 0, mtime: 0, ...p }) as Entry
it('finds the picture of each kind of row', () => {
  expect(rowPicture(e({ kind: 'video', thumb: '/api/thumb/1?k=a' }))).toBe('/api/thumb/1?k=a&v=256')
  expect(rowPicture(e({ item: { tile: '/api/thumb/2?k=b', main: [] }, cover: '/c?x' }))).toBe('/api/thumb/2?k=b&v=256')
  expect(rowPicture(e({ cover: '/api/thumb/3?k=c' }))).toBe('/api/thumb/3?k=c&v=256')
  expect(rowPicture(e({ mosaic: [4, 5] }))).toBe('/api/thumb/4?v=256')
  expect(rowPicture(e({ kind: 'video', thumb: '/t?k', broken: 'bad' }))).toBe('')
  expect(rowPicture(e({ kind: 'other' }))).toBe('')
})
