<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import { onMount } from 'svelte'
  import { api, type TreeNode, type Volume } from '../lib/api'
  import { setOverlay } from '../lib/overlay'
  import { togglePick, formatBytes } from '../lib/library'

  // existing: paths already in the editor list (shown ticked, not changeable here).
  let { existing, onAdd, onClose }: {
    existing: string[]
    onAdd: (paths: string[]) => void
    onClose: () => void
  } = $props()

  let dlg: HTMLDialogElement
  let children = $state<Record<string, TreeNode[]>>({})
  let open = $state<Record<string, boolean>>({})
  let errors = $state<Record<string, string>>({})
  let volumes = $state<Volume[]>([])
  let sel = $state<string[]>([])
  const opener = document.activeElement as HTMLElement | null

  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    load('')
    api.volumes().then((v) => (volumes = v)).catch(() => {})
    return () => { setOverlay(false); if (dlg.open) dlg.close() }
  })

  async function load(parent: string) {
    try {
      children[parent] = await api.tree(parent)
      errors[parent] = ''
    } catch (e) {
      errors[parent] = (e as Error).message
    }
  }
  async function toggleOpen(n: TreeNode) {
    open[n.path] = !open[n.path]
    if (open[n.path] && !children[n.path]) await load(n.path)
  }
  const isOffline = (n: TreeNode) => !!n.drive && n.online === false
  const below = (p: string, base: string) => p.startsWith(base + '/')
  const covered = (p: string) => existing.some((e) => p === e || below(p, e))
  const inSel = (p: string) => sel.some((s) => below(p, s))
  function driveInfo(n: TreeNode): string {
    const v = volumes.find((x) => (x.rel ? x.root + '/' + x.rel : x.root) === n.path)
    if (!v || !v.total) return ''
    return ' · ' + t('{free} free of {total}', { free: formatBytes(v.free ?? 0) || '0 B', total: formatBytes(v.total) })
  }
  function closed() {
    opener?.focus?.()
    onClose()
  }
  function add() {
    onAdd(sel)
    dlg.close()
  }
</script>

{#snippet list(parent: string)}
  {#if errors[parent]}<p class="err" role="alert">{errors[parent]}</p>{/if}
  <ul>
    {#each children[parent] ?? [] as n (n.path)}
      <li>
        <div class="row">
          {#if n.hasChildren && !isOffline(n)}
            <button class="twisty" aria-label={(open[n.path] ? t('Collapse ') : t('Expand ')) + n.name}
              aria-expanded={!!open[n.path]} onclick={() => toggleOpen(n)}><span class="chev" class:down={open[n.path]}><Icon name="chevron" size={12} /></span></button>
          {:else}
            <span class="twisty"></span>
          {/if}
          <label class:off={isOffline(n)}>
            <input type="checkbox" checked={covered(n.path) || sel.includes(n.path) || inSel(n.path)}
              disabled={isOffline(n) || covered(n.path) || inSel(n.path)}
              onchange={() => (sel = togglePick(sel, n.path))} />
            <span>{n.name}{n.drive && n.online !== false ? driveInfo(n) : ''}{isOffline(n) ? ' (offline)' : ''}</span>
          </label>
        </div>
        {#if open[n.path]}{@render list(n.path)}{/if}
      </li>
    {/each}
  </ul>
{/snippet}

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-label={t('Choose folders')} onclose={closed}
  onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <div class="body">
    <h2>{t('Choose folders')}</h2>
    <div class="tree">
      {#if children[''] === undefined && !errors['']}<p class="muted">{t('Loading…')}</p>{/if}
      {@render list('')}
    </div>
    <div class="actions">
      <button onclick={() => dlg.close()}>{t('Cancel')}</button>
      <button class="primary" disabled={sel.length === 0} onclick={add}>{t(sel.length === 1 ? 'Add {n} folder' : 'Add {n} folders', { n: sel.length })}</button>
    </div>
  </div>
</dialog>

<style>
  .chev { display: inline-block; }
  .chev.down { transform: rotate(90deg); }
  dialog {
    width: min(480px, calc(100vw - 32px)); padding: 0; border: 1px solid var(--border);
    border-radius: 8px; background: var(--surface-2); color: var(--text);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.45); }
  .body { padding: 20px 24px; }
  h2 { margin: 0 0 12px; font-size: 18px; font-weight: 600; }
  .tree { max-height: min(50vh, 400px); overflow: auto; border: 1px solid var(--border); border-radius: var(--radius-sm); background: var(--surface); padding: 4px; }
  ul { list-style: none; margin: 0; padding: 0 0 0 16px; }
  .tree > ul { padding-left: 0; }
  .row { display: flex; align-items: center; }
  .twisty { flex: none; width: 20px; background: transparent; border: 0; padding: 0; color: var(--muted); }
  label { display: flex; align-items: center; gap: 6px; padding: 3px 4px; min-width: 0; }
  label span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  label.off { color: var(--muted); }
  .muted { color: var(--muted); margin: 6px; font-size: 13px; }
  .err { color: var(--danger); margin: 4px 6px; font-size: 13px; }
  .actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 16px; }
  .primary { padding: 6px 16px; background: var(--accent); color: var(--accent-fg); border: 0; border-radius: var(--radius-sm); font-weight: 600; }
  .primary:disabled { opacity: 0.5; }
</style>
