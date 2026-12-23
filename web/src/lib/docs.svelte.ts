// Text and PDF files read in the app: which one is open, and the server call for the text.
import { msg } from './i18n.svelte'
import { call, type Entry } from './api'

const TEXT = /\.(txt|md|log|lrc|srt|vtt|ass|ssa|nfo|json|csv)$/i
export const isText = (e: Entry) => e.kind !== 'dir' && TEXT.test(e.name)
export const isPdf = (e: Entry) => e.kind !== 'dir' && /\.pdf$/i.test(e.name)
export const isDoc = (e: Entry) => isText(e) || isPdf(e)

export const CHARSETS = [
  { value: '', label: msg('Auto') }, { value: 'utf-8', label: 'UTF-8' }, { value: 'shift_jis', label: msg('Shift JIS') },
  { value: 'euc-jp', label: 'EUC-JP' }, { value: 'gbk', label: 'GBK' }, { value: 'big5', label: 'Big5' },
  { value: 'utf-16', label: 'UTF-16' },
]
export type TextFile = { text: string; charset: string; guessed: boolean; truncated: boolean }
export const readText = (path: string, charset: string, signal?: AbortSignal) =>
  call<TextFile>('GET', `/api/text?path=${encodeURIComponent(path)}&charset=${charset}`, undefined, signal)

// split cuts text at the places where what is searched for stands, without regard to case:
// [before, match, between, match, …, after]. No more than max matches.
export function split(text: string, find: string, max = 1000): string[] {
  if (!find) return [text]
  const hay = text.toLowerCase(), needle = find.toLowerCase()
  // A few characters change length in lower case; then only exact matches are safe.
  const same = hay.length === text.length && needle.length === find.length
  const h = same ? hay : text, n = same ? needle : find
  const out: string[] = []
  let at = 0
  for (let i = h.indexOf(n); i >= 0 && out.length < max * 2; i = h.indexOf(n, at)) {
    out.push(text.slice(at, i), text.slice(i, i + n.length))
    at = i + n.length
  }
  out.push(text.slice(at))
  return out
}

class Docs {
  open = $state.raw<{ list: Entry[]; index: number } | null>(null)
  // show opens e, with the other files of the same sort around it for previous and next.
  show(e: Entry, around: Entry[] = [e]) {
    const list = around.filter((x) => isText(x) === isText(e) && isDoc(x) && !x.offline)
    const index = list.findIndex((x) => x.path === e.path)
    this.open = index < 0 ? { list: [e], index: 0 } : { list, index }
  }
}
export const docs = new Docs()
