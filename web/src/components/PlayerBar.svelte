<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { fmtTime } from '../lib/time'
  import { timeAt } from '../lib/seekSheet'
  import SeekPicture from './SeekPicture.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import Icon from './Icon.svelte'
  import BarMenu from './BarMenu.svelte'
  import Marquee from './Marquee.svelte'
  import PlayerMore from './PlayerMore.svelte'
  import SoundPanel from './SoundPanel.svelte'
  import SubsPanel from './SubsPanel.svelte'
  import BookmarkMarks from './BookmarkMarks.svelte'
  import BookmarkPanel from './BookmarkPanel.svelte'
  import { fill } from '../lib/soundWords'
  import { badge, offeredQualities, qualityLabel, shownQuality, isQuality } from '../lib/stream'

  function mini() {
    player.exitFullscreen()
    player.mini = true
  }

  // A finger or button held on the bar keeps it up in fullscreen.
  function release() {
    if (!player.hoverHold) return // a bar that fades away under a resting mouse "leaves" it too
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
  // The picture over the bar: under a resting mouse, under a finger or button held, and for a
  // moment after a key.
  let hoverT = $state<number | null>(null)
  let pressed = $state(false)
  let keyed = $state(false)
  let keyTimer: ReturnType<typeof setTimeout> | undefined
  const peekT = $derived(dragT ?? (pressed || keyed ? player.time : hoverT))
  const videoId = $derived(cur?.kind === 'video' && cur.id > 0 && canPlay && player.duration > 0 ? cur.id : 0)
  const videoKey = $derived(new RegExp(`/api/thumb/${videoId}\\?(?:.*&)?k=([^&]+)`).exec(cur?.thumb ?? '')?.[1] ?? '')
  function peek(e: PointerEvent & { currentTarget: HTMLInputElement }) {
    if (e.pointerType !== 'mouse') return
    const r = e.currentTarget.getBoundingClientRect()
    hoverT = timeAt(e.clientX - r.left, r.width, player.duration)
  }
  // After the slider's own "change", which needs the value it was left at.
  function letGo() {
    setTimeout(() => { pressed = false; dragT = null })
  }
  function key(e: KeyboardEvent) {
    if (!/^(Arrow|Page|Home|End)/.test(e.key)) return
    keyed = true
    clearTimeout(keyTimer)
    keyTimer = setTimeout(() => (keyed = false), 1200)
  }

  const quals = $derived(offeredQualities(player.info))
  const mode = $derived(badge(player.info))
  // "Transcoding 720p": only the words are turned.
  const modeText = $derived(mode.replace(/^[A-Za-z ]+?(?= \d|$)/, (m) => say(m)))
  const skipText = (dir: 'Back' | 'Forward', n: number) => fill(say(dir === 'Back' ? 'Back {n} seconds' : 'Forward {n} seconds'), { n })
  // Where A and B lie on the line, whose knob keeps inside its ends.
  const spot = (t: number) => (player.duration > 0 ? `calc(7px + (100% - 14px) * ${Math.min(1, t / player.duration)})` : '0')
  const loopMarks = $derived(player.loop ? [player.loop.a, player.loop.b] : player.loopFrom !== null ? [player.loopFrom] : [])
  const thumb = $derived(cur?.thumb ? cur.thumb + '&v=256' : player.source.poster || '')
</script>

<footer class="bar" class:idle aria-label={say('Playback controls')}
  onpointerdown={() => (player.hoverHold = true)}
  onpointerup={release} onpointerleave={release} onpointercancel={release}>
  <div class="skipped" role="status">{#if player.skippedSec}<span>{fill(say('Skipped {n} s'), { n: player.skippedSec })}</span>{/if}</div>
  <!-- The cover lights the bar, like a lamp behind it. -->
  {#if thumb}<div class="amb" aria-hidden="true"><ThumbImg url={thumb} quiet fade /></div>{/if}
  <div class="now">
    {#if cur}
      <button class="th" onclick={() => (player.viewOpen ? player.closeView() : player.openView())}
        aria-label={say(player.viewOpen ? 'Hide player' : 'Show player')} title={say(player.viewOpen ? 'Hide player' : 'Show player')}>
        {#if thumb}<ThumbImg url={thumb} kind={cur!.kind} iconSize={20} />{:else}<KindIcon kind={cur!.kind} size={20} />{/if}
      </button>
      <!-- The cover beside it is the button for the keyboard. -->
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <span class="txt open" onclick={() => { if (!player.viewOpen) player.openView() }}>
        <span class="name"><Marquee text={nameOf(cur!)} title={tipOf(cur!)} /></span>
        <span class="sub"><Marquee text={sfw.beside(cur!.path, player.source.title)} title={sfw.beside(cur!.path, player.source.folder)} /></span>
      </span>
    {/if}
  </div>

  <div class="mid">
    <div class="buttons">
      <button class="iconbtn" aria-label={say('Previous')} title="{say('Previous')} (Shift+P)" disabled={idle} onclick={() => player.prev()}>
        <svg viewBox="0 0 16 16"><path d="M4 3v10M13 3.5v9L6 8z" class="fill" /></svg>
      </button>
      <button class="iconbtn skip" aria-label={skipText('Back', player.skip.back)} title="{skipText('Back', player.skip.back)} (←)" disabled={!canPlay} onclick={() => player.skipBack()}>
        <svg viewBox="0 0 20 20"><path d="M3 11a7 7 0 107-7H7M9.2 1.6L6.7 4l2.5 2.4" /><text x="10" y="13.6" class:long={player.skip.back > 99}>{player.skip.back}</text></svg>
      </button>
      <button class="play" aria-label={say(player.paused ? 'Play' : 'Pause')} title="{say('Play/Pause')} (Space)" disabled={!canPlay} onclick={() => player.toggle()}>
        {#if player.paused}
          <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>
        {:else}
          <svg viewBox="0 0 16 16"><path d="M4.5 3h2.5v10H4.5zM9 3h2.5v10H9z" /></svg>
        {/if}
      </button>
      <button class="iconbtn skip" aria-label={skipText('Forward', player.skip.forward)} title="{skipText('Forward', player.skip.forward)} (→)" disabled={!canPlay} onclick={() => player.skipForward()}>
        <svg viewBox="0 0 20 20"><path d="M17 11a7 7 0 11-7-7h3M10.8 1.6L13.3 4l-2.5 2.4" /><text x="10" y="13.6" class:long={player.skip.forward > 99}>{player.skip.forward}</text></svg>
      </button>
      <button class="iconbtn" aria-label={say('Next')} title="{say('Next')} (Shift+N)" disabled={!player.hasNext} onclick={() => player.next()}>
        <svg viewBox="0 0 16 16"><path d="M12 3v10M3 3.5v9L10 8z" class="fill" /></svg>
      </button>
      <button class="iconbtn small phone" aria-label={say('Small player')} title={say('Small player: hide everything else')} disabled={idle} onclick={mini}><Icon name="mini" size={18} /></button>
    </div>
    <div class="seek">
      <span class="t">{fmtTime(shownT * 1000)}</span>
      <span class="line">
      <input type="range" min="0" max={player.duration || 0} step="0.1" value={shownT} disabled={!canPlay || !player.duration}
        aria-label={say('Seek')} aria-valuetext="{fmtTime(shownT * 1000)} / {fmtTime(player.duration * 1000)}" style="--pct:{pct}%"
        oninput={(e) => (dragT = Number(e.currentTarget.value))}
        onchange={(e) => { player.seek(Number(e.currentTarget.value)); dragT = null }}
        onpointerdown={() => (pressed = true)} onpointerup={letGo} onpointercancel={letGo}
        onpointerenter={peek} onpointermove={peek} onpointerleave={() => (hoverT = null)} onkeydown={key} />
      {#each loopMarks as t, i (i)}<i class="mark" class:off={player.loop?.on === false} style="left:{spot(t)}">{i ? tx('B') : tx('A')}</i>{/each}
      <BookmarkMarks />
      {#if videoId}
        {#key videoId}
          <SeekPicture id={videoId} k={videoKey} durationMs={player.info?.durationMs || Math.round(player.duration * 1000)}
            time={peekT ?? player.time} show={peekT !== null} playing={!player.paused} />
        {/key}
      {/if}
      </span>
      <span class="t">{fmtTime(player.duration * 1000)}</span>
    </div>
  </div>

  <div class="right">
    {#if player.info?.mode === 'transcode'}<span class="badge busy" title={say('How the server is sending this file')}>{modeText}</span>{/if}
    {#if quals.length}
      <BarMenu class="quality" label={say('Quality')} title={say('Quality (lower uses less bandwidth; converted on the server)')}
        value={shownQuality(player.quality, quals)} options={quals.map((q) => ({ value: q, label: say(qualityLabel(q)) }))}
        onpick={(v) => { if (isQuality(v)) player.setQuality(v) }} />
    {/if}
    <SubsPanel />
    <BookmarkPanel />
    <BarMenu class="speed" label={say('Playback speed')} disabled={idle}
      value={player.rate} options={RATES.map((r) => ({ value: r, label: r + '×' }))} onpick={(v) => player.setRate(v)} />
    <button class="iconbtn mute" aria-label={say(player.muted || player.volume === 0 ? 'Unmute' : 'Mute')} title="{say('Mute')} (M)" onclick={() => player.toggleMute()}>
      {#if player.muted || player.volume === 0}
        <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM11.5 6l3 4M14.5 6l-3 4" /></svg>
      {:else}
        <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM11.5 5.5a3.5 3.5 0 010 5" /></svg>
      {/if}
    </button>
    <input class="vol" type="range" min="0" max={player.maxVolume} step="0.01" value={player.muted ? 0 : player.volume} aria-label={say('Volume')}
      style="--pct:{((player.muted ? 0 : player.volume) / player.maxVolume) * 100}%" oninput={(e) => player.setVolume(Number(e.currentTarget.value))} />
    <SoundPanel />
    <button class="iconbtn bgplay" class:on={player.background} aria-pressed={player.background} aria-label={say('Play in background')}
      title={player.background ? say('Play in background: on (keeps playing when the screen is locked or the player is closed)') : say('Play in background: off')}
      onclick={() => player.setBackground(!player.background)}>
      <svg viewBox="0 0 16 16"><path d="M3 10V8a5 5 0 0110 0v2M3 10h2v4H4a1 1 0 01-1-1zM13 10h-2v4h1a1 1 0 001-1z" /></svg>
    </button>
    <PlayerMore rates={RATES} />
    <button class="iconbtn small wide" aria-label={say('Small player')} title={say('Small player: hide everything else')} disabled={idle} onclick={mini}><Icon name="mini" size={18} /></button>
    <button class="iconbtn" aria-label={say(player.fullscreen ? 'Exit fullscreen' : 'Fullscreen')} title="{say('Fullscreen')} (F)" disabled={idle}
      onclick={() => player.toggleFullscreen()}>
      <svg viewBox="0 0 16 16"><path d="M2 6V2h4M10 2h4v4M14 10v4h-4M6 14H2v-4" /></svg>
    </button>
    <button class="iconbtn stopbtn" aria-label={say('Stop and close')} title={say('Stop')} disabled={idle} onclick={() => player.stop()}>
      <svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg>
    </button>
  </div>
</footer>

<style>
  .bar {
    /* The right group takes the width it needs (auto), so it can never slide under the middle controls. */
    flex: none; height: var(--bar-h); display: grid; grid-template-columns: minmax(0, 1fr) minmax(280px, 2fr) auto;
    align-items: center; gap: 16px; padding: 0 16px; position: relative; z-index: 32;
    padding-left: max(16px, var(--safe-left)); padding-right: max(16px, var(--safe-right));
    padding-bottom: var(--safe-bottom); box-sizing: content-box;
  }
  .skipped { position: absolute; left: 0; right: 0; bottom: 100%; display: flex; justify-content: center; pointer-events: none; }
  .skipped span { margin-bottom: 6px; padding: 3px 10px; border: 1px solid var(--border); border-radius: 999px; background: var(--surface-3); color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .amb {
    position: absolute; inset: 0; z-index: -1; overflow: hidden; opacity: 0.38; pointer-events: none;
    -webkit-mask-image: linear-gradient(90deg, #000, rgba(0, 0, 0, 0.35) 45%, transparent 85%); mask-image: linear-gradient(90deg, #000, rgba(0, 0, 0, 0.35) 45%, transparent 85%);
  }
  .amb :global(img) { filter: blur(40px) saturate(1.5); transform: scale(1.3); }
  :global(.app.fs) .amb { display: none; }
  .now { display: flex; align-items: center; gap: 12px; min-width: 0; }
  .th { flex: none; width: 54px; height: 54px; padding: 0; border: 0; border-radius: 9px; box-shadow: var(--shadow-sm); overflow: hidden; background: var(--surface-3); display: grid; place-items: center; color: var(--muted); }
  .th :global(img) { object-fit: cover; }
  button.th:hover { outline: 2px solid var(--accent); outline-offset: 1px; }
  .txt { display: grid; min-width: 0; }
  .open { flex: 1; cursor: pointer; }
  .name { font-weight: 600; letter-spacing: -0.005em; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sub { font-size: 12px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .mid { display: grid; gap: 2px; justify-items: center; min-width: 0; }
  .buttons { display: flex; align-items: center; gap: 6px; }
  .iconbtn :global(.fill) { fill: currentColor; }
  .play {
    flex: none; width: 42px; height: 42px; border-radius: 50%; border: 0; display: grid; place-items: center;
    background: var(--text); color: var(--bg);
  }
  .play { transition: transform 0.2s var(--ease-out); }
  .play svg { animation: me-pop 0.18s var(--ease-out); }
  .play:hover:not(:disabled) { transform: scale(1.05); }
  .play:active:not(:disabled) { transform: scale(0.96); }
  .play svg { width: 16px; height: 16px; fill: currentColor; }
  .seek { width: 100%; display: flex; align-items: center; gap: 10px; }
  .t { font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; min-width: 44px; }
  .seek .t:first-child { text-align: right; }
  .line { position: relative; flex: 1; display: flex; }
  .line input { flex: 1; min-width: 0; touch-action: none; }
  /* A and B stand on the line like little flags. */
  .mark { position: absolute; top: -5px; width: 0; font: 600 10px/1 var(--font); color: var(--accent); pointer-events: none; display: flex; justify-content: center; }
  .mark::after { content: ''; position: absolute; top: 10px; width: 2px; height: 8px; border-radius: 1px; background: currentColor; }
  .mark.off { color: var(--muted); }
  .skip { width: 40px; }
  .skip svg { width: 26px; height: 26px; stroke-width: 1.2; }
  .skip text { fill: currentColor; stroke: none; font: 600 6.8px var(--font); text-anchor: middle; font-variant-numeric: tabular-nums; letter-spacing: -0.02em; }
  .skip text.long { font-size: 5.4px; }
  .right { display: flex; align-items: center; justify-content: flex-end; gap: 4px; }
  .vol { width: 90px; }
  .badge {
    flex: none; margin-right: 4px; padding: 2px 8px; border-radius: 999px; font-size: 12px; font-weight: 500; white-space: nowrap;
    color: var(--muted); background: var(--hover);
  }
  .badge.busy { color: var(--accent); }
  .phone { display: none; }
  .bgplay.on { color: var(--accent); }
  .bar { transition: opacity 0.25s var(--ease); animation: bar-in 0.28s var(--ease-out); }
  @keyframes bar-in { from { transform: translateY(100%); } }
  /* Nothing to control yet: the page has the room, and the bar slides in with the first file. */
  .bar.idle { display: none; }
  .seek input::-webkit-slider-thumb { opacity: 0; transition: opacity 0.12s; }
  .seek input:hover::-webkit-slider-thumb, .seek input:focus-visible::-webkit-slider-thumb { opacity: 1; }
  @media (pointer: coarse) { .seek input::-webkit-slider-thumb { opacity: 1; } }
  /* Landscape phones and small windows: drop the extras so the controls keep their room. */
  @media (max-width: 1100px) {
    .vol, .badge { display: none; }
  }
  @media (max-width: 900px) {
    .right :global(.speed) { display: none; }
  }
  @media (max-width: 767px) {
    .bar { border-top: 1px solid var(--border); }
    .amb { -webkit-mask-image: none; mask-image: none; }
    .bar { grid-template-columns: minmax(0, 1fr) auto; gap: 8px; padding: 0 10px; }
    .mid { grid-column: 1 / -1; grid-row: 2; }
    .bar { height: auto; padding: 6px max(10px, var(--safe-right)) max(6px, var(--safe-bottom)) max(10px, var(--safe-left)); }
    /* The volume is in the sound sheet there, playing in the background under More. */
    .right .mute, .right .bgplay, .right .wide { display: none; }
    /* Under the thumb, at the end of the row. */
    .buttons .phone { display: inline-grid; }
    .buttons { width: 100%; justify-content: space-between; }
    .buttons::before { content: ''; flex: 0 1 44px; } /* keeps Play in the middle */
    .buttons .iconbtn { width: 44px; height: 40px; }
    .buttons { gap: 2px; }
    .right .stopbtn { display: inline-grid; }
  }
</style>
