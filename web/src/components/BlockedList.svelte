<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import Icon from './Icon.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import { tagName, tagWords } from '../lib/tagWords.svelte'
  import { allTerms } from '../lib/search'
  import type { TermCount } from '../lib/api'

  // The tags never to be shown, in Settings.
  let known = $state.raw<TermCount[]>([])
  let text = $state('')
  let error = $state('')
  onMount(() => {
    void blockedTags.load()
    allTerms().then((t) => (known = t.tags), () => {})
  })
  async function set(tag: string, on: boolean) {
    error = ''
    try { await blockedTags.set(tag, on) } catch (e) { error = (e as Error).message || tx('That was not saved. Try again.') }
  }
  function add(e: SubmitEvent) {
    e.preventDefault()
    if (!text.trim()) return
    const all = tagWords.namesOf(text)
    text = ''
    void (async () => { for (const t of all) await set(t, true) })()
  }
</script>

<div class="wrap">
  <span class="name">{tx('Tags never to show')}</span>
  <span class="hint">{tx('Works with one of these are left out of lists, searches and suggestions. A list says how many it leaves out and can show them.')}</span>
  <form onsubmit={add}>
    <input class="field" list="blocked-known" placeholder={tx('Add a tag')} aria-label={tx('Tag never to show')} autocomplete="off" bind:value={text} />
    <datalist id="blocked-known">{#each new Set(known.map((t) => tagName(t.name))) as t (t)}<option value={t}></option>{/each}</datalist>
    <button class="btn" disabled={!text.trim()}>{tx('Add')}</button>
  </form>
  {#if error}<p class="err" role="alert">{error}</p>{/if}
  {#if blockedTags.names.length}
    <div class="tags">
      {#each blockedTags.names as t (t)}<button class="tag" aria-label={tx('Show {name} again', { name: tagName(t) })} title={tx('Show it again')} onclick={() => set(t, false)}>{tagName(t)}<Icon name="close" size={12} /></button>{/each}
    </div>
  {/if}
</div>

<style>
  .wrap { display: grid; gap: 6px; padding: 12px 16px 14px; border-top: 1px solid var(--border); }
  .name { font-size: 14px; font-weight: 600; }
  .hint { color: var(--muted); font-size: 13px; line-height: 1.4; }
  form { display: flex; gap: 8px; margin-top: 4px; }
  .field { flex: 1; min-width: 0; max-width: 320px; }
  form .btn { height: 34px; }
  .tags { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; }
  .tag { display: inline-flex; align-items: center; gap: 7px; min-height: 32px; padding: 4px 10px 4px 12px; border: 0; border-radius: 999px; background: var(--selected); font-size: 13px; font-weight: 500; text-align: left; overflow-wrap: anywhere; }
  .tag:hover { background: var(--border-strong); }
  @media (max-width: 639px) { .field, form .btn { height: 40px; } .field { font-size: 16px; max-width: none; } .tag { min-height: 40px; } }
</style>
