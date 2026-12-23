import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import type { Entry, Term } from './api'
import { cardOf, hasCard, hue, langName, rowPicture, titleOf, whyText, workLink } from './works'

const entry = (e: Partial<Entry>): Entry => ({ id: 1, name: 'n', path: 'm/n', kind: 'dir', size: 0, mtime: 0, ...e })

describe('titleOf', () => {
  it('takes the code off the title', () => {
    expect(titleOf('RJ01234567 Rain')).toEqual({ code: 'RJ01234567', title: 'Rain' })
    expect(titleOf('SSIS-001 First', 'SSIS-001')).toEqual({ code: 'SSIS-001', title: 'First' })
  })
  it('a code looked up counts more than none or another in the name', () => {
    expect(titleOf('Rain', 'RJ01234567')).toEqual({ code: 'RJ01234567', title: 'Rain' })
    expect(titleOf('RJ01234567 Rain', 'RJ07654321')).toEqual({ code: 'RJ07654321', title: 'Rain' })
    expect(titleOf('Holiday')).toEqual({ code: '', title: 'Holiday' })
  })
  it('never leaves an empty title', () => expect(titleOf('RJ01234567', 'RJ01234567').title).toBe('RJ01234567'))
})

describe('cardOf', () => {
  it('keeps to what a card has room for', () => {
    const t = (kind: Term['kind'], n: number) => Array.from({ length: n }, (_, i) => ({ kind, name: kind + i }))
    const c = cardOf(entry({ label: 'Rain', work: { source: 'dlsite', code: 'RJ01', title: 'Rain', age: 'r15', playMs: 5, terms: [...t('maker', 2), ...t('actor', 5), ...t('tag', 9)] } }))
    expect(c).toMatchObject({ code: 'RJ01', title: 'Rain', age: 'r15', maker: 'maker0', playMs: 5 })
    expect(c.cast).toHaveLength(3)
    expect(c.tags).toHaveLength(3)
  })
  it('is only a title without details', () => {
    expect(cardOf(entry({ name: 'Holiday' }))).toMatchObject({ code: '', title: 'Holiday', maker: '', cast: [], tags: [], playMs: 0 })
    expect(hasCard(entry({}))).toBe(false)
    expect(hasCard(entry({ work: { source: 'dlsite', code: 'x', title: 'x', terms: [{ kind: 'music', name: 'm' }] } }))).toBe(false)
  })
})

describe('words', () => {
  it('links to the shop floor that sells the work', () => {
    expect(workLink({ source: 'dlsite', code: 'RJ01', site: 'home' })).toBe('https://www.dlsite.com/home/work/=/product_id/RJ01.html')
    expect(workLink({ source: 'dlsite', code: 'RJ01', site: '../x' })).toContain('/maniax/')
    expect(workLink({ source: 'r18', code: 'SSIS-001' })).toBe('https://r18.dev/videos/vod/movies/list/?dvd_id=SSIS-001')
  })
  it('says why a work is offered', () => {
    expect(whyText([{ kind: 'actor', name: 'Aoi' }, { kind: 'tag', name: 'Rain' }])).toBe('Same voice: Aoi')
    expect(whyText([{ kind: 'tag', name: 'Rain' }, { kind: 'music', name: 'x' }, { kind: 'tag', name: 'Sea' }, { kind: 'tag', name: 'Sun' }])).toBe('Same tags: Rain, Sea')
    expect(whyText(undefined)).toBe('')
  })
  it('names languages', () => {
    expect(langName({ lang: 'CHI_HANT', code: 'RJ1' })).toBe('Traditional Chinese')
    expect(langName({ lang: 'XX', label: 'Suomi', code: 'RJ1' })).toBe('Suomi')
    expect(langName({ code: 'RJ1' })).toBe('RJ1')
  })
})

describe('rowPicture', () => {
  it('picks what stands for a row', () => {
    expect(rowPicture(entry({ kind: 'video', thumb: '/api/thumb/3?k=ab' }), '/api/thumb/9?v=512')).toBe('/api/thumb/3?k=ab&v=256')
    expect(rowPicture(entry({ kind: 'audio', thumb: '/api/art/3?k=ab&v=512&r=2' }))).toBe('/api/art/3?k=ab&r=2&v=256')
    expect(rowPicture(entry({ kind: 'audio' }), '/api/thumb/9?k=c&v=512')).toBe('/api/thumb/9?k=c&v=256')
    expect(rowPicture(entry({ kind: 'dir', mosaic: [7, 8] }))).toBe('/api/thumb/7?v=256')
    expect(rowPicture(entry({ kind: 'video' }), '/api/thumb/9')).toBe('') // a video is not its cover
    expect(rowPicture(entry({ kind: 'subtitle' }), '/api/thumb/9')).toBe('')
    expect(rowPicture(entry({ item: { tile: '/api/thumb/2?k=b', main: [] } as unknown as Entry['item'], cover: '/api/thumb/3' }))).toBe('/api/thumb/2?k=b&v=256')
    expect(rowPicture(entry({ kind: 'video', thumb: '/api/thumb/3?k=ab', broken: 'bad' }))).toBe('')
  })
})

// ---- colours ----

// luminance of an oklch colour, after clipping to what a screen shows.
function luminance(l: number, c: number, h: number): number {
  const a = c * Math.cos((h * Math.PI) / 180), b = c * Math.sin((h * Math.PI) / 180)
  const L = (l + 0.3963377774 * a + 0.2158037573 * b) ** 3, M = (l - 0.1055613458 * a - 0.0638541728 * b) ** 3, S = (l - 0.0894841775 * a - 1.291485548 * b) ** 3
  const cut = (x: number) => Math.min(1, Math.max(0, x))
  return 0.2126 * cut(4.0767416621 * L - 3.3077115913 * M + 0.2309699292 * S) + 0.7152 * cut(-1.2684380046 * L + 2.6097574011 * M - 0.3413193965 * S) + 0.0722 * cut(-0.0041960863 * L - 0.7034186147 * M + 1.707614701 * S)
}

describe('hue', () => {
  it('is the same for the same name and spreads over the circle', () => {
    expect(hue('Rain')).toBe(hue('rain'))
    expect(new Set(Array.from({ length: 200 }, (_, i) => hue('tag ' + i))).size).toBe(12)
  })
  it('reads in every theme at every hue', () => {
    const css = readFileSync('src/app.css', 'utf8')
    const all = (name: string) => [...css.matchAll(new RegExp(`--${name}: ([\\d.]+) ([\\d.]+);`, 'g'))].map((m) => [Number(m[1]), Number(m[2])])
    const fills = all('tint-fill'), inks = all('tint-ink')
    expect(fills).toHaveLength(3) // dark, light, black
    fills.forEach(([fl, fc], i) => {
      for (let h = 0; h < 360; h += 30) {
        const [x, y] = [luminance(fl, fc, h), luminance(inks[i][0], inks[i][1], h)].sort((p, q) => q - p)
        expect((x + 0.05) / (y + 0.05)).toBeGreaterThan(4.5)
      }
    })
  })
})
