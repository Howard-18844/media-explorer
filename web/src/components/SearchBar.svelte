<script lang="ts" module>
  // Whether the filters are out or down to their strip: kept while the page is open.
  let out = true
</script>

<script lang="ts">
  import { tagName, tagWords } from '../lib/tagWords.svelte'
  import { t as tx } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import { smart } from '../lib/smart.svelte'
  import FilterSection from './FilterSection.svelte'
  import FollowNames from './FollowNames.svelte'
  import { onMount } from 'svelte'
  import { fold, loadForms } from '../lib/fold'
  import { blockedTags } from '../lib/blocked.svelte'
  import { settle } from '../lib/sheet'
  import { NO_FILTERS, addTerm, allTerms, applied, searchActive, suggestions, type AllTerms, type Filters, type Section, type Suggestion } from '../lib/search'

  let { q, filters, here, count, total, loading, error, onChange, onSearch, onClose }: {
    q: string
    filters: Filters
    here: string // the folder "this folder only" limits to ('' = not available)
    count: number
    total: number
    loading: boolean
    error: string
    onChange: (f: Filters) => void
    onSearch: (q: string, f: Filters) => void // another search altogether
    onClose: () => void
  } = $props()

  const SECTIONS: { v: Section; label: string }[] = [
    { v: 'tag', label: tx('Tags') }, { v: 'actor', label: tx('Voices') }, { v: 'maker', label: tx('Circles') }, { v: 'rating', label: tx('Rating') },
    { v: 'age', label: tx('Age') }, { v: 'lang', label: tx('Language') }, { v: 'progress', label: tx('Progress') }, { v: 'length', label: tx('Length') },
    { v: 'kind', label: tx('Type') }, { v: 'more', label: tx('More') },
  ]
  let terms = $state.raw<AllTerms | null>(null)
  let forms = $state(0) // the character list has arrived
  onMount(() => { loadForms().then(() => forms++) })
  $effect(() => {
    void blockedTags.changed
    let alive = true
    allTerms().then((t) => { if (alive) terms = t }, () => {})
    return () => { alive = false }
  })

  const chosen = $derived(applied(filters))
  // With exactly one voice or circle chosen, it can be followed from here.
  const followable = $derived.by(() => {
    const l = filters.terms.flatMap((f) => (f.kind === 'actor' || f.kind === 'maker' ? [{ kind: f.kind, name: f.name }] : []))
    return l.length === 1 ? l[0] : null
  })
  const used = (s: Section) => chosen.filter((a) => a.section === s).length
  const on = $derived(searchActive(q, filters))
  const hints = $derived.by((): Suggestion[] => { void forms; return terms && q.trim() ? suggestions(q, terms, fold) : [] })
  const pickHint = (h: Suggestion) => onSearch('', addTerm(filters, h.kind, h.name))
  const clear = () => onChange({ ...NO_FILTERS })

  // On a phone the filters are a sheet under the results. It takes its place in the page once it
  // rests, so it never covers a result; while it moves the results already have the room behind it.
  let phone = $state(false)
  let open = $state(out)
  let section = $state<Section | null>(null)
  $effect(() => { out = open })
  onMount(() => {
    if (smart.edit) { section = 'saved'; open = true } // a smart playlist is being made or changed
    const mq = matchMedia('(max-width: 767px), (max-height: 520px)') // as in the styles below
    const set = () => { phone = mq.matches; if (phone) section ??= 'tag' }
    set()
    mq.addEventListener('change', set)
    return () => mq.removeEventListener('change', set)
  })
  function pick(s: Section) {
    section = section === s && !phone ? null : s
  }

  let sheet: HTMLElement | undefined = $state()
  let roomH = $state(600) // of the whole search page
  let stripH = $state(76)
  // Out, it leaves a row of covers in sight, also on a small phone with the player bar showing.
  const sheetH = $derived(Math.max(stripH + 90, Math.min(350, Math.round(roomH * 0.48), roomH - 250)))
  const drop = $derived(sheetH - stripH) // how far down it goes
  $effect(() => {
    const room = sheet?.offsetParent
    if (!room) return
    const ro = new ResizeObserver(() => (roomH = room.clientHeight))
    ro.observe(room)
    return () => ro.disconnect()
  })
  let y = $state(0) // where the finger has it, 0 is out
  let held = $state(false)
  let resting = $state(true)
  const shift = $derived(held ? y : open ? 0 : drop)
  let restTimer: ReturnType<typeof setTimeout> | undefined
  onMount(() => () => clearTimeout(restTimer))
  function go(o: boolean) {
    open = o
    resting = false
    clearTimeout(restTimer)
    restTimer = setTimeout(() => (resting = true), 340)
  }

  let from = { id: -1, x: 0, y: 0, at: 0 }
  let last: { y: number; t: number }[] = []
  let moved = false // the press under way became a drag: not a tap on what lies under it
  function down(e: PointerEvent) {
    moved = false
    if (!phone || e.button !== 0) return
    const now = sheet ? new DOMMatrix(getComputedStyle(sheet).transform).m42 : 0 // it may still be on its way
    from = { id: e.pointerId, x: e.clientX, y: e.clientY, at: now }
    last = [{ y: e.clientY, t: e.timeStamp }]
  }
  function move(e: PointerEvent) {
    if (e.pointerId !== from.id) return
    const d = e.clientY - from.y
    if (!moved) {
      if (Math.abs(d) < 6 || Math.abs(d) < Math.abs(e.clientX - from.x)) return
      moved = held = true
      resting = false
      clearTimeout(restTimer)
      from.y = e.clientY
      ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    }
    const to = from.at + e.clientY - from.y
    y = to < 0 ? to / 4 : to > drop ? drop + (to - drop) / 4 : to // it gives a little past its ends
    last = [...last.filter((p) => e.timeStamp - p.t < 90), { y: e.clientY, t: e.timeStamp }]
  }
  function up(e: PointerEvent) {
    if (e.pointerId !== from.id) return
    from.id = -1
    if (!held) return
    const a = last[0], b = last[last.length - 1]
    const speed = b.t > a.t && e.timeStamp - b.t < 90 ? (b.y - a.y) / (b.t - a.t) : 0
    go(settle(y, drop, speed))
    held = false
  }
  function stopClick(e: MouseEvent) {
    if (moved && e.detail > 0) { e.preventDefault(); e.stopPropagation() } // detail 0: a key, not the finger
  }
  function key(e: KeyboardEvent) {
    if (e.key === 'ArrowDown' && open) go(false)
    else if (e.key === 'ArrowUp' && !open) go(true)
    else return
    e.preventDefault()
  }
