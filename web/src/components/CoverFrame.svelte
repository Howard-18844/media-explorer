<script lang="ts">
  import { onMount } from 'svelte'
  import { t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { frameApi } from '../lib/covers'
  import { sfw } from '../lib/sfw.svelte'
  import { fmtTime } from '../lib/time'
  import Icon from './Icon.svelte'
  import SeekPicture from './SeekPicture.svelte'

  // A cover out of a video: one is picked at once, and the slider finds any other. What is shown is
  // exactly what is saved.
  let { videos, busy, onPick }: {
    videos: Entry[]
    busy: boolean
    onPick: (pick: { file: string; at: number } | null) => void
  } = $props()

  // svelte-ignore state_referenced_locally
  let file = $state(videos[0].path)
  const video = $derived(videos.find((v) => v.path === file) ?? videos[0])
  let length = $state(0) // ms
  let at = $state(0)
  let src = $state('')
  let phase = $state<'finding' | 'loading' | 'ready' | 'error'>('finding')
  let err = $state('')
  let dragging = $state(false)
  let run: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  const last = $derived(length ? Math.max(0, length - 100) : Infinity) // a video may not say how long it is

  function begin(to: 'finding' | 'loading') {
    clearTimeout(timer)
    run?.abort()
    run = new AbortController()
    phase = to
    err = ''
    onPick(null) // not until it is seen
    return run.signal
  }
  function failed(e: unknown, signal: AbortSignal) {
    if (signal.aborted) return // a newer one runs
    err = (e as Error).message === 'offline' ? t('That drive is offline.') : t((e as Error).message)
    phase = 'error'
  }
  // The one for "Pick one for me", also when the window opens.
  async function best() {
    const signal = begin('finding')
    const f = file
    length = video.durationMs ?? 0
    try {
      const b = await frameApi.best(f, signal)
      if (signal.aborted) return
      length = b.durationMs || length
      at = b.at
      await show(signal)
    } catch (e) { failed(e, signal) }
  }
  async function show(signal: AbortSignal) {
    phase = 'loading'
    const f = file, ms = at
    try {
      const blob = await frameApi.picture(f, ms, signal)
      if (signal.aborted) return
      if (src) URL.revokeObjectURL(src)
      src = URL.createObjectURL(blob)
      phase = 'ready'
      onPick({ file: f, at: ms })
    } catch (e) { failed(e, signal) }
  }
  function goTo(ms: number, wait = 180) {
    at = Math.max(0, Math.min(last, Math.round(ms)))
    const signal = begin('loading')
    timer = setTimeout(() => void show(signal), wait)
  }
  function choose(path: string) {
    file = path
    if (src) URL.revokeObjectURL(src)
    src = ''
    void best()
  }
  onMount(() => {
    void best()
    return () => { clearTimeout(timer); run?.abort(); if (src) URL.revokeObjectURL(src) }
  })

  const STEPS = [-10, -1, -0.1, 0.1, 1, 10]
  const stepLabel = (s: number) => (s < 0 ? '−' : '+') + Math.abs(s).toLocaleString()
  const version = $derived(/[?&]k=([^&]+)/.exec(video.thumb ?? '')?.[1] ?? '')
</script>

<div class="frame">
  {#if videos.length > 1}
    <select class="field" aria-label={t('Video')} disabled={busy} value={file} onchange={(e) => choose(e.currentTarget.value)}>
      {#each videos as v (v.path)}<option value={v.path}>{sfw.name(v.path, v.name)}</option>{/each}
    </select>
  {/if}
  <div class="shot" class:waiting={phase !== 'ready'} aria-busy={phase === 'finding' || phase === 'loading'}>
    {#if src}<img {src} alt={t('The picture at {time}', { time: fmtTime(at) })} class:blur={sfw.hides(file)} />{/if}
    {#if phase === 'finding'}<p role="status">{t('Looking for a good picture…')}</p>
    {:else if phase === 'loading' && !src}<p role="status">{t('Loading…')}</p>
    {:else if phase === 'error'}<p role="alert">{err}</p>{/if}
  </div>
  {#if length > 0}
    <div class="slide">
      {#key file}<SeekPicture id={video.id} k={decodeURIComponent(version)} durationMs={length} time={at / 1000} show={dragging} playing={false} />{/key}
      <input type="range" min="0" max={last} step="100" value={at} disabled={busy} style="--pct:{last ? (at / last) * 100 : 0}%" aria-label={t('Place in the video')} aria-valuetext={fmtTime(at)}
        onpointerdown={() => (dragging = true)} onpointerup={() => (dragging = false)} onpointercancel={() => (dragging = false)} onblur={() => (dragging = false)}
        oninput={(e) => goTo(+e.currentTarget.value)} />
    </div>
  {/if}
    <div class="row">
      <div class="steps" role="group" aria-label={t('Move by seconds')}>
        {#each STEPS as s (s)}<button type="button" class="btn" disabled={busy || (s < 0 ? at <= 0 : at >= last)} aria-label={t('{n} seconds', { n: stepLabel(s) })} onclick={() => goTo(at + s * 1000, 80)}>{stepLabel(s)}</button>{/each}
      </div>
      <button type="button" class="btn auto" disabled={busy || phase === 'finding'} onclick={best}><Icon name="wand" />{t('Pick one for me')}</button>
      <span class="time">{fmtTime(at)}{length ? ' / ' + fmtTime(length) : ''}</span>
    </div>
</div>

<style>
  .frame { display: grid; gap: 12px; }
  p { margin: 0; }
  .shot { position: relative; display: grid; place-items: center; height: min(220px, 32dvh); overflow: hidden; border-radius: var(--radius); background: var(--surface-3); }
  .shot img { grid-area: 1 / 1; max-width: 100%; max-height: 100%; min-height: 0; object-fit: contain; transition: opacity 0.15s; }
  .shot.waiting img { opacity: 0.55; }
  .shot .blur { filter: blur(26px); }
  .shot p { grid-area: 1 / 1; z-index: 1; margin: 12px; padding: 8px 14px; border-radius: 999px; background: var(--surface); color: var(--text); font-size: 13px; text-align: center; }
  .slide { position: relative; display: flex; }
  .slide input { width: 100%; }
  .row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 14px; }
  .steps { display: flex; gap: 4px; }
  .steps .btn { min-width: 46px; justify-content: center; padding: 0 8px; font-variant-numeric: tabular-nums; }
  .time { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .auto { margin-inline-end: auto; display: inline-flex; align-items: center; gap: 6px; }
  .field { width: 100%; height: 38px; }
  @media (max-width: 767px) { .steps { flex: 1 0 100%; } .shot { height: min(260px, 32dvh); } .steps .btn { flex: 1; min-width: 0; } }
  @media (pointer: coarse) { .steps .btn, .auto { height: 42px; } .slide input { height: 32px; } }
</style>
