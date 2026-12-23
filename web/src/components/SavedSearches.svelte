<script lang="ts">
  import { onMount } from 'svelte'
  import Icon from './Icon.svelte'
  import { applied, opened, savedSearches, type Filters, type SavedSearch } from '../lib/search'

  // Searches kept under a name: open one again, or keep the one on screen.
  let { q, filters, on, onSearch }: {
    q: string
    filters: Filters
    on: boolean
    onSearch: (q: string, f: Filters) => void
  } = $props()

  let list = $state.raw<SavedSearch[] | null>(null)
  let name = $state('')
  let error = $state('')
  const load = () => savedSearches.list().then((l) => { list = l; error = '' }, () => (error = 'The saved searches did not load. Open this again to retry.'))
  onMount(load)

  const says = (s: SavedSearch) => {
    const o = opened(s.search)
    return [o.q && `“${o.q}”`, ...applied(o.filters).map((a) => (a.out ? 'Not ' : '') + a.label)].filter(Boolean).join(', ')
  }
  const same = $derived(!!list?.some((s) => s.name.toLowerCase() === name.trim().toLowerCase()))
  async function save(e: SubmitEvent) {
    e.preventDefault()
    try {
      const s = await savedSearches.save(name, q.trim(), filters)
      list = [...(list ?? []).filter((x) => x.id !== s.id), s].sort((a, b) => a.name.localeCompare(b.name))
      name = error = ''
    } catch (err) { error = (err as Error).message || 'It was not saved. Try again.' }
  }
  async function remove(s: SavedSearch) {
    const before = list
    list = (list ?? []).filter((x) => x.id !== s.id)
    try { await savedSearches.remove(s.id) } catch { list = before; error = 'It was not deleted. Try again.' }
  }
  function open(s: SavedSearch) {
    const o = opened(s.search)
    onSearch(o.q, o.filters)
  }
</script>

{#if on}
  <form onsubmit={save}>
    <input class="field" aria-label="Name for this search" placeholder="Name this search" maxlength="100" autocomplete="off" bind:value={name} />
    <button class="btn" disabled={!name.trim()}>{same ? 'Replace' : 'Save'}</button>
  </form>
{/if}
{#if error}<p class="err" role="alert">{error}</p>{/if}
{#if list?.length}
  <ul>
    {#each list as s (s.id)}
      <li>
        <button class="open" onclick={() => open(s)}><span class="name">{s.name}</span><span class="says">{says(s)}</span></button>
        <button class="iconbtn" aria-label="Delete {s.name}" title="Delete" onclick={() => remove(s)}><Icon name="close" size={14} /></button>
      </li>
    {/each}
  </ul>
{:else if list && !on}<p class="none">Nothing saved yet. Search for something, then give it a name here.</p>{/if}

<style>
  form { flex: none; display: flex; gap: 8px; }
  form .field { flex: 0 1 280px; min-width: 0; }
  form .btn { height: 34px; }
  .none { margin: 0; color: var(--muted); font-size: 13px; }
  ul { list-style: none; margin: 0; padding: 0; }
  li { display: flex; align-items: center; border-bottom: 1px solid var(--border); }
  li:last-child { border-bottom: 0; }
  .open { flex: 1; min-width: 0; display: grid; gap: 1px; padding: 8px 0; border: 0; background: none; text-align: left; }
  .open:hover .name { color: var(--accent-strong); }
  .name { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .says { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .iconbtn { width: 40px; height: 40px; }
  @media (max-width: 767px) {
    form .field { flex: 1; height: 40px; font-size: 16px; }
    form .btn { height: 40px; }
  }
</style>
