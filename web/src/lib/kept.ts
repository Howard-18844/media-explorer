// What was on screen a moment ago, so going back shows it at once; it is always checked with the
// server right after. Emptied on signing out.
export class Kept<T> {
  private map = new Map<string, T>()
  constructor(private max = 40) {}
  get(key: string): T | undefined {
    const v = this.map.get(key)
    if (v !== undefined) { this.map.delete(key); this.map.set(key, v) } // the ones in use stay longest
    return v
  }
  put(key: string, v: T) {
    this.map.delete(key)
    this.map.set(key, v)
    if (this.map.size > this.max) this.map.delete(this.map.keys().next().value!)
  }
  update(change: (v: T) => T) { for (const [k, v] of this.map) this.map.set(k, change(v)) }
  drop(key: string) { this.map.delete(key) }
  clear() { this.map.clear() }
}

// Lists that a page loads by itself (Home, playlists, history).
export const keptLists = new Kept<unknown>()
