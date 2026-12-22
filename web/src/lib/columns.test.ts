import { describe, it, expect } from 'vitest'
import { detailColumns, gridColumns } from './columns'

const ids = (...a: Parameters<typeof detailColumns>) => detailColumns(...a).map((c) => c.id)

describe('detailColumns', () => {
  it('has every column where there is room', () => {
    expect(ids('folder')).toEqual(['name', 'kind', 'duration', 'size', 'mtime', 'resolution'])
    expect(ids('library').slice(6)).toEqual(['added', 'location'])
    expect(ids('below')).toContain('folder')
  })
  it('keeps name, type, date and length the longest', () => {
    expect(ids('folder', 700)).toEqual(['name', 'kind', 'duration', 'size', 'mtime'])
    expect(ids('below', 640)).toEqual(['name', 'kind', 'duration', 'mtime'])
    expect(ids('library', 100)).toEqual(['name'])
  })
  it('gives names the most room', () => {
    expect(gridColumns(detailColumns('below', 640))).toBe('minmax(0, 3fr) 88px 72px 128px')
  })
})
