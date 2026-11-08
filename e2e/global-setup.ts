import { mkdirSync, writeFileSync } from 'node:fs'
import { randomBytes } from 'node:crypto'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const BASE = 'http://localhost:8750'

export default async function globalSetup() {
  const deadline = Date.now() + 30_000
  let ok = false
  while (Date.now() < deadline) {
    try {
      const r = await fetch(`${BASE}/api/health`)
      if (r.ok) { ok = true; break }
    } catch { /* not up yet */ }
    await new Promise((r) => setTimeout(r, 500))
  }
  if (!ok) throw new Error(`${BASE}/api/health did not become ready within 30s`)
  const dir = join(dirname(fileURLToPath(import.meta.url)), '.auth')
  mkdirSync(dir, { recursive: true })
  const creds = { username: 'e2e-admin', password: randomBytes(12).toString('hex') }
  writeFileSync(join(dir, 'creds.json'), JSON.stringify(creds))
}
