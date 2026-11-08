import { describe, it, expect } from 'vitest'
import { detailColumns } from './columns'

describe('detailColumns', () => {
  it('folder views sort by name, type, size, date modified, resolution and duration', () => {
    const c = detailColumns(false)
    expect(c.map((x) => x.label)).toEqual(['Name', 'Type', 'Size', 'Date modified', 'Resolution', 'Duration'])
    expect(c.map((x) => x.by)).toEqual(['name', 'kind', 'size', 'mtime', 'resolution', 'duration'])
  })
  it('library views add a sortable Date added and a Location column', () => {
    const c = detailColumns(true)
    expect(c.map((x) => x.label).slice(6)).toEqual(['Date added', 'Location'])
    expect(c.find((x) => x.label === 'Date added')?.by).toBe('added')
    expect(c.find((x) => x.label === 'Location')?.by).toBeUndefined()
  })
})
