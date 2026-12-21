<script lang="ts">
  // Switches a folder between its tracks page and the plain list of every file.
  let { mode, onPick }: { mode: 'tracks' | 'files'; onPick: (m: 'tracks' | 'files') => void } = $props()
  const OPTS = [{ v: 'tracks', label: 'Tracks' }, { v: 'files', label: 'All files' }] as const
</script>

<div class="seg" role="group" aria-label="Show">
  {#each OPTS as o (o.v)}
    <button aria-pressed={mode === o.v} onclick={() => { if (mode !== o.v) onPick(o.v) }}>{o.label}</button>
  {/each}
</div>

<style>
  .seg { display: inline-flex; flex: none; padding: 3px; gap: 2px; border-radius: 999px; background: var(--surface-3); }
  button { height: 28px; padding: 0 14px; border-radius: 999px; background: transparent; border: 0; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  button:hover { background: var(--hover); }
  button[aria-pressed='true'] { background: var(--bg); color: var(--text); box-shadow: var(--shadow-sm); }
</style>
