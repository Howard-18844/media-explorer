import { call, type Entry } from './api'
import { keptLists } from './kept'

// Followed voice actors and circles, and the works DLsite lists for them.

export type FollowKind = 'actor' | 'maker'
export type Follow = { kind: FollowKind; name: string }
export type Release = {
  code: string; title: string; circle?: string; released?: string; cover?: string
  allAges: boolean // false: adult, or not known
  names: string[]; owned?: string; entry?: Entry; new: boolean
}

class Follows {
  list = $state.raw<Follow[]>([])
  private asking: Promise<void> | undefined

  has(kind: FollowKind, name: string): boolean {
    return this.list.some((f) => f.kind === kind && f.name === name)
  }

  // load reads the list again; what is known shows meanwhile. keptLists is emptied on signing out,
  // and then nothing of the one before is shown.
  load(): Promise<void> {
    if (!keptLists.get('follows')) {
      this.list = []
      this.asking = undefined
      keptLists.put('follows', true)
    }
    return (this.asking ??= call<{ follows: Follow[] }>('GET', '/api/follows')
      .then((r) => { this.list = r.follows }, () => {})
      .finally(() => { this.asking = undefined }))
  }

  async set(kind: FollowKind, name: string, on: boolean): Promise<void> {
    await call<void>('PUT', '/api/follows', { kind, name, on })
    const rest = this.list.filter((f) => f.kind !== kind || f.name !== name)
    this.list = on ? [...rest, { kind, name }] : rest
  }
}
export const follows = new Follows()

export const releases = () => call<{ releases: Release[]; note?: string }>('GET', '/api/releases?limit=30')
export const releasePage = (code: string) => `https://www.dlsite.com/maniax/work/=/product_id/${encodeURIComponent(code)}.html`
