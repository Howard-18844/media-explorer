<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import { onMount, untrack } from 'svelte'
  import type { Entry } from '../lib/api'
  import { createViewer, imageSrc } from '../lib/viewer'
  import { setOverlay } from '../lib/overlay'
  import { sfw } from '../lib/sfw.svelte'
  import ViewerImage from './ViewerImage.svelte'

  let { images, startId, onClose }: { images: Entry[]; startId: number; onClose: () => void } = $props()

  let root: HTMLDivElement
  let stage: HTMLDivElement
  let snap = $state({ index: 0, zoom: 1, x: 0, y: 0, running: false })
  const v = createViewer(untrack(() => images), untrack(() => startId), sync)
  function sync() {
    snap = { index: v.index, zoom: v.zoom, x: v.panX, y: v.panY, running: v.slideshow.running }
  }
  sync()
  const cur = $derived(images[snap.index])
  const opener = document.activeElement as HTMLElement | null
  let preloaded: HTMLImageElement | undefined

  // Preload the next image.
  $effect(() => {
    if (images.length < 2) return
    preloaded = new Image()
    preloaded.src = imageSrc(images[(snap.index + 1) % images.length])
  })

  onMount(() => {
    setOverlay(true)
    root.focus()
    return () => {
      setOverlay(false)
      v.destroy()
      const grid = document.querySelector<HTMLElement>('[role=listbox]')
      if (opener && opener.isConnected && opener !== document.body) opener.focus({ preventScroll: true })
      else grid?.focus({ preventScroll: true })
    }
  })

  const refocus = () => root?.focus()
  function rel(clientX: number, clientY: number) {
    const r = stage.getBoundingClientRect()
    return { cx: clientX - (r.left + r.width / 2), cy: clientY - (r.top + r.height / 2) }
  }

  function onKey(e: KeyboardEvent) {
    if (e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === 'Escape') { e.preventDefault(); onClose() }
    else if (e.key === 'ArrowLeft') { e.preventDefault(); v.prev() }
    else if (e.key === 'ArrowRight') { e.preventDefault(); v.next() }
    else if (e.key === ' ') {
      if ((e.target as HTMLElement).closest('button')) return // let the focused button activate
      e.preventDefault(); v.slideshow.toggle()
    }
    else if (e.key === '0') { e.preventDefault(); v.reset() }
    else if (e.key === 'Tab') {
      const f = [...root.querySelectorAll<HTMLElement>('button')]
      if (!f.length) return
      const i = f.indexOf(document.activeElement as HTMLElement)
      const nx = e.shiftKey ? (i <= 0 ? f.length - 1 : i - 1) : (i === f.length - 1 ? 0 : i + 1)
      e.preventDefault()
      f[nx].focus()
    }
  }

  // Wheel must be non-passive to preventDefault page scroll.
  function wheelAction(node: HTMLElement) {
    const h = (e: WheelEvent) => {
      e.preventDefault()
      const d = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY
      const { cx, cy } = rel(e.clientX, e.clientY)
      v.zoomAt(Math.exp(-d * 0.0015), cx, cy)
    }
    node.addEventListener('wheel', h, { passive: false })
    return { destroy: () => node.removeEventListener('wheel', h) }
  }

  // Pointer: one pointer drags (pan), two pinch (zoom around midpoint).
  const ptrs = new Map<number, { x: number; y: number }>()
  let pinchDist = 0
  const dist = () => { const [a, b] = [...ptrs.values()]; return Math.hypot(a.x - b.x, a.y - b.y) }
  function down(e: PointerEvent) {
    if (e.button !== 0 && e.pointerType === 'mouse') return
    stage.setPointerCapture(e.pointerId)
    ptrs.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (ptrs.size === 2) pinchDist = dist()
  }
  function move(e: PointerEvent) {
    const p = ptrs.get(e.pointerId)
    if (!p) return
    const dx = e.clientX - p.x, dy = e.clientY - p.y
    p.x = e.clientX; p.y = e.clientY
    if (ptrs.size === 1) v.pan(dx, dy)
    else if (ptrs.size === 2) {
      const d = dist()
      if (pinchDist > 0 && d > 0) {
        const [a, b] = [...ptrs.values()]
        const { cx, cy } = rel((a.x + b.x) / 2, (a.y + b.y) / 2)
        v.zoomAt(d / pinchDist, cx, cy)
      }
      pinchDist = d
    }
  }
  function up(e: PointerEvent) {
    ptrs.delete(e.pointerId)
    pinchDist = ptrs.size === 2 ? dist() : 0
  }
  function dbl(e: MouseEvent) {
    if (v.zoom > 1) v.reset()
    else { const { cx, cy } = rel(e.clientX, e.clientY); v.zoomAt(2, cx, cy) }
  }
</script>

<div class="viewer" bind:this={root} role="dialog" aria-modal="true" aria-label={t('Image viewer')} tabindex="-1" onkeydown={onKey}>
  <header>
    <span class="title" title={sfw.beside(cur.path, cur.name)}>{sfw.name(cur.path, cur.name)}</span>
    <span class="count">{snap.index + 1} / {images.length}</span>
    <button class="vb" aria-label={t('Toggle slideshow')} aria-pressed={snap.running} onclick={() => { v.slideshow.toggle(); refocus() }}>
      <Icon name={snap.running ? 'pause' : 'play'} />
    </button>
    <button class="vb" aria-label={t('Close')} onclick={onClose}><Icon name="close" /></button>
  </header>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="stage" bind:this={stage} use:wheelAction onpointerdown={down} onpointermove={move} onpointerup={up}
    onpointercancel={up} ondblclick={dbl} class:zoomed={snap.zoom > 1}>
    <div class="xf" style="transform: translate({snap.x}px, {snap.y}px) scale({snap.zoom})">
      {#key cur.id}<ViewerImage entry={cur} />{/key}
    </div>
  </div>
  {#if images.length > 1}
    <button class="nav prev vb" aria-label={t('Previous image')} onclick={() => { v.prev(); refocus() }}><Icon name="left" size={24} /></button>
    <button class="nav next vb" aria-label={t('Next image')} onclick={() => { v.next(); refocus() }}><Icon name="chevron" size={24} /></button>
  {/if}
</div>

<style>
  .viewer { position: fixed; inset: 0; z-index: 100; background: rgba(0, 0, 0, 0.92); color: #eee; display: flex; flex-direction: column; outline: none; user-select: none; }
  header { position: absolute; top: 0; left: 0; right: 0; z-index: 2; display: flex; align-items: center; gap: 8px; padding: 8px 12px; background: linear-gradient(rgba(0, 0, 0, 0.6), transparent); }
  .title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .count { font-size: 12px; opacity: 0.8; }
  .vb { background: rgba(255, 255, 255, 0.12); color: #fff; border: 0; border-radius: 999px; min-width: 40px; height: 40px; display: grid; place-items: center; padding: 0; }
  .vb:hover { background: rgba(255, 255, 255, 0.25); }
  .vb[aria-pressed='true'] { background: var(--accent); color: var(--accent-fg); }
  .stage { position: absolute; inset: 0; overflow: hidden; touch-action: none; cursor: default; }
  .stage.zoomed { cursor: grab; }
  .stage.zoomed:active { cursor: grabbing; }
  .xf { position: absolute; inset: 0; transform-origin: center; will-change: transform; }
  .nav { position: absolute; top: 50%; transform: translateY(-50%); z-index: 2; width: 48px; height: 48px; }
  .prev { left: 12px; }
  .next { right: 12px; }
</style>
