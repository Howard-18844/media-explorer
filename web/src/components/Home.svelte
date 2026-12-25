<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { tr } from '../lib/translate.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import BlockedNote from './BlockedNote.svelte'
  import { onMount } from 'svelte'
  import { api, type ContinueItem, type Entry, type Library } from '../lib/api'
  import HomeRows from './HomeRows.svelte'
  import FollowRow from './FollowRow.svelte'
  import FollowingSheet from './FollowingSheet.svelte'
  import { follows } from '../lib/follows.svelte'
  import PickSheet from './PickSheet.svelte'
  import SurpriseSheet from './SurpriseSheet.svelte'
  import { ASK, surpriseLoc } from '../lib/nav'
  import { fraction } from '../lib/progress'
  import { player } from '../lib/player.svelte'
  import { fmtPair, fmtTime } from '../lib/time'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import Icon from './Icon.svelte'
  import { keptLists } from '../lib/kept'
  import { splitCode } from '../lib/code'

  let { libs, asking = false, surprise = null, onPlaySurprise, onAsked, onOpen, onWork, onPlay, onGo, onOffline }: {
    libs: Library[]
    onOpen: (c: ContinueItem) => void
    onWork: (e: Entry) => void
    onPlay: (e: Entry) => void
    asking?: boolean // "What should I play?" is open
    surprise?: string | null // "Surprise me" is open: the folder it draws from, '' for everywhere
    onPlaySurprise: (e: Entry) => void
    onAsked: () => void
    onGo: (loc: string) => void
    onOffline: (location: string) => void
  } = $props()

  let items = $state.raw<ContinueItem[] | null>(null)
  let failed = $state(false)
  let choosing = $state(false)
  let managing = $state(false)
  let followNote = $state('')
  let followRow = $state(false) // it has its own way to the list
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
  <!-- With nothing to resume this one line is all the head the page needs. -->
  <div class="top" class:idle={items !== null && !first}>
    {#if items !== null && !first}
      <p>{failed ? t('Your history did not load. Reload to try again.') : t('Nothing in progress')}</p>
    {/if}
    <button class="btn surprise" onclick={() => onGo(surpriseLoc(''))}><Icon name="wand" />{t('Surprise me')}</button>
    <button class="btn" onclick={() => onGo(ASK)}>{t('What should I play?')}</button>
    {#if follows.list.length && !followRow}<button class="btn following" aria-label={t('Following')} onclick={() => (managing = true)}><Icon name="list" /><span>{t('Following')}</span></button>{/if}
    <button class="btn folders" aria-label={t('Folders')} onclick={() => (choosing = true)}><Icon name="folder" /><span>{t('Folders')}</span></button>
  </div>
  {#if items === null}
    <div class="lead" aria-hidden="true"><div class="cover wait"></div></div>
  {:else if first}
    {@const c = first}
    <!-- What was playing last, as large as it deserves; its cover lights the page. -->
    {#if c.entry.thumb}<div class="glow" aria-hidden="true"><ThumbImg url={c.entry.thumb + '&v=512'} quiet fade /></div>{/if}
    <section class="lead" class:offline={c.entry.offline} aria-label={t('Continue')}>
      <button class="cover" data-cover={c.folder} class:wide={c.entry.kind === 'video'} tabindex="-1" aria-hidden="true" onclick={() => open(c)}>
        {#if c.entry.thumb}<ThumbImg url={c.entry.thumb + '&v=512'} kind={c.entry.kind} iconSize={56} />{:else}<KindIcon kind={c.entry.kind} size={56} />{/if}
      </button>
      <div class="about">
        <h1 title={tipOf(c.entry)}>{splitCode(sfw.name(c.entry.path, tr(c.folderName))).title}</h1>
        <p class="sub">{sfw.beside(c.entry.path, nameOf(c.entry))}</p>
        <div class="line" aria-hidden="true"><span style="width:{fraction(c) * 100}%"></span></div>
        <div class="act">
          <button class="btn primary" onclick={() => open(c)}><Icon name="play" fill />{t('Resume')}</button>
          <span class="where">{c.entry.offline ? t('Drive offline') : t('{left} left of {total}', { left: left(c), total: fmtTime(c.durationMs) })}</span>
        </div>
      </div>
    </section>
  {/if}
  {#if items && items.some((c) => c.entry.blocked)}<p class="blocked"><BlockedNote count={items.filter((c) => c.entry.blocked).length} /></p>{/if}

  {#if rest.length}
    <section aria-labelledby="cw-title">
      <h2 id="cw-title">{t('Also in progress')}</h2>
      <ul class="row">
        {#each rest as c (c.entry.path)}
          <li>
            <button class="card" class:offline={c.entry.offline}
              aria-label={t('{name}, stopped at {time}', { name: nameOf(c.entry), time: fmtPair(c.positionMs, c.durationMs) })} onclick={() => open(c)}>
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
                <span class="where">{c.entry.offline ? t('Drive offline') : left(c) + t(' left')}</span>
              </div>
            </button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if asking}<PickSheet onOpen={onWork} {onPlay} onClose={onAsked} />{/if}
  {#if surprise !== null}{#key surprise}<SurpriseSheet from={surprise} onOpen={onWork} onPlay={onPlaySurprise} onClose={onAsked} />{/key}{/if}
  <HomeRows {libs} bind:choosing onOpen={onWork} {onGo} />
  <FollowRow onOpen={onWork} onManage={() => (managing = true)} bind:note={followNote} bind:visible={followRow} />
  {#if managing}<FollowingSheet note={followNote} onClose={() => (managing = false)} />{/if}

  {#if libs.length}
    <section aria-labelledby="lib-title">
      <h2 id="lib-title">{t('Libraries')}</h2>
      <ul class="libs">
        {#each libs as l (l.id)}
          <li>
            <button class="lib" data-go={'lib:' + l.id} onclick={() => onGo('lib:' + l.id)}>
              <span class="icon" aria-hidden="true">{#if l.icon}{l.icon}{:else}<Icon name={l.type} size={22} />{/if}</span>
              <span class="lname">{l.name}</span>
              <span class="lcount">{l.folders.length} {l.folders.length === 1 ? t('folder') : t('folders')}</span>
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
  .top .btn { flex: none; height: 40px; }
  .top.idle { align-items: center; margin-bottom: 20px; min-height: 40px; }
  .idle p { margin: 0 8px 0 0; color: var(--muted); font-size: 15px; min-width: 0; }
  .idle .folders { margin-left: auto; }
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
    .top { flex-wrap: wrap; gap: 6px; }
    .top .btn { padding: 0 10px; }
    .top.idle p { flex: 1 1 100%; font-size: 13px; }
    .top .folders { width: 40px; padding: 0; justify-content: center; }
    .folders span, .following span { display: none; }
    .top .following { width: 40px; padding: 0; justify-content: center; }
    .row { grid-template-columns: 1fr 1fr; gap: 24px 14px; }
    section { margin-bottom: 40px; }
  }
  /* The narrowest phones keep the three buttons on one line. */
  @media (max-width: 374px) {
    .surprise :global(.ic) { display: none; }
  }
</style>
