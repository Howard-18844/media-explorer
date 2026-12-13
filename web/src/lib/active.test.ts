import { expect, it, vi } from 'vitest'
import { ACTIVE_EVERY_MS, watchActivity } from './active'

it('says so on use, at most every so often, and not when nothing happens', () => {
  let t = 1000
  const send = vi.fn(() => Promise.reject(new Error('offline'))) // a failure is not reported
  const target = new EventTarget()
  const stop = watchActivity(send, target, () => t)
  expect(send).toHaveBeenCalledTimes(1)
  target.dispatchEvent(new Event('keydown'))
  expect(send).toHaveBeenCalledTimes(1)
  t += ACTIVE_EVERY_MS
  expect(send).toHaveBeenCalledTimes(1)
  target.dispatchEvent(new Event('pointerdown'))
  target.dispatchEvent(new Event('wheel'))
  expect(send).toHaveBeenCalledTimes(2)
  stop()
  t += ACTIVE_EVERY_MS
  target.dispatchEvent(new Event('keydown'))
  expect(send).toHaveBeenCalledTimes(2)
})
