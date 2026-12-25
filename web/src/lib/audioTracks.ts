// Names of a video's sound tracks, such as "Japanese · 5.1 · Commentary".
import { i18n, t } from './i18n.svelte'

export type AudioTrack = { n: number; lang?: string; title?: string; codec: string; channels?: number; default?: boolean }

function language(code: string): string {
  try {
    return new Intl.DisplayNames([i18n.lang === 'zh' ? 'zh-Hant' : 'en'], { type: 'language' }).of(code) ?? code
  } catch { return code } // not a code it knows the form of
}

const layout = (n: number) => (n === 1 ? t('Mono|sound') : n === 2 ? t('Stereo') : n === 6 ? '5.1' : n === 8 ? '7.1' : n > 0 ? t('{n} channels', { n }) : '')

// trackNames: one name each. hideTitle leaves out the file's own words (SFW mode). Two that would
// read the same get their format and number.
export function trackNames(tracks: AudioTrack[], hideTitle = false): string[] {
  const names = tracks.map((x) => {
    const lang = x.lang ? language(x.lang) : ''
    let title = hideTitle ? '' : (x.title ?? '')
    if (title === 'Commentary') title = t('Commentary')
    if (title.toLowerCase() === lang.toLowerCase()) title = ''
    return [lang || t('Track {n}', { n: x.n + 1 }), layout(x.channels ?? 0), title].filter(Boolean).join(' · ')
  })
  return names.map((s, i) => (names.indexOf(s) === names.lastIndexOf(s) ? s : `${s} · ${tracks[i].codec.toUpperCase()} ${tracks[i].n + 1}`))
}
