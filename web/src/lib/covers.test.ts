import { expect, it } from 'vitest'
import { firstTrack, pointed, positionOf, refusal, shownPart, stepped, withoutPosition } from './covers'
import { rowPicture } from './works'
import type { Entry } from './api'

it('reads how a picture lies from its address, whatever else is in it', () => {
  expect(positionOf('/api/thumb/1?k=ab&pos=20-70&v=256')).toBe('20% 70%')
  expect(positionOf('/api/file/1?pos=0-100')).toBe('0% 100%')
  expect(positionOf('/api/thumb/1?k=ab')).toBe('')
  expect(positionOf(undefined)).toBe('')
  expect(withoutPosition('/api/thumb/1?k=ab&pos=20-70&v=256')).toBe('/api/thumb/1?k=ab&v=256')
  expect(withoutPosition('/api/thumb/1?k=ab&pos=20-70')).toBe('/api/thumb/1?k=ab')
})
it('keeps it in the small pictures of rows', () => {
  expect(rowPicture({ kind: 'dir', cover: '/api/thumb/1?k=ab&pos=20-70' } as Entry)).toBe('/api/thumb/1?k=ab&pos=20-70&v=256')
  expect(rowPicture({ kind: 'dir', cover: '/api/cover/ab.jpg?s=1&pos=20-70' } as Entry)).toBe('/api/cover/ab.jpg?s=1&pos=20-70&v=256')
})
it('moves with the pointer and the arrow keys, never off the picture', () => {
  const r = { left: 10, top: 10, width: 200, height: 100 }
  expect(pointed(r, 60, 60)).toEqual({ x: 25, y: 50 })
  expect(pointed(r, -5, 500)).toEqual({ x: 0, y: 100 })
  expect(stepped({ x: 50, y: 50 }, 'ArrowLeft', false)).toEqual({ x: 48, y: 50 })
  expect(stepped({ x: 95, y: 50 }, 'ArrowRight', true)).toEqual({ x: 100, y: 50 })
  expect(stepped({ x: 95, y: 50 }, 'Enter', true)).toBeNull()
})
it('shows the part a square card keeps of a wide and of a tall picture', () => {
  expect(shownPart(2, 1, { x: 100, y: 30 })).toEqual({ left: 50, top: 0, width: 50, height: 100 })
  expect(shownPart(0.5, 1, { x: 10, y: 0 })).toEqual({ left: 0, top: 0, width: 100, height: 50 })
})
it('says why a file cannot be a cover before sending it', () => {
  expect(refusal({ name: 'a.JPG', size: 10 })).toBe('')
  expect(refusal({ name: 'a.webm', size: 400 * 1024 * 1024 })).toBe('')
  expect(refusal({ name: 'a.png', size: 400 * 1024 * 1024 })).toMatch(/32 MB/)
  expect(refusal({ name: 'a.mkv', size: 10 })).toMatch(/MP4/)
  expect(refusal({ name: 'a.png', size: 0 })).toMatch(/empty/)
})
it('does not start a work with its PV', () => {
  const e = (path: string, watched = false) => ({ path, watched }) as Entry
  const list = [e('pv'), e('1', true), e('2')]
  expect(firstTrack(list, { entry: list[0] })!.path).toBe('1')
  expect(firstTrack(list, { entry: list[0] }, true)!.path).toBe('2')
  expect(firstTrack([list[0]], { entry: list[0] })!.path).toBe('pv')
  expect(firstTrack([])).toBeUndefined()
})
