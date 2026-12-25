// What the Android app's own player is asked to play. It reads the original files, so it gets the
// whole queue of videos at once and goes on by itself.
import type { Entry } from './api'
import { pickTrack, type SubTrack } from './subtitles'
import type { Repeat } from './playlist'

export type PhoneSub = { url: string; name: string; lang: string; on: boolean }
export type PhoneItem = { path: string; url: string; key: string; title: string; positionMs: number; durationMs: number; subs: PhoneSub[] }
export type PhoneRequest = {
  items: PhoneItem[]
  index: number
  positionMs: number
  subLang: string // '' no wish, 'off', or a language
  audioLang?: string // of the sound track chosen last
  from: string // what is played from, for the notification
  rate: number
  repeat: Repeat
  background: boolean
  privacy: boolean
  boost: number // percent
  sleepMs: number
  sleepTrack: boolean
  mx: boolean
  lang: 'en' | 'zh' // of the player's own words (from app 1.1.1)
}

// phoneSubs: subtitle files next to the video. Those inside it the player reads by itself.
export function phoneSubs(tracks: SubTrack[], chosen: string | null, pref: string | null): PhoneSub[] {
  const on = chosen ?? pickTrack(tracks, pref, false)?.id
  return tracks.filter((t) => /^f\d+$/.test(t.id)).map((t) => ({ url: t.url, name: t.label, lang: t.lang ?? '', on: t.id === on }))
}

// phoneLang: the language wanted from inside the video.
export function phoneLang(tracks: SubTrack[], chosen: string | null, pref: string | null): string {
  if (pref === 'off' && !chosen) return 'off'
  const t = tracks.find((x) => x.id === chosen) ?? pickTrack(tracks, pref, false)
  return t?.lang ?? (pref && pref !== 'on' && pref !== 'off' ? pref : '')
}

// phoneQueue: the current video and those right before and after it in playing order. Songs in
// between are the page's to play, so the run stops there; whole says nothing was left out.
export function phoneQueue(queue: Entry[], index: number, order: number[] | null, place: (e: Entry) => number): { items: PhoneItem[]; index: number; whole: boolean } {
  const all = order ?? queue.map((_, i) => i)
  const here = all.indexOf(index)
  let from = here, to = here
  while (from > 0 && queue[all[from - 1]].kind === 'video') from--
  while (to < all.length - 1 && queue[all[to + 1]].kind === 'video') to++
  const at = all.slice(from, to + 1)
  return {
    items: at.map((i) => {
      const e = queue[i]
      // The key changes with the file, so an old copy on the phone is never shown for a new file.
      return { path: e.path, url: `/api/file/${e.id}`, key: `${e.path}|${e.size}|${e.mtime}`, title: e.label ?? e.name, positionMs: Math.round(place(e)), durationMs: Math.round(e.durationMs ?? 0), subs: [] }
    }),
    index: here - from,
    whole: at.length === all.length,
  }
}
