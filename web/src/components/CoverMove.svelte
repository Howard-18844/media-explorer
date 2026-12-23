<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { coverApi, pointed, shownPart, sized, stepped, withoutPosition, type CoverState, type Position } from '../lib/covers'
  import ThumbImg from './ThumbImg.svelte'

  // Which part of the cover and the backdrop shows where they are cut.
  let { path, now, onChanged }: { path: string; now: CoverState; onChanged: (s: CoverState) => void } = $props()

  type What = 'cover' | 'backdrop'
  let what = $state<What>('cover')
  const usual: Record<What, Position> = { cover: { x: 50, y: 50 }, backdrop: { x: 50, y: 20 } }
  // What the page has without anybody's choice; a cover shown from a folder above lies as it does there.
  const shownAt = (): Position => {
    const m = /[?&]pos=(\d+)-(\d+)/.exec(now.cover)
    return m ? { x: Number(m[1]), y: Number(m[2]) } : usual.cover
  }
  const saved = $derived<Record<What, Position>>({ cover: now.position ?? shownAt(), backdrop: now.backdropPosition ?? usual.backdrop })
  let moved = $state<Partial<Record<What, Position>>>({})
  const at = $derived<Record<What, Position>>({ cover: moved.cover ?? saved.cover, backdrop: moved.backdrop ?? saved.backdrop })
  const p = $derived(at[what])
  const pictures = $derived<Record<What, string>>({ cover: sized(withoutPosition(now.cover), 512), backdrop: now.backdrop ? sized(now.backdrop, 512) : '' })
  const css = (q: Position) => `${q.x}% ${q.y}%`

  let stage: HTMLDivElement | undefined = $state()
  let ratio = $state(0) // of the picture; 0: not there yet
  $effect(() => { void what; ratio = 0 })
  function measured() {
    const img = stage?.querySelector('img')
    if (img?.naturalWidth) ratio = img.naturalWidth / img.naturalHeight
  }
  // A card is square; the backdrop is as wide as the page and at most 720 px high.
  const page = $derived.by(() => { void what; return (document.querySelector('main')?.clientWidth || innerWidth) / Math.min(innerHeight * 0.78, 720) })
  const part = $derived(ratio ? shownPart(ratio, what === 'cover' ? 1 : page, p) : null)

  let dragging = $state(false)
  function put(e: PointerEvent) {
    if (stage) moved = { ...moved, [what]: pointed(stage.getBoundingClientRect(), e.clientX, e.clientY) }
  }
  function down(e: PointerEvent) {
    if (e.button !== 0) return
    stage?.setPointerCapture(e.pointerId)
    stage?.focus({ preventScroll: true })
    dragging = true
    put(e)
  }
  function key(e: KeyboardEvent) {
    const next = stepped(p, e.key, e.shiftKey)
    if (!next) return
    e.preventDefault()
    moved = { ...moved, [what]: next }
  }

  const same = (a: Position, b: Position) => a.x === b.x && a.y === b.y
  const dirty = $derived((['cover', 'backdrop'] as const).some((w) => moved[w] && !same(moved[w], saved[w])))
  const custom = $derived(!same(p, usual[what]))
  let saving = $state(false)
  let err = $state('')
  async function save() {
    saving = true
    err = ''
    try {
      let s: CoverState | undefined
      for (const w of ['cover', 'backdrop'] as const) {
        const m = moved[w]
        if (m && !same(m, saved[w])) s = await coverApi.place(path, w, same(m, usual[w]) && w === 'backdrop' ? null : m)
      }
      moved = {}
      if (s) onChanged(s)
    } catch (e) {
      err = (e as Error).message
    }
    saving = false
  }
</script>

