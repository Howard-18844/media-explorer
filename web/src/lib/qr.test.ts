import { describe, expect, it } from 'vitest'
import { qrPath } from './qr'

const dark = (d: string) => new Set([...d.matchAll(/M(\d+) (\d+)/g)].map((m) => `${m[1]},${m[2]}`))

describe('qrPath', () => {
  const uri = 'otpauth://totp/Media%20Explorer:sam?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=Media%20Explorer&algorithm=SHA1&digits=6&period=30'
  const { size, d } = qrPath(uri)
  const on = dark(d)

  it('is a square of a QR size with a margin of 4', () => {
    expect((size - 8 - 17) % 4).toBe(0)
    for (const p of on) for (const v of p.split(',').map(Number)) expect(v >= 4 && v < size - 4).toBe(true)
  })
  it('has the three finder squares', () => {
    for (const [ox, oy] of [[4, 4], [size - 11, 4], [4, size - 11]]) {
      for (let i = 0; i < 7; i++) {
        for (const p of [`${ox + i},${oy}`, `${ox + i},${oy + 6}`, `${ox},${oy + i}`, `${ox + 6},${oy + i}`]) expect(on.has(p)).toBe(true)
      }
      expect(on.has(`${ox + 1},${oy + 1}`)).toBe(false)
      expect(on.has(`${ox + 3},${oy + 3}`)).toBe(true)
    }
  })
  it('holds the longest address a name can give', () => {
    expect(() => qrPath(uri.replace('sam', '%E4%B8%AD'.repeat(32)))).not.toThrow()
  })
})
