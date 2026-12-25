// The Android app shows this same web page and adds what a page can't do by itself. In a browser
// `native` is null and everything here falls back to what the page can do.
export type MxRequest = {
  path: string // the file, given back with the result
  url: string // where MX Player reads it, relative to the server
  title: string
  positionMs: number
  kind: 'video' | 'audio'
  subs: { url: string; name: string; on: boolean }[]
}
export type NowPlaying = { title: string; artist: string; art: string; playing: boolean; positionMs: number; durationMs: number; rate: number } | null

type Bridge = {
  getBrightness(): number // 0..1
  setBrightness(v: number): void
  getVolume(): number // 0..1
  setVolume(v: number): void
  version(): string // of the app, e.g. 1.0.0
  hasMx(): boolean
  floatLyrics?(json: string): void // {on, line, next, look}: a lyrics window over other apps (from app 1.3.0)
  keepOffline?(path: string): void // keeps a work or a file on the phone (from app 1.3.0)
  offlineState?(): string // JSON list of {path, state, done, total}
  openOffline?(): void // the app's own "On this phone" screen
  hideKept?(json: string): void // the kept paths whose title and cover the app must not show
  picksFiles?(): boolean // file fields work (from app 1.3.0)
  openMx(json: string): void
  openVideo?(json: string): boolean // the app's own player (from app 1.1.0)
  videoSubs?(path: string, json: string): void // subtitle files of a video waiting in its queue
  nowPlaying(json: string): void
  takeEvents(): string // JSON list of what happened since the last call
  fullscreen(on: boolean, landscape: boolean): void // on and not landscape: held upright (from app 1.1.1)
  controls?(shown: boolean): void // in fullscreen the phone's own buttons come and go with ours (from app 1.4.0)
  buttonRoom?(): string // JSON {left, right, bottom}: the room they take, in CSS pixels
  changeServer(): void // asks for another server address
}
declare global {
  interface Window {
    MEApp?: Bridge
    meBack?: () => boolean // the phone's Back: closes what is on top, false when there is nothing
  }
}
export const native: Bridge | null = typeof window !== 'undefined' && window.MEApp ? window.MEApp : null

// What the app sends back: where MX Player stopped, or a button on the notification.
export type NativeEvent =
  | { type: 'mx'; path: string; positionMs: number; durationMs: number; finished: boolean; error?: string }
  | { type: 'video'; path: string; positionMs: number; durationMs: number; finished: boolean; closed?: boolean; fallback?: boolean; noPicture?: boolean; vertical?: boolean; lang?: string; mx?: boolean; sleepMs?: number; sleepTrack?: boolean; audioTrack?: number }
  | { type: 'media'; action: 'play' | 'pause' | 'next' | 'prev' | 'stop' | 'seek'; positionMs?: number }
// The app keeps events until they are taken, so a result still arrives when Android threw this page
// away while MX Player was open.
export function onNative(f: (e: NativeEvent) => void): () => void {
  if (!native) return () => {}
  const n = native
  const take = () => {
    let list: NativeEvent[] = []
    try { list = JSON.parse(n.takeEvents()) } catch { /* nothing readable */ }
    for (const e of list) f(e)
  }
  take()
  window.addEventListener('me-native', take)
  return () => window.removeEventListener('me-native', take)
}
