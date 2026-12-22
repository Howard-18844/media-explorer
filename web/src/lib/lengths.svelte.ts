import { call, type Entry } from './api'

// The playing time of folders, asked for only when a listing is sorted by it.
class Lengths {
  ms = $state.raw<Record<number, number>>({})
  private asked = new Set<number>()
  async want(entries: Entry[]) {
    const ids = entries.filter((e) => e.kind === 'dir' && !this.asked.has(e.id)).map((e) => e.id)
    for (let i = 0; i < ids.length; i += 10000) {
      const part = ids.slice(i, i + 10000)
      part.forEach((id) => this.asked.add(id))
      try {
        const r = await call<{ ms: Record<number, number> }>('POST', '/api/lengths', { ids: part })
        this.ms = { ...this.ms, ...r.ms }
      } catch {
        part.forEach((id) => this.asked.delete(id))
      }
    }
  }
  // forget: files changed; the known times stay until the new ones are here.
  forget() { this.asked.clear() }
}
export const lengths = new Lengths()
