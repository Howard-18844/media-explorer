<script lang="ts" module>
  export type MenuItem = { label: string; hidden?: boolean; disabled?: boolean; action: () => void }
</script>

<script lang="ts">
  import { onMount } from 'svelte'

  let { x, y, items, onClose }: { x: number; y: number; items: MenuItem[]; onClose: () => void } = $props()

  let el: HTMLDivElement
  let left = $state(0)
  let top = $state(0)
  const shown = $derived(items.filter((i) => !i.hidden))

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

<div class="menu" role="menu" bind:this={el} style="left:{left}px; top:{top}px">
  {#each shown as it (it.label)}
    <button role="menuitem" disabled={it.disabled} onclick={() => { it.action(); onClose() }}>{it.label}</button>
  {/each}
</div>

<style>
  .menu {
    transform-origin: 0 0; animation: me-open 0.16s var(--ease-out);
    position: fixed; z-index: 100; min-width: 200px; padding: 6px; background: var(--surface-3);
    border: 1px solid var(--border); border-radius: 12px; box-shadow: var(--shadow-lg);
  }
  button { display: block; width: 100%; text-align: left; background: transparent; border: 0; padding: 8px 12px; border-radius: var(--radius-sm); }
  button:hover:not(:disabled), button:focus-visible { background: var(--hover); outline: none; }
</style>
