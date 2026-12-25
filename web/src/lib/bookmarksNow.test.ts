import { beforeEach, describe, expect, it, vi } from 'vitest'

const call = vi.fn()
vi.mock('./api', () => ({ call: (...a: unknown[]) => call(...a) }))
vi.mock('./player.svelte', () => ({ player: { current: null } }))

const { bookmarks } = await import('./bookmarks.svelte')
const one = { id: 1, path: 'm/a.mp3', atMs: 1000, note: 'old' }
const two = { id: 2, path: 'm/a.mp3', atMs: 2000, note: '' }
const settle = () => new Promise((r) => setTimeout(r))

describe('a note that could not be saved', () => {
  let fail: () => void
  beforeEach(async () => {
    call.mockImplementation((method: string) => (method === 'PUT' ? new Promise((_, no) => (fail = () => no(new Error())))
      : Promise.resolve({ bookmarks: [one, two], entries: [] })))
    bookmarks.editing = null
    await bookmarks.load('')
    await bookmarks.load('m/a.mp3')
    bookmarks.edit(one)
    bookmarks.draft = 'typed'
    bookmarks.commit()
  })
  it('opens again with what was typed, and says so', async () => {
    fail()
    await settle()
    expect([bookmarks.editing, bookmarks.draft, bookmarks.list[0].note]).toEqual([1, 'typed', 'old'])
    expect(bookmarks.said?.text).toBe('The note was not saved.')
  })
  it('leaves another note being written alone', async () => {
    bookmarks.edit(two)
    fail()
    await settle()
    expect([bookmarks.editing, bookmarks.draft]).toEqual([2, ''])
  })
  it('stays shut once another file plays', async () => {
    await bookmarks.load('m/b.mp3')
    fail()
    await settle()
    expect(bookmarks.editing).toBe(null)
  })
})
