<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { files } from '../lib/files.svelte'
  import type { Entry, TermKind, Work, WorkEdition } from '../lib/api'
  import WorkFinder from './WorkFinder.svelte'
  import WorkFacts from './WorkFacts.svelte'
  import CodeChip from './CodeChip.svelte'
  import TermChip from './TermChip.svelte'
  import FollowNames from './FollowNames.svelte'
  import Editions from './Editions.svelte'
  import Icon from './Icon.svelte'
  import { cards } from '../lib/cards.svelte'
  import { kindLabel, workApi } from '../lib/works'
  import { tr } from '../lib/translate.svelte'
  import { sfw } from '../lib/sfw.svelte'
  import BlockTags from './BlockTags.svelte'

  // What was looked up about a folder or file, and a way to correct it.
  let { work: given, path, own = true, shown = '', page = false, editions = [], onTerm, onChanged, onOpen = () => {} }: {
    work: Work | undefined
    path: string
    own?: boolean // false: the details belong to a folder above, where they are corrected
    shown?: string // the title already on screen, not repeated here
    page?: boolean // on the work's page, whose header has its title, code and facts
    editions?: WorkEdition[]
    onTerm: (kind: TermKind, name: string) => void
    onChanged: () => void
    onOpen?: (e: Entry) => void // another edition
  } = $props()

  // A long listing carries only the names on its cards; the rest is fetched when looked at.
  let full = $state.raw<{ path: string; work: Work } | null>(null)
  const work = $derived(given?.brief && full?.path === path && full.work.code === given.code ? full.work : given)
  $effect(() => {
    if (!given?.brief) return
    const p = path
    let current = true
    workApi.full(p).then((r) => { if (current && r.work) full = { path: p, work: r.work } }, () => {})
    return () => { current = false }
  })

  const secret = $derived(sfw.hides(path)) // SFW mode: nothing that tells what it is
  const FIRST: TermKind[] = ['maker', 'series', 'actor', 'tag']
  const REST: TermKind[] = ['author', 'scenario', 'illust', 'music']
  const rows = (kinds: TermKind[]) => kinds.map((kind) => ({ kind, list: (work?.terms ?? []).filter((t) => t.kind === kind) })).filter((r) => r.list.length && !(secret && (r.kind === 'tag' || r.kind === 'series')))
  const first = $derived(rows(FIRST))
  const rest = $derived(rows(REST))
  // Its titles that are not on screen.
  const others = $derived(!work || secret ? [] : [page ? work.title : '', work.original ?? (tr(work.title) !== work.title ? work.title : ''), work.altTitle ?? ''].filter((t, i, all) => t && t !== shown && all.indexOf(t) === i))

  let finding = $state(false)
  // The value, not the prop: that also changes when the same folder is merely loaded again, which
  // must not close the window.
  const at = $derived(path)
  $effect(() => {
    void at
    finding = false
  })
</script>

{#snippet names(list: ReturnType<typeof rows>)}
  {#each list as r (r.kind)}
    <div class="row">
      <span class="lab">{tx(kindLabel(r.kind, work))}</span>
      <span class="terms">{#each r.list as t (t.name)}<TermChip kind={t.kind} name={t.name} alt={t.alt} {onTerm} />{/each}{#if r.kind === 'tag'}<span class="never"><BlockTags tags={r.list.map((t) => t.name)} /></span>{/if}{#if (r.kind === 'maker' || r.kind === 'actor') && work?.source === 'dlsite'}<FollowNames kind={r.kind} names={r.list.map((t) => t.name)} />{/if}</span>
    </div>
  {/each}
{/snippet}

<div class="work">
  {#if work}
    {#if !page}
      {#if work.title !== shown && !secret}<p class="wt">{tr(work.title)}</p>{/if}
      {#if !secret}<div><CodeChip code={work.code} /></div>{/if}
      <WorkFacts {work} {secret} {onTerm} />
    {/if}
    {@render names(first)}
    {#if editions.length}
      <div class="row"><span class="lab">{tx('Editions')}</span><Editions {editions} {path} site={work.site} {onOpen} /></div>
    {/if}
  {/if}
  {#if work && (rest.length || others.length || own)}
    <button class="more" aria-expanded={cards.more} onclick={() => (cards.more = !cards.more)}>
      {cards.more ? tx('Less') : tx('More details')}<span class="chev" class:on={cards.more}><Icon name="chevron" size={12} /></span>
    </button>
    {#if cards.more}
      <div class="rest">
        {#if others.length}
          <div class="row"><span class="lab">{tx('Also titled')}</span><span class="alts">{#each others as t (t)}<span class="alt" lang={t === work.altTitle ? 'en' : t === work.original || !work.original ? 'ja' : 'zh'}>{t}</span>{/each}</span></div>
        {/if}
        {@render names(rest)}
        {#if own && files.allowed}<button class="btn fix" onclick={() => (finding = true)}>{tx('Wrong details? Find the right ones')}</button>{/if}
      </div>
    {/if}
  {:else if !work && own && files.allowed}
    <button class="btn fix" onclick={() => (finding = true)}>{tx('Find details by title or code')}</button>
  {/if}
  {#if finding}<WorkFinder {path} {work} {onChanged} onClose={() => (finding = false)} />{/if}
</div>

<style>
  .work, .rest { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; font-size: 13px; }
  .rest { animation: me-fade 0.2s var(--ease); }
  .wt { margin: 0; font-weight: 600; font-size: 14px; overflow-wrap: anywhere; }
  .row { display: grid; grid-template-columns: 84px minmax(0, 1fr); gap: 8px; align-items: baseline; }
  .lab { color: var(--muted); font-size: 13px; }
  .terms { display: flex; flex-wrap: wrap; gap: 6px; }
  .never { align-self: center; margin-left: 4px; font-size: 12px; }
  .alts { display: grid; gap: 4px; }
  .alt { overflow-wrap: anywhere; }
  .more { position: relative; justify-self: start; display: inline-flex; align-items: center; gap: 6px; min-height: 28px; padding: 0; border: 0; background: none; color: var(--muted); font-size: 13px; font-weight: 500; }
  .more::after { content: ''; position: absolute; inset: -6px -8px; }
  .more:hover { color: var(--text); }
  .chev { transition: transform 0.2s var(--ease-out); transform: rotate(90deg); }
  .chev.on { transform: rotate(-90deg); }
  .fix { justify-self: start; height: 32px; padding: 0 14px; font-size: 13px; }
  @media (pointer: coarse) { .fix { height: 40px; } .terms { gap: 8px; } }
  @media (max-width: 767px) { .row { grid-template-columns: 64px minmax(0, 1fr); } }
</style>
