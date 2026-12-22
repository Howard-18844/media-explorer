import type { SoundSettings } from './soundSettings'

// subsVars: the look of subtitles as CSS variables, for the stage and for the preview. The line
// moves up by its own height as it nears the top, so it stays on the picture at any size.
export function subsVars(l: SoundSettings['subs']): string {
  return `--cc-size:${l.size};--cc-color:${l.color};--cc-back:${l.back};--cc-pos:${l.pos}%;--cc-shift:${l.pos}%`
}
