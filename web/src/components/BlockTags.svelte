<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { onDestroy, tick } from 'svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import { tagName } from '../lib/tagWords.svelte'
  import { setOverlay } from '../lib/overlay'

  // "Never show…" beside tags: puts some of them on the list of tags the user never wants to see.
  let { tags }: { tags: string[] } = $props()

  let open = $state(false)
  let error = $state('')
  let dlg: HTMLDialogElement | undefined = $state()
  async function show() {
    open = true
    error = ''
    await tick()
    setOverlay(true)
    dlg?.showModal()
  }
  function closed() {
    setOverlay(false)
    open = false
  }
  onDestroy(() => { if (open) setOverlay(false) })
  async function set(tag: string, on: boolean) {
    error = ''
    try { await blockedTags.set(tag, on) } catch (e) { error = (e as Error).message || tx('That was not saved. Try again.') }
  }
</script>

<button class="link" onclick={show}>{tx('Never show a tag…')}</button>
{#if open}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <dialog bind:this={dlg} aria-labelledby="block-title" onclose={closed} onclick={(e) => { if (e.target === dlg) dlg?.close() }}>
    <div class="in">
      <h2 id="block-title">{tx('Never show a tag')}</h2>
      <p>{tx('Works with a tag you turn on here are left out of lists, searches and suggestions. Settings has the whole list.')}</p>
      <ul>
        {#each tags as t (t)}
          <li><label><span>{tagName(t)}</span><input type="checkbox" role="switch" checked={blockedTags.has(t)} onchange={(e) => set(t, e.currentTarget.checked)} /></label></li>
        {/each}
      </ul>
      {#if error}<p class="err" role="alert">{error}</p>{/if}
      <button class="btn primary" onclick={() => dlg?.close()}>{tx('Done')}</button>
    </div>
  </dialog>
{/if}

<style>
  .link { padding: 0; border: 0; background: none; color: var(--muted); font-size: inherit; text-decoration: underline; text-underline-offset: 2px; }
  .link:hover { color: var(--text); }
  dialog {
    width: min(420px, calc(100vw - 32px)); max-height: min(560px, calc(100dvh - 48px)); padding: 0; border: 1px solid var(--border); border-radius: var(--radius-lg);
    background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg); overflow: hidden;
  }
  dialog[open] { display: flex; }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); backdrop-filter: blur(2px); }
  .in { flex: 1; min-width: 0; min-height: 0; display: flex; flex-direction: column; gap: 10px; padding: 22px; }
  h2 { margin: 0; font: 600 18px/1.2 var(--font-display); }
  p { margin: 0; color: var(--muted); font-size: 13px; line-height: 1.5; }
  ul { flex: 1; min-height: 0; overflow: auto; list-style: none; margin: 0; padding: 0; }
  li { border-bottom: 1px solid var(--border); }
  li:last-child { border: 0; }
  label { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-height: 44px; cursor: pointer; font-size: 14px; font-weight: 500; }
  label span { min-width: 0; overflow-wrap: anywhere; }
  .btn { align-self: flex-end; }
  input { appearance: none; flex: none; width: 38px; height: 22px; margin: 0; border-radius: 999px; background: var(--border-strong); position: relative; cursor: pointer; transition: background 0.15s var(--ease); }
  input::after { content: ''; position: absolute; top: 3px; left: 3px; width: 16px; height: 16px; border-radius: 50%; background: #fff; transition: transform 0.15s var(--ease); }
  input:checked { background: var(--accent); }
  input:checked::after { transform: translateX(16px); }
  /* On a phone it comes from below, within the thumb's reach. */
  @media (max-width: 639px) {
    dialog { width: 100vw; max-width: none; margin: auto 0 0; border-width: 1px 0 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0; }
    .in { padding-bottom: calc(22px + env(safe-area-inset-bottom)); }
    .btn { align-self: stretch; justify-content: center; height: 44px; }
  }
</style>
