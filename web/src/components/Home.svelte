<script lang="ts">
  import { tr } from '../lib/translate.svelte'
  import { onMount } from 'svelte'
  import { api, type ContinueItem, type Library } from '../lib/api'
  import { TYPE_ICONS } from '../lib/library'
  import { FAVORITES, HISTORY, PLAYLISTS } from '../lib/nav'
  import { fraction } from '../lib/progress'
  import { player } from '../lib/player.svelte'
  import { fmtPair, fmtTime } from '../lib/time'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'

  let { libs, onOpen, onGo, onOffline }: {
    libs: Library[]
    onOpen: (c: ContinueItem) => void
    onGo: (loc: string) => void
    onOffline: (location: string) => void
  } = $props()

  let items = $state<ContinueItem[] | null>(null)
  let failed = $state(false)
  // A save made this session (e.g. the pause on the way here) may land after the fetch.
  const withLocal = (r: ContinueItem[]) =>
    r.map((c) => {
      const p = player.progressFor(c.entry)
      return p && p.positionMs > 0 && c.entry.path in player.progress ? { ...c, positionMs: p.positionMs, durationMs: p.durationMs || c.durationMs } : c
    })
  onMount(() => {
    api.continueWatching(20).then((r) => (items = withLocal(r ?? [])), () => { items = []; failed = true })
  })
  const left = (c: ContinueItem) => fmtTime(Math.max(0, c.durationMs - c.positionMs))
</script>

<div class="home">
  <header>
    <h1>Welcome back</h1>
    <p class="sub">Pick up where you left off.</p>
    <div class="quick">
      <button class="btn" onclick={() => onGo(FAVORITES)}>♥ Favourites</button>
      <button class="btn" onclick={() => onGo(PLAYLISTS)}>Playlists</button>
      <button class="btn" onclick={() => onGo(HISTORY)}>History</button>
    </div>
  </header>

  <section aria-labelledby="cw-title">
    <h2 id="cw-title">Continue watching</h2>
    {#if items === null}
      <div class="row">
        {#each [0, 1, 2, 3] as i (i)}<div class="card skeleton" aria-hidden="true"></div>{/each}
      </div>
    {:else if items.length === 0}
      <div class="empty">
        <KindIcon kind="video" size={40} />
        <p>{failed ? 'Could not load your history.' : 'Nothing in progress yet. Start a video or a song and it shows up here, with the exact spot you stopped.'}</p>
      </div>
    {:else}
      <ul class="row">
        {#each items as c (c.entry.path)}
          <li>
            <button class="card" class:offline={c.entry.offline}
              aria-label="{c.entry.name}, stopped at {fmtPair(c.positionMs, c.durationMs)}"
              onclick={() => (c.entry.offline ? onOffline(c.entry.location || c.entry.path.split('/')[0]) : onOpen(c))}>
              <div class="thumb">
                {#if c.entry.thumb}
                  <ThumbImg url={c.entry.thumb + '&v=512'} kind={c.entry.kind} iconSize={40} />
                {:else}
                  <KindIcon kind={c.entry.kind} size={40} />
                {/if}
                <span class="play" aria-hidden="true"><svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg></span>
                <span class="stamp">{fmtPair(c.positionMs, c.durationMs)}</span>
                <span class="bar"><span style="width:{fraction(c) * 100}%"></span></span>
              </div>
              <div class="meta">
                <span class="title" title={c.entry.name}>{tr(c.entry.label ?? c.entry.name)}</span>
                <span class="where" title={c.folder}>{c.folderName}{c.entry.offline ? ' · offline' : ` · ${left(c)} left`}</span>
              </div>
            </button>
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  {#if libs.length}
    <section aria-labelledby="lib-title">
      <h2 id="lib-title">Your libraries</h2>
      <ul class="libs">
        {#each libs as l (l.id)}
          <li>
            <button class="lib" onclick={() => onGo('lib:' + l.id)}>
              <span class="icon" aria-hidden="true">{l.icon || TYPE_ICONS[l.type]}</span>
              <span class="lname">{l.name}</span>
              <span class="lcount">{l.folders.length} {l.folders.length === 1 ? 'folder' : 'folders'}</span>
            </button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
</div>

<style>
  .home { height: 100%; overflow: auto; padding: 32px clamp(16px, 4vw, 40px) 40px; }
  header { margin-bottom: 28px; }
  .quick { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }
  h1 { margin: 0; font: 700 28px/1.15 var(--font-display); letter-spacing: -0.02em; }
  .sub { margin: 6px 0 0; color: var(--muted); }
  section { margin-bottom: 36px; }
  h2 { margin: 0 0 14px; font-size: 15px; font-weight: 700; }
  .row { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(240px, 1fr)); gap: 18px; }
  .card { width: 100%; padding: 0; text-align: left; background: transparent; border: 0; border-radius: var(--radius); color: inherit; display: grid; gap: 10px; }
  .card.skeleton { aspect-ratio: 16 / 9; background: var(--surface-3); animation: pulse 1.4s ease-in-out infinite; }
  @keyframes pulse { 50% { opacity: 0.5; } }
  .thumb {
    position: relative; aspect-ratio: 16 / 9; border-radius: var(--radius); overflow: hidden; background: var(--surface-3);
    display: grid; place-items: center; box-shadow: var(--shadow-sm); transition: transform 0.18s var(--ease), box-shadow 0.18s var(--ease);
  }
  .thumb :global(img) { object-fit: cover; }
  .card:hover .thumb, .card:focus-visible .thumb { transform: translateY(-2px); box-shadow: var(--shadow); }
  .card.offline { opacity: 0.5; }
  .play {
    position: absolute; width: 46px; height: 46px; border-radius: 50%; display: grid; place-items: center;
    background: rgba(0, 0, 0, 0.55); backdrop-filter: blur(6px); opacity: 0; transition: opacity 0.15s;
  }
  .play svg { width: 18px; height: 18px; fill: #fff; margin-left: 2px; }
  .card:hover .play, .card:focus-visible .play { opacity: 1; }
  .stamp {
    position: absolute; right: 8px; bottom: 10px; padding: 2px 7px; border-radius: 6px;
    background: rgba(0, 0, 0, 0.72); color: #fff; font-size: 12px; font-weight: 600; font-variant-numeric: tabular-nums;
  }
  .bar { position: absolute; left: 0; right: 0; bottom: 0; height: 4px; background: rgba(255, 255, 255, 0.25); }
  .bar span { display: block; height: 100%; background: var(--accent); }
  .meta { display: grid; gap: 2px; min-width: 0; }
  .title { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .where { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .empty { display: flex; gap: 16px; align-items: center; padding: 20px; border: 1px dashed var(--border-strong); border-radius: var(--radius); color: var(--muted); max-width: 640px; }
  .empty p { margin: 0; }
  .libs { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 12px; }
  .lib {
    width: 100%; display: grid; grid-template-columns: auto 1fr; grid-template-rows: auto auto; column-gap: 12px; align-items: center;
    padding: 14px; text-align: left; background: var(--surface); border: 1px solid var(--border); border-radius: var(--radius); color: inherit;
  }
  .lib:hover { border-color: var(--border-strong); background: var(--surface-3); }
  .icon { grid-row: span 2; font-size: 26px; }
  .lname { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .lcount { color: var(--muted); font-size: 12px; }
</style>
