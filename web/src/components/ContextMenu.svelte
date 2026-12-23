<script lang="ts" module>
  export type MenuItem = { label: string; key?: string; rule?: boolean; touch?: boolean; hidden?: boolean; disabled?: boolean; sub?: MenuItem[]; action?: () => void; slot?: 'open' | 'mark' | 'series' | 'get' | 'file' }
</script>

<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount, tick } from 'svelte'

  let { x, y, items, onClose }: { x: number; y: number; items: MenuItem[]; onClose: () => void } = $props()

  let el: HTMLDivElement
  let left = $state(0)
  let top = $state(0)
  // A line with more lines behind it opens them in the menu's place.
  let inner = $state.raw<MenuItem | null>(null)
  const shown = $derived((inner?.sub ?? items).filter((i) => !i.hidden && (!i.sub || i.sub.some((s) => !s.hidden))))
  async function open(it: MenuItem | null) {
    inner = it
    await tick()
    top = Math.max(4, Math.min(top, window.innerHeight - el.offsetHeight - 4))
    el.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
  }

  onMount(() => {
    left = x
    top = y
    const r = el.getBoundingClientRect()
    left = Math.max(4, Math.min(x, window.innerWidth - r.width - 4))
    top = Math.max(4, Math.min(y, window.innerHeight - r.height - 4))
    el.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
    const down = (e: PointerEvent) => { if (!el.contains(e.target as Node)) onClose() }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onClose() }
      else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        const b = [...el.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')]
        const i = b.indexOf(document.activeElement as HTMLButtonElement)
        b[(i + (e.key === 'ArrowDown' ? 1 : b.length - 1)) % b.length]?.focus()
      }
    }
    window.addEventListener('pointerdown', down, true)
    window.addEventListener('keydown', key, true)
    window.addEventListener('blur', onClose)
    window.addEventListener('resize', onClose)
    return () => {
      window.removeEventListener('pointerdown', down, true)
      window.removeEventListener('keydown', key, true)
      window.removeEventListener('blur', onClose)
      window.removeEventListener('resize', onClose)
    }
  })
</script>

<div class="veil" aria-hidden="true"></div>
<div class="menu" role="menu" bind:this={el} style="left:{left}px; top:{top}px">
  {#if inner}<button role="menuitem" class="back" onclick={() => open(null)}><span>‹ {inner.label.replace('…', '')}</span></button><hr />{/if}
  {#each shown as it, i (it.label)}
    {#if it.rule && i}<hr />{/if}
    <button role="menuitem" class:touch={it.touch} disabled={it.disabled} aria-haspopup={it.sub ? 'menu' : undefined} onclick={() => { if (it.sub) void open(it); else { it.action?.(); onClose() } }}><span>{it.label}</span>{#if it.key}<kbd>{it.key}</kbd>{/if}</button>
  {/each}
</div>

<style>
  .menu {
    transform-origin: 0 0; animation: me-open 0.16s var(--ease-out);
    position: fixed; z-index: 100; min-width: 200px; padding: 6px; background: var(--surface-3);
    border: 1px solid var(--border); border-radius: 12px; box-shadow: var(--shadow-lg);
  }
  .menu { max-height: calc(100dvh - 8px); overflow-y: auto; }
  hr { margin: 6px 12px; border: 0; border-top: 1px solid var(--border); }
  .back { color: var(--muted); }
  kbd { font: inherit; font-size: 12px; color: var(--faint); }
  .touch, .veil { display: none; }
  button { display: flex; align-items: center; justify-content: space-between; gap: 24px; width: 100%; text-align: left; background: transparent; border: 0; padding: 8px 12px; border-radius: var(--radius-sm); }
  button:hover:not(:disabled), button:focus-visible { background: var(--hover); outline: none; }
  @media (pointer: coarse) { button.touch { display: flex; } kbd { display: none; } button { min-height: 44px; } }
  /* A phone gets a sheet at the bottom, in reach of the thumb. */
  @media (max-width: 639px) {
    .veil { display: block; position: fixed; inset: 0; z-index: 99; background: rgba(0, 0, 0, 0.5); animation: me-fade 0.2s var(--ease); }
    .menu {
      left: 0 !important; right: 0; top: auto !important; bottom: 0; max-height: 80dvh; padding: 10px 10px calc(10px + env(safe-area-inset-bottom));
      border-width: 1px 0 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0;
    }
    button { min-height: 46px; font-size: 15px; }
  }
</style>
