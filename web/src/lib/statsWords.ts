import { locale, t } from './i18n.svelte'

// spent is a length of time in words: minutes under an hour, then hours.
export function spent(ms: number): string {
  const n = (v: number, digits: number) => v.toLocaleString(locale(), { maximumFractionDigits: digits })
  const min = Math.round(ms / 60_000)
  if (ms > 0 && min < 1) return t('under a minute')
  return min < 60 ? t('{n} min played', { n: n(min, 0) }) : t('{n} hours', { n: n(ms / 3_600_000, ms < 36_000_000 ? 1 : 0) })
}

// barDate is a day (2026-01-31) or a month (2026-01) as written in lang.
export function barDate(at: string, lang: string, year = false): string {
  const month = at.length === 7
  return new Date(at + (month ? '-01' : '') + 'T00:00:00Z').toLocaleDateString(lang, {
    timeZone: 'UTC', month: 'short', day: month ? undefined : 'numeric', year: month || year ? 'numeric' : undefined,
  })
}
