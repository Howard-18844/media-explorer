import { describe, expect, it } from 'vitest'
import { clock, minutes, statusLine, type ScheduleState } from './schedule'

const s: ScheduleState = { chosen: true, days: [], from: 60, to: 420, zone: '', now: 'closed', until: '01:00', left: 12, held: 0, letSleep: true }

describe('schedule', () => {
  it('reads and writes times', () => {
    expect(clock(65)).toBe('01:05')
    expect(minutes('23:59')).toBe(1439)
    expect(minutes('')).toBeNull()
  })
  it('says what runs now', () => {
    expect(statusLine(s)).toBe('Waiting until 01:00')
    expect(statusLine({ ...s, now: 'busy' })).toBe('Paused while you use the app')
    expect(statusLine({ ...s, now: 'working' })).toBe('Working: 12 left')
  })
})
