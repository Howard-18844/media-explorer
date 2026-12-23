<script lang="ts">
  import { tick } from 'svelte'
  import { CHARSETS, readText, split, type TextFile } from '../lib/docs.svelte'
  import type { Entry } from '../lib/api'
  import { nameOf, tipOf } from '../lib/sfw.svelte'
  import DocShell from './DocShell.svelte'
  import Icon from './Icon.svelte'

  let { entry, place, onStep, onClose }: {
    entry: Entry
    place: { index: number; count: number } // among the text files beside it
    onStep: (by: number) => void
    onClose: () => void
  } = $props()

  const SIZES = [13, 15, 17, 19, 22, 26]
  const read = (k: string) => { try { return localStorage.getItem(k) } catch { return null } }
  const keep = (k: string, v: string) => { try { localStorage.setItem(k, v) } catch { /* private mode */ } }
  let size = $state(Math.min(SIZES.length - 1, Math.max(0, Number(read('me.text.size') ?? 2) || 0)))
  let mono = $state(read('me.text.mono') === '1')
  const resize = (by: number) => { size = Math.min(SIZES.length - 1, Math.max(0, size + by)); keep('me.text.size', String(size)) }
  const face = () => { mono = !mono; keep('me.text.mono', mono ? '1' : '0') }

  let charset = $state('')
  let file = $state.raw<TextFile | null>(null)
  let problem = $state('')
  let tries = $state(0)
  let box: HTMLDivElement | undefined = $state()
  $effect(() => {
    const path = entry.path, as = charset
    void tries
    const stop = new AbortController()
    file = null
    problem = ''
    readText(path, as, stop.signal).then(
      (f) => { file = f; box?.scrollTo(0, 0) },
      (e) => { if (!stop.signal.aborted) problem = e.status === 409 ? 'This file is on a drive that is not connected. Connect it and try again.' : 'Could not read this file. Check that it is still there.' })
    return () => stop.abort()
  })

  let find = $state('')
  let at = $state(0)
  const parts = $derived(split(file?.text ?? '', find))
  const found = $derived((parts.length - 1) / 2)
  $effect(() => { void parts; at = 0 })
  $effect(() => {
    void parts
    const i = at
    void tick().then(() => box?.querySelectorAll('mark')[i]?.scrollIntoView({ block: 'center' }))
  })
  const go = (by: number) => { if (found) at = (at + by + found) % found }
  let input: HTMLInputElement | undefined = $state()
  function onKey(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') { e.preventDefault(); input?.select() }
  }
  const chosen = $derived(CHARSETS.find((c) => c.value === file?.charset)?.label ?? file?.charset)
</script>

<DocShell title={nameOf(entry)} tip={tipOf(entry)} {onClose} {onKey}>
  {#snippet tools()}
    <span class="group find">
      <input bind:this={input} bind:value={find} class="field" type="search" placeholder="Find in text" aria-label="Find in text"
        onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); go(e.shiftKey ? -1 : 1) } }} />
      {#if find}
        <span class="num" role="status">{found ? `${at + 1} of ${found}` : 'None'}</span>
        <button class="iconbtn" aria-label="Previous match" disabled={!found} onclick={() => go(-1)}><Icon name="up" /></button>
        <button class="iconbtn" aria-label="Next match" disabled={!found} onclick={() => go(1)}><Icon name="down" /></button>
      {/if}
    </span>
    <span class="group">
      <button class="iconbtn" aria-label="Smaller text" title="Smaller text" disabled={size === 0} onclick={() => resize(-1)}>A−</button>
      <button class="iconbtn" aria-label="Larger text" title="Larger text" disabled={size === SIZES.length - 1} onclick={() => resize(1)}>A+</button>
      <button class="btn mono" aria-pressed={mono} title="Every character the same width" onclick={face}>Mono</button>
    </span>
    <select class="field" aria-label="Encoding" bind:value={charset}>
      {#each CHARSETS as c (c.value)}<option value={c.value}>{c.label}{!c.value && !charset && chosen ? ` (${chosen})` : ''}</option>{/each}
    </select>
    {#if place.count > 1}
      <span class="group step">
        <button class="iconbtn" aria-label="Previous file" title="Previous file" disabled={place.index === 0} onclick={() => onStep(-1)}><Icon name="left" /></button>
        <span class="num">{place.index + 1} / {place.count}</span>
        <button class="iconbtn" aria-label="Next file" title="Next file" disabled={place.index === place.count - 1} onclick={() => onStep(1)}><Icon name="chevron" /></button>
      </span>
    {/if}
  {/snippet}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="page" bind:this={box} tabindex="0" role="region" aria-label="Text">
    {#if problem}
      <p class="note">{problem}</p>
      <button class="btn" onclick={() => tries++}>Try again</button>
    {:else if !file}
      <p class="note">Loading…</p>
    {:else if !file.text}
      <p class="note">This file is empty.</p>
    {:else}
      <pre class:mono style="font-size:{SIZES[size]}px">{#each parts as p, i}{#if i % 2}<mark class:now={(i - 1) / 2 === at}>{p}</mark>{:else}{p}{/if}{/each}</pre>
      {#if file.truncated}<p class="note">Only the first 2 MB is shown. Download the file to read the rest.</p>{/if}
      {#if find && found === 1000}<p class="note">Only the first 1000 matches are marked.</p>{/if}
    {/if}
  </div>
</DocShell>

<style>
  .group { display: flex; align-items: center; gap: 2px; }
  .find { flex: 1 1 200px; min-width: 0; }
  .find input { flex: 1; min-width: 0; height: 40px; }
  select { height: 40px; }
  .iconbtn { min-width: 40px; height: 40px; }
  .mono.btn { height: 40px; }
  .mono.btn[aria-pressed='true'] { color: var(--accent-strong); border-color: var(--accent); }
  .num { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; white-space: nowrap; padding: 0 4px; }
  .page { flex: 1; min-height: 0; overflow: auto; padding: 20px clamp(16px, 5vw, 48px) 40px; }
  pre { max-width: 42em; margin: 0 auto; white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.7; font-family: inherit; }
  pre.mono { max-width: none; font-family: ui-monospace, Consolas, monospace; line-height: 1.5; }
  mark { background: var(--accent-soft); color: inherit; }
  mark.now { background: var(--accent); color: var(--bg); }
  .note { color: var(--muted); text-align: center; }
  .page > .btn { display: flex; margin: 0 auto; }
</style>
