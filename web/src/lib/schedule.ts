import { call } from './api'

// When background work runs (internal/idle, internal/api/schedule.go).

export type Schedule = { chosen: boolean; days: boolean[]; from: number; to: number; letSleep: boolean }
export type ScheduleState = Schedule & { zone: string; now: 'closed' | 'busy' | 'working' | 'done'; until?: string; left: number; held: number }

export const scheduleApi = {
  get: () => call<ScheduleState>('GET', '/api/schedule'),
  put: (s: Schedule) => call<ScheduleState>('PUT', '/api/schedule', s),
}

// Weekdays as shown, Monday first; i is the place in Schedule.days (from Sunday).
export const WEEKDAYS = [1, 2, 3, 4, 5, 6, 0].map((i) => ({
  i,
  short: ['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa'][i],
  name: ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'][i],
}))

export const clock = (minutes: number) => `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`

/** "01:30" as minutes after midnight, or null. */
export function minutes(text: string): number | null {
  const m = /^(\d{2}):(\d{2})/.exec(text)
  return m ? Number(m[1]) * 60 + Number(m[2]) : null
}

export function statusLine(s: ScheduleState): string {
  if (s.now === 'closed') return s.until ? `Waiting until ${s.until}` : 'Waiting for a day to be chosen'
  if (s.now === 'busy') return 'Paused while you use the app'
  if (s.now === 'working') return `Working: ${s.left} left`
  if (s.held) return `Waiting for a drive to wake: ${s.held}`
  return 'Nothing waiting'
}