{#if !now.cover}
  <div class="empty"><p>{t('There is no cover to move yet. Choose one first.')}</p></div>
{:else}
  <div class="scroll">
    <div class="top">
      <p class="hint" id="move-hint">{t('Drag the dot to what should always show')}<span class="keys">{t(', or use the arrow keys')}</span>.</p>
      {#if now.backdrop}
        <div class="seg" role="group" aria-label={t('Picture')}>
          <button aria-pressed={what === 'cover'} onclick={() => (what = 'cover')}>{t('Cover')}</button>
          <button aria-pressed={what === 'backdrop'} onclick={() => (what = 'backdrop')}>{t('Backdrop')}</button>
        </div>
      {/if}
    </div>
    <div class="work">
      <div class="room">
        {#key what}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <div class="stage" class:ready={ratio > 0} class:dragging bind:this={stage} role="slider" tabindex="0" aria-label={t('Part that shows')} aria-describedby="move-hint"
            aria-valuemin="0" aria-valuemax="100" aria-valuenow={p.x} aria-valuetext={t('{x}% from the left, {y}% from the top', { x: p.x, y: p.y })}
            onmousedown={(e) => e.preventDefault()} onpointerdown={down} onpointermove={(e) => { if (dragging) put(e) }} onpointerup={() => (dragging = false)} onpointercancel={() => (dragging = false)} onkeydown={key}>
            <ThumbImg url={pictures[what]} kind="image" onload={measured} />
            {#if part}
              <span class="crop"><span class="part" style="left:{part.left}%;top:{part.top}%;width:{part.width}%;height:{part.height}%"></span></span>
              <span class="dot" style="left:{p.x}%;top:{p.y}%"></span>
            {/if}
          </div>
        {/key}
      </div>
      <div class="previews" aria-hidden="true">
        <figure class="square"><div style:--at={css(at.cover)}><ThumbImg url={pictures.cover} /></div><figcaption>{t('Card')}</figcaption></figure>
        <figure class="home"><div style:--at={css(at.cover)}><ThumbImg url={pictures.cover} /></div><figcaption>{t('Home')}</figcaption></figure>
        <figure class="page">
          <div>
            <span class="back" class:blur={!now.backdrop} style:--at={css(now.backdrop ? at.backdrop : at.cover)}><ThumbImg url={pictures.backdrop || pictures.cover} /></span>
            <span class="shade"></span>
            <span class="mini" style:--at={css(at.cover)}><ThumbImg url={pictures.cover} /></span>
            <span class="lines"><i></i><i></i></span>
          </div>
          <figcaption>{t('Page and backdrop')}</figcaption>
        </figure>
      </div>
    </div>
    {#if err}<p class="err" role="alert">{err}</p>{/if}
  </div>
  <div class="foot">
    <button class="btn" disabled={saving || !custom} onclick={() => (moved = { ...moved, [what]: usual[what] })}>{t('Reset')}</button>
    <button class="btn primary" disabled={saving || !dirty} onclick={save}>{saving ? t('Saving…') : t('Save position')}</button>
  </div>
{/if}

<style>
  .scroll { flex: 1; min-height: 0; overflow: auto; padding: 0 22px 18px; }
  .top { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 40px; margin-bottom: 12px; }
  .hint { margin: 0; color: var(--muted); font-size: 13px; }
  .seg { display: inline-flex; flex: none; padding: 3px; gap: 2px; border-radius: 999px; background: var(--surface-3); }
  .seg button { height: 28px; padding: 0 14px; border-radius: 999px; background: transparent; border: 0; color: var(--muted); font-size: 13px; font-weight: 500; }
  .seg button:hover { background: var(--hover); }
  .seg button[aria-pressed='true'] { background: var(--bg); color: var(--text); box-shadow: var(--shadow-sm); }
  .work { display: grid; grid-template-columns: minmax(0, 1fr) 216px; gap: 22px; align-items: start; }
  .room { display: grid; place-items: center; height: 340px; border-radius: var(--radius); background: var(--surface-3); }
  .crop { position: absolute; inset: 0; overflow: hidden; border-radius: inherit; pointer-events: none; }
  .stage { position: relative; min-width: 80px; min-height: 80px; touch-action: none; cursor: grab; border-radius: var(--radius-sm); }
  .stage.dragging { cursor: grabbing; }
  .stage :global(img) { width: auto; height: auto; max-width: 100%; max-height: 308px; border-radius: inherit; }
  .part { position: absolute; border-radius: 4px; box-shadow: 0 0 0 1.5px rgba(255, 255, 255, 0.9), 0 0 0 999px rgba(0, 0, 0, 0.55); pointer-events: none; }
  .dot { position: absolute; width: 26px; height: 26px; margin: -13px; border: 2.5px solid #fff; border-radius: 50%; background: rgba(0, 0, 0, 0.25); box-shadow: 0 1px 6px rgba(0, 0, 0, 0.5); pointer-events: none; transition: scale 0.15s var(--ease-out); }
  .dragging .dot { scale: 1.2; }
  .previews { display: grid; grid-template-columns: 86px 1fr; gap: 14px 12px; }
  figure { margin: 0; display: grid; gap: 6px; align-content: start; }
  figure > div { position: relative; overflow: hidden; border-radius: var(--radius-sm); background: var(--surface-3); }
  figure :global(img) { object-position: var(--at); }
  figcaption { color: var(--muted); font-size: 12px; }
  .square > div { height: 86px; }
  .home > div { height: 86px; }
  .page { grid-column: 1 / -1; }
  .page > div { height: 128px; }
  .page .back { position: absolute; inset: 0; }
  .page .back.blur { filter: blur(9px) saturate(1.2); transform: scale(1.15); opacity: 0.45; }
  .page .shade { position: absolute; inset: 0; background: linear-gradient(180deg, color-mix(in srgb, var(--bg) 35%, transparent), var(--bg) 95%); }
  .page .mini { position: absolute; left: 12px; top: 26px; width: 76px; height: 58px; overflow: hidden; border-radius: 5px; box-shadow: var(--shadow-sm); }
  .lines { position: absolute; left: 100px; right: 14px; top: 32px; display: grid; gap: 8px; }
  .lines i { height: 8px; border-radius: 4px; background: var(--border-strong); }
  .lines i + i { width: 60%; }
  .err { margin: 12px 0 0; color: var(--danger); font-size: 13px; }
  .foot { flex: none; display: flex; justify-content: flex-end; gap: 8px; padding: 14px 22px calc(14px + env(safe-area-inset-bottom)); border-top: 1px solid var(--border); }
  .empty { flex: 1; display: grid; place-items: center; padding: 22px; color: var(--muted); text-align: center; }
  @media (max-width: 767px) {
    .scroll { padding: 0 16px 16px; }
    .work { grid-template-columns: minmax(0, 1fr); gap: 16px; }
    .room { height: 260px; }
    .stage :global(img) { max-height: 228px; }
    .previews { grid-template-columns: 86px 115px minmax(0, 1fr); }
    .page { grid-column: auto; }
    .page > div { height: 86px; }
    .page .mini { left: 8px; top: 18px; width: 44px; height: 34px; }
    .lines { left: 60px; right: 8px; top: 22px; gap: 6px; }
    .foot { padding: 12px 16px calc(12px + env(safe-area-inset-bottom)); }
  }
  @media (pointer: coarse) { .keys { display: none; } .foot .btn { height: 42px; } .seg button { height: 36px; } }
</style>
