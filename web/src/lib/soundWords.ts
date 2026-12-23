// Words of the sound settings, in English; the screens turn them with say().
import { msg } from './i18n.svelte'
import type { EqPreset } from './soundSettings'

export const PRESETS: Record<Exclude<EqPreset, 'custom'>, string> = {
  flat: msg('Flat'), voice: msg('Clear voice'), whisper: msg('Whisper'), close: msg('Close and warm'), soft: msg('Soft highs'), night: msg('Night'), music: msg('Music'), bass: msg('More bass'), treble: msg('More treble'),
}
export const hzText = (f: number) => (f < 1000 ? `${f} Hz` : `${f / 1000} kHz`)
// fill puts values into a sentence: fill('Back {n} seconds', { n: 5 }).
export const fill = (text: string, v: Record<string, string | number>) => text.replace(/\{(\w+)\}/g, (m, k: string) => String(v[k] ?? m))
