<script lang="ts">
  import { folderOf, isHome, isLibrary } from '../lib/nav'
  let { path, error = $bindable(''), libName = '', onGo }: {
    path: string; error?: string; libName?: string; onGo: (p: string) => void
  } = $props()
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
  // A successful navigation (path change) closes the editor.
  let last: string | undefined
  $effect(() => {
    if (last !== undefined && path !== last) editing = false
    last = path
  })
</script>

<div class="wrap">
  {#if isHome(path)}
    <div class="crumbs lib"><span class="seg">Home</span></div>
  {:else if isLibrary(path)}
    <div class="crumbs lib"><span class="seg">Libraries</span><span class="sep">›</span><span class="seg">{libName}</span></div>
  {:else if editing}
    <input bind:this={input} bind:value={text} onkeydown={key} onblur={() => { editing = false; error = '' }}
      class="edit" aria-label="Path" aria-invalid={error ? 'true' : 'false'} />
  {:else}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="crumbs" onclick={(e) => { if (e.target === e.currentTarget) edit() }}>
      {#each segs as s, i (s.path)}
        {#if i > 0}<span class="sep">›</span>{/if}
        <button class="seg" onclick={() => onGo(s.path)}>{s.name}</button>
      {/each}
    </div>
  {/if}
  {#if error}<div class="error" role="alert">{error}</div>{/if}
</div>

<style>
  .wrap { position: relative; flex: 1; min-width: 0; }
  .crumbs, .edit { width: 100%; height: 34px; padding: 0 6px; background: var(--surface-2); border: 1px solid var(--border); border-radius: var(--radius-sm); }
  .crumbs:hover { border-color: var(--border-strong); }
  .edit:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .crumbs { display: flex; align-items: center; gap: 2px; overflow: hidden; white-space: nowrap; cursor: text; }
  .edit[aria-invalid="true"] { border-color: var(--danger); }
  .crumbs.lib { cursor: default; }
  .seg { background: transparent; border: 0; padding: 3px 7px; border-radius: var(--radius-sm); font-weight: 500; }
  .seg:last-child { color: var(--text); font-weight: 600; }
  .seg:hover { background: var(--hover); }
  .sep { color: var(--muted); }
  .crumbs.lib .seg:hover { background: transparent; }
  /* A phone's toolbar has no room left for the path; it would only show as a sliver. */
  /* The wrapper stays (zero width) so a path error can still show below it. */
  @media (max-width: 479px) {
    .wrap { flex: 0 0 0; }
    .crumbs, .edit { display: none; }
    .error { white-space: nowrap; }
  }
  .error { position: absolute; top: 36px; left: 0; z-index: 5; padding: 4px 8px; background: var(--surface-2); border: 1px solid var(--danger); border-radius: var(--radius-sm); color: var(--danger); font-size: 12px; }
</style>
