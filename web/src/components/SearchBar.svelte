<script lang="ts">
  import Icon from './Icon.svelte'
  import { onMount } from 'svelte'
  import { api, type TermCount, type TermKind, type TermLists } from '../lib/api'
  import { fold, loadForms } from '../lib/fold'
  import { NO_FILTERS, PICKS, cycleTerm, dropTerm, searchActive, termState, type Filters } from '../lib/search'

  let { q, filters, here, count, truncated, loading, error, onChange, onClose }: {
    q: string
    filters: Filters
    here: string // the folder "this folder only" limits to ('' = not available)
    count: number
    truncated: boolean
    loading: boolean
    error: string
    onChange: (f: Filters) => void
    onClose: () => void
  } = $props()

  const KINDS = [
    { v: 'dir', label: 'Folders' }, { v: 'video', label: 'Videos' }, { v: 'audio', label: 'Audio' },
    { v: 'image', label: 'Pictures' }, { v: 'subtitle', label: 'Subtitles' }, { v: 'other', label: 'Other files' },
  ]
  let terms = $state<TermLists | null>(null)
  let forms = $state(0) // the character list has arrived
  onMount(() => { loadForms().then(() => forms++); api.terms().then((t) => (terms = t), () => {}) })

  // Series, music and the like only show once some work has them.
  const picks = $derived(PICKS.filter((p) => ['tag', 'actor', 'maker'].includes(p.kind) || terms?.[p.list]?.length))
  let open = $state<TermKind | null>(null)
  let find = $state('')
  const SHOWN = 80 // the rest is a few typed letters away
  const pick = $derived(PICKS.find((p) => p.kind === open))
  const options = $derived.by((): TermCount[] => {
    if (!pick || !terms) return []
    void forms
    const f = fold(find.trim())
    return terms[pick.list].filter((t) => !f || fold(t.name).includes(f) || (!!t.alt && fold(t.alt).includes(f)))
  })
  const active = $derived([
    ...filters.tags.map((name) => ({ kind: 'tag' as TermKind, name, out: false })),
    ...filters.notTags.map((name) => ({ kind: 'tag' as TermKind, name, out: true })),
    ...filters.terms.map((t) => ({ kind: t.kind as TermKind, name: t.name, out: false })),
    ...(filters.released ? [{ kind: 'month' as TermKind, name: filters.released, out: false }] : []),
  ])
  const drop = (a: (typeof active)[number]) => onChange(dropTerm(filters, a.kind, a.name))
  const toggleKind = (k: string) => onChange({ ...filters, kinds: filters.kinds.includes(k) ? filters.kinds.filter((x) => x !== k) : [...filters.kinds, k] })
  const WATCHED = [{ v: '', label: 'All' }, { v: 'no', label: 'Not watched' }, { v: 'yes', label: 'Watched' }] as const
  const on = $derived(searchActive(q, filters))
</script>

