<script lang="ts">
  import { player } from '../lib/player.svelte'
  import { fmtTime } from '../lib/time'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import { badge, offeredQualities, qualityLabel, shownQuality, isQuality } from '../lib/stream'

  // A finger, mouse or keyboard focus on the bar keeps it up in fullscreen.
  function release() {
    player.hoverHold = false
    player.poke()
  }

  const RATES = [0.5, 0.75, 1, 1.25, 1.5, 2]
  const cur = $derived(player.current)
  const idle = $derived(!cur)
  const canPlay = $derived(!!player.info && player.info.mode !== 'unsupported')
  // While the thumb is dragged the bar shows the drag position; the seek happens on release.
  let dragT = $state<number | null>(null)
  const shownT = $derived(dragT ?? player.time)
  const pct = $derived(player.duration > 0 ? Math.min(100, (shownT / player.duration) * 100) : 0)
  const quals = $derived(offeredQualities(player.info))
  const mode = $derived(badge(player.info))
  const thumb = $derived(cur?.thumb ? cur.thumb + '&v=256' : player.source.poster || '')
</script>

<footer class="bar" class:idle aria-label="Playback controls"
  onpointerenter={(e) => { if (e.pointerType === 'mouse') player.hoverHold = true }}
  onpointerdown={() => (player.hoverHold = true)}
  onpointerleave={release} onpointercancel={release}
  onfocusin={() => (player.focusHold = true)}
  onfocusout={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node)) { player.focusHold = false; player.poke() } }}>
  <div class="now">
    {#if idle}
      <span class="th empty"><KindIcon kind="audio" size={20} /></span>
      <span class="txt"><span class="name muted">Nothing playing</span><span class="sub">Open a video or a song to start</span></span>
    {:else}
      <button class="th" onclick={() => (player.viewOpen ? player.closeView() : player.openView())}
        aria-label={player.viewOpen ? 'Hide player' : 'Show player'} title={player.viewOpen ? 'Hide player' : 'Show player'}>
        {#if thumb}<ThumbImg url={thumb} kind={cur!.kind} iconSize={20} />{:else}<KindIcon kind={cur!.kind} size={20} />{/if}
      </button>
      <span class="txt">
        <span class="name" title={cur!.name}>{cur!.name}</span>
        <span class="sub" title={player.source.folder}>{player.source.title}</span>
      </span>
    {/if}
  </div>

  <div class="mid">
    <div class="buttons">
      <button class="iconbtn" aria-label="Previous" title="Previous (Shift+P)" disabled={idle} onclick={() => player.prev()}>
        <svg viewBox="0 0 16 16"><path d="M4 3v10M13 3.5v9L6 8z" class="fill" /></svg>
      </button>
      <button class="iconbtn" aria-label="Back 10 seconds" title="Back 10 s (←)" disabled={!canPlay} onclick={() => player.seekBy(-10)}>
        <svg viewBox="0 0 16 16"><path d="M3 8a5 5 0 105-5H5M5 1v4h4" /></svg>
      </button>
      <button class="play" aria-label={player.paused ? 'Play' : 'Pause'} title="Play/Pause (Space)" disabled={!canPlay} onclick={() => player.toggle()}>
        {#if player.paused}
          <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>
        {:else}
          <svg viewBox="0 0 16 16"><path d="M4.5 3h2.5v10H4.5zM9 3h2.5v10H9z" /></svg>
        {/if}
      </button>
      <button class="iconbtn" aria-label="Forward 10 seconds" title="Forward 10 s (→)" disabled={!canPlay} onclick={() => player.seekBy(10)}>
        <svg viewBox="0 0 16 16"><path d="M13 8a5 5 0 11-5-5h3M11 1v4H7" /></svg>
      </button>
      <button class="iconbtn" aria-label="Next" title="Next (Shift+N)" disabled={!player.hasNext} onclick={() => player.next()}>
        <svg viewBox="0 0 16 16"><path d="M12 3v10M3 3.5v9L10 8z" class="fill" /></svg>
      </button>
    </div>
    <div class="seek">
      <span class="t">{fmtTime(shownT * 1000)}</span>
      <input type="range" min="0" max={player.duration || 0} step="0.1" value={shownT} disabled={!canPlay || !player.duration}
        aria-label="Seek" aria-valuetext="{fmtTime(shownT * 1000)} of {fmtTime(player.duration * 1000)}" style="--pct:{pct}%"
        oninput={(e) => (dragT = Number(e.currentTarget.value))}
        onchange={(e) => { player.seek(Number(e.currentTarget.value)); dragT = null }} />
      <span class="t">{fmtTime(player.duration * 1000)}</span>
    </div>
  </div>

  <div class="right">
    {#if mode}<span class="badge" class:busy={mode.startsWith('Trans') || mode.startsWith('Conv')} title="How the server is sending this file">{mode}</span>{/if}
    {#if quals.length}
      <select class="rate quality" aria-label="Quality" title="Quality (lower uses less bandwidth; converted on the server)"
        value={shownQuality(player.quality, quals)}
        onchange={(e) => { const v = e.currentTarget.value; if (isQuality(v)) player.setQuality(v) }}>
        {#each quals as q (q)}<option value={q}>{qualityLabel(q)}</option>{/each}
      </select>
    {/if}
    {#if player.subs.length}
      <select class="rate subs" class:on={!!player.subId} aria-label={player.isLyrics ? 'Lyrics' : 'Subtitles'}
        title={player.subError || (player.isLyrics ? 'Lyrics' : 'Subtitles')}
        value={player.subId ?? ''} onchange={(e) => player.setSub(e.currentTarget.value || null)}>
        <option value="">{player.isLyrics ? 'Lyrics off' : 'Subtitles off'}</option>
        {#each player.subs as t (t.id)}<option value={t.id}>{t.label}</option>{/each}
      </select>
    {/if}
    <select class="rate" aria-label="Playback speed" title="Playback speed" disabled={idle}
      value={player.rate} onchange={(e) => player.setRate(Number(e.currentTarget.value))}>
      {#each RATES as r (r)}<option value={r}>{r}×</option>{/each}
    </select>
    <button class="iconbtn" aria-label={player.muted || player.volume === 0 ? 'Unmute' : 'Mute'} title="Mute (M)" onclick={() => player.toggleMute()}>
      {#if player.muted || player.volume === 0}
        <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM11.5 6l3 4M14.5 6l-3 4" /></svg>
      {:else}
        <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM11.5 5.5a3.5 3.5 0 010 5" /></svg>
      {/if}
    </button>
    <input class="vol" type="range" min="0" max="1" step="0.01" value={player.muted ? 0 : player.volume} aria-label="Volume"
      style="--pct:{(player.muted ? 0 : player.volume) * 100}%" oninput={(e) => player.setVolume(Number(e.currentTarget.value))} />
    <button class="iconbtn bgplay" class:on={player.background} aria-pressed={player.background} aria-label="Play in background"
      title={player.background ? 'Play in background: on (keeps playing when the screen is locked or the player is closed)' : 'Play in background: off'}
      onclick={() => player.setBackground(!player.background)}>
      <svg viewBox="0 0 16 16"><path d="M3 10V8a5 5 0 0110 0v2M3 10h2v4H4a1 1 0 01-1-1zM13 10h-2v4h1a1 1 0 001-1z" /></svg>
    </button>
    <button class="iconbtn" aria-label={player.fullscreen ? 'Exit fullscreen' : 'Fullscreen'} title="Fullscreen (F)" disabled={idle || !player.isVideo}
      onclick={() => player.toggleFullscreen()}>
      <svg viewBox="0 0 16 16"><path d="M2 6V2h4M10 2h4v4M14 10v4h-4M6 14H2v-4" /></svg>
    </button>
    <button class="iconbtn" aria-label="Stop and close" title="Stop" disabled={idle} onclick={() => player.stop()}>
      <svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg>
    </button>
  </div>
</footer>

<style>
  .bar {
    /* The right group takes the width it needs (auto), so it can never slide under the middle controls. */
    flex: none; height: var(--bar-h); display: grid; grid-template-columns: minmax(0, 1fr) minmax(280px, 2fr) auto;
    align-items: center; gap: 16px; padding: 0 16px; background: var(--surface); border-top: 1px solid var(--border);
    padding-left: max(16px, env(safe-area-inset-left)); padding-right: max(16px, env(safe-area-inset-right));
    padding-bottom: env(safe-area-inset-bottom); box-sizing: content-box;
  }
  .now { display: flex; align-items: center; gap: 12px; min-width: 0; }
  .th { flex: none; width: 48px; height: 48px; padding: 0; border: 0; border-radius: 8px; overflow: hidden; background: var(--surface-3); display: grid; place-items: center; color: var(--muted); }
  .th :global(img) { object-fit: cover; }
  button.th:hover { outline: 2px solid var(--accent); outline-offset: 1px; }
  .txt { display: grid; min-width: 0; }
  .name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name.muted { color: var(--muted); }
  .sub { font-size: 12px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .mid { display: grid; gap: 2px; justify-items: center; min-width: 0; }
  .buttons { display: flex; align-items: center; gap: 6px; }
  .iconbtn :global(.fill) { fill: currentColor; }
  .play {
    width: 38px; height: 38px; border-radius: 50%; border: 0; display: grid; place-items: center;
    background: var(--text); color: var(--bg);
  }
  .play:hover:not(:disabled) { transform: scale(1.06); }
  .play svg { width: 16px; height: 16px; fill: currentColor; }
  .seek { width: 100%; display: flex; align-items: center; gap: 10px; }
  .t { font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; min-width: 44px; }
  .seek .t:first-child { text-align: right; }
  .seek input { flex: 1; }
  .right { display: flex; align-items: center; justify-content: flex-end; gap: 4px; }
  .vol { width: 90px; }
  .badge {
    flex: none; margin-right: 4px; padding: 2px 8px; border-radius: 999px; font-size: 11px; font-weight: 600; white-space: nowrap;
    color: var(--muted); background: var(--surface-3); border: 1px solid var(--border);
  }
  .badge.busy { color: var(--accent); border-color: color-mix(in srgb, var(--accent) 40%, transparent); }
  .bgplay.on { color: var(--accent); }
  .subs { max-width: 120px; text-overflow: ellipsis; }
  .subs.on { color: var(--accent); border-color: color-mix(in srgb, var(--accent) 45%, var(--border)); }
  .rate { height: 30px; padding: 0 4px; background: transparent; border: 1px solid var(--border); border-radius: var(--radius-sm); color: var(--muted); font-size: 12px; }
  input[type='range'] {
    -webkit-appearance: none; appearance: none; height: 16px; background: transparent; cursor: pointer;
  }
  input[type='range']::-webkit-slider-runnable-track {
    height: 4px; border-radius: 4px; background: linear-gradient(90deg, var(--accent) var(--pct, 0%), var(--border-strong) var(--pct, 0%));
  }
  input[type='range']::-moz-range-track { height: 4px; border-radius: 4px; background: var(--border-strong); }
  input[type='range']::-moz-range-progress { height: 4px; border-radius: 4px; background: var(--accent); }
  input[type='range']::-webkit-slider-thumb { -webkit-appearance: none; width: 12px; height: 12px; margin-top: -4px; border-radius: 50%; background: var(--text); border: 0; opacity: 0; transition: opacity 0.12s; }
  input[type='range']::-moz-range-thumb { width: 12px; height: 12px; border-radius: 50%; background: var(--text); border: 0; }
  input[type='range']:hover::-webkit-slider-thumb, input[type='range']:focus-visible::-webkit-slider-thumb { opacity: 1; }
  input[type='range']:disabled { cursor: default; opacity: 0.5; }
  /* Landscape phones and small windows: drop the extras so the controls keep their room. */
  @media (max-width: 1100px) {
    .vol, .badge { display: none; }
  }
  @media (max-width: 900px) {
    .rate:not(.quality):not(.subs) { display: none; }
  }
  @media (max-width: 767px) {
    /* Small screens need the room for the files; the bar appears once something plays. */
    .bar.idle { display: none; }
    .bar { grid-template-columns: minmax(0, 1fr) auto; gap: 8px; padding: 0 10px; }
    .mid { grid-column: 1 / -1; grid-row: 2; }
    .bar { height: auto; padding: 6px max(10px, env(safe-area-inset-right)) max(6px, env(safe-area-inset-bottom)) max(10px, env(safe-area-inset-left)); }
    .buttons .iconbtn[aria-label$='seconds'] { display: none; }
    .subs { max-width: 92px; }
    .right .iconbtn[aria-label='Stop and close'] { display: inline-grid; }
  }
</style>
