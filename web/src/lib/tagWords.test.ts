import { afterEach, expect, it, vi } from 'vitest'
import { tagName, tagWords } from './tagWords.svelte'

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); tagWords.set('zh') })
const LIST = [{ name: '癒し', en: 'Healing', zh: '治癒' }, { name: '人妻', en: 'Married Woman', zh: '人妻' }, { name: 'ヘンテコ', en: 'Odd' }, { name: 'Plain' }]

it('shows tags in the language chosen, Chinese at first', () => {
  tagWords.take(LIST)
  expect([tagName('癒し'), tagName('healing'), tagName('Plain'), tagName('mine')]).toEqual(['治癒', '治癒', 'Plain', 'mine'])
  expect(tagWords.others('癒し')).toBe('癒し · Healing')
  expect(tagWords.others('人妻')).toBe('Married Woman')
  tagWords.set('en')
  expect([tagName('癒し'), tagName('Plain')]).toEqual(['Healing', 'Plain'])
  tagWords.set('ja')
  expect(tagName('Healing')).toBe('癒し')
})
it('finds the tag for a name typed in any language', () => {
  tagWords.take(LIST)
  expect(['治癒', ' HEALING ', '癒し', 'new one'].map((x) => tagWords.namesOf(x)[0])).toEqual(['癒し', '癒し', '癒し', 'new one'])
  tagWords.take([{ name: 'ナース', zh: '護士' }, { name: '看護師', zh: '護士' }])
  expect(tagWords.namesOf('護士')).toEqual(['ナース', '看護師'])
})
it('has the ones without a Chinese name translated once', async () => {
  const fetch = vi.fn(async (url: string) => new Response(JSON.stringify(url.includes('names') ? LIST : { names: { ヘンテコ: '古怪' }, problem: '' })))
  vi.stubGlobal('fetch', fetch)
  await tagWords.load()
  await vi.waitFor(() => expect(tagName('ヘンテコ')).toBe('古怪'))
  expect(fetch).toHaveBeenCalledTimes(2)
})