</script>

<div class="head">
  <h2>{q.trim() ? tx('Results for “{q}”', { q: q.trim() }) : tx('Search')}</h2>
  <span class="meta" class:busy={loading && on && !error} role="status" aria-live="polite">
    {#if error}<span class="err">{error}</span>
    {:else if !on}{tx('Type above, or choose filters.')}
    {:else if loading && !total}{tx('Searching…')}
    {:else}{tx(total === 1 ? '{n} result' : '{n} results', { n: total.toLocaleString() })}{#if total > count}<span class="cut">{tx(', the first {n} shown', { n: count })}</span>{/if}{/if}
  </span>
  {#if !phone}<button class="tab saved" aria-expanded={section === 'saved'} aria-controls="filters" onclick={() => pick('saved')}>{smart.edit ? tx('Smart playlist') : tx('Saved')}</button>{/if}
  <button class="iconbtn close" aria-label={tx('Close search')} title={tx('Close search')} onclick={onClose}><Icon name="close" size={17} /></button>
  {#if q.trim()}
    <div class="hints" role="group" aria-label={tx('Suggestions')}>
      {#each hints as h (h.kind + h.name)}
        <button class="opt" title={h.kind === 'tag' ? tagWords.others(h.name) : h.alt} onclick={() => pickHint(h)}><small>{h.what}</small>{h.kind === 'tag' ? tagName(h.name) : h.name}<i>{h.count}</i></button>
      {:else}<span class="none">{terms ? tx('No tag, voice or circle has this in its name.') : ''}</span>{/each}
    </div>
  {/if}
</div>

{#if phone}<div class="room" style:height="{resting && open ? sheetH : stripH}px"></div>{/if}

<section class="sheet" class:phone class:held bind:this={sheet} aria-label={tx('Filters')}
  style={phone ? `height:${sheetH}px; transform:translate3d(0, ${shift}px, 0)` : undefined}>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="top" onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up} onclickcapture={stopClick}>
    <div class="strip" bind:offsetHeight={stripH}>
      {#if phone}
        <button class="grip" aria-label={open ? tx('Hide the filters') : tx('Show the filters')} aria-expanded={open} aria-controls="filters" onclick={() => go(!open)} onkeydown={key}><span></span></button>
      {/if}
      <div class="line">
        <div class="chosen" role="group" aria-label={tx('Filters in use')}>
          {#each chosen as a (a.key)}
            <button class="opt in" class:out={a.out} aria-label={tx(a.out ? 'Remove not {name}' : 'Remove {name}', { name: a.label })} onclick={() => onChange(a.without)}>
              <span class="what">{a.out ? tx('Not ') : ''}{a.label}</span><Icon name="close" size={12} />
            </button>
          {:else}<span class="none">{tx('No filters in use')}</span>{/each}
        </div>
        {#if followable}{#key followable.kind + followable.name}<FollowNames kind={followable.kind} names={[followable.name]} />{/key}{/if}
        {#if chosen.length > 1}<button class="clear" onclick={clear}>{tx('Clear')}</button>{/if}
        {#if phone}
          <button class="iconbtn turn" class:open aria-label={open ? tx('Hide the filters') : tx('Show the filters')} aria-expanded={open} aria-controls="filters" onclick={() => go(!open)}><Icon name="chevron" size={17} /></button>
        {/if}
      </div>
    </div>
    <div class="tabs" role="group" aria-label={tx('Kinds of filters')} inert={phone && !open}>
      {#each SECTIONS as s (s.v)}
        {@const n = used(s.v)}
        <button class="tab" aria-expanded={section === s.v} aria-controls="filters" onclick={() => pick(s.v)}>{tx(s.label)}{#if n}<b>{n}</b>{/if}</button>
      {/each}
      {#if phone}<button class="tab" aria-expanded={section === 'saved'} aria-controls="filters" onclick={() => pick('saved')}>{smart.edit ? tx('Smart playlist') : tx('Saved')}</button>{/if}
    </div>
  </div>
  <div class="body" id="filters" class:shut={!section} inert={phone && !open}>
    {#if section}{#key section}<FilterSection {section} {q} {filters} {terms} {forms} {here} {on} {onChange} {onSearch} />{/key}{/if}
  </div>
</section>

<style>
  .head { flex: none; display: grid; grid-template-columns: minmax(0, 1fr) auto auto; gap: 2px 8px; align-items: center; padding: 14px 16px 0; }
  .saved { grid-column: 2; grid-row: 1 / span 2; }
  .close { grid-column: 3; grid-row: 1 / span 2; width: 40px; height: 40px; }
  h2 { margin: 0; font: 600 18px/1.3 var(--font-display); letter-spacing: -0.01em; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .meta { color: var(--muted); font-size: 13px; line-height: 18px; font-variant-numeric: tabular-nums; transition: opacity 0.2s var(--ease); }
  /* A search that answers at once never shows that it was busy. */
  .meta.busy { opacity: 0.45; transition-delay: 0.3s; }
  .err { color: var(--danger); }
  .none { color: var(--muted); font-size: 13px; }
  .hints { grid-column: 1 / -1; display: flex; align-items: center; gap: 6px; height: 40px; margin: 4px -16px 0; padding: 0 16px; overflow: auto hidden; scrollbar-width: none; }
  .hints small { color: var(--muted); font-size: 12px; }

  .sheet { flex: none; display: flex; flex-direction: column; border-bottom: 1px solid var(--border); }
  .top { flex: none; }
  .strip { padding: 8px 16px 0; }
  .line { display: flex; align-items: center; gap: 8px; min-height: 34px; }
  .chosen { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
  .clear { flex: none; height: 32px; padding: 0 8px; border: 0; border-radius: var(--radius-sm); background: none; color: var(--muted); font-size: 13px; font-weight: 500; }
  .clear:hover { color: var(--text); background: var(--hover); }
  .opt {
    flex: none; display: inline-flex; align-items: center; gap: 7px; max-width: 100%; height: 32px; padding: 0 12px; border: 1px solid var(--border-strong); border-radius: 999px;
    background: transparent; color: var(--text); font-size: 13px; font-weight: 500; white-space: nowrap;
  }
  .opt i { color: var(--muted); font-style: normal; font-size: 12px; font-variant-numeric: tabular-nums; }
  .opt:hover { background: var(--hover); }
  .opt.in { padding-right: 9px; background: var(--accent-soft); border-color: transparent; color: var(--accent-strong); }
  .opt.in:hover { border-color: var(--accent); }
  .opt.out { background: var(--selected); color: var(--text); }
  .what { overflow: hidden; text-overflow: ellipsis; }

  .tabs { display: flex; flex-wrap: wrap; gap: 2px; padding: 6px 8px 8px; }
  .tab { flex: none; display: inline-flex; align-items: center; gap: 6px; height: 34px; padding: 0 9px; border: 0; border-radius: var(--radius-sm); background: none; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  .tab:hover { background: var(--hover); color: var(--text); }
  .tab[aria-expanded='true'] { background: var(--selected); color: var(--text); }
  .tab b { min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: var(--accent-soft); color: var(--accent-strong); font-size: 11px; font-weight: 600; line-height: 18px; text-align: center; font-variant-numeric: tabular-nums; }
  /* As tall for every kind of filter, so the results stay where they are while one is chosen. */
  .body { height: min(212px, 30vh - 40px); border-top: 1px solid var(--border); }
  .body.shut { display: none; }

  @media (max-width: 767px), (max-height: 520px) {
    /* One line: what is above the results is taken from them. */
    .head { padding: 0 8px 0 16px; }
    .meta { grid-column: 2; text-align: right; }
    .close { grid-row: 1; }
    .cut { display: none; }
    .hints { margin: 4px -8px 0 -16px; height: 44px; }
    .hints .opt { height: 40px; }
    .room { flex: none; order: 2; }
    .sheet {
      position: absolute; left: 0; right: 0; bottom: 0; z-index: 5; background: var(--surface); border: 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0;
      box-shadow: var(--shadow-lg), inset 0 1px 0 var(--border-strong); transition: transform 0.32s var(--ease-out);
    }
    /* What shows when it is pulled a little past its place. */
    .sheet::after { content: ''; position: absolute; top: 100%; left: 0; right: 0; height: 90px; background: var(--surface); }
    .sheet.held { transition: none; }
    .top { touch-action: pan-x; }
    .strip { padding: 0 6px 6px 14px; }
    .grip { display: grid; place-items: center; width: 100%; height: 22px; margin-left: -4px; padding: 0; border: 0; background: none; touch-action: none; }
    .grip span { width: 36px; height: 4px; border-radius: 4px; background: var(--faint); }
    .line { min-height: 42px; gap: 4px; }
    /* The strip keeps to one line; more filters than fit are swiped into view. */
    .chosen { flex-wrap: nowrap; overflow: auto hidden; scrollbar-width: none; align-self: stretch; -webkit-mask-image: linear-gradient(90deg, #000 calc(100% - 20px), transparent); mask-image: linear-gradient(90deg, #000 calc(100% - 20px), transparent); padding-right: 16px; }
    .chosen .opt { height: 40px; max-width: 220px; }
    .clear { height: 40px; }
    .turn { width: 40px; height: 40px; }
    .turn :global(svg) { transform: rotate(-90deg); transition: transform 0.25s var(--ease-out); }
    .turn.open :global(svg) { transform: rotate(90deg); }
    .tabs { flex-wrap: nowrap; padding: 0 10px 6px; overflow: auto hidden; scrollbar-width: none; }
    .tab { height: 40px; padding: 0 12px; font-size: 14px; }
    .body { flex: 1; min-height: 0; height: auto; }
  }
</style>
