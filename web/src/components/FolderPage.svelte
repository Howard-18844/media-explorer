<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { t as tx } from '../lib/i18n.svelte'
  import { tr } from '../lib/translate.svelte'
  import { keepItem } from '../lib/offline'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import BlockedNote from './BlockedNote.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import type { Entry, FolderData, TermKind } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { resumeAt } from '../lib/progress'
  import { fmtTime } from '../lib/time'
  import KindIcon from './KindIcon.svelte'
  import ContextMenu from './ContextMenu.svelte'
  import { files } from '../lib/files.svelte'
  import { uploads } from '../lib/uploads.svelte'
  import Icon from './Icon.svelte'
  import { itemLoc } from '../lib/nav'
  import { tagName } from '../lib/tagWords.svelte'
  import { titleOf } from '../lib/works'
  import { shownTracks, tracksOf } from '../lib/tree'
  import ViewSwitch from './ViewSwitch.svelte'
  import MarkButtons, { type OnMark } from './MarkButtons.svelte'
  import Stars from './Stars.svelte'
  import { actions } from '../lib/actions.svelte'
  import { tileBadges } from '../lib/library'
  import WorkDetails from './WorkDetails.svelte'
  import WorkFacts from './WorkFacts.svelte'
  import CodeChip from './CodeChip.svelte'
  import PathLine from './PathLine.svelte'
  import TrackList from './TrackList.svelte'
  import DocList from './DocList.svelte'
  import FolderBookmarks from './FolderBookmarks.svelte'
  import { downloadOf } from '../lib/zip.svelte'
  import SimilarWorks from './SimilarWorks.svelte'
  import PosterTools from './PosterTools.svelte'
  import SampleVideo from './SampleVideo.svelte'
  import { firstTrack, positionOf } from '../lib/covers'

  let { data, onSurprise, highlight = null, hideWatched = false, onPlay, onBrowse, onOpenFolder, onMark, onHideWatched, onTerm, onWork, onOpenWork }: {
    data: FolderData
    onSurprise: () => void
    highlight?: string | null // a track path to point out (from Continue watching)
    onPlay: (track: Entry, startMs?: number) => void
    onBrowse: () => void // open the folder as a normal grid
    hideWatched?: boolean
    onOpenFolder: (e: Entry) => void // a subfolder: its own page
    onMark: OnMark
    onHideWatched: () => void
    onTerm: (kind: TermKind, name: string) => void
    onWork: () => void // the details were changed
    onOpenWork: (e: Entry) => void // another edition, or a work like this one
  } = $props()

  // A work's subfolders open in place among its tracks; other folders have pages of their own.
  const list = $derived(shownTracks(data))
  const tracks = $derived(tracksOf(data))
  const work = $derived(data.work)
  const own = $derived(!data.work || !!data.entry.work)
  const folders = $derived(blockedTags.seen(data.tree ? [] : data.folders ?? []).filter((f) => !(hideWatched && f.watched)))
  const blocked = $derived((data.tree?.filter((e) => e.kind !== 'dir') ?? [...(data.folders ?? []), ...data.tracks]).filter((e) => e.blocked).length)
  const hidden = $derived(hideWatched ? tracks.filter((t) => t.watched).length : 0)
  const folderArt = (f: Entry) => f.item?.tile || f.cover || (f.mosaic?.length ? '/api/thumb/' + f.mosaic[0] + '?' : '')
  // A work's own length counts a track that is there as MP3 and WAV once.
  const total = $derived(data.entry.work?.playMs || tracks.reduce((s, t) => s + (t.durationMs ?? 0), 0))
  const kinds = $derived.by(() => {
    const v = tracks.filter((t) => t.kind === 'video').length
    const a = tracks.length - v
    const parts = []
    if (v) parts.push(tx(v === 1 ? '{n} video' : '{n} videos', { n: v }))
    if (a) parts.push(tx(a === 1 ? '{n} track' : '{n} tracks', { n: a }))
    return parts.join(' · ')
  })
  // With watched tracks hidden, Play starts at the first one that is left.
  const first = $derived(firstTrack(tracks, data.pv, hideWatched))
  // The track a "Resume" button continues: the highlighted one when it has a position, else the
  // first track the user stopped part-way through.
  const resume = $derived.by(() => {
    const order = [...tracks.filter((t) => t.path === highlight), ...tracks]
    for (const track of order) {
      const at = resumeAt(player.progressFor(track))
      if (at > 0) return { track, at }
    }
    return null
  })
  const bg = $derived(sfw.pic(data.backdrop || data.poster))
  const bgVideo = $derived(sfw.pic(data.backdropVideo))
  const reduceMotion = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches

  const bgAt = $derived(positionOf(bg)) // where the picture was moved to, if it was

  let menu = $state<{ x: number; y: number } | null>(null)
  let moreBtn: HTMLButtonElement | undefined = $state()
  function openMenu() {
    const r = moreBtn!.getBoundingClientRect()
    menu = { x: r.left, y: r.bottom + 6 }
  }
  const covers = (view?: 'position') => (actions.cover = { path: data.entry.path, name: name.title, view })

  // The PV large: in the player like any video; DLsite's sample is not one of the files.
  let sample = $state('')
  function openPv() {
    const pv = data.pv
    if (pv?.entry) void player.play([pv.entry], 0, { folder: data.entry.path, title: name.title }, { startMs: 0 })
    else if (pv?.sample) { if (!player.paused) player.toggle(); sample = pv.sample }
  }

  const secret = $derived(sfw.hides(data.entry.path))
  const name = $derived(titleOf(sfw.name(data.entry.path, tr(data.title || data.entry.name)), own ? work?.code : ''))
