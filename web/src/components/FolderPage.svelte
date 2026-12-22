<script lang="ts">
  import { tr } from '../lib/translate.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import BlockedNote from './BlockedNote.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import { tick } from 'svelte'
  import type { Entry, FolderData, TermKind } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { fraction, resumeAt } from '../lib/progress'
  import { fmtTime } from '../lib/time'
  import KindIcon from './KindIcon.svelte'
  import Icon from './Icon.svelte'
  import { itemLoc } from '../lib/nav'
  import { splitCode } from '../lib/code'
  import ViewSwitch from './ViewSwitch.svelte'
  import MarkButtons, { type OnMark } from './MarkButtons.svelte'
  import Stars from './Stars.svelte'
  import { actions } from '../lib/actions.svelte'
  import { tileBadges } from '../lib/library'
  import WorkDetails from './WorkDetails.svelte'

  let { data, highlight = null, hideWatched = false, onPlay, onBrowse, onOpenFolder, onMark, onHideWatched, onTerm, onWork }: {
    data: FolderData
    highlight?: string | null // a track path to point out (from Continue watching)
    onPlay: (index: number, startMs?: number) => void
    onBrowse: () => void // open the folder as a normal grid
    hideWatched?: boolean
    onOpenFolder: (e: Entry) => void // a subfolder: its own page
    onMark: OnMark
    onHideWatched: () => void
    onTerm: (kind: TermKind, name: string) => void
    onWork: () => void // the details were changed
  } = $props()

  const tracks = $derived(data.tracks)
  const folders = $derived(blockedTags.seen(data.folders ?? []).filter((f) => !(hideWatched && f.watched)))
  const hidden = $derived(hideWatched ? tracks.filter((t) => t.watched).length : 0)
  const folderArt = (f: Entry) => f.item?.tile || f.cover || (f.mosaic?.length ? '/api/thumb/' + f.mosaic[0] + '?' : '')
  const total = $derived(tracks.reduce((s, t) => s + (t.durationMs ?? 0), 0))
  const kinds = $derived.by(() => {
    const v = tracks.filter((t) => t.kind === 'video').length
    const a = tracks.length - v
    const parts = []
    if (v) parts.push(`${v} ${v === 1 ? 'video' : 'videos'}`)
    if (a) parts.push(`${a} ${a === 1 ? 'track' : 'tracks'}`)
    return parts.join(' · ')
  })
  // With watched tracks hidden, Play starts at the first one that is left.
  const first = $derived(hideWatched ? Math.max(0, tracks.findIndex((t) => !t.watched)) : 0)
  // The track a "Resume" button continues: the highlighted one when it has a position, else the
  // first track the user stopped part-way through.
  const resume = $derived.by(() => {
    const order = highlight ? [tracks.findIndex((t) => t.path === highlight), ...tracks.keys()] : [...tracks.keys()]
    for (const i of order) {
      if (i < 0) continue
      const at = resumeAt(player.progressFor(tracks[i]))
      if (at > 0) return { index: i, at }
    }
    return null
  })
  const bg = $derived(sfw.pic(data.backdrop || data.poster))
  const bgVideo = $derived(sfw.pic(data.backdropVideo))
  const reduceMotion = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches

  let list: HTMLOListElement | undefined = $state()
  $effect(() => {
    const h = highlight
    if (!h) return
    tick().then(() => list?.querySelector<HTMLElement>('[data-hl]')?.scrollIntoView({ block: 'center' }))
  })
  const name = $derived(splitCode(sfw.name(data.entry.path, data.title || data.entry.name)))
</script>

