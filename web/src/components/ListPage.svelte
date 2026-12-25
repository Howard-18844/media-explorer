<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { t as tx } from '../lib/i18n.svelte'
  import { docs, isDoc } from '../lib/docs.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { api, type Entry, type PlaylistInfo } from '../lib/api'
  import { ruleWords, type Rule } from '../lib/search'
  import type { SmartEdit } from '../lib/smart.svelte'
  import Icon from './Icon.svelte'
  import { PLAYLISTS, playlistId, playlistLoc } from '../lib/nav'
  import { player } from '../lib/player.svelte'
  import { playable } from '../lib/playlist'
  import { fmtTime } from '../lib/time'
  import { untrack } from 'svelte'
  import { keptLists } from '../lib/kept'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import Empty from './Empty.svelte'

  // All playlists, one playlist, or the play history: lists kept in their own order.
  let { loc, onGo, onOffline, onToast, onRule }: {
    loc: string
    onGo: (loc: string) => void
    onOffline: (location: string) => void
    onToast: (message: string) => void
    onRule: (edit: SmartEdit) => void // make or change a smart playlist, on the search page
  } = $props()

  let lists = $state<PlaylistInfo[]>([])
  let entries = $state.raw<Entry[]>([])
  let title = $state('')
  let rule = $state.raw<Rule | undefined>() // of a playlist that fills itself
  let gone = $state(0) // files of the playlist that can't be found right now
  let ready = $state(false)
  let error = $state('')
  let newName = $state('')
  const id = $derived(playlistId(loc))
  type Shown = { lists: PlaylistInfo[]; entries: Entry[]; title: string; gone: number; rule?: Rule }
  let shownAt = $state('') // the location the lists above belong to
  $effect(() => { if (shownAt) keptLists.put(shownAt, { lists, entries, title, gone, rule } satisfies Shown) })
  let seq = 0
  let during: ((e: Entry) => Entry)[] = [] // changes made while a list is on its way
  async function load(at: string) {
    const s = ++seq
    during = []
    const pl = playlistId(at)
    try {
      if (at === PLAYLISTS) {
        const l = await api.playlists()
        if (s === seq) lists = l
      } else {
        const r = pl !== null ? await api.playlist(pl) : { name: tx('History'), count: 0, ...(await api.history()) }
        if (s !== seq) return
        entries = during.reduce((l, change) => l.map(change), r.entries)
        title = r.name
        rule = 'rule' in r ? (r.rule as Rule | undefined) : undefined
        gone = Math.max(0, r.count - r.entries.length)
      }
      if (s === seq) { error = ''; shownAt = at }
    } catch (e) {
      if (s === seq) error = (e as Error).message || tx('Could not load this list.')
    }
    if (s === seq) ready = true
  }
  $effect(() => {
    const at = loc
    const k = keptLists.get(at) as Shown | undefined
    untrack(() => {
      shownAt = ''
      ready = !!k
      lists = k?.lists ?? []
      entries = k?.entries ?? []
      title = k?.title ?? ''
      gone = k?.gone ?? 0
      rule = k?.rule
      error = ''
    })
    void load(at)
  })

  // For Layout: a file was added somewhere, or an entry changed.
  export function reload() { void queue.then(() => load(loc)) }
  export function patch(change: (e: Entry) => Entry) {
    during.push(change)
    entries = entries.map(change)
  }

  const tracks = $derived(playable(entries))
  // Nothing to show: then only one message, without counts or buttons that could do nothing.
  const empty = $derived(ready && !error && (loc === PLAYLISTS ? !lists.length : !entries.length))
  const total = $derived(entries.reduce((n, e) => n + (e.durationMs ?? 0), 0))
  function play(list: Entry[], i: number, shuffle = false) {
    if (shuffle) player.setShuffle(true)
    void player.play(list, i, { folder: '', title })
  }
  function open(e: Entry) {
    const i = tracks.findIndex((t) => t.path === e.path)
    if (i >= 0) play(tracks, i)
    else if (e.offline) onOffline(e.location || e.path.split('/')[0])
    else if (isDoc(e)) docs.show(e, entries)
  }
  // Changes show at once and are sent one after the other; a refused one loads the list again.
  let queue: Promise<unknown> = Promise.resolve()
  function arrange(next: Entry[], change: { remove?: string[]; move?: string; after?: string }) {
    if (id === null) return
    const to = id
    entries = next
    const s = ++seq // a list still on its way predates this
    queue = queue.then(() => api.setPlaylist(to, change)).then(
      () => { if (s === seq) void load(playlistLoc(to)) },
      () => {
        onToast(tx('Could not save that. Try again.'))
        if (id === to) void load(playlistLoc(to))
      })
  }
  function move(i: number, by: number) {
    const next = [...entries]
    const [e] = next.splice(i, 1)
    next.splice(i + by, 0, e)
    arrange(next, { move: e.path, after: next[i + by - 1]?.path ?? '' })
  }
  async function attempt(f: () => Promise<unknown>) {
    try { await f() } catch (e) { onToast((e as Error).message || tx('That did not work. Try again.')) }
  }
  const create = () => attempt(async () => {
    const p = await api.createPlaylist(newName)
    newName = ''
    onGo(playlistLoc(p.id))
  })
  // Renaming and the two "are you sure" steps happen in the page: the Android app shows no browser pop-ups.
  let renaming = $state<string | null>(null)
  let sure = $state(false)
  $effect(() => { void loc; renaming = null; sure = false })
  const rename = () => {
    const name = renaming?.trim()
    if (!name || id === null) return
    const to = id
    void attempt(async () => { await api.setPlaylist(to, { name }); title = name; renaming = null })
  }
  const remove = () => {
    if (!sure) { sure = true; return }
    const to = id
    void attempt(async () => {
      if (to !== null) { await api.deletePlaylist(to); onGo(PLAYLISTS) } else { await api.clearHistory(); entries = []; sure = false }
    })
  }
