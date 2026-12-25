<script lang="ts">
  import { tagName, tagWords } from '../lib/tagWords.svelte'
  import { t as tx } from '../lib/i18n.svelte'
  import type { TermCount, TermKind } from '../lib/api'
  import { fold } from '../lib/fold'
  import { AGES, KINDS, LENGTHS, PICKS, PROGRESS, cycleTerm, langLabel, termState, toggled, type AllTerms, type Filters, type Range, type Section } from '../lib/search'
  import SavedSearches from './SavedSearches.svelte'
  import BlockTags from './BlockTags.svelte'

  // The choices of one kind of filter, in the search page.
  let { section, q, filters, terms, forms, here, on, onChange, onSearch }: {
    section: Section
    q: string
    filters: Filters
    terms: AllTerms | null
    forms: number
    here: string
    on: boolean // something is searched for
    onChange: (f: Filters) => void
    onSearch: (q: string, f: Filters) => void
  } = $props()

  const MAIN: TermKind[] = ['tag', 'actor', 'maker']
  // Release dates, series and the like only show once some work has them.
  const others = $derived(PICKS.filter((p) => !MAIN.includes(p.kind) && terms?.[p.list]?.length))
  let other = $state<TermKind | null>(null)
  const pick = $derived(PICKS.find((p) => p.kind === (section === 'more' ? (other ?? others[0]?.kind) : section)))
  let find = $state('')
  const SHOWN = 80 // the rest is a few typed letters away
  const options = $derived.by((): TermCount[] => {
    if (!pick || !terms) return []
    void forms
    const f = fold(find.trim())
    return terms[pick.list].filter((t) => !f || (pick.kind === 'tag' ? tagWords.all(t.name) : [t.name, t.alt ?? '']).some((n) => fold(n).includes(f)))
  })
  const anyKind = $derived(pick?.kind === 'tag' || pick?.kind === 'actor' ? pick.kind : null)
  const isAny = $derived(!!anyKind && filters.any.includes(anyKind))

  const nums = (from: number, to: number, step: number) => Array.from({ length: Math.round((to - from) / step) + 1 }, (_, i) => from + i * step)
  function setEnd(k: 'stars' | 'rating' | 'minutes', end: keyof Range, v: number) {
    const r = { ...filters[k], [end]: v > 0 && Number.isFinite(v) ? v : 0 }
    if (r.from && r.to && r.from > r.to) r[end === 'from' ? 'to' : 'from'] = v // the end just set wins
    onChange({ ...filters, [k]: r })
  }
  const sameLength = (r: Range) => filters.minutes.from === r.from && filters.minutes.to === r.to
</script>

