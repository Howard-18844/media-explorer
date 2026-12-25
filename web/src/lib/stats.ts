import { call, type Entry } from './api'

// What was listened to, from GET /api/stats.
export type StatsRange = 'week' | 'month' | 'year' | 'all'
export type StatsName = { name: string; ms: number }
export type Stats = {
  range: StatsRange
  since: string // the first day with counted hours, '' while there is none
  totalMs: number
  bars: { at: string; ms: number }[] // a day (2026-01-31) or a month (2026-01)
  works: number
  files: number
  streak: number
  voices: StatsName[]
  circles: StatsName[]
  tags: StatsName[]
  top: { entry: Entry; ms: number }[]
  unplayed: { count: number; works: Entry[] }
}

export const getStats = (range: StatsRange) => call<Stats>('GET', `/api/stats?range=${range}&zone=${-new Date().getTimezoneOffset()}`)
