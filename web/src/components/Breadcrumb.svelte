<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { tick } from 'svelte'
  import { sfw } from '../lib/sfw.svelte'
  import { ASK, DRIVES, LOG, folderOf, isFavorites, isHome, isLibrary, isListPage, seriesId, surpriseIn, STATS, TRENDING } from '../lib/nav'
  let { path, error = $bindable(''), libName = '', onGo }: {
    path: string; error?: string; libName?: string; onGo: (p: string) => void
  } = $props()
  const page = $derived(isHome(path) ? t('Home') : isFavorites(path) || isListPage(path) || seriesId(path) !== null ? t('My list') : surpriseIn(path) !== null ? t('Surprise me') : { [DRIVES]: t('Drives'), [TRENDING]: t('DLsite ranking'), [ASK]: t('Help me choose'), [STATS]: t('Statistics'), [LOG]: t('What happened') }[path])
  let editing = $state(false)
  let text = $state('')
  let input = $state<HTMLInputElement>()
  const segs = $derived(
    folderOf(path).split('/').filter(Boolean).map((name, i, a) => ({ name, path: a.slice(0, i + 1).join('/') })),
  )
  function edit() {
    text = folderOf(path)
    editing = true
    queueMicrotask(() => {
      input?.focus()
      input?.select()
    })
  }
  function key(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault()
      const target = text.trim().replace(/^\/+|\/+$/g, '')
      if (target === folderOf(path)) {
        editing = false
        error = ''
      } else onGo(target)
    } else if (e.key === 'Escape') {
      editing = false
      error = ''
    }
  }
  // A long path scrolls sideways: start with the open folder in view, its parent peeking in before it.
  let row = $state<HTMLDivElement>()
  $effect(() => {
    void segs
    const el = row
    if (!el) return
    tick().then(() => {
      const last = el.lastElementChild as HTMLElement | null
      if (last) el.scrollLeft = Math.max(0, last.offsetLeft - el.offsetLeft - 56)
    })
  })
  // A successful navigation (path change) closes the editor.
  let last: string | undefined
  $effect(() => {
    if (last !== undefined && path !== last) editing = false
    last = path
  })
</script>

<div class="wrap">
  {#if page}
    <div class="crumbs lib"><span class="seg">{page}</span></div>
  {:else if isLibrary(path)}
    <div class="crumbs lib"><span class="seg">{t('Libraries')}</span><span class="sep">›</span><span class="seg">{libName}</span></div>
  {:else if editing}
    <input bind:this={input} bind:value={text} onkeydown={key} onblur={() => { editing = false; error = '' }}
      class="edit" aria-label={t('Path')} aria-invalid={error ? 'true' : 'false'} />
  {:else}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="crumbs" bind:this={row} onclick={(e) => { if (e.target === e.currentTarget) edit() }}>
      {#each segs as s, i (s.path)}
        {#if i > 0}<span class="sep">›</span>{/if}
        <button class="seg" onclick={() => onGo(s.path)}>{sfw.name(s.path, s.name)}</button>
      {/each}
    </div>
  {/if}
  {#if error}<div class="error" role="alert">{error}</div>{/if}
</div>

<style>
  .wrap { position: relative; flex: 1; min-width: 0; }
  .crumbs, .edit { width: 100%; height: 34px; padding: 0 6px; background: transparent; border: 1px solid transparent; border-radius: var(--radius-sm); }
  .crumbs:hover { background: var(--hover); }
  .edit:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .crumbs { display: flex; align-items: center; gap: 2px; overflow-x: auto; overflow-y: hidden; white-space: nowrap; cursor: text; scrollbar-width: none; position: relative; }
  .crumbs::-webkit-scrollbar { display: none; }
  .edit[aria-invalid="true"] { border-color: var(--danger); }
  .crumbs.lib { cursor: default; }
  .seg { flex: none; background: transparent; border: 0; padding: 3px 7px; border-radius: var(--radius-sm); font-weight: 500; color: var(--muted); font-size: 14px; }
  .seg:last-child { color: var(--text); font-weight: 600; }
  .seg:hover { background: var(--hover); }
  .sep { color: var(--faint); }
  .crumbs.lib .seg:hover { background: transparent; }
  /* On a phone this is the title of the page. */
  @media (max-width: 767px) { .crumbs, .edit { height: 44px; } .seg { font-size: 16px; } .crumbs.lib .seg:first-child:last-child { font-size: 19px; letter-spacing: -0.012em; } }
  /* A phone has room for where you are only; Back does the rest. */
  @media (max-width: 767px) {
    .seg:not(:last-child), .sep { display: none; }
    .seg:last-child { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  }
  .error { position: absolute; top: 36px; left: 0; z-index: 5; padding: 4px 8px; background: var(--surface-2); border: 1px solid var(--danger); border-radius: var(--radius-sm); color: var(--danger); font-size: 12px; }
</style>
