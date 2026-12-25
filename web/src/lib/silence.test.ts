import { describe, expect, it, vi } from 'vitest'
import { SilenceSkip, type Silences } from './silence'

const ready: Silences = { state: 'ready', spans: [[10_000, 16_000]] }
async function skipper(reply: Silences = ready) {
  const ask = vi.fn(async (_path: string) => reply)
  const s = new SilenceSkip(ask)
  s.tick('a', 0, 4, 0)
  await Promise.resolve()
  return { s, ask }
}

describe('SilenceSkip', () => {
  it('jumps over a long silence, keeping half a second at each side, once', async () => {
    const { s } = await skipper()
    expect(s.tick('a', 10.2, 4, 1)).toBeNull()
    expect(s.tick('a', 10.6, 4, 2)).toEqual({ to: 15.5, skipped: 15.5 - 10.6 })
    expect(s.tick('a', 15.3, 4, 3)).toBeNull() // the seek landed early
    expect(s.tick('a', 16.1, 4, 4)).toBeNull()
    expect(s.tick('a', 11, 4, 5)?.to).toBe(15.5) // played into it again
  })
  it('leaves shorter silences and does nothing while off', async () => {
    const { s } = await skipper()
    expect(s.tick('a', 12, 8, 1)).toBeNull()
    expect(s.tick('a', 12, 0, 2)).toBeNull()
  })
  it('respects a seek into a silence until it is left', async () => {
    const { s } = await skipper()
    s.seeked(12)
    expect(s.tick('a', 12, 4, 1)).toBeNull()
    expect(s.tick('a', 14, 4, 2)).toBeNull()
    expect(s.tick('a', 17, 4, 3)).toBeNull()
    expect(s.tick('a', 11, 4, 4)?.to).toBe(15.5)
    s.seeked(5) // before it: playing runs into it
    expect(s.tick('a', 5, 4, 5)).toBeNull()
    expect(s.tick('a', 10.7, 4, 6)?.to).toBe(15.5)
  })
  it('keeps a seek made before the silences were known', async () => {
    const s = new SilenceSkip(async () => ready)
    s.seeked(12)
    expect(s.tick('a', 12, 4, 0)).toBeNull()
    await Promise.resolve()
    expect(s.tick('a', 12.3, 4, 1)).toBeNull()
  })
  it('asks again while the server looks, less and less often, and only while on', async () => {
    const { s, ask } = await skipper({ state: 'working', spans: [] })
    s.tick('a', 1, 4, 2999)
    s.tick('a', 1, 0, 60_000)
    expect(ask).toHaveBeenCalledTimes(1)
    s.tick('a', 1, 4, 3000)
    await Promise.resolve()
    s.tick('a', 1, 4, 8999)
    expect(ask).toHaveBeenCalledTimes(2)
    s.tick('b', 1, 4, 9000)
    expect(ask).toHaveBeenLastCalledWith('b')
  })
  it('ignores an answer about the file before', async () => {
    let answer: (r: Silences) => void = () => {}
    const s = new SilenceSkip((p) => (p === 'a' ? new Promise((r) => (answer = r)) : Promise.resolve({ state: 'working', spans: [] })))
    s.tick('a', 0, 4, 0)
    s.tick('b', 0, 4, 1)
    answer(ready)
    await Promise.resolve()
    expect(s.tick('b', 12, 4, 2)).toBeNull()
  })
})
