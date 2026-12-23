import { describe, expect, it } from 'vitest'
import { split } from './docs.svelte'

describe('split', () => {
  it('finds without regard to case', () => expect(split('aBab', 'ab')).toEqual(['', 'aB', '', 'ab', '']))
  it('leaves text alone without a search', () => expect(split('abc', '')).toEqual(['abc']))
  it('stops at the most matches asked for', () => expect(split('aaaa', 'a', 2)).toEqual(['', 'a', '', 'a', 'aa']))
})
