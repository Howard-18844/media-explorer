import { readdirSync, readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { actionsSaying, aside, ACTIONS, byDay, headline, problem } from './logbook'

const DIR = '../internal/api/'
describe('the log', () => {
  it('has words for every action the server writes down', () => {
    const src = readdirSync(DIR).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go')).map((f) => readFileSync(DIR + f, 'utf8')).join('\n')
    const routes = new Set([...src.matchAll(/\w\("((?:POST|PUT|DELETE) \/api\/[^"]*)"/g)].map((m) => m[1]))
    const list = /var notLogged = map\[string\]bool\{([\s\S]*?)\n\}/.exec(src)![1]
    const silent = new Set(['PUT /api/progress' /* told as play */, ...[...list.matchAll(/"([A-Z]+ [^"]+)"/g)].map((m) => m[1])])
    expect(routes.size).toBeGreaterThan(70)
    expect([...routes].filter((r) => !silent.has(r) && !ACTIONS[r])).toEqual([])
    expect(Object.keys(ACTIONS).filter((a) => a.includes('/api/') && !a.startsWith('GET') && !routes.has(a))).toEqual([])
  })
  it('says which way a switch went', () => {
    expect(headline({ id: '', at: 0, do: 'PUT /api/favorite', with: { favorite: true } })).toBe('Made a favourite')
    expect(headline({ id: '', at: 0, do: 'PUT /api/rating', with: { stars: 4 } })).toBe('Rated 4 of 5')
    expect(headline({ id: '', at: 0, do: 'POST /api/login', failed: 'x' })).toBe('Could not sign in')
    expect(problem({ id: '', at: 0, do: 'POST /api/files/delete', failed: 'in use', with: { failed: 2, done: 3 } })).toBe('2 of 5 did not work: in use')
    expect(aside({ id: '', at: 0, do: 'POST /api/playlists', with: { name: 'Rain', on: true } })).toBe('Rain')
  })
  it('finds actions by their words', () => {
    expect(actionsSaying('renamed')).toEqual(['POST /api/files/rename'])
    expect(actionsSaying('no longer a fav')).toEqual(['PUT /api/favorite'])
    expect(actionsSaying('zzz')).toEqual([])
  })
  it('groups by day', () => {
    const at = (d: number, h: number) => ({ id: '', do: 'play', at: new Date(2026, 0, d, h).getTime() })
    expect(byDay([at(2, 9), at(2, 1), at(1, 23)]).map((d) => d.entries.length)).toEqual([2, 1])
  })
})
