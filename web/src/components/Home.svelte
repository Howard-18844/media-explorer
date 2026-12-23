<script lang="ts">
  import { tr } from '../lib/translate.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import BlockedNote from './BlockedNote.svelte'
  import { onMount } from 'svelte'
  import { api, type ContinueItem, type Entry, type Library } from '../lib/api'
  import HomeRows from './HomeRows.svelte'
  import PickSheet from './PickSheet.svelte'
  import { ASK } from '../lib/nav'
  import { FAVORITES, HISTORY, PLAYLISTS } from '../lib/nav'
  import { fraction } from '../lib/progress'
  import { player } from '../lib/player.svelte'
  import { fmtPair, fmtTime } from '../lib/time'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import Icon from './Icon.svelte'
  import { keptLists } from '../lib/kept'
  import { splitCode } from '../lib/code'

  let { libs, asking = false, onAsked, onOpen, onWork, onPlay, onGo, onOffline }: {
    libs: Library[]
    onOpen: (c: ContinueItem) => void
    onWork: (e: Entry) => void
    onPlay: (e: Entry) => void
    asking?: boolean // "What should I play?" is open
    onAsked: () => void
    onGo: (loc: string) => void
    onOffline: (location: string) => void
  } = $props()

  let items = $state.raw<ContinueItem[] | null>(null)
  let failed = $state(false)
  let choosing = $state(false)
  // A save made this session (e.g. the pause on the way here) may land after the fetch.
  const withLocal = (r: ContinueItem[]) =>
    r.map((c) => {
      const p = player.progressFor(c.entry)
      return p && p.positionMs > 0 && c.entry.path in player.progress ? { ...c, positionMs: p.positionMs, durationMs: p.durationMs || c.durationMs } : c
    })
  onMount(() => {
    const known = keptLists.get('home') as ContinueItem[] | undefined
    if (known) items = withLocal(known)
    let alive = true // signed out meanwhile: the next user must not see it
    api.continueWatching(20).then((r) => { if (!alive) return; keptLists.put('home', r ?? []); items = withLocal(r ?? []) }, () => { if (!known) { items = []; failed = true } })
    return () => { alive = false }
  })
  const left = (c: ContinueItem) => fmtTime(Math.max(0, c.durationMs - c.positionMs))
  const seen = $derived(items?.filter((c) => blockedTags.show || !c.entry.blocked))
  const first = $derived(seen?.[0])
  const rest = $derived(seen?.slice(1) ?? [])
  const open = (c: ContinueItem) => (c.entry.offline ? onOffline(c.entry.location || c.entry.path.split('/')[0]) : onOpen(c))
</script>

