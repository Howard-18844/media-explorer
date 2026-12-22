<script lang="ts">
  import { KIND_GROUPS, type KindGroup } from '../lib/kinds'
  import Icon from './Icon.svelte'

  // Which kinds of files the list shows: a small panel under its button, a sheet on a phone.
  let { hidden, counts, onChange }: {
    hidden: KindGroup[]
    counts: Record<KindGroup, number> // in the open list
    onChange: (hidden: KindGroup[]) => void
  } = $props()

  let open = $state(false)
  let root: HTMLDivElement
  const label = $derived.by(() => {
    if (!hidden.length) return 'All kinds'
    const left = KIND_GROUPS.filter((g) => !hidden.includes(g.v))
    if (!left.length) return 'Nothing shown'
    return left.length <= 2 ? left.map((g) => g.label).join(', ') : `${left.length} of ${KIND_GROUPS.length} kinds`
  })
  const toggle = (g: KindGroup) => onChange(hidden.includes(g) ? hidden.filter((x) => x !== g) : [...hidden, g])
  function key(e: KeyboardEvent) {
    if (e.key === 'Escape' && open) {
      e.stopPropagation()
      open = false
      root.querySelector<HTMLElement>('.kbtn')?.focus()
    }
  }
</script>

<svelte:window onpointerdown={(e) => { if (open && !root.contains(e.target as Node)) open = false }} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="kf" bind:this={root} onkeydown={key} onfocusout={(e) => { if (e.relatedTarget && !root.contains(e.relatedTarget as Node)) open = false }}>
  <button class="kbtn" class:on={hidden.length > 0} aria-expanded={open} aria-haspopup="true" aria-label="Kinds of files shown: {label}" onclick={() => (open = !open)}>
    {label}<span class="chev" class:open><Icon name="chevron" size={11} /></span>
  </button>
  {#if open}
    <button class="veil" aria-label="Close" tabindex="-1" onclick={() => (open = false)}></button>
    <div class="panel" role="group" aria-label="Show these kinds">
      {#each KIND_GROUPS as g (g.v)}
        <label><input type="checkbox" checked={!hidden.includes(g.v)} onchange={() => toggle(g.v)} /><span class="box"><Icon name="check" size={12} /></span><span class="l">{g.label}</span><span class="n">{counts[g.v] || ''}</span></label>
      {/each}
      <button class="all" disabled={!hidden.length} onclick={() => onChange([])}>Show all kinds</button>
    </div>
  {/if}
</div>

<style>
  .kf { position: relative; flex: none; }
  .kbtn { display: inline-flex; align-items: center; gap: 6px; height: 30px; padding: 0 10px 0 12px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  .kbtn:hover { background: var(--hover); }
  .kbtn.on { background: var(--accent-soft); color: var(--accent-strong); border-color: transparent; }
  .chev { transform: rotate(90deg); transition: transform 0.15s var(--ease); }
  .chev.open { transform: rotate(-90deg); }
  .veil { display: none; }
  .panel {
    position: absolute; z-index: 30; top: calc(100% + 6px); left: 0; min-width: 232px; padding: 6px; background: var(--surface-3);
    border: 1px solid var(--border); border-radius: 12px; box-shadow: var(--shadow-lg); transform-origin: 0 0; animation: me-open 0.16s var(--ease-out);
  }
  label { display: flex; align-items: center; gap: 10px; min-height: 36px; padding: 0 10px; border-radius: var(--radius-sm); cursor: pointer; }
  label:hover { background: var(--hover); }
  input { position: absolute; opacity: 0; width: 1px; height: 1px; }
  .box { display: grid; place-items: center; width: 18px; height: 18px; border: 1.5px solid var(--faint); border-radius: 5px; color: transparent; }
  input:checked + .box { background: var(--accent); border-color: var(--accent); color: var(--accent-fg); }
  input:focus-visible + .box { outline: 2px solid var(--accent); outline-offset: 2px; }
  .l { flex: 1; }
  .n { color: var(--faint); font-size: 12px; font-variant-numeric: tabular-nums; }
  .all { width: 100%; height: 36px; margin-top: 4px; padding: 0 10px; border: 0; border-top: 1px solid var(--border); background: transparent; text-align: left; color: var(--muted); font-size: 13px; }
  .all:hover:not(:disabled) { color: var(--text); }
  @media (max-width: 639px) {
    .veil { display: block; position: fixed; inset: 0; z-index: 64; border: 0; background: rgba(0, 0, 0, 0.5); animation: me-fade 0.2s var(--ease); cursor: default; }
    .panel { position: fixed; z-index: 65; top: auto; left: 0; right: 0; bottom: 0; padding: 10px 10px calc(10px + env(safe-area-inset-bottom)); border-width: 1px 0 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0; }
    label, .all { min-height: 46px; font-size: 15px; }
  }
</style>
