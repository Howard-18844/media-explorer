<script lang="ts">
  import ThumbImg from './ThumbImg.svelte'
  import { tick } from 'svelte'
  import type { FolderData } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { fraction, resumeAt } from '../lib/progress'
  import { fmtTime } from '../lib/time'
  import KindIcon from './KindIcon.svelte'

  let { data, highlight = null, onPlay, onBrowse }: {
    data: FolderData
    highlight?: string | null // a track path to point out (from Continue watching)
    onPlay: (index: number, startMs?: number) => void
    onBrowse: () => void // open the folder as a normal grid
  } = $props()

  const tracks = $derived(data.tracks)
  const total = $derived(tracks.reduce((s, t) => s + (t.durationMs ?? 0), 0))
  const kinds = $derived.by(() => {
    const v = tracks.filter((t) => t.kind === 'video').length
    const a = tracks.length - v
    const parts = []
    if (v) parts.push(`${v} ${v === 1 ? 'video' : 'videos'}`)
    if (a) parts.push(`${a} ${a === 1 ? 'track' : 'tracks'}`)
    return parts.join(' · ')
  })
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
  const bg = $derived(data.backdrop || data.poster || '')
  const reduceMotion = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches

  let list: HTMLOListElement | undefined = $state()
  $effect(() => {
    const h = highlight
    if (!h) return
    tick().then(() => list?.querySelector<HTMLElement>('[data-hl]')?.scrollIntoView({ block: 'center' }))
  })
</script>

<div class="page" class:has-bg={!!bg || !!data.backdropVideo}>
  {#if data.backdropVideo && !reduceMotion}
    <!-- cover.mp4 stands in for a missing backdrop image: muted, looping, behind the shade. -->
    <video class="bg video" src={data.backdropVideo} autoplay muted loop playsinline
      disablepictureinpicture preload="auto" aria-hidden="true" tabindex="-1"></video>
  {:else if bg}
    <div class="bg" class:blur={!data.backdrop} style="background-image:url('{bg}')" aria-hidden="true"></div>
  {/if}
  <div class="shade" aria-hidden="true"></div>
  <div class="content">
    <div class="hero">
      {#if data.poster}
        <div class="poster"><ThumbImg url={data.poster} kind="dir" iconSize={56} /></div>
      {:else}
        <div class="poster icon"><KindIcon kind={tracks[0]?.kind ?? 'dir'} size={56} /></div>
      {/if}
      <div class="info">
        <h1>{data.title || data.entry.name}</h1>
        <p class="meta">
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
            <button class="btn primary" onclick={() => onPlay(0, 0)}>
              <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>Play
            </button>
          {/if}
          <button class="btn ghost" onclick={onBrowse}>Show all files</button>
        </div>
      </div>
    </div>

    {#if tracks.length}
      <ol class="tracks" bind:this={list} aria-label="Tracks">
        {#each tracks as t, i (t.path)}
          {@const p = player.progressFor(t)}
          {@const playing = player.current?.path === t.path}
          <li data-hl={highlight === t.path ? '' : undefined}>
            <button class="track" class:hl={highlight === t.path} class:playing disabled={!!t.offline} onclick={() => onPlay(i)}
              aria-current={playing ? 'true' : undefined}>
              <span class="num">
                {#if playing && !player.paused}
                  <span class="eq" aria-label="Playing"><i></i><i></i><i></i></span>
                {:else}{i + 1}{/if}
              </span>
              <span class="tname" title={t.name}>{t.name}</span>
              {#if resumeAt(p) > 0}
                <span class="tprog" title="Stopped at {fmtTime(p!.positionMs)}"><span style="width:{fraction(p) * 100}%"></span></span>
                <span class="at">{fmtTime(p!.positionMs)}</span>
              {/if}
              <span class="dur">{t.durationMs ? fmtTime(t.durationMs) : ''}</span>
            </button>
          </li>
        {/each}
      </ol>
    {:else}
      <p class="none">No audio or video files in this folder.</p>
    {/if}
  </div>
</div>

<style>
  .page { position: relative; height: 100%; overflow: auto; isolation: isolate; background: var(--bg); }
  .bg { position: absolute; inset: 0 0 auto; height: min(78vh, 720px); z-index: -2; background-size: cover; background-position: center 20%; }
  .bg.video { width: 100%; object-fit: cover; object-position: center 20%; pointer-events: none; }
  .bg.blur { filter: blur(28px) saturate(1.2); transform: scale(1.15); opacity: 0.6; }
  .shade { position: absolute; inset: 0 0 auto; height: min(78vh, 720px); z-index: -1; background: linear-gradient(180deg, color-mix(in srgb, var(--bg) 30%, transparent) 0%, color-mix(in srgb, var(--bg) 82%, transparent) 45%, var(--bg) 85%); }
  .page:not(.has-bg) .shade { background: radial-gradient(900px 400px at 10% 0%, var(--accent-soft), transparent 70%); }
  .content { position: relative; padding: clamp(24px, 6vh, 64px) clamp(16px, 4vw, 48px) 40px; max-width: 1100px; }
  .hero { display: flex; gap: 28px; align-items: flex-end; margin-bottom: 32px; flex-wrap: wrap; }
  .poster { width: clamp(140px, 18vw, 220px); aspect-ratio: 2 / 3; overflow: hidden; object-fit: cover; border-radius: var(--radius); box-shadow: var(--shadow-lg); background: var(--surface-3); }
  .poster.icon { display: grid; place-items: center; aspect-ratio: 1; }
  .info { flex: 1; min-width: 240px; }
  h1 { margin: 0 0 10px; font: 800 clamp(26px, 3.4vw, 42px)/1.1 var(--font-display); letter-spacing: -0.02em; text-shadow: 0 2px 20px rgba(0, 0, 0, 0.35); word-break: break-word; }
  .meta { display: flex; flex-wrap: wrap; gap: 8px 14px; align-items: center; margin: 0 0 18px; color: var(--muted); font-weight: 600; }
  .actions { display: flex; flex-wrap: wrap; gap: 10px; }
  .btn.ghost { background: transparent; }
  .tracks { list-style: none; margin: 0; padding: 0; display: grid; gap: 2px; }
  .track {
    width: 100%; display: grid; grid-template-columns: 36px 1fr auto auto auto; gap: 14px; align-items: center;
    padding: 10px 12px; text-align: left; background: transparent; border: 0; border-radius: var(--radius-sm); color: inherit;
  }
  .track:hover:not(:disabled) { background: var(--hover); }
  .track.hl { background: var(--accent-soft); box-shadow: inset 3px 0 0 var(--accent); }
  .track.playing .tname { color: var(--accent-strong); }
  .num { color: var(--muted); font-variant-numeric: tabular-nums; text-align: center; }
  .tname { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
  .tprog { width: 80px; height: 4px; border-radius: 4px; background: var(--border-strong); overflow: hidden; }
  .tprog span { display: block; height: 100%; background: var(--accent); }
  .at, .dur { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .dur { min-width: 56px; text-align: right; }
  .none { color: var(--muted); }
  .eq { display: inline-flex; gap: 2px; align-items: flex-end; height: 14px; }
  .eq i { width: 3px; background: var(--accent); border-radius: 1px; animation: eq 0.9s ease-in-out infinite; }
  .eq i:nth-child(2) { animation-delay: -0.3s; }
  .eq i:nth-child(3) { animation-delay: -0.6s; }
  @keyframes eq { 0%, 100% { height: 4px; } 50% { height: 14px; } }
  @media (max-width: 767px) {
    .hero { align-items: flex-start; }
    .poster { width: 120px; }
    .tprog { display: none; }
  }
</style>
