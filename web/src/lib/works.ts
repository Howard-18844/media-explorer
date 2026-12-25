import { tagName } from './tagWords.svelte'
import { msg, t as tx } from './i18n.svelte'
import { call, type Entry, type Term, type TermKind, type Work } from './api'
import { splitCode } from './code'

// What cards and work pages show about a work, worked out in one place.

export const workApi = {
  // full: every detail of a file or folder whose listing only had the short form (Work.brief).
  full: (path: string) => call<{ work?: Work }>('GET', '/api/work?path=' + encodeURIComponent(path)),
  similar: (path: string) => call<SimilarWorks>('GET', '/api/work/similar?path=' + encodeURIComponent(path)),
}
export type SimilarWorks = { entries: Entry[]; why: Record<string, Term[]> }

// hue: the colour of a tag or a person, always the same for the same name. Twelve steps, so two
// that differ look different; how light and strong it is comes from the theme (.tinted in app.css).
export function hue(name: string): number {
  let h = 2166136261
  for (const c of name.toLowerCase()) h = Math.imul(h ^ c.codePointAt(0)!, 16777619)
  return ((h ^ (h >>> 15)) >>> 0) % 12 * 30
}

export type Age = NonNullable<Work['age']>
export const AGE: Record<Age, { short: string; label: string }> = {
  all: { short: msg('All'), label: msg('All ages') },
  r15: { short: '15+', label: msg('Ages 15 and up') },
  r18: { short: '18+', label: msg('Adults only') },
}

export type Card = {
  code: string
  title: string
  age?: Age
  maker: string
  cast: string[]
  tags: string[]
  playMs: number // 0: not known, or not a folder
}
const names = (w: Work | undefined, kind: TermKind) => (w?.terms ?? []).filter((t) => t.kind === kind).map((t) => t.name)

// cardOf: the words of a card, the tags in the order of the server: those that say most first. shown is the name on screen (translated or not).
export function cardOf(e: Entry, shown = e.label ?? e.name): Card {
  const w = e.work
  const { code, title } = titleOf(shown, w?.code)
  return { code, title, age: w?.age, maker: names(w, 'maker')[0] ?? '', cast: names(w, 'actor').slice(0, 3), tags: names(w, 'tag').slice(0, 8), playMs: w?.playMs ?? 0 }
}

// titleOf splits a name into a work's code and the rest; a code looked up counts more than one in the name.
export function titleOf(name: string, known = ''): { code: string; title: string } {
  if (known && name.length > known.length + 1 && name.toUpperCase().startsWith(known.toUpperCase() + ' ')) return { code: known, title: name.slice(known.length).trim() }
  const s = splitCode(name)
  return { code: known || s.code, title: s.title }
}
// hasCard: there is more to say than a title.
export const hasCard = (e: Entry) => !!e.work?.terms?.some((t) => t.kind === 'maker' || t.kind === 'actor' || t.kind === 'tag')

// workLink: the work's page on the site its details are from.
export function workLink(w: Pick<Work, 'source' | 'code' | 'site'>): string {
  const code = encodeURIComponent(w.code)
  return w.source === 'r18' ? 'https://r18.dev/videos/vod/movies/list/?dvd_id=' + code
    : `https://www.dlsite.com/${/^[a-z]+$/.test(w.site ?? '') ? w.site : 'maniax'}/work/=/product_id/${code}.html`
}

const LANGS: Record<string, string> = {
  JPN: msg('Japanese'), ENG: msg('English|lang'), CHI_HANT: msg('Traditional Chinese'), CHI_HANS: msg('Simplified Chinese'), KO_KR: msg('Korean'), SPA: msg('Spanish'),
  GER: msg('German'), FRE: msg('French'), IND: msg('Indonesian'), ITA: msg('Italian'), POR: msg('Portuguese'), SWE: msg('Swedish'), THA: msg('Thai'), VIE: msg('Vietnamese'),
}
export const langName = (e: { lang?: string; label?: string; code: string }) => (LANGS[e.lang ?? ''] ? tx(LANGS[e.lang ?? '']) : '') || e.label || e.code

// KIND: what a name on a work stands for.
export const KIND: Record<TermKind, string> = {
  maker: msg('Circle'), series: msg('Series'), actor: msg('Voice'), tag: msg('Tags'), month: msg('Released'),
  author: msg('Author'), scenario: msg('Scenario'), illust: msg('Illustration'), music: msg('Music'),
}
export const kindLabel = (kind: TermKind, w?: Work) => (w?.source === 'r18' && kind === 'maker' ? tx('Studio') : w?.source === 'r18' && kind === 'actor' ? tx('Cast') : KIND[kind])

// whyText: why a work is offered, from the names it shares, most telling first.
export function whyText(why: Term[] | undefined, w?: Work): string {
  const t = why?.[0]
  if (!t) return ''
  if (t.kind === 'tag') return tx('Same tags: ') + why!.filter((x) => x.kind === 'tag').slice(0, 2).map((x) => tagName(x.name)).join(', ')
  return tx('Same {kind}: {name}', { kind: tx(kindLabel(t.kind, w)).toLowerCase(), name: t.name })
}

// rowPicture: the small picture of a row in a list of files. poster is the work's cover, for a
// song without a picture of its own. '' leaves the kind's icon.
export function rowPicture(e: Entry, poster = ''): string {
  if (e.kind !== 'dir' && e.broken) return ''
  const url = e.kind === 'dir' ? e.item?.tile || e.cover || (e.mosaic?.length ? `/api/thumb/${e.mosaic[0]}` : '') : e.thumb || e.cover || (e.kind === 'audio' ? poster : '')
  if (!url) return ''
  const [path, query = ''] = url.split('?')
  if (!/^\/api\/(thumb|art|cover)\//.test(path)) return url
  const rest = query.split('&').filter((p) => p && !p.startsWith('v='))
  return path + '?' + [...rest, 'v=256'].join('&')
}
