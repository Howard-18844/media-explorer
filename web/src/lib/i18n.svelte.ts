// The language of the whole site: English or traditional Chinese, chosen in Settings (or with the
// player's button) and kept per device. English is the key, so a text without a translation (a
// message from the server, say) is shown as it is. Titles are not touched here:
// translate.svelte.ts does names.
export type Lang = 'en' | 'zh'
export type LangChoice = Lang | 'system'
const KEY = 'me.playerLang' // the name it had when only the player spoke Chinese

const device = (): string => (typeof navigator === 'undefined' ? 'en' : navigator.language || 'en')

class I18n {
  choice = $state<LangChoice>('system')
  dict = $state.raw<Record<string, string> | null>(null)
  get lang(): Lang {
    return this.choice !== 'system' ? this.choice : device().startsWith('zh') ? 'zh' : 'en'
  }
  constructor() {
    try {
      const v = localStorage.getItem(KEY)
      if (v === 'en' || v === 'zh') this.choice = v
    } catch { /* private mode */ }
  }
  // load fetches the dictionary when it is needed, and tells the page its language.
  async load(): Promise<void> {
    if (typeof document !== 'undefined') document.documentElement.lang = this.lang === 'zh' ? 'zh-Hant' : 'en'
    if (this.lang === 'zh' && !this.dict) this.dict = (await import('./zh-hant')).ZH
  }
  set(v: LangChoice): Promise<void> {
    this.choice = v
    try {
      if (v === 'system') localStorage.removeItem(KEY)
      else localStorage.setItem(KEY, v)
    } catch { /* private mode */ }
    return this.load().catch(() => {}) // without the dictionary the English shows
  }
}
export const i18n = new I18n()

// t is an English text as shown now, with its {placeholders} filled in.
export function t(key: string, p?: Record<string, string | number>): string {
  const s = (i18n.lang === 'zh' ? i18n.dict?.[key] : undefined) ?? key.replace(/\|[a-z]+$/, '')
  return p ? s.replace(/\{(\w+)\}/g, (all, k: string) => (k in p ? String(p[k]) : all)) : s
}

// msg marks a text kept in a table; it is turned with t where it is shown.
export const msg = (key: string): string => key

// locale is what dates and numbers are written in.
export const locale = (): string => (i18n.lang === 'zh' ? 'zh-HK' : device().startsWith('en') ? device() : 'en-GB')

// jaLang marks a Japanese name (it has kana), so it keeps Japanese letter shapes on a Chinese page.
export const jaLang = (s: string | undefined): 'ja' | undefined => (s && /[\u3040-\u30ff]/.test(s) ? 'ja' : undefined)
