<script lang="ts">
  // A PDF drawn by pdf.js, for where the browser has no viewer of its own: pages stacked and fitted
  // to the width, only those near the screen drawn. pdf.js is fetched when the first PDF opens.
  import { onMount, tick, type Snippet } from 'svelte'
  import type { PDFDocumentLoadingTask, PDFDocumentProxy, PDFPageProxy, RenderTask } from 'pdfjs-dist'
  import { t } from '../lib/i18n.svelte'
  import { anchorAt, canvasScale, clampZoom, current, GAP, layout, MAX_ZOOM, wanted, yOf } from '../lib/pdfPages'
  import Icon from './Icon.svelte'

  // start: the page to begin at. onRetry: open it all again, at that page. pdf.js does not ask a
  // second time for a part that did not arrive, so only a fresh start helps after that.
  let { url, start = 1, actions, onRetry }: { url: string; start?: number; actions: Snippet; onRetry: (page: number) => void } = $props()

  let scroller: HTMLDivElement
  let sheet: HTMLDivElement
  let status = $state<'loading' | 'ready' | 'password' | 'broken' | 'failed'>('loading')
  let viewW = $state(0), viewH = $state(0)
  let zoom = $state(1)
  let stuck = $state(false) // a page could not be drawn
  let ratios = $state.raw<number[]>([])
  let now = $state(1)
  const place = $derived(layout(ratios, Math.max(0, viewW - GAP * 2) * zoom))

  // Not state: pdf.js's own objects must not be wrapped.
  let task: PDFDocumentLoadingTask | undefined
  let doc: PDFDocumentProxy | undefined
  let dead = false
  let busy = false
  let drawing: { index: number; task: RenderTask } | undefined
  type Drawn = { canvas: HTMLCanvasElement; width: number; page: PDFPageProxy }
  const drawn = new Map<number, Drawn>()
  const bad = new Set<number>()
  const SLOW = 45_000 // ms for one page, over a phone's line too
  function inTime<T>(p: Promise<T>): Promise<T> {
    let timer: ReturnType<typeof setTimeout>
    return Promise.race([p, new Promise<never>((_, no) => { timer = setTimeout(() => no(new Error('timeout')), SLOW) })]).finally(() => clearTimeout(timer))
  }
  const boxes: HTMLElement[] = []

  function box(node: HTMLElement, i: number) {
    boxes[i] = node
    const d = drawn.get(i)
    if (d) node.append(d.canvas)
  }

  async function open() {
    try {
      const [pdfjs, worker] = await Promise.all([import('pdfjs-dist/legacy/build/pdf.mjs'), import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url')])
      if (dead) return
      pdfjs.GlobalWorkerOptions.workerSrc = worker.default
      // Served by our own server (vite.config.ts puts them there): nothing comes from elsewhere.
      const files = `${location.origin}/assets/pdfjs-${pdfjs.version}/`
      task = pdfjs.getDocument({
        url,
        cMapUrl: files + 'cmaps/',
        standardFontDataUrl: files + 'standard_fonts/',
        wasmUrl: files + 'wasm/',
        iccUrl: files + 'iccs/',
        disableStream: true, // only the parts that are looked at are fetched
        disableAutoFetch: true,
        canvasMaxAreaInBytes: 32 << 20,
      })
      const loaded = await task.promise
      const first = await loaded.getPage(1)
      if (dead) return
      doc = loaded
      const v = first.getViewport({ scale: 1 })
      ratios = Array(loaded.numPages).fill(v.height / v.width) // each is corrected when it is drawn
      status = 'ready'
      await tick()
      if (start > 1) scroller.scrollTop = place.tops[Math.min(start, loaded.numPages) - 1]
      update()
    } catch (e) {
      if (dead) return
      const name = (e as Error)?.name
      status = name === 'PasswordException' ? 'password' : name === 'InvalidPDFException' ? 'broken' : 'failed'
    }
  }

  function release(i: number) {
    const d = drawn.get(i)
    if (!d) return
    d.canvas.width = d.canvas.height = 0
    d.canvas.remove()
    d.page.cleanup()
    drawn.delete(i)
  }

  function update() {
    if (!doc || dead) return
    const top = scroller.scrollTop
    now = current(place, top, viewH) + 1
    const want = wanted(place, top, viewH)
    for (const i of [...drawn.keys()]) if (!want.includes(i)) release(i)
    if (drawing && !want.includes(drawing.index)) drawing.task.cancel()
    void draw()
  }

  // draw makes one canvas at a time, the most needed first.
  async function draw() {
    if (busy) return
    busy = true
    try {
      while (doc && !dead) {
        const width = Math.round(place.width)
        const i = wanted(place, scroller.scrollTop, viewH).find((n) => !bad.has(n) && drawn.get(n)?.width !== width)
        if (i === undefined || width <= 0) break
        let page: PDFPageProxy | undefined
        try {
          page = await inTime(doc.getPage(i + 1))
          if (dead) break
          const one = page.getViewport({ scale: 1 })
          const ratio = one.height / one.width
          if (Math.abs(ratio - ratios[i]) > 0.001) await correct(i, ratio)
          const k = canvasScale(width, width * ratio, devicePixelRatio)
          const viewport = page.getViewport({ scale: (width * k) / one.width })
          // A new canvas each time: the old picture stays, stretched, until this one is whole.
          const canvas = document.createElement('canvas')
          canvas.width = Math.floor(viewport.width)
          canvas.height = Math.floor(viewport.height)
          drawing = { index: i, task: page.render({ canvas, viewport }) }
          await inTime(drawing.task.promise)
          if (dead) break
          const old = drawn.get(i)?.canvas
          drawn.set(i, { canvas, width, page })
          boxes[i]?.replaceChildren(canvas)
          if (old) old.width = old.height = 0
          if (!wanted(place, scroller.scrollTop, viewH).includes(i)) release(i)
        } catch (e) {
          drawing?.task.cancel()
          if (!drawn.has(i)) page?.cleanup() // its pictures would stay in memory
          if (dead || (e as Error)?.name === 'RenderingCancelledException') continue
          bad.add(i)
          stuck = true
        } finally {
          drawing = undefined
        }
      }
    } finally {
      busy = false
    }
  }

  // keeping changes the size of pages without moving what is at (x, y) of the screen.
  async function keeping(change: () => void, x = 0, y = 0) {
    if (!ratios.length) return change()
    const a = anchorAt(place, scroller.scrollTop + y)
    const left = scroller.scrollLeft + x, was = place.width
    change()
    const to = was ? (left * place.width) / was - x : 0
    await tick()
    if (dead) return
    scroller.scrollTop = yOf(place, a) - y
    scroller.scrollLeft = to
  }

  // correct gives page i its own shape. A page that begins above the screen grows upwards: what
  // follows it stays where it is.
  async function correct(i: number, ratio: number) {
    const top = scroller.scrollTop, was = place.heights[i], above = place.tops[i] < top
    ratios = ratios.map((r, n) => (n === i ? ratio : r))
    await tick()
    if (!dead && above) scroller.scrollTop = top + place.heights[i] - was
  }

  async function zoomTo(z: number, x = viewW / 2, y = viewH / 2) {
    await keeping(() => { zoom = clampZoom(z) }, x, y)
    update()
  }
  const toggle = (x: number, y: number) => zoomTo(zoom > 1.01 ? 1 : 2.5, x, y)
  function local(x: number, y: number) {
    const r = scroller.getBoundingClientRect()
    return { x: x - r.left, y: y - r.top }
  }

  // Pinch and double tap. While pinching the pages are only stretched; they are drawn anew after.
  function touches(node: HTMLElement) {
    let pinch: { from: number; by: number; x: number; y: number } | undefined
    let start: { x: number; y: number; at: number } | undefined
    let tap: { x: number; y: number; at: number } | undefined
    const apart = (e: TouchEvent) => Math.hypot(e.touches[0].clientX - e.touches[1].clientX, e.touches[0].clientY - e.touches[1].clientY)
    function down(e: TouchEvent) {
      if (e.touches.length === 1) start = { x: e.touches[0].clientX, y: e.touches[0].clientY, at: e.timeStamp }
      else start = tap = undefined
      if (e.touches.length !== 2) return
      const [a, b] = [e.touches[0], e.touches[1]]
      pinch = { from: apart(e), by: 1, ...local((a.clientX + b.clientX) / 2, (a.clientY + b.clientY) / 2) }
      sheet.style.transformOrigin = `${node.scrollLeft + pinch.x}px ${node.scrollTop + pinch.y}px`
    }
    function move(e: TouchEvent) {
      if (!pinch || e.touches.length < 2) return
      e.preventDefault()
      pinch.by = clampZoom(zoom * (apart(e) / (pinch.from || 1))) / zoom
      sheet.style.transform = `scale(${pinch.by})`
    }
    function up(e: TouchEvent) {
      if (pinch) {
        if (e.touches.length >= 2) return
        const p = pinch
        pinch = undefined
        sheet.style.transform = ''
        void zoomTo(zoom * p.by, p.x, p.y)
        return
      }
      const s = start, c = e.changedTouches[0]
      start = undefined
      if (e.type !== 'touchend' || !s || e.timeStamp - s.at > 300 || Math.hypot(c.clientX - s.x, c.clientY - s.y) > 10) return
      if (tap && e.timeStamp - tap.at < 350 && Math.hypot(c.clientX - tap.x, c.clientY - tap.y) < 40) {
        e.preventDefault() // no double click of the mouse's kind after this one
        tap = undefined
        const p = local(c.clientX, c.clientY)
        void toggle(p.x, p.y)
      } else tap = { x: c.clientX, y: c.clientY, at: e.timeStamp }
    }
    node.addEventListener('touchstart', down, { passive: true })
    node.addEventListener('touchmove', move, { passive: false })
    node.addEventListener('touchend', up, { passive: false })
    node.addEventListener('touchcancel', up)
  }
  function double(e: MouseEvent) {
    const p = local(e.clientX, e.clientY)
    void toggle(p.x, p.y)
  }

  onMount(() => {
    const watch = new ResizeObserver(() => {
      const w = scroller.clientWidth, h = scroller.clientHeight
      void keeping(() => { viewW = w; viewH = h }).then(update)
    })
    watch.observe(scroller)
    void open()
    return () => {
      dead = true
      watch.disconnect()
      drawing?.task.cancel()
      for (const i of [...drawn.keys()]) release(i)
      void task?.destroy() // ends its worker too
    }
  })
</script>

<div class="pdf">
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_static_element_interactions -->
  <div class="scroll" class:fits={zoom === 1} bind:this={scroller} use:touches onscroll={update} ondblclick={double} tabindex="0" aria-busy={status === 'loading'}>
    {#if status === 'loading'}
      <p class="none" role="status">{t('Loading…')}</p>
    {:else if status !== 'ready'}
      <div class="none" role="alert">
        <p>{status === 'password' ? t('This PDF is protected with a password.') : status === 'broken' ? t('This PDF file is damaged.') : t('Could not open this file. Try again, or download it.')}</p>
        {#if status === 'failed'}<button class="btn" onclick={() => onRetry(start)}>{t('Try again')}</button>{/if}
        {@render actions()}
      </div>
    {/if}
    <div class="sheet" bind:this={sheet} style:height="{status === 'ready' ? place.total : 0}px" style:width="{status === 'ready' ? place.width + GAP * 2 : 0}px">
      {#if status === 'ready'}
        {#each place.tops as top, i (i)}
          <div class="page" use:box={i} data-page={i + 1} style:top="{top}px" style:left="{GAP}px" style:width="{place.width}px" style:height="{place.heights[i]}px"></div>
        {/each}
      {/if}
    </div>
  </div>
  {#if stuck}
    <div class="stuck" role="alert"><span>{t('Some pages could not be loaded.')}</span><button class="btn" onclick={() => onRetry(now)}>{t('Try again')}</button></div>
  {/if}
  {#if status === 'ready'}
    <div class="bar">
      <button class="iconbtn" aria-label={t('Zoom out')} title={t('Zoom out')} disabled={zoom <= 1} onclick={() => zoomTo(zoom / 1.5)}><Icon name="minus" /></button>
      <span class="num">{now} / {ratios.length}</span>
      <button class="iconbtn" aria-label={t('Zoom in')} title={t('Zoom in')} disabled={zoom >= MAX_ZOOM} onclick={() => zoomTo(zoom * 1.5)}><Icon name="plus" /></button>
    </div>
  {/if}
</div>

<style>
  .pdf { flex: 1; min-height: 0; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; overflow: auto; background: var(--bg); touch-action: pan-x pan-y; overscroll-behavior: contain; scrollbar-gutter: stable; overflow-anchor: none; }
  .scroll.fits { overflow-x: hidden; } /* it fits; a rounded width must not bring a scrollbar */
  .scroll::-webkit-scrollbar-corner { background: transparent; }
  .sheet { position: relative; }
  .page { position: absolute; overflow: hidden; background: var(--surface-3); box-shadow: var(--shadow-sm); display: grid; place-content: center; text-align: center; color: var(--muted); }
  .page :global(canvas) { display: block; width: 100%; height: 100%; }
  .bar { flex: none; display: flex; justify-content: center; align-items: center; gap: 12px; padding: 4px 12px; border-top: 1px solid var(--border); }
  .stuck { flex: none; display: flex; flex-wrap: wrap; justify-content: center; align-items: center; gap: 4px 12px; padding: 6px 12px; border-top: 1px solid var(--border); font-size: 13px; }
  .btn { min-height: 40px; }
  .iconbtn { width: 40px; height: 40px; }
  .num { min-width: 7ch; text-align: center; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .none { display: flex; flex-direction: column; align-items: center; gap: 10px; margin: 0; padding: 48px 20px; text-align: center; color: var(--muted); }
  .none p { margin: 0 0 8px; }
</style>