<div class="page" class:has-bg={!!bg || !!bgVideo}>
  {#if bgVideo && !reduceMotion}
    <!-- cover.mp4 stands in for a missing backdrop image: muted, looping, behind the shade. -->
    <video class="bg video" src={bgVideo} autoplay muted loop playsinline
      disablepictureinpicture preload="auto" aria-hidden="true" tabindex="-1"></video>
  {:else if bg}
    <div class="bg" class:blur={!data.backdrop} style="background-image:url('{bg}')" aria-hidden="true"></div>
  {/if}
  <div class="shade" aria-hidden="true"></div>
  <div class="content">
    <div class="hero">
      {#if data.poster}
        {#key data.entry.path}<div class="poster" data-cover={data.entry.path} data-shape="own"><ThumbImg url={data.poster} kind="dir" iconSize={56} /></div>{/key}
      {:else}
        <div class="poster icon"><KindIcon kind={tracks[0]?.kind ?? 'dir'} size={56} /></div>
      {/if}
      <div class="info">
        <h1>{name.title}</h1>
        <p class="meta">
          {#if name.code}<span>{name.code}</span>{/if}
          {#if kinds}<span>{kinds}</span>{/if}
          {#if total}<span>{fmtTime(total)}</span>{/if}
          {#each data.entry.tags ?? [] as t (t)}<span class="chip">{t}</span>{/each}
        </p>
        <div class="actions">
          {#if resume}
            <button class="btn primary" onclick={() => onPlay(resume.index, resume.at)}>
              <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>Resume from {fmtTime(resume.at)}
            </button>
            <button class="btn" onclick={() => onPlay(resume.index, 0)}>Start over</button>
          {:else if tracks.length}
            <button class="btn primary" onclick={() => onPlay(first, 0)}>
              <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>Play
            </button>
          {/if}
          <MarkButtons entry={data.entry} {onMark} />
          {#if tracks.length || data.folders?.length}<button class="btn" onclick={() => (actions.addTo = [data.entry])}>Add to playlist</button>{/if}
          <Stars entry={data.entry} />
        </div>
      </div>
    </div>

    <div class="wd">
      <WorkDetails work={data.work} path={data.entry.path} own={!data.work || !!data.entry.work} shown={data.title} {onTerm} onChanged={onWork} />
    </div>

    <div class="bar">
      <ViewSwitch mode="tracks" onPick={onBrowse} />
      <button class="toggle" aria-pressed={hideWatched} onclick={onHideWatched}>Hide watched</button>
      {#if data.folders?.some((f) => f.blocked)}<BlockedNote count={data.folders.filter((f) => f.blocked).length} />{/if}
    </div>

    {#if folders.length}
      <ul class="folders" aria-label="Folders">
        {#each folders as f (f.path)}
          {@const art = folderArt(f)}
          <li>
            <button class="folder" data-go={f.offline ? undefined : itemLoc(f.path)} class:off={tileBadges(f, false).offline} onclick={() => onOpenFolder(f)}>
              <span class="fart" data-cover={f.path}>{#if art}<ThumbImg url={art + '&v=256'} kind="dir" iconSize={24} />{:else}<KindIcon kind="dir" size={24} />{/if}</span>
              <span class="fname" title={tipOf(f)}>{nameOf(f)}</span>
              {#if f.watched}<span class="seen" role="img" aria-label="Watched"><Icon name="check" /></span>{:else if f.watchedCount}<span class="part">{f.watchedCount}/{f.mediaCount}</span>{/if}
            </button>
          </li>
        {/each}
      </ul>
    {/if}

    {#if tracks.length}
      <ol class="tracks" bind:this={list} aria-label="Tracks">
        {#each tracks as t, i (t.path)}
          {@const p = player.progressFor(t)}
          {@const playing = player.current?.path === t.path}
          {#if !(hideWatched && t.watched && !playing)}
          <li class:hl={highlight === t.path} data-hl={highlight === t.path ? '' : undefined}>
            <button class="track" class:playing disabled={!!t.offline} onclick={() => onPlay(i)}
              aria-current={playing ? 'true' : undefined}>
              <span class="num">
                {#if playing && !player.paused}
                  <span class="eq" aria-label="Playing"><i></i><i></i><i></i></span>
                {:else}{i + 1}{/if}
              </span>
              <span class="tname" title={tipOf(t)}>{nameOf(t)}</span>
              {#if resumeAt(p) > 0}
                <span class="tprog" title="Stopped at {fmtTime(p!.positionMs)}"><span style="width:{fraction(p) * 100}%"></span></span>
                <span class="at">{fmtTime(p!.positionMs)}</span>
              {/if}
              <span class="dur">{t.durationMs ? fmtTime(t.durationMs) : ''}</span>
            </button>
            <MarkButtons entry={t} {onMark} compact />
          </li>
          {/if}
        {/each}
      </ol>
      {#if hidden}<p class="none">{hidden} watched {hidden === 1 ? 'track is' : 'tracks are'} hidden.</p>{/if}
    {:else if !data.folders?.length}
      <p class="none">No audio or video files in this folder.</p>
    {/if}
  </div>
</div>

<style>
  .page { position: relative; height: 100%; overflow: hidden auto; isolation: isolate; background: var(--bg); }
  .bg { position: absolute; inset: 0 0 auto; height: min(78vh, 720px); z-index: -2; background-size: cover; background-position: center 20%; -webkit-mask-image: linear-gradient(#000 45%, transparent 85%); mask-image: linear-gradient(#000 45%, transparent 85%); }
  .bg { animation: me-fade 0.6s 0.36s var(--ease) backwards; } /* after the cover has landed */
  .bg.video { width: 100%; object-fit: cover; object-position: center 20%; pointer-events: none; }
  .bg.blur { filter: blur(28px) saturate(1.2); transform: scale(1.15); opacity: 0.6; }
  .shade { position: absolute; inset: 0 0 auto; height: min(78vh, 720px); z-index: -1; background: linear-gradient(180deg, color-mix(in srgb, var(--bg) 30%, transparent) 0%, color-mix(in srgb, var(--bg) 82%, transparent) 45%, var(--bg) 85%); }
  .page:not(.has-bg) .shade { background: radial-gradient(900px 400px at 10% 0%, var(--accent-soft), transparent 70%); }
  .content { position: relative; padding: clamp(24px, 6vh, 64px) clamp(16px, 4vw, 48px) 40px; max-width: 1100px; }
  .hero { display: flex; gap: 28px; align-items: flex-end; margin-bottom: 32px; flex-wrap: wrap; }
  /* Covers keep their own shape: works are wide, films tall, albums square. */
  .poster { position: relative; flex: none; height: clamp(190px, 21vw, 290px); min-width: 130px; max-width: min(420px, 84vw); overflow: hidden; border-radius: 12px; box-shadow: var(--shadow-lg); background: var(--surface-3); }
  .poster :global(img) { width: auto; max-width: min(420px, 84vw); }
  .poster::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); }
  .poster.icon { display: grid; place-items: center; aspect-ratio: 1; }
  .info { flex: 1; min-width: 240px; }
  h1 { margin: 0 0 10px; font: 600 34px/1.18 var(--font-display); letter-spacing: -0.025em; word-break: break-word; }
  .meta { display: flex; flex-wrap: wrap; gap: 8px 14px; align-items: center; margin: 0 0 22px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .actions { display: flex; flex-wrap: wrap; gap: 10px; }
  .bar { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 16px; }
  .toggle { height: 32px; padding: 0 14px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--muted); font-size: 13px; font-weight: 500; }
  .toggle:hover { background: var(--hover); }
  .toggle[aria-pressed='true'] { background: var(--accent-soft); color: var(--accent-strong); border-color: transparent; }
  .folders { list-style: none; margin: 0 0 20px; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(min(260px, 100%), 1fr)); gap: 8px; }
  .folder { width: 100%; display: grid; grid-template-columns: 52px 1fr auto; gap: 12px; align-items: center; padding: 8px 14px 8px 8px; text-align: left; background: var(--hover); border: 1px solid transparent; border-radius: var(--radius); color: inherit; }
  .folder:hover { background: var(--selected); }
  .folder.off { opacity: 0.5; }
  .fart { width: 52px; height: 52px; display: grid; place-items: center; overflow: hidden; border-radius: var(--radius-sm); background: var(--surface-3); color: var(--muted); }
  .fname { font-weight: 600; overflow: hidden; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; word-break: break-word; }
  .seen { color: var(--ok); font-weight: 600; }
  .part { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .wd { margin: -8px 0 24px; max-width: 720px; user-select: text; -webkit-user-select: text; }
  .tracks li { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; }
  .tracks { list-style: none; margin: 0; padding: 0; display: grid; border-top: 1px solid var(--border); }
  .tracks li { border-bottom: 1px solid var(--border); }
  .track {
    width: 100%; display: grid; grid-template-columns: 36px 1fr auto auto auto; gap: 14px; align-items: center;
    padding: 14px 10px; text-align: left; background: transparent; border: 0; color: inherit;
  }
  .tracks li:hover { background: var(--hover); }
  .tracks li.hl { background: var(--accent-soft); }
  .track.playing .tname { color: var(--accent-strong); }
  .num { color: var(--muted); font-variant-numeric: tabular-nums; text-align: center; }
  .tname { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
  .tprog { width: 80px; height: 4px; border-radius: 4px; background: var(--border-strong); overflow: hidden; }
  .tprog span { display: block; height: 100%; background: var(--accent); }
  .at, .dur { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .dur { grid-column: 5; min-width: 56px; text-align: right; }
  .none { color: var(--muted); }
  .eq { display: inline-flex; gap: 2px; align-items: flex-end; height: 14px; }
  .eq i { width: 3px; background: var(--accent); border-radius: 1px; animation: eq 0.9s ease-in-out infinite; }
  .eq i:nth-child(2) { animation-delay: -0.3s; }
  .eq i:nth-child(3) { animation-delay: -0.6s; }
  @keyframes eq { 0%, 100% { height: 4px; } 50% { height: 14px; } }
  @media (max-width: 767px) {
    .hero { align-items: flex-start; }
    .poster { height: 200px; }
    .tprog, .at { display: none; }
    .dur { grid-column: 3; }
    .track { grid-template-columns: 24px 1fr auto; gap: 8px; padding: 10px 6px; }
    .tname { white-space: normal; word-break: break-word; }
    .hero { gap: 16px; margin-bottom: 24px; }
    h1 { font-size: 25px; }
    .info { min-width: 200px; }
  }
</style>
