// Pictures the server makes before anybody asks for them (see /api/ahead).
import { call } from './api'
import { t } from './i18n.svelte'

export type Ahead = { on: boolean; stage: '' | 'large' | 'hover' | 'seek'; left: number; all: number; full: boolean }

export const aheadApi = {
  get: () => call<Ahead>('GET', '/api/ahead'),
  put: (on: boolean) => call<Ahead>('PUT', '/api/ahead', { on }),
}

// aheadLine: how far it is, in a few words.
export function aheadLine(a: Ahead): string {
  if (!a.on) return ''
  if (a.full) return t('Paused: less than 5 GB is free on the server.')
  if (!a.stage) return t('All pictures are ready.')
  const what = a.stage === 'large' ? t('Sharp previews') : a.stage === 'hover' ? t('Hover pictures') : t('Seek bar pictures')
  // Never 100% while something is left.
  return a.all ? t('{what}: {n}% checked', { what, n: Math.floor(((a.all - a.left) / a.all) * 100) }) : t('{what}: in progress', { what })
}
