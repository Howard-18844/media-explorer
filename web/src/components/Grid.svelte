<script lang="ts" module>
  import type { Entry } from '../lib/api'
  export type Cell = { entry: Entry; index: number; selected: boolean }
</script>

<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { onMount, tick, untrack, type Snippet } from 'svelte'
  import { computeLayout, fillTile, fitTile, NARROW, visibleRange, indicesInRect, type Layout } from '../lib/virtual'
  import { click, clear, selectAll, moveFocus, rubberBand, type Sel } from '../lib/selection'
  import { clicks, firstClick } from '../lib/clicks.svelte'
  import Icon from './Icon.svelte'

  // Generic virtual scroller with Explorer selection. Grid mode: wrapped tiles;
  // rows mode (Details): one column of fixed-height rows.
  let {
    items, sel = $bindable(), dragging = $bindable(false), tileSize = 160, labelH = 44, rowsMode = false, rowH = 28, headerH = 0, minWidth = 0, picking = false, tail = 0,
    label, cell, header, onOpen, onContext, tile,
  }: {
    items: Entry[]
    sel: Sel
    dragging?: boolean
    tileSize?: number
    labelH?: number // room for the words under a tile
    rowsMode?: boolean
    rowH?: number
    headerH?: number
    minWidth?: number
    picking?: boolean // each press adds or takes away, as with Ctrl held
    tail?: number // empty room after the last row
    label: string
    cell?: Snippet<[Cell]>
    header?: Snippet
    onOpen: (e: Entry, forceFolder: boolean) => void
    onContext: (x: number, y: number, e: Entry) => void
    tile?: Snippet<[Entry, number, boolean]>
  } = $props()

  const ROOMY = 16 // the space between tiles where there is room for it
  let box: HTMLDivElement
  let width = $state(800)
  let viewH = $state(600)
  let scrollTop = $state(0)

  const pad = $derived(rowsMode ? 0 : width < 640 ? 8 : ROOMY)
  const innerW = $derived(Math.max(width, minWidth) - 2 * pad)
  const layout: Layout = $derived(
    rowsMode
      ? { cols: 1, tile: innerW, gap: 0, rowH, rows: items.length, totalH: items.length * rowH, count: items.length }
      : innerW < NARROW
        ? computeLayout(items.length, innerW, fitTile(innerW, tileSize), 8, labelH)
        : computeLayout(items.length, innerW + ROOMY, fillTile(innerW, tileSize, ROOMY), ROOMY, labelH),
  )
  // The page comes first with what is in sight; the rows around it, for scrolling, a moment later.
  let ready = $state(false)
  const range = $derived(visibleRange(layout, scrollTop, viewH, !ready ? 0 : rowsMode ? 12 : 3))
  // As numbers: scrolling within a row then changes nothing, and the tiles are left alone.
  const start = $derived(range[0])
  const end = $derived(range[1])
  const visible = $derived(items.slice(start, end))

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
    const t = setTimeout(() => (ready = true), 350)
    return () => { ro.disconnect(); clearTimeout(t) }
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
    if (!box) return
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

  let pressedBy = '' // the kind of pointer of the last press
  function onPointerDown(e: PointerEvent) {
    pressedBy = e.pointerType
    if (e.button !== 0) return
    const r = box.getBoundingClientRect()
    // Ignore presses on the scrollbars and the sticky header.
    if (e.clientX - r.left >= box.clientWidth || e.clientY - r.top >= box.clientHeight) return
    if ((e.target as HTMLElement).closest('[data-header]')) return
    box.focus({ preventScroll: true })
    const check = !!(e.target as HTMLElement).closest('.check')
    const mods = { ctrl: e.ctrlKey || e.metaKey || picking || check, shift: e.shiftKey }
    const i = cellOf(e.target)
    if (i !== null && opensAtOnce(e)) return // the click after this opens it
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

  // With "open with one click", a plain press of the mouse on an entry only opens it.
  const opensAtOnce = (e: MouseEvent) =>
    clicks.single && !picking && pressedBy === 'mouse' && !e.ctrlKey && !e.metaKey && !e.shiftKey && !(e.target as HTMLElement).closest('button')
  function onClick(e: MouseEvent) {
    const i = cellOf(e.target)
    if (i !== null && items[i] && opensAtOnce(e) && firstClick(e)) onOpen(items[i], false)
  }
  function onDblClick(e: MouseEvent) {
    if (picking || opensAtOnce(e) || (e.target as HTMLElement).closest('.check')) return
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

<div class="box" class:single={clicks.single} class:picking class:some={sel.selected.size > 0} bind:this={box} role="listbox" tabindex="0" aria-label={label} aria-multiselectable="true"
  onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)} onpointerdown={onPointerDown} onclick={onClick} ondblclick={onDblClick}
  oncontextmenu={onContextMenu} onkeydown={onKeyDown}>
  {#if header}<div class="hdr" data-header style="height:{headerH}px; min-width:{minWidth}px">{@render header()}</div>{/if}
  <div class="content" style="height:{layout.totalH}px; margin-bottom:{tail}px; min-width:{minWidth}px">
    {#each visible as e, k (e.path)}
      {@const i = start + k}
      {@const p = pos(i)}
      {@const selected = sel.selected.has(i)}
      <div class="cell" class:rows={rowsMode} class:selected class:focused={sel.focus === i} role="option" aria-selected={selected}
        aria-disabled={e.offline ? 'true' : undefined} data-i={i} style="left:{p.left}px; top:{p.top}px; width:{p.w}px; height:{p.h}px">
        {#if cell}{@render cell({ entry: e, index: i, selected })}{:else if tile}{@render tile(e, layout.tile, selected)}{/if}
        {#if clicks.single || picking}<button class="check" tabindex="-1" aria-label={selected ? tx('Take ') + e.name + tx(' out of the selection') : tx('Select ') + e.name}><span><Icon name="check" size={13} /></span></button>{/if}
      </div>
    {/each}
    {#if band}<div class="band" style="left:{band.x}px; top:{band.y}px; width:{band.w}px; height:{band.h}px"></div>{/if}
  </div>
</div>

<style>
  .box { flex: 1; min-height: 0; overflow: auto; position: relative; outline: none; user-select: none; }
  /* Once a tile has the focus, the tile shows it. */
  .box:focus-visible:not(:has(.focused)) { outline: 1px solid var(--faint); outline-offset: -1px; border-radius: var(--radius-sm); }
  .hdr { position: sticky; top: 0; z-index: 2; background: var(--surface-2); border-bottom: 1px solid var(--border); }
  @media (max-width: 767px) { .hdr { background: var(--bg); } }
  .content { position: relative; overflow: hidden; }
  .cell { position: absolute; border-radius: var(--radius); }
  .cell.rows:hover { background: var(--hover); }
  .cell.selected, .cell.rows.selected { background: var(--accent-soft); }
  .cell.selected:not(.rows)::after { content: ''; position: absolute; inset: 0; z-index: 1; border-radius: inherit; box-shadow: inset 0 0 0 2px var(--accent); pointer-events: none; }
  .cell.rows { border-radius: var(--radius-sm); overflow: hidden; }
  .box:focus-visible .cell.focused { outline: 2px solid var(--accent-strong); outline-offset: -2px; }
  /* The circle that selects, where a click opens. */
  .check { position: absolute; z-index: 2; top: 0; left: 0; display: none; place-items: center; width: 40px; height: 40px; padding: 0; border: 0; background: transparent; }
  .check span { display: grid; place-items: center; width: 22px; height: 22px; border-radius: 50%; background: rgba(0, 0, 0, 0.55); box-shadow: inset 0 0 0 1.5px rgba(255, 255, 255, 0.85); color: transparent; }
  .check:hover span { background: rgba(0, 0, 0, 0.75); color: rgba(255, 255, 255, 0.85); }
  .cell.selected .check span { background: var(--accent); box-shadow: none; color: var(--accent-fg); }
  .rows .check { top: 50%; left: 16px; translate: 0 -50%; }
  .picking .check, .some .check { display: grid; }
  @media (hover: hover) { .single .cell:hover .check { display: grid; } }
  .single .cell { cursor: pointer; }
  .band { position: absolute; z-index: 1; pointer-events: none; border: 1px solid var(--accent); background: var(--accent-soft); border-radius: 4px; }
</style>
