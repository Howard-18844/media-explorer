<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { blockedTags } from '../lib/blocked.svelte'
  import { keptLists } from '../lib/kept'
  import { whyText, workApi, type SimilarWorks } from '../lib/works'
  import WorkCard from './WorkCard.svelte'

  // Works of the library like this one, each with the reason. Last on the page, so it can arrive
  // after the rest without moving anything.
  let { path, code, onOpen }: { path: string; code: string; onOpen: (e: Entry) => void } = $props()
  let list = $state.raw<SimilarWorks | null>(null)
  let failed = $state(false)
  let width = $state(1024)
  let again = $state(0)

  // The values: a refresh of the same work asks for nothing new, a corrected one does.
  const here = $derived(path)
  const which = $derived(code)
  $effect(() => {
    const p = here
    void which
    void again
    void blockedTags.changed
    failed = false
    list = (keptLists.get('similar:' + p) as SimilarWorks | undefined) ?? null
    let current = true
    workApi.similar(p).then((r) => {
      if (!current) return
      keptLists.put('similar:' + p, r)
      if (JSON.stringify(r) !== JSON.stringify(list)) list = r
    }, () => { if (current && !list) failed = true })
    return () => { current = false }
  })
</script>

<svelte:window bind:innerWidth={width} />

{#if list?.entries.length}
  <section aria-labelledby="similar-title">
    <h2 id="similar-title">{t('Similar works')}</h2>
    <ul>
      {#each list.entries as e (e.path)}<li><WorkCard entry={e} why={whyText(list.why[e.path], e.work)} small={width < 768} {onOpen} /></li>{/each}
    </ul>
  </section>
{:else if failed}
  <p>{t('Similar works did not load.')} <button onclick={() => again++}>{t('Try again')}</button></p>
{/if}

<style>
  section { margin-top: 40px; }
  h2 { margin: 0 0 14px; font: 600 18px/1.25 var(--font-display); letter-spacing: -0.012em; }
  /* The row runs to the edges of the page, so a cut-off card shows there is more. */
  ul { display: grid; grid-auto-flow: column; grid-auto-columns: 164px; gap: 16px; list-style: none; margin: 0 calc(-1 * var(--gutter, 0px)); padding: 2px var(--gutter, 0px) 14px; overflow-x: auto; overscroll-behavior-x: contain; scroll-snap-type: x proximity; scroll-padding: 0 var(--gutter, 0px); }
  @media (pointer: coarse) { ul { scrollbar-width: none; } ul::-webkit-scrollbar { display: none; } }
  li { scroll-snap-align: start; min-width: 0; }
  p { margin: 32px 0 0; color: var(--muted); font-size: 13px; }
  p button { min-height: 40px; padding: 0 4px; border: 0; background: none; color: var(--accent-strong); font-weight: 500; }
  @media (max-width: 767px) { ul { grid-auto-columns: 138px; gap: 12px; } }
</style>
