// How the player treats each kind of stream the server offers (see /api/play), and the
// quality choice remembered per browser.
import { t } from './i18n.svelte'
import type { PlayInfo } from './api'

export type Quality = 'original' | '1080' | '720'
const QUALITIES: Quality[] = ['original', '1080', '720']
const KEY = 'me.quality'

// streamed: a piped stream (remux or transcode) with no range requests. The browser only knows
// the time since the stream started, so the player keeps an offset and seeks by reloading.
export function streamed(info: PlayInfo | null): boolean {
  return !!info && (info.mode === 'remux' || info.mode === 'transcode')
}

// snaps: the stream copies the video, so it can only start on a keyframe; the player asks the
// server where that is first. A re-encode starts exactly where asked.
export function snaps(info: PlayInfo | null): boolean {
  return !!info && (info.mode === 'remux' || (info.mode === 'transcode' && info.videoCopy === true))
}

// MediaError codes: the browser can't decode what it got. Network errors (2) and aborts (1),
// such as a busy server (429), are not reasons to start a full transcode.
const MEDIA_ERR_DECODE = 3
const MEDIA_ERR_SRC_NOT_SUPPORTED = 4

// original: the video reaches the browser as it is in the file, converted sound or not.
const original = (info: PlayInfo | null) => !!info && (info.mode === 'direct' || info.mode === 'remux' || (info.mode === 'transcode' && info.videoCopy === true))

// shouldRetry: the browser couldn't decode a stream with the original video; ask the server once
// to convert it instead (force=1). Where the sound is converted already, "not supported" is how a
// busy server's refusal looks, and no reason to ask it for more work.
export function shouldRetry(info: PlayInfo | null, alreadyForced: boolean, errorCode: number | undefined): boolean {
  return !alreadyForced && original(info) &&
    (errorCode === MEDIA_ERR_DECODE || (errorCode === MEDIA_ERR_SRC_NOT_SUPPORTED && info?.mode !== 'transcode'))
}

// noPicture: a browser that can't decode the video (10-bit HEVC on many phones) plays the sound
// alone and reports no error; only the missing picture size tells. 'convert' when the server can help,
// 'never' when it can't (converting is turned off there).
export function noPicture(info: PlayInfo | null, videoWidth: number): 'convert' | 'never' | null {
  if (videoWidth > 0 || !info?.video || !original(info)) return null
  return info.qualities?.length ? 'convert' : 'never'
}

// endedEarly: a piped stream reported its end well before the file's end, so the stream broke
// (ffmpeg died, the connection dropped). Not finished: keep the position and show an error.
export function endedEarly(info: PlayInfo | null, offsetSec: number, elementSec: number, durationSec: number): boolean {
  if (!streamed(info) || !(durationSec > 0)) return false
  const at = offsetSec + (Number.isFinite(elementSec) ? elementSec : 0)
  return at < durationSec - 5
}

// streamDuration: the length to show when the server didn't know it. Only a direct file's element
// knows its real length; a piped stream's element reports just what has arrived so far.
export function streamDuration(info: PlayInfo | null, _offsetSec: number, elementDuration: number): number {
  if (streamed(info) || !Number.isFinite(elementDuration) || elementDuration <= 0) return 0
  return elementDuration
}

export function isQuality(v: unknown): v is Quality {
  return typeof v === 'string' && (QUALITIES as string[]).includes(v)
}

export function readQuality(): Quality {
  try {
    const v = localStorage.getItem(KEY)
    if (isQuality(v)) return v
  } catch { /* storage unavailable */ }
  return 'original'
}

export function saveQuality(q: Quality) {
  try { localStorage.setItem(KEY, q) } catch { /* storage unavailable */ }
}

// offeredQualities: the quality menu for this stream; empty when there is nothing to choose.
export function offeredQualities(info: PlayInfo | null): Quality[] {
  const q = (info?.qualities ?? []).filter(isQuality)
  return q.length > 1 ? q : []
}

// shownQuality: what the menu shows: the preferred quality when this video offers it, else Original.
export function shownQuality(pref: Quality, offered: Quality[]): Quality {
  return offered.includes(pref) ? pref : 'original'
}

export function qualityLabel(q: Quality): string {
  return q === 'original' ? t('Original') : q + 'p'
}

// badge: what the server is doing with the current file, in a word or two.
export function badge(info: PlayInfo | null): string {
  if (!info) return ''
  switch (info.mode) {
    case 'direct':
      return t('Direct')
    case 'remux':
      return t('Remux')
    case 'transcode': {
      if (info.videoCopy) return t('Converting audio')
      const q = new URL(info.url, 'http://x').searchParams.get('q')
      return q ? t('Transcoding {q}p', { q }) : t('Transcoding')
    }
  }
  return ''
}
