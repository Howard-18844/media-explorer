// Subtitles of JAV videos, looked for on the web by the server (see /api/subs/jav).
import { call } from './api'
import { t } from './i18n.svelte'

export type JavSubs = { on: boolean; found: number; none: number; waiting: number; problem?: string }
export const javSubsApi = {
  get: () => call<JavSubs>('GET', '/api/subs/jav'),
  put: (on: boolean) => call<JavSubs>('PUT', '/api/subs/jav', { on }),
  // look: for one video, now. It can take a minute.
  look: (path: string) => call<{ id: string }>('POST', '/api/subs/jav', { path }),
}

export function javSubsLine(s: JavSubs): string {
  if (!s.found && !s.none && !s.waiting) return s.on ? t('No JAV video without subtitles is known.') : ''
  const n = t('{found} found, {none} without any on the sites, {waiting} waiting', { found: s.found, none: s.none, waiting: s.waiting })
  return s.on && s.problem ? n + '. ' + t(s.problem) : n
}
