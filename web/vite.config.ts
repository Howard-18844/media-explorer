import { defineConfig } from 'vitest/config'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { readdirSync, readFileSync, writeFileSync } from 'node:fs'

// emptyOutDir wipes dist/.keep (needed so the Go embed compiles before a
// build), so put it back after every build.
const keepFile = {
  name: 'keep-dist-keep',
  apply: 'build' as const,
  closeBundle() {
    writeFileSync('dist/.keep', '')
  },
}

// pdf.js fetches character maps, fonts and image decoders while it runs (PdfPages.svelte): they are
// served by our own server, under a path with the version so that they may be cached for good.
const pdfjsDir = new URL('./node_modules/pdfjs-dist/', import.meta.url)
const pdfjsPath = `assets/pdfjs-${JSON.parse(readFileSync(new URL('package.json', pdfjsDir), 'utf8')).version}/`
const pdfjsKinds = ['cmaps', 'standard_fonts', 'wasm', 'iccs']
const pdfjsFiles = {
  name: 'pdfjs-files',
  generateBundle(this: { emitFile: (f: { type: 'asset'; fileName: string; source: Uint8Array }) => string }) {
    for (const kind of pdfjsKinds) {
      for (const name of readdirSync(new URL(kind + '/', pdfjsDir))) {
        if (name.includes('quickjs') || name.includes('QUICKJS')) continue // scripts in forms are not run
        this.emitFile({ type: 'asset', fileName: `${pdfjsPath}${kind}/${name}`, source: readFileSync(new URL(`${kind}/${name}`, pdfjsDir)) })
      }
    }
  },
  configureServer(server: import('vite').ViteDevServer) {
    server.middlewares.use('/' + pdfjsPath, (req, res, next) => {
      const [, kind, name] = /^\/(\w+)\/([\w-][\w.-]*)$/.exec(req.url ?? '') ?? []
      if (!pdfjsKinds.includes(kind)) return next()
      try {
        const body = readFileSync(new URL(`${kind}/${name}`, pdfjsDir))
        res.setHeader('Content-Type', name.endsWith('.js') ? 'text/javascript' : name.endsWith('.wasm') ? 'application/wasm' : 'application/octet-stream')
        res.end(body)
      } catch { next() }
    })
  },
}

export default defineConfig({
  plugins: [svelte(), keepFile, pdfjsFiles],
  build: { outDir: 'dist', emptyOutDir: true },
  server: { proxy: { '/api': 'http://localhost:8750' } },
  test: { environment: 'jsdom', include: ['src/**/*.test.ts'] },
})
