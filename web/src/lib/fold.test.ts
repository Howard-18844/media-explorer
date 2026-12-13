import { describe, expect, it } from 'vitest'
import { fold, setForms } from './fold'

describe('fold', () => {
  it('makes every form of a character the same', () => {
    expect(fold('图')).not.toBe(fold('圖'))
    setForms('# comment 图圖\n图図圖\n书書\n')
    expect(fold('圖書')).toBe(fold('图书'))
    expect(fold('図書')).toBe(fold('图书'))
    expect(fold('ASMR 耳かき')).toBe('asmr 耳かき')
  })
})