{#snippet choice(on: boolean, label: string, set: () => void, n: number | undefined = undefined)}
  <button class="opt" class:in={on} aria-pressed={on} onclick={set}>{label}{#if n !== undefined}<i>{n.toLocaleString()}</i>{/if}</button>
{/snippet}

{#snippet range(k: 'stars' | 'rating', title: string, steps: number[])}
  <div class="row">
    <span class="lab">{title}</span>
    <select class="field" aria-label={tx('{title}, from', { title })} value={filters[k].from} onchange={(e) => setEnd(k, 'from', Number(e.currentTarget.value))}>
      <option value={0}>{tx('Any')}</option>{#each steps as s (s)}<option value={s}>{s}</option>{/each}
    </select>
    <span class="to">{tx('to')}</span>
    <select class="field" aria-label={tx('{title}, up to', { title })} value={filters[k].to} onchange={(e) => setEnd(k, 'to', Number(e.currentTarget.value))}>
      <option value={0}>{tx('Any')}</option>{#each steps as s (s)}<option value={s}>{s}</option>{/each}
    </select>
  </div>
{/snippet}

<div class="sec" class:list={!!pick && section !== 'more'}>
  {#if section === 'saved'}
    <SavedSearches {q} {filters} {here} {on} {onSearch} />
  {:else if section === 'rating'}
    {@render range('stars', tx('My stars'), nums(1, 5, 1))}
    {@render range('rating', 'DLsite', nums(1, 5, 0.5))}
  {:else if section === 'age'}
    <div class="opts">{#each AGES as a (a.v)}{@render choice(filters.ages.includes(a.v), tx(a.label), () => onChange({ ...filters, ages: toggled(filters.ages, a.v) }), terms ? (terms.ages.find((t) => t.name === a.v)?.count ?? 0) : undefined)}{/each}</div>
    <p class="hint">{tx('As DLsite rates a work. JAV counts as adults only.')}</p>
  {:else if section === 'lang'}
    <div class="opts">
      {#each terms?.langs ?? [] as l (l.name)}{@render choice(filters.langs.includes(l.name), langLabel(l.name), () => onChange({ ...filters, langs: toggled(filters.langs, l.name) }), l.count)}{/each}
    </div>
    {#if terms && !terms.langs.length}<p class="hint">{tx('No language is known yet. It comes with the details from DLsite, while nobody uses the app.')}</p>{/if}
  {:else if section === 'progress'}
    <div class="opts">{#each PROGRESS as p (p.v)}{@render choice(filters.progress.includes(p.v), tx(p.label), () => onChange({ ...filters, progress: toggled(filters.progress, p.v) }))}{/each}</div>
  {:else if section === 'length'}
    <div class="opts">{#each LENGTHS as l (l.label)}{@render choice(sameLength(l.r), tx(l.label), () => onChange({ ...filters, minutes: sameLength(l.r) ? { from: 0, to: 0 } : l.r }))}{/each}</div>
    <div class="row">
      <span class="lab">{tx('Minutes')}</span>
      <input class="field num" type="number" inputmode="numeric" min="0" placeholder={tx('Any')} aria-label={tx('Minutes, from')} value={filters.minutes.from || ''} onchange={(e) => setEnd('minutes', 'from', Number(e.currentTarget.value))} />
      <span class="to">{tx('to')}</span>
      <input class="field num" type="number" inputmode="numeric" min="0" placeholder={tx('Any')} aria-label={tx('Minutes, up to')} value={filters.minutes.to || ''} onchange={(e) => setEnd('minutes', 'to', Number(e.currentTarget.value))} />
    </div>
    <p class="hint">{tx('Of a folder, everything in it counts together.')}</p>
  {:else if section === 'kind'}
    <div class="opts">{#each KINDS as k (k.v)}{@render choice(filters.kinds.includes(k.v), tx(k.label), () => onChange({ ...filters, kinds: toggled(filters.kinds, k.v) }))}{/each}</div>
    <p class="hint">{tx('Remembered for the next search. None chosen means everything.')}</p>
  {:else}
    {#if section === 'more'}
      <div class="opts plain">
        {@render choice(filters.favorite, tx('Favourites'), () => onChange({ ...filters, favorite: !filters.favorite }))}
        {@render choice(filters.subs, tx('Has subtitles'), () => onChange({ ...filters, subs: !filters.subs }))}
        {#if here}{@render choice(filters.here, tx('This folder only'), () => onChange({ ...filters, here: !filters.here }))}{/if}
      </div>
    {/if}
    {#if pick}
      <div class="tools">
        {#if section === 'more'}
          <select class="field" aria-label={tx('Look through')} value={pick.kind} onchange={(e) => { other = e.currentTarget.value as TermKind; find = '' }}>
            {#each others as p (p.kind)}<option value={p.kind}>{tx(p.label)}</option>{/each}
          </select>
        {/if}
        <input class="field find" type="search" placeholder={tx('Find in {name}', { name: tx(pick.label).toLowerCase() })} aria-label={tx('Find in {name}', { name: tx(pick.label).toLowerCase() })} autocomplete="off" spellcheck="false" bind:value={find} />
        {#if anyKind}
          {@const k = anyKind}
          <div class="seg" role="group" aria-label={tx('With several chosen')}>
            <button aria-pressed={!isAny} onclick={() => onChange({ ...filters, any: filters.any.filter((x) => x !== k) })}>{tx('All of them')}</button>
            <button aria-pressed={isAny} onclick={() => { if (!isAny) onChange({ ...filters, any: [...filters.any, k] }) }}>{tx('Any')}</button>
          </div>
        {/if}
      </div>
      <div class="opts scroll">
        {#each options.slice(0, SHOWN) as t (t.name)}
          {@const s = termState(filters, pick.kind, t.name)}
          <button class="opt" class:in={s === 'in'} class:out={s === 'out'} aria-pressed={s !== ''} title={pick.kind === 'tag' ? tagWords.others(t.name) : t.alt} onclick={() => onChange(cycleTerm(filters, pick.kind, t.name))}>
            {s === 'out' ? tx('Not ') : ''}{pick.kind === 'tag' ? tagName(t.name) : t.name}<i>{t.count.toLocaleString()}</i>
          </button>
        {:else}
          {#if terms}<p class="hint">{find ? tx('Nothing by that name.') : tx('None yet. They appear as details are found.')}</p>{/if}
        {/each}
        {#if options.length > SHOWN}<p class="hint wide">{tx('{n} more. Type to find them.', { n: (options.length - SHOWN).toLocaleString() })}</p>{/if}
        {#if section === 'tag' && options.length}
          <p class="hint wide">{tx('Tap a tag again to leave it out of the results.')} {#if filters.tags.length + filters.notTags.length}<BlockTags tags={[...filters.tags, ...filters.notTags]} />{/if}</p>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  .sec { height: 100%; display: flex; flex-direction: column; gap: 12px; padding: 12px 16px; overflow: auto; overscroll-behavior: contain; animation: me-fade 0.16s var(--ease); }
  .sec.list { overflow: hidden; padding-bottom: 0; gap: 10px; }
  .sec:not(.list) .scroll { flex: none; overflow: visible; }
  .tools, .row { flex: none; display: flex; align-items: center; gap: 8px; }
  .find { flex: 0 1 280px; min-width: 0; }
  .lab { width: 72px; color: var(--muted); font-size: 13px; }
  .to { color: var(--muted); font-size: 13px; }
  .row select, .num { width: 88px; font-variant-numeric: tabular-nums; }
  .hint { margin: 0; color: var(--muted); font-size: 13px; line-height: 1.45; max-width: 60ch; }
  .hint.wide { flex-basis: 100%; max-width: none; }
  .opts { flex: none; display: flex; flex-wrap: wrap; gap: 6px; }
  .scroll { flex: 1; min-height: 0; align-content: flex-start; margin: 0 -16px; padding: 0 16px 14px; overflow: auto; overscroll-behavior: contain; }
  .opt {
    display: inline-flex; align-items: center; gap: 7px; max-width: 100%; min-height: 32px; padding: 4px 12px; border: 1px solid var(--border-strong); border-radius: 999px;
    background: transparent; color: var(--text); font-size: 13px; font-weight: 500; text-align: left; overflow-wrap: anywhere;
  }
  .opt i { flex: none; color: var(--muted); font-style: normal; font-size: 12px; font-variant-numeric: tabular-nums; }
  .opt:hover { background: var(--hover); }
  .opt:active { background: var(--selected); }
  .opt.in { background: var(--accent-soft); border-color: transparent; color: var(--accent-strong); }
  .opt.in i { color: inherit; }
  .opt.out { background: var(--selected); border-color: transparent; }
  .seg { flex: none; display: flex; gap: 2px; margin-left: auto; padding: 3px; border-radius: 999px; background: var(--surface-3); }
  .seg button { height: 28px; padding: 0 12px; border: 0; border-radius: 999px; background: none; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  .seg button[aria-pressed='true'] { background: var(--bg); color: var(--text); box-shadow: var(--shadow-sm); }
  @media (max-width: 767px), (max-height: 520px) {
    .opt { min-height: 40px; padding: 6px 14px; font-size: 14px; }
    .opts { gap: 8px; }
    /* The sheet may be low: everything in it scrolls together. */
    .sec.list { overflow: auto; }
    .scroll { flex: none; overflow: visible; }
    .field { height: 40px; font-size: 16px; }
    .find { flex: 1; }
    .seg button { height: 34px; }
  }
</style>
