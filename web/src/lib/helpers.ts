// Helper copies: videos kept a second time with sound every device plays (see /api/helpers).
import { call } from './api'

export type Helpers = { on: boolean; limitGB: number; usedBytes: number; count: number }

export const helperCopies = () => call<Helpers>('GET', '/api/helpers')
export const saveHelperCopies = (s: Pick<Helpers, 'on' | 'limitGB'>) => call<Helpers>('PUT', '/api/helpers', s)
export const clearHelperCopies = () => call<Helpers>('DELETE', '/api/helpers')
