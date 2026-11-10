<script lang="ts" module>
  import type { Entry } from '../lib/api'
  export type Cell = { entry: Entry; index: number; selected: boolean }
</script>

<script lang="ts">
  import { onMount, tick, untrack, type Snippet } from 'svelte'
  import { computeLayout, fitTile, visibleRange, indicesInRect, type Layout } from '../lib/virtual'
  import { click, clear, selectAll, moveFocus, rubberBand, type Sel } from '../lib/selection'

  // Generic virtual scroller with Explorer selection. Grid mode: wrapped tiles;
  // rows mode (Details): one column of fixed-height rows.
  let {
    items, sel = $bindable(), dragging = $bindable(false), tileSize = 160, rowsMode = false, rowH = 28, headerH = 0, minWidth = 0,
    label, cell, header, onOpen, onContext, tile,
  }: {
    items: Entry[]
    sel: Sel
    dragging?: boolean
    tileSize?: number
    rowsMode?: boolean
    rowH?: number
    headerH?: number
    minWidth?: number
    label: string
    cell?: Snippet<[Cell]>
    header?: Snippet
    onOpen: (e: Entry, forceFolder: boolean) => void
    onContext: (x: number, y: number, e: Entry) => void
    tile?: Snippet<[Entry, number, boolean]>
  } = $props()

  const PAD = 8
  let box: HTMLDivElement
  let width = $state(800)
  let viewH = $state(600)
  let scrollTop = $state(0)

  const pad = $derived(rowsMode ? 0 : PAD)
  const innerW = $derived(Math.max(width, minWidth) - 2 * pad)
  const layout: Layout = $derived(
    rowsMode
      ? { cols: 1, tile: innerW, gap: 0, rowH, rows: items.length, totalH: items.length * rowH, count: items.length }
      : computeLayout(items.length, innerW, fitTile(innerW, tileSize)),
  )
  const range = $derived(visibleRange(layout, scrollTop, viewH))
  const visible = $derived(items.slice(range[0], range[1]))

  function pos(i: number) {
    const r = Math.floor(i / layout.cols), c = i % layout.cols
    return {
      left: pad + c * (layout.tile + layout.gap), top: r * layout.rowH,
      w: rowsMode ? innerW : layout.tile, h: layout.rowH - layout.gap,
    }
  }

  onMount(() => {
    const measure = () => { width = box.clientWidth; viewH = box.clientHeight }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(box)
    return () => ro.disconnect()
  })

  // Keep the scroll position valid when the content shrinks (view switch, reload).
  $effect(() => {
    const max = Math.max(0, layout.totalH + headerH - viewH)
    if (box && untrack(() => box.scrollTop) > max) box.scrollTop = max
  })

  function local(e: { clientX: number; clientY: number }) {
    const r = box.getBoundingClientRect()
    // Clamped to the content area so a drag outside the box can't grow the scroll extents.
    const x = e.clientX - r.left + box.scrollLeft
    const y = e.clientY - r.top + box.scrollTop - headerH
    return {
      x: Math.max(0, Math.min(Math.max(width, minWidth), x)),
      y: Math.max(0, Math.min(layout.totalH, y)),
    }
  }

  export function getScroll(): number {
    return box?.scrollTop ?? 0
  }
  export function setScroll(y: number) {
    if (!box) return
    box.scrollTop = y
    scrollTop = box.scrollTop
  }

  export function reveal(i: number) {
    const top = Math.floor(i / layout.cols) * layout.rowH
    const bottom = top + layout.rowH
    if (top < box.scrollTop) box.scrollTop = top
    else if (bottom + headerH > box.scrollTop + box.clientHeight) box.scrollTop = bottom + headerH - box.clientHeight
  }

  function cellOf(t: EventTarget | null): number | null {
    const el = (t as HTMLElement | null)?.closest?.('[data-i]') as HTMLElement | null
    return el ? Number(el.dataset.i) : null
  }

  let band = $state<{ x: number; y: number; w: number; h: number } | null>(null)
  $effect(() => { dragging = band !== null })

  function onPointerDown(e: PointerEvent) {
    if (e.button !== 0) return
    const r = box.getBoundingClientRect()
    // Ignore presses on the scrollbars and the sticky header.
    if (e.clientX - r.left >= box.clientWidth || e.clientY - r.top >= box.clientHeight) return
    if ((e.target as HTMLElement).closest('[data-header]')) return
    box.focus({ preventScroll: true })
    const mods = { ctrl: e.ctrlKey || e.metaKey, shift: e.shiftKey }
    const i = cellOf(e.target)
    if (i !== null) {
      sel = click(sel, i, mods)
      return
    }
    // Empty space: rubber band.
    const start = local(e)
    const base = mods.ctrl ? sel : clear()
    if (!mods.ctrl) sel = clear()
    let lastEv = e
    const update = () => {
      const p = local(lastEv)
      if (Math.hypot(p.x - start.x, p.y - start.y) < 4 && !band) return
      const rect = { x: Math.min(start.x, p.x), y: Math.min(start.y, p.y), w: Math.abs(p.x - start.x), h: Math.abs(p.y - start.y) }
      band = rect
      sel = rubberBand(base, indicesInRect(layout, { ...rect, x: rect.x - pad }), mods.ctrl)
    }
    const move = (ev: PointerEvent) => {
      lastEv = ev
      update()
      const br = box.getBoundingClientRect()
      if (ev.clientY < br.top + headerH + 24) box.scrollTop -= 20
      else if (ev.clientY > br.bottom - 24) box.scrollTop += 20
    }
    const done = () => {
      box.removeEventListener('pointermove', move)
      box.removeEventListener('pointerup', done)
      box.removeEventListener('pointercancel', done)
      band = null
    }
    box.setPointerCapture(e.pointerId)
    box.addEventListener('pointermove', move)
    box.addEventListener('pointerup', done)
    box.addEventListener('pointercancel', done)
  }

  function onDblClick(e: MouseEvent) {
    const i = cellOf(e.target)
    if (i !== null && items[i]) onOpen(items[i], e.ctrlKey)
  }

  function onContextMenu(e: MouseEvent) {
    e.preventDefault()
    const i = cellOf(e.target)
    if (i === null || !items[i]) return
    if (!sel.selected.has(i)) sel = click(clear(), i, { ctrl: false, shift: false })
    else sel = { ...sel, focus: i }
    onContext(e.clientX, e.clientY, items[i])
  }

  const NAV = new Set(['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'])
  function onKeyDown(e: KeyboardEvent) {
    const t = e.target as HTMLElement
    if (t.closest('[data-header]')) return
    if (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable) return
    if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      e.preventDefault()
      const i = sel.focus
      if (i === null || !items[i]) return
      if (!sel.selected.has(i)) sel = click(clear(), i, { ctrl: false, shift: false })
      reveal(i)
      const r = box.getBoundingClientRect(), p = pos(i)
      onContext(r.left + p.left - box.scrollLeft + 16, r.top + headerH + p.top - box.scrollTop + 16, items[i])
    } else if (NAV.has(e.key) && !e.altKey) {
      if (rowsMode && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) return
      e.preventDefault()
      sel = moveFocus(sel, e.key as 'Home', layout.cols, items.length, e.shiftKey)
      if (sel.focus !== null) reveal(sel.focus)
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a') {
      e.preventDefault()
      sel = selectAll(sel, items.length)
    } else if (e.key === 'Escape') {
      sel = clear()
    } else if (e.key === 'Enter' && sel.focus !== null && items[sel.focus]) {
      e.preventDefault()
      onOpen(items[sel.focus], e.ctrlKey)
    }
  }
  export async function focusBox() { await tick(); box?.focus({ preventScroll: true }) }