<div class="sbar">
  <div class="head">
    <h2>{q.trim() ? `Results for “${q.trim()}”` : 'Search'}</h2>
    <span class="meta" role="status" aria-live="polite">
      {#if error}<span class="err">{error}</span>
      {:else if !on}Type something, or pick a tag, a person or a circle.
      {:else if loading}Searching…
      {:else}{count} {count === 1 ? 'result' : 'results'}{truncated ? ' (showing the first ' + count + ')' : ''}{/if}
    </span>
    <button class="iconbtn close" aria-label="Close search" onclick={onClose}><svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg></button>
  </div>

  <div class="line" role="group" aria-label="Show">
    <button class="pill" aria-pressed={filters.kinds.length === 0} onclick={() => onChange({ ...filters, kinds: [] })}>Everything</button>
    {#each KINDS as k (k.v)}<button class="pill" aria-pressed={filters.kinds.includes(k.v)} onclick={() => toggleKind(k.v)}>{k.label}</button>{/each}
  </div>

  <div class="line">
    {#each picks as p (p.kind)}
      <button class="pill drop" aria-expanded={open === p.kind} onclick={() => { open = open === p.kind ? null : p.kind; find = '' }}>{p.label}<span class="dn"><Icon name="chevron" size={11} /></span></button>
    {/each}
    <select class="field" aria-label="Watched" value={filters.watched} onchange={(e) => onChange({ ...filters, watched: e.currentTarget.value as Filters['watched'] })}>
      {#each WATCHED as w (w.v)}<option value={w.v}>{w.label}</option>{/each}
    </select>
    <select class="field" aria-label="Your rating" value={filters.stars} onchange={(e) => onChange({ ...filters, stars: Number(e.currentTarget.value) })}>
      <option value={0}>Any rating</option>
      {#each [5, 4, 3, 2, 1] as n (n)}<option value={n}>{'★'.repeat(n)}{n < 5 ? ' or more' : ''}</option>{/each}
    </select>
    <button class="pill" aria-pressed={filters.favorite} onclick={() => onChange({ ...filters, favorite: !filters.favorite })}>Favourites</button>
    <button class="pill" aria-pressed={filters.here && !!here} disabled={!here} title={here ? 'Only ' + here + ' and its subfolders' : 'Open a folder to limit the search to it'}
      onclick={() => onChange({ ...filters, here: !filters.here })}>This folder only</button>
  </div>

  {#if pick}
    <div class="picker">
      <input class="field" type="search" placeholder="Find in {pick.label.toLowerCase()}" aria-label="Find in {pick.label.toLowerCase()}" bind:value={find} />
      {#if open === 'tag'}<p class="hint">Tap once to want a tag, twice to rule it out.</p>{/if}
      <div class="opts">
        {#each options.slice(0, SHOWN) as t (t.name)}
          {@const s = termState(filters, pick.kind, t.name)}
          <button class="opt" class:in={s === 'in'} class:out={s === 'out'} aria-pressed={s !== ''} onclick={() => onChange(cycleTerm(filters, pick.kind, t.name))}>
            {s === 'out' ? '− ' : ''}{t.name}{#if t.alt}<small>{t.alt}</small>{/if}<i>{t.count}</i>
          </button>
        {:else}
          <p class="hint">{terms ? (find ? 'Nothing by that name.' : 'None yet. They appear as details are found.') : 'Loading…'}</p>
        {/each}
      </div>
      {#if options.length > SHOWN}<p class="hint">{options.length - SHOWN} more. Type to narrow them down.</p>{/if}
    </div>
  {/if}

  {#if active.length}
    <div class="line chosen" aria-label="Chosen filters">
      {#each active as a (a.kind + a.out + a.name)}
        <button class="opt in" class:out={a.out} aria-label="Remove {a.name}" onclick={() => drop(a)}>{a.out ? '− ' : ''}{a.name} ×</button>
      {/each}
      <button class="clear" onclick={() => onChange({ ...NO_FILTERS, kinds: filters.kinds })}>Clear</button>
    </div>
  {/if}
</div>

<style>
  .dn { display: inline-block; vertical-align: -1px; margin-left: 5px; transform: rotate(90deg); }
  .sbar { flex: none; display: grid; gap: 10px; padding: 14px 16px 12px; border-bottom: 1px solid var(--border); max-height: 65%; overflow: auto; }
  .head { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 2px 8px; align-items: center; }
  .close { grid-column: 2; grid-row: 1 / span 2; }
  h2 { margin: 0; font: 600 18px/1.2 var(--font-display); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .meta, .hint { color: var(--muted); font-size: 12px; }
  .hint { margin: 0; }
  .err { color: var(--danger); }
  .line { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
  .pill, .line select { height: 30px; font-size: 13px; }
  .pill { padding: 0 12px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--muted); font-weight: 600; white-space: nowrap; }
  .pill:hover:not(:disabled) { background: var(--hover); }
  .pill[aria-pressed='true'], .pill[aria-expanded='true'] { background: var(--selected); color: var(--text); border-color: transparent; }
  .picker { display: grid; gap: 8px; padding: 10px; border: 1px solid var(--border); border-radius: var(--radius); background: var(--surface); }
  .opts { display: flex; flex-wrap: wrap; gap: 6px; max-height: 220px; overflow: auto; }
  .opt { display: inline-flex; align-items: center; gap: 6px; min-height: 30px; padding: 0 10px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--text); font-size: 13px; text-align: left; }
  .opt small, .opt i { color: var(--muted); font-style: normal; font-size: 11px; }
  .opt:hover { background: var(--hover); }
  .opt.in { background: var(--accent-soft); border-color: var(--accent); color: var(--accent-strong); }
  .opt.out { background: color-mix(in srgb, var(--danger) 16%, transparent); border-color: var(--danger); color: var(--danger); }
  .clear { background: none; border: 0; color: var(--muted); font-size: 13px; text-decoration: underline; }
</style>
