import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { SoundStore } from './soundStore.svelte'

let server: { user: string; sound: Record<string, unknown> }
let sent: Record<string, unknown>[]
let fail: number | null
beforeEach(() => {
  vi.useFakeTimers()
  localStorage.clear()
  server = { user: 'ann', sound: {} }
  sent = []
  fail = null
  vi.stubGlobal('fetch', vi.fn(async (_url: string, o: { method: string; body?: string }) => {
    if (fail === 0) throw new TypeError('no network')
    if (fail) return new Response('{"error":"no"}', { status: fail })
    if (o.method === 'PUT') {
      const p = JSON.parse(o.body!)
      sent.push(p)
      server.sound = { ...server.sound, ...p }
    }
    return new Response(JSON.stringify(server))
  }))
})
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

it('starts from this device, then follows the server', async () => {
  localStorage.setItem('me.sound', JSON.stringify({ user: 'ann', sound: { balanceDb: 3 }, unsent: [] }))
  server.sound = { balanceDb: -2 }
  const s = new SoundStore()
  expect(s.s.balanceDb).toBe(3)
  const heard = vi.fn()
  s.onChange(heard)
  await s.load()
  expect(s.s.balanceDb).toBe(-2)
  expect(heard).toHaveBeenCalled()
})

it('sends only what changed, once, and tries again after a failure', async () => {
  const s = new SoundStore()
  await s.load()
  s.set('balanceDb', 1)
  s.set('balanceDb', 2)
  fail = 0
  await vi.advanceTimersByTimeAsync(1000)
  expect(sent).toEqual([])
  fail = null
  const later = new SoundStore() // the page was opened again
  expect(later.s.balanceDb).toBe(2)
  await later.load()
  await vi.advanceTimersByTimeAsync(0)
  expect(sent).toEqual([{ balanceDb: 2 }])
  expect(JSON.parse(localStorage.getItem('me.sound')!).unsent).toEqual([])
})

it('does not give one user what another left unsent', async () => {
  localStorage.setItem('me.sound', JSON.stringify({ user: 'bob', sound: { balanceDb: 9 }, unsent: ['balanceDb'] }))
  const s = new SoundStore()
  await s.load()
  await vi.advanceTimersByTimeAsync(1000)
  expect(s.s.balanceDb).toBe(0)
  expect(sent).toEqual([])
})

it('keeps a change made while the server answers', async () => {
  server.sound = { balanceDb: 5, volumeCap: 0.5 }
  const s = new SoundStore()
  const p = s.load()
  s.set('balanceDb', 1)
  await p
  expect(s.s).toMatchObject({ balanceDb: 1, volumeCap: 0.5 })
})

it('keeps what two devices each added', async () => {
  const loop = { a: 1, b: 2, on: true }
  const prof = (id: string) => ({ id, name: id, at: 0, left: {}, right: {}, centreDb: 0, strength: 100, limitDb: 6, quietDb: null, loudDb: null })
  server.sound = { hearing: { on: true, active: 'a', profiles: [prof('a'), prof('old')] }, loops: {} }
  const s = new SoundStore()
  await s.load()
  // Meanwhile the phone makes a profile and a loop.
  server.sound = { hearing: { on: true, active: 'phone', profiles: [prof('a'), prof('old'), prof('phone')] }, loops: { p: loop } }
  s.set('hearing', { ...s.s.hearing, profiles: [{ ...prof('a'), strength: 50 }] }) // changes one, deletes "old"
  s.set('loops', { d: loop })
  await vi.advanceTimersByTimeAsync(1000)
  const h = server.sound.hearing as { active: string; profiles: { id: string; strength: number }[] }
  expect(h.active).toBe('phone')
  expect(h.profiles.map((p) => [p.id, p.strength])).toEqual([['a', 50], ['phone', 100]])
  expect(server.sound.loops).toEqual({ p: loop, d: loop })
  expect(s.s.hearing.profiles).toHaveLength(2)
})