</script>

{#snippet tools()}<PosterTools path={data.entry.path} name={name.title} pv={data.pv} onOpen={openPv} />{/snippet}

<div class="page" data-scroll class:has-bg={!!bg || !!bgVideo}>
  {#if bgVideo && !reduceMotion}
    <!-- cover.mp4 stands in for a missing backdrop image: muted, looping, behind the shade. -->
    <video class="bg video" src={bgVideo} style:object-position={positionOf(bgVideo) || null} autoplay muted loop playsinline
      disablepictureinpicture preload="auto" aria-hidden="true" tabindex="-1"></video>
  {:else if bg}
    <div class="bg" class:blur={!data.backdrop} style="background-image:url('{bg}')" style:background-position={bgAt || null} aria-hidden="true"></div>
  {/if}
  <div class="shade" aria-hidden="true"></div>
  <div class="content">
    <div class="hero">
      {#if data.poster}
        {#key data.entry.path}<div class="poster" data-cover={data.entry.path} data-shape="own"><ThumbImg url={data.poster} kind="dir" iconSize={56} />{@render tools()}</div>{/key}
      {:else}
        <div class="poster icon"><KindIcon kind={tracks[0]?.kind ?? 'dir'} size={56} />{@render tools()}</div>
      {/if}
      <div class="info">
        <h1 lang={jaLang(name.title)}>{name.title}{#if (work || name.code) && !secret}{' '}<span class="hcode"><CodeChip code={work?.code ?? name.code} /></span>{/if}</h1>
        {#if work && !own}<p class="of">{tx('In {name}', { name: sfw.name(data.entry.path, tr(work.title)) })}</p>{/if}
        {#if work}<WorkFacts {work} {secret} playMs={total} {onTerm} />{/if}
        {#if !work || data.entry.tags?.length}
          <p class="meta">
            {#if !work && kinds}<span>{kinds}</span>{/if}
            {#if !work && total}<span>{fmtTime(total)}</span>{/if}
            {#each data.entry.tags ?? [] as t (t)}<span class="chip">{tagName(t)}</span>{/each}
          </p>
        {/if}
        <div class="actions">
          {#if resume}
            <button class="btn primary" onclick={() => onPlay(resume.track, resume.at)}>
              <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>{tx('Resume from {time}', { time: fmtTime(resume.at) })}
            </button>
            <button class="btn" onclick={() => onPlay(resume.track, 0)}>{tx('Start over')}</button>
          {:else if tracks.length}
            <button class="btn primary" onclick={() => onPlay(first!, 0)}>
              <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>{tx('Play')}
            </button>
          {/if}
          <MarkButtons entry={data.entry} {onMark} compact />
          {#if tracks.length || data.folders?.length}<button class="iconbtn" aria-label={tx('Add to playlist')} title={tx('Add to playlist')} onclick={() => (actions.addTo = [data.entry])}><Icon name="plus" /></button>{/if}
          <button class="iconbtn" aria-label={tx('More')} title={tx('More')} aria-haspopup="menu" aria-expanded={!!menu} bind:this={moreBtn} onclick={openMenu}><Icon name="dots" /></button>
          <span class="yours"><span aria-hidden="true">{tx('Your rating')}</span><Stars entry={data.entry} /></span>
        </div>
        {#if !secret}<p class="where"><PathLine path={data.entry.path} /></p>{/if}
        <div class="wd">
          <WorkDetails {work} path={data.entry.path} {own} page shown={name.title} editions={data.editions} {onTerm} onChanged={onWork} onOpen={onOpenWork} />
        </div>
      </div>
    </div>

    <div class="bar">
      <ViewSwitch mode="tracks" onPick={onBrowse} />
      {#if work && kinds}<span class="kinds">{kinds}</span>{/if}
      <button class="toggle" aria-pressed={hideWatched} onclick={onHideWatched}>{tx('Hide watched')}</button>
      {#if blocked}<BlockedNote count={blocked} />{/if}
    </div>

    {#if folders.length}
      <ul class="folders" aria-label={tx('Folders')}>
        {#each folders as f (f.path)}
          {@const art = folderArt(f)}
          <li>
            <button class="folder" data-go={f.offline ? undefined : itemLoc(f.path)} class:off={tileBadges(f, false).offline} onclick={() => onOpenFolder(f)}>
              <span class="fart" data-cover={f.path}>{#if art}<ThumbImg url={art + '&v=256'} kind="dir" iconSize={24} />{:else}<KindIcon kind="dir" size={24} />{/if}</span>
              <span class="fname" lang={jaLang(nameOf(f))} title={tipOf(f)}>{nameOf(f)}</span>
              {#if f.watched}<span class="seen" role="img" aria-label={tx('Watched')}><Icon name="check" /></span>{:else if f.watchedCount}<span class="part">{f.watchedCount}/{f.mediaCount}</span>{/if}
            </button>
          </li>
        {/each}
      </ul>
    {/if}

    {#if tracks.length}
      <TrackList path={data.entry.path} {list} poster={data.poster} {highlight} {hideWatched} onPlay={(t) => onPlay(t)} {onMark} />
      {#if hidden}<p class="none">{tx(hidden === 1 ? '{n} watched track is hidden.' : '{n} watched tracks are hidden.', { n: hidden })}</p>{/if}
    {:else if !data.folders?.length}
      <p class="none">{tx('No audio or video files in this folder. “All files” shows what else is here.')}</p>
    {/if}
    <FolderBookmarks path={data.entry.path} {tracks} {onPlay} />
    <DocList list={blockedTags.seen(data.docs ?? [])} />
    {#if work}<SimilarWorks path={data.entry.path} code={work.code} onOpen={onOpenWork} />{/if}
  </div>
</div>
{#if menu}
  <ContextMenu x={menu.x} y={menu.y} onClose={() => { menu = null; if (!actions.cover) moreBtn?.focus() }}
    items={[{ label: tx('Surprise me from here'), action: onSurprise }, { label: tx('Upload files'), hidden: uploads.target !== data.entry.path, action: () => uploads.pick() }, { label: tx('Cover and PV…'), hidden: !files.allowed, action: () => covers() }, { label: tx('Move the cover…'), hidden: !files.allowed || !data.poster, action: () => covers('position') }, keepItem(data.entry.path), downloadOf([data.entry]), ...files.items([data.entry], false)]} />
{/if}
{#if sample}<SampleVideo src={sample} name={name.title} onClose={() => (sample = '')} />{/if}

<style>
  .page { position: relative; height: 100%; overflow: hidden auto; isolation: isolate; background: var(--bg); }
  .bg { position: absolute; inset: 0 0 auto; height: min(78vh, 720px); z-index: -2; background-size: cover; background-position: center 20%; -webkit-mask-image: linear-gradient(#000 45%, transparent 85%); mask-image: linear-gradient(#000 45%, transparent 85%); }
  .bg { animation: me-fade 0.6s 0.36s var(--ease) backwards; } /* after the cover has landed */
  .bg.video { width: 100%; object-fit: cover; object-position: center 20%; pointer-events: none; }
  .bg.blur { filter: blur(28px) saturate(1.2); transform: scale(1.15); opacity: 0.38; }
  .shade { position: absolute; inset: 0 0 auto; height: min(78vh, 720px); z-index: -1; background: linear-gradient(180deg, color-mix(in srgb, var(--bg) 56%, transparent) 0%, color-mix(in srgb, var(--bg) 82%, transparent) 45%, var(--bg) 85%); }
  .page:not(.has-bg) .shade { background: radial-gradient(900px 400px at 10% 0%, var(--accent-soft), transparent 70%); }
  .content { --gutter: clamp(16px, 4vw, 48px); position: relative; padding: clamp(24px, 5vh, 48px) var(--gutter) 40px; max-width: 1100px; }
  .hero { display: flex; gap: 28px; align-items: flex-start; margin-bottom: 24px; flex-wrap: wrap; }
  /* Covers keep their own shape: works are wide, films tall, albums square. */
  .poster { position: relative; flex: none; height: clamp(168px, 17vw, 220px); min-width: 120px; max-width: min(320px, 84vw); overflow: hidden; border-radius: 12px; box-shadow: var(--shadow-lg); background: var(--surface-3); }
  .poster :global(img) { width: auto; max-width: min(320px, 84vw); }
  .poster::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); }
  .poster.icon { display: grid; place-items: center; aspect-ratio: 1; }
  /* Positioned, so the words lie over the shadow of the cover above or beside them, not under it. */
  .info { position: relative; flex: 1; min-width: 240px; }
  h1 { margin: 0 0 10px; font: 600 28px/1.25 var(--font-display); letter-spacing: -0.02em; overflow-wrap: anywhere; }
  .hcode { display: inline-flex; vertical-align: 0.15em; margin-left: 4px; }
  .of { margin: -4px 0 10px; color: var(--muted); }
  .meta { display: flex; flex-wrap: wrap; gap: 8px 14px; align-items: center; margin: 10px 0 0; color: var(--muted); font-variant-numeric: tabular-nums; }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 18px; }
  .actions .iconbtn { width: 36px; height: 36px; border-radius: 999px; color: inherit; }
  .actions :global(.marks.compact) { gap: 8px; }
  .yours { display: inline-flex; align-items: center; gap: 6px; color: var(--muted); font-size: 13px; }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-bottom: 16px; }
  .kinds { margin: 0 4px 0 6px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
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
  .where { margin: 12px 0 0; }
  .wd { margin-top: 22px; user-select: text; -webkit-user-select: text; }
  .none { color: var(--muted); }
  @media (max-width: 767px) {
    .hero { gap: 18px; margin-bottom: 20px; }
    .poster { height: 168px; }
    h1 { font-size: 23px; }
    .info { min-width: 100%; }
    .yours { width: 100%; }
    .kinds { display: none; }
  }
  @media (pointer: coarse) { .actions .btn { height: 42px; } .actions :global(.m), .actions .iconbtn { width: 42px; height: 42px; } .toggle { height: 40px; } }
</style>
