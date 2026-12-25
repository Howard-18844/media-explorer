import { api, call } from './api'
import { hasKana } from './translate.svelte'

// Tags as shown: in traditional Chinese, English or Japanese, as chosen in Settings, whatever
// language the site is in. Only what is shown changes: searches, filters and blocked tags go by
// the name a work has it under (the Japanese one).

export type TagLang = 'zh' | 'en' | 'ja'
export type TagName = { name: string; en?: string; zh?: string }
export const TAG_LANGS: { v: TagLang; label: string }[] = [{ v: 'zh', label: '繁體中文' }, { v: 'en', label: 'English' }, { v: 'ja', label: '日本語' }]
export const isTagLang = (v: unknown): v is TagLang => v === 'zh' || v === 'en' || v === 'ja'

const KEY = 'me.tagLang' // so the first page after a start is right before the settings are here
const REFRESH_MS = 5 * 60_000
const low = (s: string) => s.toLowerCase()

class TagWords {
  lang = $state<TagLang>('zh')
  private known = $state.raw(new Map<string, TagName>()) // by the Japanese and the English name
  private asked = false
  private at = 0
  private timer: ReturnType<typeof setTimeout> | undefined
  constructor() {
    try { const v = localStorage.getItem(KEY); if (isTagLang(v)) this.lang = v } catch { /* private mode */ }
  }
  set(lang: TagLang) {
    this.lang = lang
    try { localStorage.setItem(KEY, lang) } catch { /* private mode */ }
    this.asked = false
    void this.translate()
  }
  take(list: TagName[]) {
    const m = new Map<string, TagName>()
    for (const n of list) if (n.en) m.set(low(n.en), n)
    for (const n of list) m.set(low(n.name), n) // a tag's own name counts before another's English one
    this.known = m
  }
  async load() {
    this.at = Date.now()
    try {
      this.take(await call<TagName[]>('GET', '/api/tags/names'))
      this.asked = false
      void this.translate()
    } catch { /* they show as they are, and are asked for again */ }
  }
  // translate has the ones neither DLsite nor the server's own list has done by the translating
  // service, when there is a key for it. Each is sent once, ever.
  private async translate() {
    if (this.lang !== 'zh' || this.asked) return
    const left = [...new Set([...this.known.values()].filter((n) => !n.zh && hasKana(n.name)).map((n) => n.name))]
    if (!left.length) return
    this.asked = true
    for (let i = 0; i < left.length; i += 200) {
      try {
        const { names, problem } = await api.translate(left.slice(i, i + 200))
        if (Object.keys(names).length) this.take([...new Set(this.known.values())].map((n) => (!n.zh && names[n.name] ? { ...n, zh: names[n.name] } : n)))
        if (problem) return
      } catch { return }
    }
  }
  // of is a tag as shown.
  of(name: string): string {
    const n = this.known.get(low(name))
    if (!n) {
      this.miss()
      return name
    }
    return (this.lang === 'zh' ? n.zh : this.lang === 'en' ? n.en : '') || n.name
  }
  // others are its names in the languages not shown, for a tip.
  others(name: string): string {
    const n = this.known.get(low(name)), shown = this.of(name)
    return n ? [n.zh, n.name, n.en].filter((x, i, all) => x && x !== shown && all.indexOf(x) === i).join(' · ') : ''
  }
  // all are the names it can be found by.
  all(name: string): string[] {
    const n = this.known.get(low(name))
    return n ? [n.name, n.en ?? '', n.zh ?? ''].filter(Boolean) : [name]
  }
  // namesOf are the tags a typed text stands for: two may have the same Chinese name.
  namesOf(text: string): string[] {
    const t = low(text.trim())
    const found = [...new Set(this.known.values())].filter((n) => this.all(n.name).some((x) => low(x) === t)).map((n) => n.name)
    return found.length ? found : [text.trim()]
  }
  // A tag not heard of (a work looked up since): the list is asked for again, not too often.
  private miss() {
    if (!this.at || this.timer || Date.now() - this.at < REFRESH_MS) return
    this.timer = setTimeout(() => { this.timer = undefined; void this.load() }, 1000)
  }
}

export const tagWords = new TagWords()
export const tagName = (name: string): string => tagWords.of(name)