</script>

<div class="box" bind:this={box} role="listbox" tabindex="0" aria-label={label} aria-multiselectable="true"
  onscroll={() => (scrollTop = box.scrollTop)} onpointerdown={onPointerDown} ondblclick={onDblClick}
  oncontextmenu={onContextMenu} onkeydown={onKeyDown}>
  {#if header}<div class="hdr" data-header style="height:{headerH}px; min-width:{minWidth}px">{@render header()}</div>{/if}
  <div class="content" style="height:{layout.totalH}px; min-width:{minWidth}px">
    {#each visible as e, k (e.path)}
      {@const i = range[0] + k}
      {@const p = pos(i)}
      {@const selected = sel.selected.has(i)}
      <div class="cell" class:selected class:focused={sel.focus === i} role="option" aria-selected={selected}
        aria-disabled={e.offline ? 'true' : undefined} data-i={i} style="left:{p.left}px; top:{p.top}px; width:{p.w}px; height:{p.h}px">
        {#if cell}{@render cell({ entry: e, index: i, selected })}{:else if tile}{@render tile(e, layout.tile, selected)}{/if}
      </div>
    {/each}
    {#if band}<div class="band" style="left:{band.x}px; top:{band.y}px; width:{band.w}px; height:{band.h}px"></div>{/if}
  </div>
</div>

<style>
  .box { flex: 1; min-height: 0; overflow: auto; position: relative; outline: none; user-select: none; }
  .box:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
  .hdr { position: sticky; top: 0; z-index: 2; background: var(--surface-2); border-bottom: 1px solid var(--border); }
  .content { position: relative; overflow: hidden; }
  .cell { position: absolute; border-radius: var(--radius); overflow: hidden; }
  .cell:hover { background: var(--hover); }
  .cell.selected { background: var(--selected); }
  .box:focus-visible .cell.focused { outline: 1px dotted var(--accent); outline-offset: -1px; }
  .band { position: absolute; z-index: 1; pointer-events: none; border: 1px solid var(--accent); background: var(--selected); }
</style>
