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
  .seg { display: inline-flex; flex: none; border: 1px solid var(--border-strong); border-radius: 999px; overflow: hidden; }
  button { height: 30px; padding: 0 14px; background: transparent; border: 0; color: var(--muted); font-size: 13px; font-weight: 600; white-space: nowrap; }
  button + button { border-left: 1px solid var(--border-strong); }
  button:hover { background: var(--hover); }
  button[aria-pressed='true'] { background: var(--selected); color: var(--text); }
</style>
