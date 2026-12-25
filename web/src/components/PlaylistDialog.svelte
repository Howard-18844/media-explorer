<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { nameOf } from '../lib/sfw.svelte'
  import { onMount } from 'svelte'
  import { api, type Entry, type PlaylistInfo } from '../lib/api'
  import { setOverlay } from '../lib/overlay'

  let { entries, onDone, onClose }: { entries: Entry[]; onDone: (message: string) => void; onClose: () => void } = $props()

  let dlg: HTMLDialogElement
  let lists = $state<PlaylistInfo[] | null>(null)
  let name = $state('')
  let busy = $state(false)
  let made: PlaylistInfo | null = null
  let error = $state('')
  const opener = document.activeElement as HTMLElement | null
  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    // One that fills itself takes nothing by hand.
    api.playlists().then((l) => (lists = l.filter((x) => !x.smart)), () => { lists = []; error = t('Could not load your playlists.') })
    return () => { setOverlay(false); if (dlg.open) dlg.close() }
  })
  async function add(to: PlaylistInfo | null) {
    if (busy) return
    busy = true
    error = ''
    try {
      // One made just now, whose files then failed to go in, is used again.
      if (!to && made?.name !== name.trim()) made = await api.createPlaylist(name)
      const p = to ?? made!
      await api.addToPlaylist(p.id, entries.map((e) => e.path))
      onDone(t('Added to {name}.', { name: p.name }))
      dlg.close()
    } catch (e) {
      error = (e as Error).message || t('Could not add that. Try again.')
    }
    busy = false
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-labelledby="pl-title" onclose={() => { opener?.focus?.(); onClose() }} onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <div class="body">
    <h2 id="pl-title">{t('Add to playlist')}</h2>
    <p class="name">{entries.length === 1 ? nameOf(entries[0]) : t('{n} items', { n: entries.length })}</p>
    <form onsubmit={(e) => { e.preventDefault(); if (name.trim()) void add(null) }}>
      <input class="field" placeholder={t('New playlist')} aria-label={t('New playlist name')} maxlength="100" bind:value={name} />
      <button class="btn primary" disabled={busy || !name.trim()}>{t('Create')}</button>
    </form>
    {#if lists?.length}
      <ul>{#each lists as l (l.id)}<li><button disabled={busy} onclick={() => add(l)}><span>{l.name}</span><small>{l.count}</small></button></li>{/each}</ul>
    {/if}
    {#if error}<p class="err" role="alert">{error}</p>{/if}
    <div class="actions"><button class="btn" onclick={() => dlg.close()}>{t('Cancel')}</button></div>
  </div>
</dialog>

<style>
  dialog {
    width: min(420px, calc(100vw - 32px)); padding: 0; border: 1px solid var(--border); border-radius: var(--radius-lg);
    background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); }
  .body { padding: 22px; display: grid; gap: 12px; }
  h2 { margin: 0; font: 600 18px/1.2 var(--font-display); }
  .name { margin: 0; color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  form { display: flex; gap: 8px; }
  form .field { flex: 1; min-width: 0; }
  ul { list-style: none; margin: 0; padding: 0; max-height: 40vh; overflow: auto; }
  li button {
    width: 100%; min-height: 44px; display: flex; justify-content: space-between; align-items: center; gap: 12px; padding: 0 12px;
    border: 0; border-radius: var(--radius-sm); background: transparent; color: inherit; text-align: left;
  }
  li button:hover { background: var(--hover); }
  li span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { color: var(--muted); }
  .err { margin: 0; color: var(--danger); font-size: 13px; }
  .actions { display: flex; justify-content: flex-end; }
</style>
