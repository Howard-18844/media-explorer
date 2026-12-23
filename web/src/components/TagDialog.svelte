<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import type { Entry } from '../lib/api'
  import { setOverlay } from '../lib/overlay'
  import TagEditor from './TagEditor.svelte'
  import { sfw } from '../lib/sfw.svelte'

  let { entry, onChanged, onClose }: {
    entry: Entry
    onChanged: (path: string, tags: string[]) => void
    onClose: () => void
  } = $props()

  let dlg: HTMLDialogElement
  let tags = $state<string[]>([])
  const opener = document.activeElement as HTMLElement | null
  onMount(() => {
    tags = entry.tags ?? []
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('input')?.focus()
    return () => { setOverlay(false); if (dlg.open) dlg.close() }
  })
  function closed() {
    opener?.focus?.()
    onClose()
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-labelledby="tags-title" onclose={closed} onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <div class="body">
    <h2 id="tags-title">{tx('Tags')}</h2>
    <p class="name" title={sfw.beside(entry.path, entry.path)}>{sfw.name(entry.path, entry.name)}</p>
    <TagEditor path={entry.path} {tags} onChanged={(t) => { tags = t; onChanged(entry.path, t) }} />
    <div class="actions"><button class="btn primary" onclick={() => dlg.close()}>{tx('Done')}</button></div>
  </div>
</dialog>

<style>
  dialog {
    width: min(420px, calc(100vw - 32px)); padding: 0; border: 1px solid var(--border); border-radius: var(--radius-lg);
    background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); backdrop-filter: blur(2px); }
  .body { padding: 22px; display: grid; gap: 12px; }
  h2 { margin: 0; font: 600 18px/1.2 var(--font-display); }
  .name { margin: 0; color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .actions { display: flex; justify-content: flex-end; }
</style>
