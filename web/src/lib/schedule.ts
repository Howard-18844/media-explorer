import { t } from './i18n.svelte'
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
  get short() { return [t('Su'), t('Mo'), t('Tu'), t('We'), t('Th'), t('Fr'), t('Sa')][i] },
  get name() { return [t('Sunday'), t('Monday'), t('Tuesday'), t('Wednesday'), t('Thursday'), t('Friday'), t('Saturday')][i] },
}))

export const clock = (minutes: number) => `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`

/** "01:30" as minutes after midnight, or null. */
export function minutes(text: string): number | null {
  const m = /^(\d{2}):(\d{2})/.exec(text)
  return m ? Number(m[1]) * 60 + Number(m[2]) : null
}

export function statusLine(s: ScheduleState): string {
  if (s.now === 'closed') return s.until ? t('Waiting until {time}', { time: s.until }) : t('Waiting for a day to be chosen')
  if (s.now === 'busy') return t('Paused while you use the app')
  if (s.now === 'working') return t('Working: {n} left', { n: s.left })
  if (s.held) return t('Waiting for a drive to wake: {n}', { n: s.held })
  return t('Nothing waiting')
}
