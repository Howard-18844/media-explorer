<script lang="ts">
  import { msg, t as tx } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import { onMount, untrack } from 'svelte'
  import { api, ApiError, type Library, type LibraryType } from '../lib/api'
  import { setOverlay } from '../lib/overlay'
  import { togglePick } from '../lib/library'
  import FolderPicker from './FolderPicker.svelte'

  // lib: the library being edited, or null to add one.
  let { lib, onSaved, onDeleted, onClose }: {
    lib: Library | null
    onSaved: (l: Library, created: boolean) => void
    onDeleted: (id: number) => void
    onClose: () => void
  } = $props()

  const TYPES: { value: LibraryType; label: string }[] = [
    { value: 'movies', label: msg('Movies') },
    { value: 'tv', label: 'TV' },
    { value: 'music', label: msg('Music') },
    { value: 'photos', label: msg('Photos') },
    { value: 'mixed', label: msg('Mixed') },
  ]
  const BADGES = { ok: msg('Online'), offline: msg('Offline'), missing: msg('Missing') }

  const init = untrack(() => lib) // the form starts from the library as opened
  let dlg: HTMLDialogElement
  let name = $state(init?.name ?? '')
  let type = $state<LibraryType>(init?.type ?? 'movies')
  let icon = $state(init?.icon ?? '')
  let folders = $state<string[]>(init?.folders.map((f) => f.path) ?? [])
  const states = new Map((init?.folders ?? []).map((f) => [f.path, f.state]))
  let errors = $state<Record<string, string>>({})
  let general = $state('')
  let busy = $state(false)
  let picking = $state(false)
  let confirming = $state(false)
  const opener = document.activeElement as HTMLElement | null

  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('input')?.focus()
    return () => { setOverlay(false); if (dlg.open) dlg.close() }
  })

  function closed() {
    opener?.focus?.()
    onClose()
  }
  function addFolders(paths: string[]) {
    let next = folders
    for (const p of paths) if (!next.includes(p)) next = togglePick(next, p)
    folders = next
  }
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 400 && e.field && e.msg) errors = { [e.field]: e.msg }
    else general = (e as Error).message
  }
  async function save(ev: Event) {
    ev.preventDefault()
    if (confirming) return // Enter in a field while the delete confirm is open saves nothing
    errors = {}
    general = ''
    busy = true
    try {
      const input = { name: name.trim(), type, icon: icon.trim(), folders }
      const saved = lib ? await api.updateLibrary(lib.id, input) : await api.createLibrary(input)
      onSaved(saved, lib === null)
      dlg.close()
    } catch (e) {
      fail(e)
    } finally {
      busy = false
    }
  }
  async function remove() {
    if (!lib) return
    busy = true
    try {
      await api.deleteLibrary(lib.id)
      onDeleted(lib.id)
      dlg.close()
    } catch (e) {
      confirming = false
      fail(e)
    } finally {
      busy = false
    }
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-label={lib ? tx('Edit library') : tx('Add library')} onclose={closed}
  onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <form class="body" onsubmit={save}>
    <h2>{lib ? tx('Edit library') : tx('Add library')}</h2>

    <label class="field">
      <span>{tx('Name')}</span>
      <input bind:value={name} required aria-invalid={!!errors.name} />
      {#if errors.name}<small class="err" role="alert">{errors.name}</small>{/if}
    </label>

    <label class="field">
      <span>{tx('Type')}</span>
      <select bind:value={type}>
        {#each TYPES as t}<option value={t.value}>{tx(t.label)}</option>{/each}
      </select>
      {#if errors.type}<small class="err" role="alert">{errors.type}</small>{/if}
    </label>

    <label class="field">
      <span>{tx('Icon (optional emoji)')}</span>
      <input class="icon" bind:value={icon} maxlength="8" />
      {#if errors.icon}<small class="err" role="alert">{errors.icon}</small>{/if}
    </label>

    <div class="field">
      <span>{tx('Folders')}</span>
      <ul class="folders">
        {#each folders as p (p)}
          {@const st = states.get(p) ?? 'ok'}
          <li>
            <span class="path" title={p}>{p}</span>
            <span class="badge {st}">{tx(BADGES[st])}</span>
            <button type="button" class="rm" aria-label={tx('Remove {name}', { name: p })} onclick={() => (folders = folders.filter((x) => x !== p))}><Icon name="close" size={14} /></button>
          </li>
        {/each}
      </ul>
      {#if errors.folders}<small class="err" role="alert">{errors.folders}</small>{/if}
      <button type="button" class="add" onclick={() => (picking = true)}>{tx('＋ Add folder')}</button>
    </div>

    {#if general}<p class="err" role="alert">{general}</p>{/if}

    {#if confirming && lib}
      <div class="confirm" role="alertdialog">
        <p>{tx('Delete library "{name}"? Your files are not touched.', { name: lib.name })}</p>
        <div class="actions">
          <button type="button" onclick={() => (confirming = false)}>{tx('Cancel')}</button>
          <button type="button" class="danger" disabled={busy} onclick={remove}>{tx('Delete')}</button>
        </div>
      </div>
    {:else}
      <div class="actions">
        {#if lib}<button type="button" class="danger" onclick={() => (confirming = true)}>{tx('Delete library')}</button>{/if}
        <span class="spacer"></span>
        <button type="button" onclick={() => dlg.close()}>{tx('Cancel')}</button>
        <button type="submit" class="primary" disabled={busy}>{tx('Save')}</button>
      </div>
    {/if}
  </form>
</dialog>

{#if picking}
  <FolderPicker existing={folders} onAdd={addFolders} onClose={() => (picking = false)} />
{/if}

<style>
  dialog {
    width: min(480px, calc(100vw - 32px)); padding: 0; border: 1px solid var(--border);
    border-radius: 8px; background: var(--surface-2); color: var(--text);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.45); }
  .body { padding: 20px 24px; user-select: text; }
  h2 { margin: 0 0 12px; font-size: 18px; font-weight: 600; }
  .field { display: flex; flex-direction: column; gap: 4px; margin: 10px 0; }
  .field > span { font-size: 12px; font-weight: 600; color: var(--muted); }
  input, select { padding: 5px 8px; background: var(--surface); border: 1px solid var(--border); border-radius: var(--radius-sm); color: var(--text); }
  input.icon { width: 80px; }
  .folders { list-style: none; margin: 0; padding: 0; }
  .folders li { display: flex; align-items: center; gap: 8px; padding: 3px 0; }
  .path { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .badge { flex: none; font-size: 12px; color: var(--ok); }
  .badge.offline { color: var(--muted); }
  .badge.missing { color: var(--danger); }
  .rm { flex: none; background: transparent; border: 0; color: var(--muted); }
  .add { align-self: flex-start; }
  .err { color: var(--danger); font-size: 13px; }
  .actions { display: flex; align-items: center; gap: 8px; margin-top: 16px; }
  .spacer { flex: 1; }
  .confirm { margin-top: 16px; }
  .confirm p { margin: 0 0 8px; }
  .confirm .actions { justify-content: flex-end; margin-top: 8px; }
  .danger { color: var(--danger); }
  .primary { padding: 6px 16px; background: var(--accent); color: var(--accent-fg); border: 0; border-radius: var(--radius-sm); font-weight: 600; }
  .primary:disabled { opacity: 0.6; }
</style>
