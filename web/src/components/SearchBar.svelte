<script lang="ts">
  import { knownTags } from './TagEditor.svelte'
  import type { Filters } from '../lib/search'

  let { q, filters, here, count, truncated, loading, error, onChange }: {
    q: string
    filters: Filters
    here: string // the folder "this folder only" limits to ('' = not available)
    count: number
    truncated: boolean
    loading: boolean
    error: string
    onChange: (f: Filters) => void
  } = $props()

  const KINDS = [
    { v: '', label: 'Everything' }, { v: 'dir', label: 'Folders' }, { v: 'video', label: 'Videos' },
    { v: 'audio', label: 'Music & audio' }, { v: 'image', label: 'Pictures' }, { v: 'subtitle', label: 'Subtitles' },
  ]
  const tags = $derived(knownTags())
</script>

<div class="sbar">
  <div class="head">
    <h2>
      {#if q.trim()}Results for “{q.trim()}”{:else if filters.tag}Tagged “{filters.tag}”{:else}Search{/if}
    </h2>
    <span class="meta" role="status" aria-live="polite">
      {#if error}<span class="err">{error}</span>
      {:else if loading}Searching…
      {:else}{count} {count === 1 ? 'result' : 'results'}{truncated ? ' (showing the first ' + count + ')' : ''}{/if}
    </span>
  </div>
  <div class="filters">
    <select class="field" aria-label="Kind" value={filters.kind} onchange={(e) => onChange({ ...filters, kind: e.currentTarget.value })}>
      {#each KINDS as k (k.v)}<option value={k.v}>{k.label}</option>{/each}
    </select>
    <select class="field" aria-label="Tag" value={filters.tag} onchange={(e) => onChange({ ...filters, tag: e.currentTarget.value })}>
      <option value="">Any tag</option>
      {#each tags as t (t.name)}<option value={t.name}>{t.name} ({t.count})</option>{/each}
      {#if filters.tag && !tags.some((t) => t.name === filters.tag)}<option value={filters.tag}>{filters.tag}</option>{/if}
    </select>
    <label class="here" class:off={!here} title={here ? 'Only ' + here + ' and its subfolders' : 'Open a folder to limit the search to it'}>
      <input type="checkbox" role="switch" checked={filters.here && !!here} disabled={!here}
        onchange={(e) => onChange({ ...filters, here: e.currentTarget.checked })} />
      <span>This folder only</span>
    </label>
  </div>
</div>

<style>
  .sbar { flex: none; display: flex; flex-wrap: wrap; gap: 10px 20px; align-items: center; justify-content: space-between; padding: 16px 16px 12px; border-bottom: 1px solid var(--border); }
  .head { display: grid; gap: 2px; min-width: 0; }
  h2 { margin: 0; font: 700 18px/1.2 var(--font-display); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .meta { color: var(--muted); font-size: 12px; }
  .err { color: var(--danger); }
  .filters { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .filters select { height: 32px; font-size: 13px; }
  .here { display: inline-flex; align-items: center; gap: 8px; font-size: 13px; color: var(--muted); padding: 0 4px; }
  .here.off { opacity: 0.5; }
  .here input { accent-color: var(--accent); width: 16px; height: 16px; }
</style>
