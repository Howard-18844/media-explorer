<script lang="ts">
  import { msg, t as tx } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { coverApi, type CoverState, type CoverView } from '../lib/covers'
  import { setOverlay } from '../lib/overlay'
  import { sfw } from '../lib/sfw.svelte'
  import { tr } from '../lib/translate.svelte'
  import CoverPick from './CoverPick.svelte'
  import CoverMove from './CoverMove.svelte'
  import PvPick from './PvPick.svelte'
  import Icon from './Icon.svelte'

  // Everything about how a folder looks: its cover, which part of it shows, and its PV.
  let { path, name, view = 'cover', onChanged, onToast, onClose }: {
    path: string
    name: string
    view?: CoverView
    onChanged: (path: string) => void
    onToast: (message: string) => void
    onClose: () => void
  } = $props()

  const TABS: { v: CoverView; label: string }[] = [{ v: 'cover', label: msg('Cover') }, { v: 'position', label: msg('Position') }, { v: 'pv', label: 'PV' }]
  // svelte-ignore state_referenced_locally
  let tab = $state<CoverView>(view)
  let now = $state.raw<CoverState | null>(null)
  let err = $state('')
  let dlg: HTMLDialogElement
  const opener = document.activeElement as HTMLElement | null

  async function load() {
    err = ''
    try { now = await coverApi.get(path) } catch (e) { err = (e as Error).message }
  }
  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('[role=tab][aria-selected=true]')?.focus()
    void load()
    return () => { stop?.(); setOverlay(false); if (dlg.open) dlg.close() }
  })

  function changed(s: CoverState) {
    now = s
    onChanged(path)
  }
  function done(s: CoverState) {
    changed(s)
    onToast(tx('Cover changed.'))
    dlg?.close()
  }
  async function askDlsite() {
    const r = await coverApi.dlsite(path)
    if (now) now = { ...now, pictures: r.pictures, sample: r.sample }
  }

  let stop = $state.raw<(() => void) | null>(null) // the upload under way
  let dropped = $state.raw<File | null>(null)
  function drop(e: DragEvent) {
    const f = e.dataTransfer?.files?.[0]
    e.preventDefault() // else the browser leaves the app for the file
    if (!f || !now?.canSave || stop) return
    tab = 'cover'
    dropped = f
  }
  function tabKey(e: KeyboardEvent) {
    const step = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
    if (!step || stop) return
    e.preventDefault()
    tab = TABS[(TABS.findIndex((t) => t.v === tab) + step + TABS.length) % TABS.length].v
    queueMicrotask(() => dlg.querySelector<HTMLElement>('[role=tab][aria-selected=true]')?.focus())
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-labelledby="cover-title" onclose={() => { opener?.focus?.(); onClose() }}
  onclick={(e) => { if (e.target === dlg && !stop) dlg.close() }} ondragover={(e) => e.preventDefault()} ondrop={drop}>
  <div class="win">
    <header>
      <div class="ttl"><h2 id="cover-title">{tx('Cover and PV')}</h2><p title={sfw.name(path, name)}>{sfw.name(path, tr(name))}</p></div>
      <button class="iconbtn" aria-label={tx('Close')} onclick={() => dlg.close()}><Icon name="close" /></button>
    </header>
    <div class="tabs" role="tablist" tabindex="-1" onkeydown={tabKey}>
      {#each TABS as t (t.v)}
        <button role="tab" id="cover-tab-{t.v}" aria-controls="cover-pane" aria-selected={tab === t.v} tabindex={tab === t.v ? 0 : -1} disabled={!!stop && tab !== t.v} onclick={() => (tab = t.v)}>{tx(t.label)}</button>
      {/each}
    </div>
    <div class="pane" id="cover-pane" role="tabpanel" aria-labelledby="cover-tab-{tab}" aria-busy={!now && !err}>
      {#if now}
        {#if tab === 'cover'}<CoverPick {path} {now} {dropped} onTaken={() => (dropped = null)} onChanged={changed} onDone={done} onDlsite={askDlsite} onBusy={(s) => (stop = s)} />
        {:else if tab === 'position'}{#key now.cover}<CoverMove {path} {now} onChanged={(s) => { changed(s); onToast(tx('Position saved.')) }} />{/key}
        {:else}<PvPick {path} {now} onChanged={changed} onDlsite={askDlsite} />{/if}
      {:else if err}
        <div class="fail"><p role="alert">{err}</p><button class="btn" onclick={load}>{tx('Try again')}</button></div>
      {/if}
    </div>
  </div>
</dialog>

<style>
  dialog {
    width: min(720px, calc(100vw - 32px)); height: min(660px, calc(100dvh - 32px)); max-height: none; padding: 0; overflow: hidden;
    border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); backdrop-filter: blur(2px); }
  .win { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; padding: 18px 14px 0 22px; }
  .ttl { min-width: 0; }
  h2 { margin: 0; font: 600 18px/1.3 var(--font-display); }
  header p { margin: 2px 0 0; color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tabs { flex: none; display: flex; gap: 22px; margin: 10px 22px 18px; border-bottom: 1px solid var(--border); }
  [role='tab'] { position: relative; height: 40px; padding: 0; border: 0; background: none; color: var(--muted); font-weight: 500; }
  [role='tab']:hover, [role='tab'][aria-selected='true'] { color: var(--text); }
  [role='tab'][aria-selected='true']::after { content: ''; position: absolute; left: 0; right: 0; bottom: -1px; height: 2px; border-radius: 2px; background: var(--accent); }
  .pane { flex: 1; min-height: 0; display: flex; flex-direction: column; }
  .fail { margin: auto; display: grid; justify-items: center; gap: 14px; padding: 22px; text-align: center; color: var(--muted); }
  .fail p { margin: 0; }
  @media (max-width: 767px) {
    /* A sheet: it comes up from the edge the thumb is at. */
    dialog { width: 100vw; max-width: none; height: min(720px, 90dvh); margin: auto 0 0; border-width: 1px 0 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0; }
    header { padding: 16px 10px 0 16px; }
    .tabs { margin: 8px 16px 16px; }
  }
  @media (pointer: coarse) { header .iconbtn { width: 42px; height: 42px; } [role='tab'] { height: 44px; min-width: 40px; } }
</style>
