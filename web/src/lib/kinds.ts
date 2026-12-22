// What kinds of files the lists show. Remembered in this browser.
import type { Entry } from './api'

export type KindGroup = 'dir' | 'video' | 'audio' | 'image' | 'text' | 'other'
export const KIND_GROUPS: { v: KindGroup; label: string }[] = [
  { v: 'dir', label: 'Folders' },
  { v: 'video', label: 'Video' },
  { v: 'audio', label: 'Audio' },
  { v: 'image', label: 'Pictures' },
  { v: 'text', label: 'Subtitles and text' },
  { v: 'other', label: 'Other files' },
]

const TEXT = /\.(txt|md|nfo|log|pdf|doc|docx|rtf|html?|json|xml|csv|ini|cue|epub)$/i

export function kindGroup(e: Pick<Entry, 'kind' | 'name'>): KindGroup {
  if (e.kind === 'subtitle') return 'text'
  if (e.kind === 'other') return TEXT.test(e.name) ? 'text' : 'other'
  return e.kind
}

// ofKinds leaves out what is hidden; the same list when nothing is.
export function ofKinds(list: Entry[], hidden: KindGroup[]): Entry[] {
  return hidden.length ? list.filter((e) => !hidden.includes(kindGroup(e))) : list
}

const KEY = 'me.hiddenKinds'
export function readHidden(): KindGroup[] {
  try {
    const v = (localStorage.getItem(KEY) ?? '').split(',')
    return KIND_GROUPS.map((g) => g.v).filter((g) => v.includes(g))
  } catch { return [] }
}
export function saveHidden(hidden: KindGroup[]) {
  try { localStorage.setItem(KEY, hidden.join()) } catch { /* storage unavailable */ }
}
