<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { t as tx } from '../lib/i18n.svelte'
  import { files } from '../lib/files.svelte'
  import { tick, untrack } from 'svelte'
  import { api, type Entry, type TermKind } from '../lib/api'
  import { actions } from '../lib/actions.svelte'
  import { seriesId } from '../lib/nav'
  import { player } from '../lib/player.svelte'
  import { nameOf, sfw } from '../lib/sfw.svelte'
  import { leftOut, nextEpisode, seriesApi, type Episode, type SeriesView } from '../lib/series'
  import { playable } from '../lib/playlist'
  import { fmtTime } from '../lib/time'
  import ContextMenu from './ContextMenu.svelte'
  import Icon from './Icon.svelte'
  import RowThumb from './RowThumb.svelte'
  import SeriesPreview from './SeriesPreview.svelte'
  import TermChip from './TermChip.svelte'

  // A series: its episodes down the left, a preview of the one pointed at on the right; on a
  // phone one column, where a tapped episode opens in place. at is a folder, or ':series/<id>'.
  let { at, onPlay, onOpen, onTerm, onFolders, onRest, onDeleted }: {
    at: string
    onPlay: (episodes: Episode[], i: number, title: string) => void
    onOpen: (e: Entry) => void
    onTerm: (kind: TermKind, name: string) => void
    onFolders: (path: string) => void
    onRest: (path: string) => void // look at the files that are in no episode
    onDeleted: () => void
  } = $props()

  let view = $state.raw<SeriesView | null>(null)
  let error = $state('')
  let here = $state.raw<Entry[]>([]) // everything in a detected series' folder
  let sel = $state(0) // the episode previewed (phone: opened; -1 none)
  let menu = $state<{ x: number; y: number } | null>(null)
  let list: HTMLOListElement | undefined = $state()

  const media = matchMedia('(max-width: 767px)')
  let narrow = $state(media.matches)
  $effect(() => {
    const change = () => (narrow = media.matches)
    media.addEventListener('change', change)
    return () => media.removeEventListener('change', change)
  })

  const episodes = $derived((view?.episodes ?? []).filter((e) => !e.entry.blocked))
  const title = $derived(view ? sfw.name(episodes[0]?.entry.path ?? at, view.title) : '')
  // A detected series takes only the episodes of its folder; the rest must not vanish silently.
  const rest = $derived(view?.auto ? leftOut(here, view.episodes, at) : '')
  const total = $derived(episodes.reduce((n, e) => n + e.durationMs, 0))
  const next = $derived(nextEpisode(episodes))
  const playLabel = $derived.by(() => {
    const e = episodes[next]
    if (!e) return tx('Play')
    if (e.progress > 0 && !e.watched) return tx('Resume episode {n}', { n: e.number })
    if (e.watched) return tx('Play again')
    return next > 0 ? tx('Play episode {n}', { n: e.number }) : tx('Play')
  })

  let asked = 0
  async function load() {
    const n = ++asked
    const id = seriesId(at)
    try {
      const v = await (id !== null ? seriesApi.get(id) : seriesApi.at(at))
      await sfw.know(v.episodes.map((e) => e.entry))
      if (n !== asked) return
      const first = !view
      view = v
      error = ''
      // All files too, which a folder's page does not list; without them there is just no last line.
      if (v.auto) void api.ls(at).then((l) => { if (n === asked) here = l.entries }, () => {})
      if (first) sel = narrow ? -1 : Math.max(0, nextEpisode(v.episodes.filter((e) => !e.entry.blocked)))
    } catch (e) {
      if (n === asked) error = (e as Error).message || tx('Could not load this series.')
    }
  }
  // Again after it is edited, and after the player closes: what was watched may have changed.
  $effect(() => {
    void actions.seriesChanged
    if (!player.viewOpen) untrack(load)
  })

  function play(i: number) {
    if (i >= 0) onPlay(episodes, i, title)
  }
  async function move(i: number) {
    if (i < 0 || i >= episodes.length) return
    if (!narrow) sel = i
    await tick()
    list?.querySelectorAll<HTMLButtonElement>('.row')[i]?.focus()
  }
  function key(e: KeyboardEvent, i: number) {
    if (e.key === 'Enter') play(i)
    else if (e.key === 'ArrowDown') void move(i + 1)
    else if (e.key === 'ArrowUp') void move(i - 1)
    else return
    e.preventDefault()
    e.stopPropagation()
  }
  const terms = (e: Entry, ...kinds: TermKind[]) => (e.work?.terms ?? []).filter((t) => kinds.includes(t.kind)).slice(0, 12)

  async function remove() {
    if (!view?.id || !confirm(tx('Delete the series “{title}”? The folders and files stay.', { title }))) return
    try {
      await seriesApi.remove(view.id)
      actions.seriesChanged++
      onDeleted()
    } catch (e) {
      error = (e as Error).message
    }
  }
  const items = $derived([
    { label: tx('Edit'), hidden: !files.allowed || !view?.id, action: () => (actions.series = { kind: 'edit', id: view!.id!, name: view!.title, entries: view!.episodes.map((e) => e.entry) }) },
    { label: tx('Show as folders'), hidden: !files.allowed || !view?.auto, action: () => onFolders(at) },
    { label: tx('Delete series'), hidden: !files.allowed || !view?.id, action: () => void remove() },
  ])
</script>

