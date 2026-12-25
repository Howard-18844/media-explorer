// Retry tracker for thumbnails that answered 202 (pending): fires onReady once when the SSE
// "thumb" event for (id, variant) arrives. A "ready" with nobody waiting is dropped, not remembered.
export function createThumbTracker() {
  const waiting = new Map<string, Set<() => void>>()
  const ids = new Map<number, Set<string>>()
  const key = (id: number, v: string) => id + ':' + v
  return {
    // Returns an unsubscribe that removes exactly this callback.
    want(id: number, v: string, onReady: () => void): () => void {
      const k = key(id, v)
      let s = waiting.get(k)
      if (!s) waiting.set(k, (s = new Set()))
      s.add(onReady)
      let vs = ids.get(id)
      if (!vs) ids.set(id, (vs = new Set()))
      vs.add(v)
      return () => {
        const cur = waiting.get(k)
        if (!cur) return
        cur.delete(onReady)
        if (!cur.size) { waiting.delete(k); ids.get(id)?.delete(v) }
      }
    },
    ready(id: number, v: string) {
      const k = key(id, v)
      const s = waiting.get(k)
      if (!s) return
      waiting.delete(k)
      ids.get(id)?.delete(v)
      s.forEach((f) => f())
    },
    drop(id: number) {
      const vs = ids.get(id)
      if (!vs) return
      vs.forEach((v) => waiting.delete(key(id, v)))
      ids.delete(id)
    },
  }
}
export type ThumbTracker = ReturnType<typeof createThumbTracker>

// Derive (id, SSE variant) from an asset URL: /api/thumb/{id}?v=256, /api/art/{id}?v=512, /api/sprite/{id}, /api/seek/{id}.
export function parseAsset(url: string): { id: number; v: string } | null {
  const m = /\/api\/(thumb|art|sprite|seek)\/(\d+)(?:\?(.*))?/.exec(url)
  if (!m) return null
  const id = Number(m[2])
  if (m[1] === 'sprite' || m[1] === 'seek') return { id, v: m[1] }
  const v = new URLSearchParams(m[3] ?? '').get('v') ?? '256'
  return { id, v: m[1] === 'art' ? 'art' + v : v }
}

// smaller: the small picture of the same thing, to show until the larger one is made ('' when the
// address is not a larger one).
export const smaller = (url: string): string =>
  /\/api\/(thumb|art)\/\d+\?/.test(url) && /[?&]v=512(&|$)/.test(url) ? url.replace(/([?&])v=512(?=&|$)/, '$1v=256') : ''

// One tracker per app, wired to api.events in Layout.
export const tracker = createThumbTracker()
