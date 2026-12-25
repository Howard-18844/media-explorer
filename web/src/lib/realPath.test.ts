import { describe, expect, it } from 'vitest'
import { realPath } from './realPath.svelte'

describe('realPath', () => {
  it('puts the folder of the root in front', () => {
    realPath.roots = [{ name: 'media', path: '/srv/media/' }, { name: 'win', path: 'D:\\Media' }, { name: 'other' }, { name: 'all', path: '/' }]
    expect(realPath.of('media/ASMR/a b.mp3')).toBe('/srv/media/ASMR/a b.mp3')
    expect(realPath.of('media')).toBe('/srv/media/')
    expect(realPath.of('win/A/b.mkv')).toBe('D:\\Media\\A\\b.mkv')
    expect(realPath.of('all/x')).toBe('/x')
    expect(realPath.of('other/x')).toBe('other/x')
    expect(realPath.of('gone/x')).toBe('gone/x')
  })
})