</script>

{#snippet createForm()}
  <form onsubmit={(e) => { e.preventDefault(); if (newName.trim()) void create() }}>
    <input class="field" placeholder={tx('New playlist')} aria-label={tx('New playlist name')} maxlength="100" required bind:value={newName} />
    <button class="btn primary">{tx('Create')}</button>
  </form>
  <p class="new"><button class="btn" type="button" onclick={() => onRule({ id: null, name: '', rule: null })}><Icon name="wand" size={16} /> {tx('New smart playlist')}</button></p>
{/snippet}

<div class="page" class:empty data-scroll>
  {#if loc === PLAYLISTS}
    {#if empty}
      <Empty icon="list">
        <p>{tx('No playlists yet. Use “Add to playlist” on a file or folder, or start one here.')}</p>
        {@render createForm()}
      </Empty>
    {:else}
      {@render createForm()}
    {/if}
    {#if error}<p class="none" role="alert">{error}</p>{/if}
    <ul>
      {#each lists as l (l.id)}
        <li><button class="row" onclick={() => onGo(playlistLoc(l.id))}>
          <span class="th">{#if l.smart}<Icon name="wand" size={20} />{:else}<KindIcon kind="audio" size={20} />{/if}</span>
          <span class="txt"><span class="name">{l.name}</span><span class="sub">{l.smart ? tx('Fills itself') : `${l.count} ${l.count === 1 ? tx('file') : tx('files')}`}</span></span>
        </button></li>
      {/each}
    </ul>
  {:else}
    {#if renaming !== null}
      <form onsubmit={(e) => { e.preventDefault(); rename() }}>
        <input class="field" aria-label={tx('Playlist name')} maxlength="100" bind:value={renaming} />
        <button class="btn primary" disabled={!renaming.trim()}>{tx('Save')}</button>
        <button class="btn" type="button" onclick={() => (renaming = null)}>{tx('Cancel')}</button>
      </form>
    {:else if id !== null}<h1>{title || tx('Playlist')}</h1>{/if}
    {#if rule}
      <p class="rule"><Icon name="wand" size={16} /><span>{tx('Fills itself')}{tx(': ')}{ruleWords(rule, (p) => sfw.beside(p, p.split('/').pop())).join(' · ')}</span></p>
    {/if}
    {#if ready && !error && !empty}<p class="sub">{tx(entries.length === 1 ? '{n} file' : '{n} files', { n: entries.length })}{total ? ' · ' + fmtTime(total) : ''}{gone ? ' · ' + tx('{n} can\'t be found right now', { n: gone }) : ''}</p>{/if}
    {#if !empty || id !== null}
      <div class="acts">
        {#if !empty}
          <button class="btn primary" disabled={!tracks.length} onclick={() => play(tracks, 0)}>{tx('Play')}</button>
          <button class="btn" disabled={tracks.length < 2} onclick={() => play(tracks, Math.floor(Math.random() * tracks.length), true)}>{tx('Shuffle')}</button>
        {/if}
        {#if id !== null && rule}<button class="btn" onclick={() => onRule({ id, name: title, rule: rule! })}>{tx('Edit')}</button>{/if}
        {#if id !== null}<button class="btn" onclick={() => (renaming = title)}>{tx('Rename')}</button>{/if}
        <button class="btn" class:danger={sure} onclick={remove}>
          {sure ? (id !== null ? tx('Delete this playlist?') : tx('Clear it all?')) : id !== null ? tx('Delete') : tx('Clear')}
        </button>
        {#if sure}<button class="btn" onclick={() => (sure = false)}>{tx('Keep')}</button>{/if}
      </div>
    {/if}
    {#if error}<p class="none" role="alert">{error}</p>
    {:else if empty}
      {#if rule}<Empty icon="list"><p>{tx('Nothing matches its rule right now.')}</p></Empty>
      {:else if id !== null}<Empty icon="list"><p>{tx('Nothing in here yet. Use “Add to playlist” on a file or folder.')}</p></Empty>
      {:else}<Empty icon="clock"><p>{tx('Nothing played yet. Play a video or a song and it is listed here.')}</p></Empty>{/if}
    {/if}
    <ol>
      {#each entries as e, i (e.path)}
        <li class:off={e.offline}>
          <button class="row" aria-current={player.current?.path === e.path ? 'true' : undefined} onclick={() => open(e)}>
            <span class="th">{#if e.thumb}<ThumbImg url={e.thumb + '&v=256'} kind={e.kind} iconSize={20} />{:else}<KindIcon kind={e.kind} size={20} />{/if}</span>
            <span class="txt">
              <span class="name" lang={jaLang(nameOf(e))} title={tipOf(e)}>{nameOf(e)}</span>
              <span class="sub" title={sfw.beside(e.path, e.location)}>{sfw.beside(e.path, e.location?.split('/').pop())}{e.offline ? tx(' · offline') : ''}</span>
            </span>
            <span class="dur">{e.durationMs ? fmtTime(e.durationMs) : ''}</span>
          </button>
          {#if id !== null && !rule}
            <button class="iconbtn" aria-label={tx('Move up')} title={tx('Move up')} disabled={i === 0} onclick={() => move(i, -1)}><svg viewBox="0 0 16 16"><path d="M4 10l4-4 4 4" /></svg></button>
            <button class="iconbtn" aria-label={tx('Move down')} title={tx('Move down')} disabled={i === entries.length - 1} onclick={() => move(i, 1)}><svg viewBox="0 0 16 16"><path d="M4 6l4 4 4-4" /></svg></button>
            <button class="iconbtn" aria-label={tx('Remove from playlist')} title={tx('Remove from playlist')} onclick={() => arrange(entries.filter((x) => x.path !== e.path), { remove: [e.path] })}><svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg></button>
          {/if}
        </li>
      {/each}
    </ol>
  {/if}
</div>

<style>
  .page { height: 100%; overflow: hidden auto; padding: 16px clamp(16px, 4vw, 40px) 40px; }
  /* The message of an empty list takes the middle of what is left. */
  .page.empty { display: flex; flex-direction: column; }
  .page.empty > :global(.nothing) { flex: 1; min-height: auto; }
  .page.empty form { justify-content: center; }
  .page.empty > :global(.nothing form) { max-width: 360px; margin: 0; }
  h1 { margin: 0 0 8px; font: 600 28px/1.2 var(--font-display); letter-spacing: -0.022em; word-break: break-word; }
  .sub { margin: 0; color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  form, .acts { display: flex; flex-wrap: wrap; gap: 8px; margin: 16px 0; max-width: 480px; }
  form .field { flex: 1; min-width: 160px; }
  .danger { color: var(--danger); border-color: var(--danger); }
  ul, ol { list-style: none; margin: 0; padding: 0; max-width: 900px; }
  li { display: flex; align-items: center; }
  li.off { opacity: 0.55; }
  .row {
    flex: 1; min-width: 0; min-height: 56px; display: flex; align-items: center; gap: 12px; padding: 6px 8px;
    border: 0; border-radius: var(--radius-sm); background: transparent; color: inherit; text-align: left;
  }
  .row:hover { background: var(--hover); }
  .row[aria-current] { background: var(--selected); }
  .th { flex: none; width: 56px; aspect-ratio: 4 / 3; border-radius: 5px; overflow: hidden; background: var(--surface-3); display: grid; place-items: center; }
  .th :global(img) { object-fit: cover; }
  .txt { flex: 1; min-width: 0; display: grid; }
  .name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .dur { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .none { color: var(--muted); }
  .new { margin: -8px 0 16px; }
  .new .btn { display: inline-flex; align-items: center; gap: 6px; }
  .page.empty .new, .page.empty > :global(.nothing .new) { margin: 8px 0 0; text-align: center; }
  .rule { display: flex; gap: 8px; margin: 0 0 8px; max-width: 900px; color: var(--muted); font-size: 13px; line-height: 1.45; overflow-wrap: anywhere; }
  .rule :global(svg) { flex: none; margin-top: 2px; }
  @media (max-width: 767px) {
    .btn, form .field { height: 40px; }
    .new .btn { min-height: 40px; }
    li .iconbtn { width: 40px; height: 40px; }
  }
</style>
