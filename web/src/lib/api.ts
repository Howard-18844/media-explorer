export type Entry = {
  id: number
  name: string
  path: string
  kind: 'dir' | 'image' | 'video' | 'audio' | 'subtitle' | 'other'
  size: number
  mtime: number
  width?: number
  height?: number
  durationMs?: number
  broken?: string
  thumb?: string
  mosaic?: number[]
  item?: { tile: string; hover?: { kind: 'video' | 'image'; url: string }; main: number[]; mainKind?: 'audio' | 'video' }
}
export type UserSettings = {
  hoverSound: boolean
  hoverDelayMs: number
  hoverVolume: number
  tileSize: number
  view: 'grid' | 'details'
}
export type Health = { ok: boolean; version: string; vaapi: boolean; watch: '' | 'limited' }
export type TreeNode = { name: string; path: string; hasChildren: boolean }

export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

let csrf = ''
const unauthorizedSubs = new Set<() => void>()
export function onUnauthorized(fn: () => void): () => void {
  unauthorizedSubs.add(fn)
  return () => unauthorizedSubs.delete(fn)
}

async function call<T>(method: string, url: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  if (method !== 'GET') headers['X-CSRF-Token'] = csrf
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const res = await fetch(url, {
    method,
    headers,
    credentials: 'same-origin',
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  let data: any = null
  try {
    data = await res.json()
  } catch {
    /* empty or non-JSON body */
  }
  if (!res.ok) {
    if (res.status === 401) unauthorizedSubs.forEach((f) => f())
    throw new ApiError(data?.error ?? res.statusText ?? 'request failed', res.status)
  }
  return data as T
}

const q = encodeURIComponent

export async function needsSetup(): Promise<boolean> {
  return (await call<{ needsSetup: boolean }>('GET', '/api/setup')).needsSetup
}

export const api = {
  ls: (path: string, sort?: string, order?: string) =>
    call<{ path: string; entries: Entry[] }>(
      'GET',
      `/api/ls?path=${q(path)}` + (sort ? `&sort=${q(sort)}` : '') + (order ? `&order=${q(order)}` : ''),
    ),
  tree: (path: string) => call<TreeNode[]>('GET', `/api/tree?path=${q(path)}`),
  roots: () => call<{ name: string }[]>('GET', '/api/roots'),
  async me() {
    const m = await call<{ username: string; isAdmin: boolean; csrf: string }>('GET', '/api/me')
    csrf = m.csrf
    return m
  },
  health: () => call<Health>('GET', '/api/health'),
  settings: () => call<UserSettings>('GET', '/api/settings'),
  saveSettings: (p: Partial<UserSettings>) => call<UserSettings>('PUT', '/api/settings', p),
  async setup(u: string, p: string) {
    csrf = (await call<{ csrf: string }>('POST', '/api/setup', { username: u, password: p })).csrf
  },
  async login(u: string, p: string) {
    csrf = (await call<{ csrf: string }>('POST', '/api/login', { username: u, password: p })).csrf
  },
  async logout() {
    await call('POST', '/api/logout', {})
    csrf = ''
  },
  events(on: (type: string, data: any) => void): () => void {
    const es = new EventSource('/api/events')
    for (const t of ['thumb', 'dir']) {
      es.addEventListener(t, (e) => {
        try {
          on(t, JSON.parse((e as MessageEvent).data))
        } catch {
          /* ignore malformed event */
        }
      })
    }
    return () => es.close()
  },
}
