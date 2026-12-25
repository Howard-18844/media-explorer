import { tagName } from './tagWords.svelte'
import { msg, t } from './i18n.svelte'
import { call, type Entry } from './api'

// The rows of Home, and how they are worded.

export type Why = { kind: string; name?: string }
export type HomeRow = { id: string; kind: string; name?: string; about?: Entry; entries: Entry[]; why: Record<string, Why> }
// Folders are "root/rel", libraries "lib:ID"; an empty list means everywhere.
export type HomeFilter = { default: string[]; rows: Record<string, string[]> }

export type Period = 'day' | 'week' | 'month' | 'year'
export type Place = { pos: number; code: string; title: string; circle?: string; owned: boolean; entry?: Entry }

export type Answer = { q: string; a: string; tags?: string[] }
export type Question = { q: 'length' | 'voice' | 'tags' | 'familiar' | 'mood'; choices: string[] }
export type Picked = { entry: Entry; why: Why }

export const homeApi = {
  // One random thing to play, from a folder or from everywhere (''); seen ones are passed over.
  surprise: (from: string, seen: string[]) => call<{ entry: Entry | null; left: number }>('POST', '/api/surprise', { in: from, seen }),
  pick: (answers: Answer[]) => call<{ question?: Question; examples?: Entry[][]; picks?: Picked[] }>('POST', '/api/pick', { answers }),
  verdict: (path: string, good: boolean, answers: Answer[]) => call<void>('POST', '/api/pick/feedback', { path, good, answers }),
  trending: (period: Period) => call<{ works: Place[] }>('GET', '/api/trending?period=' + period),
  rows: () => call<{ rows: HomeRow[] }>('GET', '/api/home'),
  filter: () => call<HomeFilter>('GET', '/api/home/filter'),
  setFilter: (f: HomeFilter) => call<void>('PUT', '/api/home/filter', f),
  folders: (q: string, top: boolean) => call<{ folders: string[] }>('GET', `/api/home/folders?q=${encodeURIComponent(q)}${top ? '&top=1' : ''}`),
}

const TERM: Record<string, string> = { actor: msg('Voice'), tag: msg('Tag'), maker: msg('Circle'), series: msg('Series') }

export function whyLine(w: Why | undefined): string {
  if (!w?.name || !TERM[w.kind]) return '' // "well rated", "new" and such say nothing about this work
  return `${t(TERM[w.kind])}: ${w.name}`
}

// sharedWhy is the reasons that most of a row gives: under every card they tell nothing apart.
export function sharedWhy(r: HomeRow): Set<string> {
  const n = new Map<string, number>()
  for (const w of Object.values(r.why)) {
    const line = whyLine(w)
    if (line) n.set(line, (n.get(line) ?? 0) + 1)
  }
  return new Set([...n].filter(([, c]) => c > r.entries.length / 2).map(([line]) => line))
}

// rowTitle: secret leaves the name out (SFW mode); about is the title of the work a row goes by.
export function rowTitle(r: HomeRow, secret: boolean, about = ''): string {
  switch (r.kind) {
    case 'for_you': return r.name === 'rated' ? t('Well rated') : t('For you') // 'rated': no history yet
    case 'trending': return t('Trending on DLsite')
    case 'new': return t('Added lately')
    case 'same_cv': return secret ? t('More from a voice you like') : t('More with {name}', { name: r.name ?? '' })
    case 'because': return t('Because you enjoyed {name}', { name: about || t('a work') })
    default: return secret ? t('A tag you like') : t('Tagged {name}', { name: tagName(r.name ?? '') })
  }
}
