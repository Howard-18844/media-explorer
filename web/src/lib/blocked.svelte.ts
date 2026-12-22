import { call, type Entry } from './api'

// Tags the user never wants to see. The server marks what has one (Entry.blocked) and leaves it
// out of searches and suggestions; the page leaves it out of its lists and says how many there are.
class BlockedTags {
  names = $state.raw<string[]>([])
  show = $state(false) // for now, until the page is loaded again
  changed = $state(0) // goes up when the server's list has changed, so lists are fetched again
  private queue: Promise<unknown> = Promise.resolve()

  async load() {
    try { this.names = (await call<{ tags: string[] }>('GET', '/api/blocked')).tags } catch { /* asked again with the next change */ }
  }
  has(tag: string): boolean {
    return this.names.some((n) => n.toLowerCase() === tag.toLowerCase())
  }
  // set puts a tag on the list or takes it off. It shows at once; the promise fails, and the list
  // is as before, when the server did not take it.
  set(tag: string, blocked: boolean): Promise<void> {
    const before = this.names
    const rest = this.names.filter((n) => n.toLowerCase() !== tag.toLowerCase())
    this.names = blocked ? [...rest, tag].sort((a, b) => a.localeCompare(b)) : rest
    const run = this.queue.then(async () => {
      try {
        this.names = (await call<{ tags: string[] }>('PUT', '/api/blocked', { tag, blocked })).tags
        this.changed++
      } catch (e) {
        this.names = before
        throw e
      }
    })
    this.queue = run.catch(() => {})
    return run
  }
  // seen: what is left of a list; all of it while the hidden ones are shown.
  seen(list: Entry[]): Entry[] {
    return this.show || !list.some((e) => e.blocked) ? list : list.filter((e) => !e.blocked)
  }
}
export const blockedTags = new BlockedTags()
