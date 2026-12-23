// The player's language is the site's (i18n.svelte.ts); these are the names the player uses.
import { i18n, t, type Lang } from './i18n.svelte'

export type { Lang }
export const playerText = {
  get lang(): Lang { return i18n.lang },
  set: (l: Lang) => i18n.set(l),
  toggle: () => i18n.set(i18n.lang === 'zh' ? 'en' : 'zh'),
}
export const say = t

// sayTrack is a subtitle track's label: the language and title stay, what the server adds is turned.
export function sayTrack(label: string): string {
  if (i18n.lang !== 'zh') return label
  return label.replace(/ \(embedded\)$/, '（內嵌）').replace(/ · forced(?=（|$)/, ' · 強制').replace(/^Track (\d+)/, '字幕 $1')
}
