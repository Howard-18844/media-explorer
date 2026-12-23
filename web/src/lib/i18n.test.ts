// @vitest-environment node
import { expect, it } from 'vitest'
// @ts-ignore: the checker is a plain script
import { files, scan } from '../../scripts/untranslated.mjs'
import { ZH } from './zh-hant'

type Scan = { found: { line: number; text: string }[]; keys: string[] }
const all = (files() as string[]).map((f) => ({ f, ...(scan(f) as Scan) }))
const marks = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort()

it('leaves no text on screen outside t()', () => {
  expect(all.flatMap((a) => a.found.map((x) => `${a.f}:${x.line} ${x.text.trim()}`))).toEqual([])
})

it('has Chinese, with the same {placeholders}, for every text', () => {
  const keys = [...new Set(all.flatMap((a) => a.keys))]
  expect(keys.length).toBeGreaterThan(900)
  expect(keys.filter((k) => !(k in ZH))).toEqual([])
  expect(Object.entries(ZH).filter(([en, zh]) => marks(en).join() !== marks(zh).join()).map(([en]) => en)).toEqual([])
})
