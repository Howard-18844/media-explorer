import { defineConfig } from 'vitest/config'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { writeFileSync } from 'node:fs'

// emptyOutDir wipes dist/.keep (needed so the Go embed compiles before a
// build), so put it back after every build.
const keepFile = {
  name: 'keep-dist-keep',
  apply: 'build' as const,
  closeBundle() {
    writeFileSync('dist/.keep', '')
  },
}

export default defineConfig({
  plugins: [svelte(), keepFile],
  build: { outDir: 'dist', emptyOutDir: true },
  server: { proxy: { '/api': 'http://localhost:8750' } },
  test: { environment: 'jsdom', include: ['src/**/*.test.ts'] },
})