{#snippet detail(e: Episode, i: number)}
  {#key e.entry.path}<SeriesPreview episode={e} />{/key}
  <h2>{nameOf(e.entry)}</h2>
  <div class="chips">
    {#each terms(e.entry, 'maker', 'actor', 'tag') as t (t.kind + t.name)}<TermChip kind={t.kind} name={t.name} alt={t.alt} {onTerm} />{/each}
  </div>
  <div class="acts">
    <button class="btn" disabled={!playable(e.files).length} onclick={() => play(i)}><Icon name="play" fill />{tx('Play')}</button>
    <button class="btn" disabled={e.entry.offline} onclick={() => onOpen(e.entry)}>{tx('Open')}</button>
  </div>
{/snippet}

<div class="series">
  {#if !view}
    <p class="note" role={error ? 'alert' : 'status'}>{error || tx('Loading…')} {#if error}<button class="btn" onclick={load}>{tx('Try again')}</button>{/if}</p>
  {:else}
    <header>
      <div class="head">
        <h1>{title}</h1>
        <p>{episodes.length} {episodes.length === 1 ? tx('episode') : tx('episodes')}{total ? ` · ${fmtTime(total)}` : ''}</p>
      </div>
      <button class="btn primary" disabled={next < 0} onclick={() => play(next)}><Icon name="play" fill />{playLabel}</button>
      {#if items.some((i) => !i.hidden)}<button class="iconbtn" aria-label={tx('More')} title={tx('More')} aria-haspopup="menu" onclick={(e) => { const r = e.currentTarget.getBoundingClientRect(); menu = { x: r.right - 200, y: r.bottom + 4 } }}><Icon name="dots" /></button>{/if}
    </header>
    {#if error}<p class="note" role="alert">{error}</p>{/if}
    {#if !episodes.length}<p class="note">{tx('No episodes to show. Use More to change the series.')}</p>{/if}
    <div class="body">
      <ol bind:this={list}>
        {#each episodes as e, i (e.entry.path)}
          <li class:on={sel === i}>
            <button class="row" aria-expanded={narrow ? sel === i : undefined} aria-current={!narrow && sel === i}
              onclick={() => (narrow ? (sel = sel === i ? -1 : i) : play(i))} onkeydown={(ev) => key(ev, i)}
              onpointerenter={(ev) => { if (!narrow && ev.pointerType === 'mouse') sel = i }} onfocus={() => { if (!narrow) sel = i }}>
              <RowThumb entry={e.entry} />
              <span class="num">{e.number}</span>
              <span class="what">
                <span class="name" lang={jaLang(nameOf(e.entry))}>{nameOf(e.entry)}</span>
                <span class="sub">{e.entry.offline ? tx('Offline') : e.durationMs ? fmtTime(e.durationMs) : ''}</span>
                {#if e.progress > 0 && !e.watched}<span class="bar" role="progressbar" aria-label={tx('Watched so far')} aria-valuenow={Math.round(e.progress * 100)}><i style="width:{e.progress * 100}%"></i></span>{/if}
              </span>
              {#if e.watched}<span class="done" title={tx('Watched')}><Icon name="check" /><span class="sr">{tx('Watched')}</span></span>{/if}
            </button>
            {#if narrow && sel === i}<div class="inline">{@render detail(e, i)}</div>{/if}
          </li>
        {/each}
        {#if rest}<li><button class="row rest" onclick={() => onRest(at)}><Icon name="folder" /><span class="what">{rest}</span><Icon name="chevron" /></button></li>{/if}
      </ol>
      {#if !narrow && episodes[sel]}<aside>{@render detail(episodes[sel], sel)}</aside>{/if}
    </div>
  {/if}
</div>
{#if menu}<ContextMenu x={menu.x} y={menu.y} {items} onClose={() => (menu = null)} />{/if}

<style>
  .series { height: 100%; overflow: auto; padding: 16px; }
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; margin-bottom: 16px; }
  .head { flex: 1; min-width: 200px; }
  h1 { margin: 0; font: 600 24px/1.25 var(--font-display); overflow-wrap: anywhere; }
  header p { margin: 4px 0 0; color: var(--muted); }
  .btn { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 40px; }
  header .iconbtn { width: 40px; height: 40px; }
  .note { color: var(--muted); }
  .body { display: flex; align-items: flex-start; gap: 24px; }
  ol { flex: 1; min-width: 0; list-style: none; margin: 0; padding: 0; }
  aside { position: sticky; top: 0; width: min(420px, 45%); display: grid; gap: 12px; }
  .row { width: 100%; min-height: 56px; display: flex; align-items: center; gap: 12px; padding: 6px 8px; border: 0; border-radius: var(--radius-sm); background: transparent; color: inherit; text-align: left; }
  .row:hover, li.on .row { background: var(--hover); }
  .rest { color: var(--muted); }
  .num { flex: none; min-width: 2ch; color: var(--muted); font-variant-numeric: tabular-nums; }
  .what { flex: 1; min-width: 0; display: grid; gap: 2px; }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sub { color: var(--muted); font-size: 13px; }
  .bar { height: 3px; border-radius: 999px; background: var(--selected); overflow: hidden; }
  .bar i { display: block; height: 100%; background: var(--accent); }
  .done { color: var(--muted); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  .inline { display: grid; gap: 12px; padding: 8px 8px 16px; }
  h2 { margin: 0; font: 600 16px/1.3 var(--font-display); overflow-wrap: anywhere; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .acts { display: flex; gap: 8px; }
  @media (max-width: 767px) { .series { padding: 12px; } }
</style>
