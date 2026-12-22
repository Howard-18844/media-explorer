// Words of the sound settings, in English; the screens turn them with say().
import type { EqPreset } from './soundSettings'

export const PRESETS: Record<Exclude<EqPreset, 'custom'>, string> = {
  flat: 'Flat', voice: 'Clear voice', whisper: 'Whisper', close: 'Close and warm', soft: 'Soft highs', night: 'Night', music: 'Music', bass: 'More bass', treble: 'More treble',
}
export const hzText = (f: number) => (f < 1000 ? `${f} Hz` : `${f / 1000} kHz`)
// fill puts values into a sentence: fill('Back {n} seconds', { n: 5 }).
export const fill = (text: string, v: Record<string, string | number>) => text.replace(/\{(\w+)\}/g, (m, k: string) => String(v[k] ?? m))