<div class="home" data-scroll>
  <div class="top">
    <button class="btn" onclick={() => onGo(ASK)}>What should I play?</button>
    <button class="btn" onclick={() => (choosing = true)}>Folders</button>
  </div>
  {#if items === null}
    <div class="lead" aria-hidden="true"><div class="cover wait"></div></div>
  {:else if first}
    {@const c = first}
    <!-- What was playing last, as large as it deserves; its cover lights the page. -->
    {#if c.entry.thumb}<div class="glow" aria-hidden="true"><ThumbImg url={c.entry.thumb + '&v=512'} quiet fade /></div>{/if}
    <section class="lead" class:offline={c.entry.offline} aria-label="Continue">
      <button class="cover" data-cover={c.folder} class:wide={c.entry.kind === 'video'} tabindex="-1" aria-hidden="true" onclick={() => open(c)}>
        {#if c.entry.thumb}<ThumbImg url={c.entry.thumb + '&v=512'} kind={c.entry.kind} iconSize={56} />{:else}<KindIcon kind={c.entry.kind} size={56} />{/if}
      </button>
      <div class="about">
        <h1 title={tipOf(c.entry)}>{splitCode(sfw.name(c.entry.path, tr(c.folderName))).title}</h1>
        <p class="sub">{sfw.beside(c.entry.path, nameOf(c.entry))}</p>
        <div class="line" aria-hidden="true"><span style="width:{fraction(c) * 100}%"></span></div>
        <div class="act">
          <button class="btn primary" onclick={() => open(c)}><Icon name="play" fill />Resume</button>
          <span class="where">{c.entry.offline ? 'Drive offline' : `${left(c)} left of ${fmtTime(c.durationMs)}`}</span>
        </div>
      </div>
    </section>
  {:else}
    <section class="empty">
      <h1>{failed ? 'Your history did not load' : 'Nothing in progress'}</h1>
      <p>{failed ? 'The server did not answer. Reload the page to try again.' : 'Play a video or a song and it waits here, at the spot where you stopped.'}</p>
    </section>
  {/if}

  <nav class="quick" aria-label="Your lists">
    <button class="btn" onclick={() => onGo(FAVORITES)}>Favourites</button>
    <button class="btn" onclick={() => onGo(PLAYLISTS)}>Playlists</button>
    <button class="btn" onclick={() => onGo(HISTORY)}>History</button>
  </nav>
  {#if items && items.some((c) => c.entry.blocked)}<p class="blocked"><BlockedNote count={items.filter((c) => c.entry.blocked).length} /></p>{/if}

  {#if rest.length}
    <section aria-labelledby="cw-title">
      <h2 id="cw-title">Also in progress</h2>
      <ul class="row">
        {#each rest as c (c.entry.path)}
          <li>
            <button class="card" class:offline={c.entry.offline}
              aria-label="{nameOf(c.entry)}, stopped at {fmtPair(c.positionMs, c.durationMs)}" onclick={() => open(c)}>
              <div class="thumb" data-cover={c.folder}>
                {#if c.entry.thumb}
                  <ThumbImg url={c.entry.thumb + '&v=512'} kind={c.entry.kind} iconSize={40} />
                {:else}
                  <KindIcon kind={c.entry.kind} size={40} />
                {/if}
                <span class="play" aria-hidden="true"><Icon name="play" size={18} fill /></span>
                <span class="bar"><span style="width:{fraction(c) * 100}%"></span></span>
              </div>
              <div class="meta">
                <span class="title" title={sfw.beside(c.entry.path, c.folder)}>{splitCode(sfw.name(c.entry.path, tr(c.folderName))).title}</span>
                <span class="where" title={tipOf(c.entry)}>{sfw.beside(c.entry.path, nameOf(c.entry))}</span>
                <span class="where">{c.entry.offline ? 'Drive offline' : left(c) + ' left'}</span>
              </div>
            </button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if asking}<PickSheet onOpen={onWork} {onPlay} onClose={onAsked} />{/if}
  <HomeRows {libs} bind:choosing onOpen={onWork} {onGo} />

  {#if libs.length}
    <section aria-labelledby="lib-title">
      <h2 id="lib-title">Libraries</h2>
      <ul class="libs">
        {#each libs as l (l.id)}
          <li>
            <button class="lib" data-go={'lib:' + l.id} onclick={() => onGo('lib:' + l.id)}>
              <span class="icon" aria-hidden="true">{#if l.icon}{l.icon}{:else}<Icon name={l.type} size={22} />{/if}</span>
              <span class="lname">{l.name}</span>
              <span class="lcount">{l.folders.length} {l.folders.length === 1 ? 'folder' : 'folders'}</span>
              <Icon name="chevron" />
            </button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
</div>

<style>
  .home { --gutter: clamp(18px, 4vw, 48px); position: relative; isolation: isolate; height: 100%; overflow: hidden auto; padding: 16px var(--gutter) 48px; }
  .top { display: flex; justify-content: flex-end; gap: 8px; margin-bottom: 12px; }
  .top .btn { height: 40px; }
  .glow {
    position: absolute; inset: -60px -60px auto; height: 520px; z-index: -1; filter: blur(70px) saturate(1.35); opacity: 0.38; pointer-events: none;
    -webkit-mask-image: linear-gradient(#000 35%, transparent); mask-image: linear-gradient(#000 35%, transparent);
  }
  .lead { display: grid; grid-template-columns: minmax(0, 380px) minmax(0, 1fr); gap: 36px; align-items: center; margin-bottom: 52px; }
  .cover {
    position: relative; width: 100%; padding: 0; border: 0; aspect-ratio: 4 / 3; border-radius: var(--radius-lg); overflow: hidden; background: var(--surface-3);
    display: grid; place-items: center; box-shadow: var(--shadow-lg);
  }
  .cover.wide { aspect-ratio: 16 / 9; }
  .cover::after, .thumb::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); pointer-events: none; }
  .wait { animation: pulse 1.4s ease-in-out infinite; }
  @keyframes pulse { 50% { opacity: 0.5; } }
  .about { min-width: 0; }
  h1 {
    margin: 0; font: 600 34px/1.18 var(--font-display); letter-spacing: -0.025em; word-break: break-word;
    display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden;
  }
  .sub { margin: 10px 0 0; color: var(--muted); font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .line { height: 3px; max-width: 380px; margin: 26px 0 20px; border-radius: 3px; background: var(--border-strong); overflow: hidden; }
  .line span, .bar span { display: block; height: 100%; background: var(--accent); }
  .act { display: flex; align-items: center; flex-wrap: wrap; gap: 10px 18px; }
  .act .btn { height: 44px; padding: 0 24px 0 20px; font-size: 15px; }
  .offline { opacity: 0.5; }
  /* The side panel has these; phones keep it closed. */
  .quick { display: none; }
  .blocked { margin: -24px 0 28px; }
  section { margin-bottom: 48px; }
  h2 { margin: 0 0 18px; font: 600 19px/1.3 var(--font-display); letter-spacing: -0.015em; }
  .row { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(210px, 1fr)); gap: 28px 20px; }
  .card { width: 100%; padding: 0; text-align: left; background: transparent; border: 0; border-radius: var(--radius); color: inherit; display: grid; gap: 12px; }
  .thumb { position: relative; aspect-ratio: 4 / 3; border-radius: var(--radius); overflow: hidden; background: var(--surface-3); display: grid; place-items: center; }
  .thumb :global(img) { transition: transform 0.45s var(--ease), opacity 0.25s; }
  .card:hover .thumb :global(img) { transform: scale(1.035); }
  .play { position: absolute; width: 48px; height: 48px; border-radius: 50%; display: grid; place-items: center; background: #f2f0eb; color: #111110; opacity: 0; transition: opacity 0.18s var(--ease); }
  .play :global(svg) { margin-left: 2px; }
  .card:hover .play, .card:focus-visible .play { opacity: 1; }
  .bar { position: absolute; left: 0; right: 0; bottom: 0; height: 3px; background: rgba(0, 0, 0, 0.55); z-index: 1; }
  .bar span { background: #e2bf83; }
  .meta { display: grid; gap: 3px; min-width: 0; }
  .title { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .where { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .empty { max-width: 520px; padding: 24px 0 8px; }
  .empty p { margin: 12px 0 0; color: var(--muted); font-size: 15px; line-height: 1.55; }
  .libs { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--border); }
  .libs li { border-bottom: 1px solid var(--border); }
  .lib { width: 100%; display: grid; grid-template-columns: 28px 1fr auto 16px; gap: 14px; align-items: center; padding: 16px 8px; text-align: left; background: transparent; border: 0; color: inherit; }
  .lib:hover { background: var(--hover); }
  .lib :global(.ic) { color: var(--muted); }
  .icon { display: grid; place-items: center; font-size: 20px; }
  .icon :global(.ic) { color: var(--accent); }
  .lname { font-weight: 500; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .lcount { color: var(--muted); font-size: 13px; }
  @media (max-width: 767px) {
    .home { --gutter: 18px; padding: 12px 18px 32px; }
    .lead { grid-template-columns: minmax(0, 1fr); gap: 22px; margin-bottom: 30px; }
    h1 { font-size: 25px; }
    .line { margin: 18px 0 16px; max-width: none; }
    .quick { display: flex; gap: 8px; margin-bottom: 36px; }
    .quick .btn { flex: 1; justify-content: center; padding: 0 8px; }
    .row { grid-template-columns: 1fr 1fr; gap: 24px 14px; }
    section { margin-bottom: 40px; }
  }
</style>
