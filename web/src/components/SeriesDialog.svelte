<script lang="ts">
  import { onMount } from 'svelte'
  import Sheet from './Sheet.svelte'
  import type { Entry } from '../lib/api'
  import type { SeriesAsk } from '../lib/actions.svelte'
  import { nameOf, sfw } from '../lib/sfw.svelte'
  import { guessName, seriesApi, type SeriesCard } from '../lib/series'
  import Icon from './Icon.svelte'

  let { ask, onDone, onClose }: { ask: SeriesAsk; onDone: (message: string) => void; onClose: () => void } = $props()

  // svelte-ignore state_referenced_locally
  let entries = $state.raw<Entry[]>([...ask.entries])
  // svelte-ignore state_referenced_locally
  let name = $state(ask.kind === 'edit' ? ask.name : guessName(ask.entries.map((e) => e.label ?? e.name)))
  let lists = $state.raw<SeriesCard[] | null>(null)
  let dragged = -1
  let busy = $state(false)
  let error = $state('')
  const least = $derived(ask.kind === 'edit' ? 1 : 2)

  onMount(() => {
    if (ask.kind === 'add') seriesApi.list().then((l) => (lists = l), () => { lists = []; error = 'Could not load the series.' })
  })

  function move(from: number, to: number) {
    if (from < 0 || to < 0 || to >= entries.length || from === to) return
    const next = [...entries]
    next.splice(to, 0, ...next.splice(from, 1))
    entries = next
  }
  async function run(work: () => Promise<string>) {
    if (busy) return
    busy = true
    error = ''
    try {
      onDone(await work())
      onClose()
    } catch (e) {
      error = (e as Error).message || 'Could not save that. Try again.'
    }
    busy = false
  }
  const save = () => run(async () => {
    const paths = entries.map((e) => e.path)
    if (ask.kind === 'edit') await seriesApi.save(ask.id, name, paths)
    else await seriesApi.make(name, paths)
    return ask.kind === 'edit' ? 'Series saved.' : `Made the series ${name.trim()}. It is in My list.`
  })
  const add = (to: SeriesCard) => run(async () => {
    const now = await seriesApi.get(to.id)
    await seriesApi.save(to.id, to.name, [...now.episodes.map((e) => e.entry.path), ...entries.map((e) => e.path)])
    return `Added to ${to.name}.`
  })
</script>

<Sheet title={ask.kind === 'add' ? 'Add to series' : ask.kind === 'edit' ? 'Edit series' : 'Make a series'} {onClose}>
  <form id="series" onsubmit={(e) => { e.preventDefault(); if (ask.kind !== 'add' && name.trim() && entries.length >= least) void save() }}>
    {#if ask.kind === 'add'}
      {#if lists === null}<p class="note">Loading…</p>
      {:else if !lists.length}<p class="note">No series yet. Select two or more folders and choose “Make a series”.</p>
      {:else}<ul>{#each lists as l (l.id)}<li><button type="button" class="pick" disabled={busy} onclick={() => add(l)}><span>{l.cover ? sfw.name(l.cover.path, l.name) : l.name}</span><small>{l.count}</small></button></li>{/each}</ul>{/if}
    {:else}
      <input class="field" aria-label="Series name" placeholder="Series name" maxlength="100" bind:value={name} />
      <ul>
        {#each entries as e, i (e.path)}
          <li draggable="true" ondragstart={(ev) => { dragged = i; ev.dataTransfer?.setData('text/plain', e.path) }} ondragover={(ev) => ev.preventDefault()} ondrop={(ev) => { ev.preventDefault(); move(dragged, i); dragged = -1 }}>
            <Icon name="grip" />
            <span>{nameOf(e)}</span>
            <button type="button" class="iconbtn" aria-label="Move up" disabled={i === 0} onclick={() => move(i, i - 1)}><Icon name="up" /></button>
            <button type="button" class="iconbtn" aria-label="Move down" disabled={i === entries.length - 1} onclick={() => move(i, i + 1)}><Icon name="down" /></button>
            <button type="button" class="iconbtn" aria-label="Remove from the series" onclick={() => (entries = entries.filter((x) => x !== e))}><Icon name="close" /></button>
          </li>
        {/each}
      </ul>
      {#if entries.length < least}<p class="note">A series needs at least {least === 1 ? 'one folder' : 'two folders'}.</p>{/if}
    {/if}
    {#if error}<p class="err" role="alert">{error}</p>{/if}
  </form>
  {#snippet foot(close)}
    <button class="btn" onclick={close}>Cancel</button>
    {#if ask.kind !== 'add'}<button class="btn primary" form="series" disabled={busy || !name.trim() || entries.length < least}>{ask.kind === 'edit' ? 'Save' : 'Make series'}</button>{/if}
  {/snippet}
</Sheet>

<style>
  form { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
  ul { list-style: none; margin: 0; padding: 0; }
  li { display: flex; align-items: center; gap: 4px; min-height: 44px; }
  li span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  li .iconbtn { width: 40px; height: 40px; }
  .pick { width: 100%; min-height: 44px; display: flex; align-items: center; gap: 12px; padding: 0 12px; border: 0; border-radius: var(--radius-sm); background: transparent; color: inherit; text-align: left; }
  .pick:hover { background: var(--hover); }
  small, .note { margin: 0; color: var(--muted); }
  .err { margin: 0; color: var(--danger); font-size: 13px; }
</style>
