<script lang="ts">
  import { onMount } from 'svelte'
  import { jaLang } from '../lib/i18n.svelte'
  import { setOverlay } from '../lib/overlay'
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { nameOf, sfw } from '../lib/sfw.svelte'
  import { fill } from '../lib/soundWords'
  import { subsNow } from '../lib/subsNow.svelte'
  import { fmtTime } from '../lib/time'
  import Icon from './Icon.svelte'
  import KindIcon from './KindIcon.svelte'
  import MarkButtons, { type OnMark } from './MarkButtons.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import Toast from './Toast.svelte'

  // Only a small player, and nothing of the rest: as a music player looks. It lies over everything
  // and closes with Escape, Back, or the button under the thumb.
  let { onMark, toast = '', onToastDone }: { onMark: OnMark; toast?: string; onToastDone: () => void } = $props()

  let dlg: HTMLDialogElement
  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('.play')?.focus({ preventScroll: true })
    return () => { setOverlay(false); if (dlg.open) dlg.close() }
  })

  const cur = $derived(player.current)
  const canPlay = $derived(!!player.info && player.info.mode !== 'unsupported')
  const cover = $derived(cur?.thumb ? cur.thumb + '&v=512' : player.source.poster || '')
  let dragT = $state<number | null>(null) // the seek happens on release
  const shownT = $derived(dragT ?? player.time)
  const pct = $derived(player.duration > 0 ? Math.min(100, (shownT / player.duration) * 100) : 0)
  const line = $derived(sfw.hides(cur?.path) ? '' : subsNow.line)

  function key(e: KeyboardEvent) {
    const on = e.target as HTMLElement
    if (e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === ' ' && on.tagName !== 'BUTTON') player.toggle()
    else if (e.key === 'ArrowLeft' && on.tagName !== 'INPUT') player.skipBack()
    else if (e.key === 'ArrowRight' && on.tagName !== 'INPUT') player.skipForward()
    else return
    e.preventDefault()
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} class="mini" aria-label={say('Small player')} onclose={() => (player.mini = false)} onkeydown={key}>
  {#if cover}<div class="amb" aria-hidden="true"><ThumbImg url={cover} quiet fade /></div>{/if}
  {#if cur}
    <div class="card">
      <div class="art">
        {#if cover}{#key cover}<ThumbImg url={cover} kind={cur.kind} iconSize={64} />{/key}{:else}<KindIcon kind={cur.kind} size={64} />{/if}
      </div>
      <div class="head">
        <div class="txt">
          <p class="name" lang={jaLang(nameOf(cur))}>{nameOf(cur)}</p>
          <p class="sub">{sfw.beside(cur.path, player.source.title)}</p>
        </div>
        <MarkButtons entry={cur} {onMark} {say} compact />
      </div>
      {#if player.subId && player.cues.length}<p class="line" lang={jaLang(line)} aria-live="off">{line}</p>{/if}
      {#if player.error}<p class="err" role="alert">{say(player.error)}</p>{/if}
      <div class="seek">
        <input type="range" min="0" max={player.duration || 0} step="0.1" value={shownT} disabled={!canPlay || !player.duration} style="--pct:{pct}%"
          aria-label={say('Seek')} aria-valuetext="{fmtTime(shownT * 1000)} / {fmtTime(player.duration * 1000)}"
          oninput={(e) => (dragT = Number(e.currentTarget.value))} onchange={(e) => { player.seek(Number(e.currentTarget.value)); dragT = null }} />
        <div><span>{fmtTime(shownT * 1000)}</span><span>{fmtTime(player.duration * 1000)}</span></div>
      </div>
      <div class="buttons">
        <button class="iconbtn" aria-label={say('Previous')} onclick={() => player.prev()}><svg viewBox="0 0 16 16"><path d="M4 3v10M13 3.5v9L6 8z" class="fill" /></svg></button>
        <button class="iconbtn skip" aria-label={fill(say('Back {n} seconds'), { n: player.skip.back })} disabled={!canPlay} onclick={() => player.skipBack()}>
          <svg viewBox="0 0 20 20"><path d="M3 11a7 7 0 107-7H7M9.2 1.6L6.7 4l2.5 2.4" /><text x="10" y="13.6">{player.skip.back}</text></svg>
        </button>
        <button class="play" aria-label={say(player.paused ? 'Play' : 'Pause')} disabled={!canPlay} onclick={() => player.toggle()}>
          <svg viewBox="0 0 16 16"><path d={player.paused ? 'M5 3.5v9l7-4.5z' : 'M4.5 3h2.5v10H4.5zM9 3h2.5v10H9z'} /></svg>
        </button>
        <button class="iconbtn skip" aria-label={fill(say('Forward {n} seconds'), { n: player.skip.forward })} disabled={!canPlay} onclick={() => player.skipForward()}>
          <svg viewBox="0 0 20 20"><path d="M17 11a7 7 0 11-7-7h3M10.8 1.6L13.3 4l-2.5 2.4" /><text x="10" y="13.6">{player.skip.forward}</text></svg>
        </button>
        <button class="iconbtn" aria-label={say('Next')} disabled={!player.hasNext} onclick={() => player.next()}><svg viewBox="0 0 16 16"><path d="M12 3v10M3 3.5v9L10 8z" class="fill" /></svg></button>
      </div>
      <button class="btn back" onclick={() => dlg.close()}><Icon name="expand" />{say('Show everything')}</button>
    </div>
  {/if}
  {#if toast}<Toast message={toast} onDone={onToastDone} />{/if}
</dialog>

<style>
  .mini { width: 100vw; height: 100dvh; max-width: none; max-height: none; margin: 0; padding: 0; border: 0; overflow: hidden auto; background: var(--bg); color: var(--text); }
  .mini[open] { display: grid; place-items: center; animation: me-fade 0.18s var(--ease); }
  .amb { position: fixed; inset: 0; overflow: hidden; opacity: 0.3; pointer-events: none; }
  .amb :global(img) { width: 100%; height: 100%; object-fit: cover; filter: blur(70px) saturate(1.4); transform: scale(1.3); }
  .card { position: relative; box-sizing: border-box; width: min(360px, 100%); display: grid; gap: 14px; padding: 18px; padding-bottom: calc(18px + env(safe-area-inset-bottom)); }
  p { margin: 0; }
  .art { justify-self: center; width: min(100%, 46dvh); aspect-ratio: 1; display: grid; place-items: center; overflow: hidden; border-radius: var(--radius-lg); background: var(--surface-3); color: var(--muted); box-shadow: var(--shadow-lg); }
  .art :global(img) { width: 100%; height: 100%; object-fit: cover; }
  .head { display: flex; align-items: center; gap: 10px; min-width: 0; }
  .txt { flex: 1; min-width: 0; }
  .name { font: 600 17px/1.35 var(--font-display); overflow-wrap: anywhere; }
  .sub { margin-top: 2px; color: var(--muted); font-size: 13px; line-height: 1.4; overflow-wrap: anywhere; }
  .line { min-height: 2.9em; max-height: 2.9em; overflow: hidden; color: var(--text); font-size: 14px; line-height: 1.45; text-align: center; white-space: pre-line; }
  .err { color: var(--danger); font-size: 13px; }
  .mini .seek input[type='range'] { width: 100%; height: 24px; padding: 0; border: 0; background: none; touch-action: none; }
  .seek div { display: flex; justify-content: space-between; color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .buttons { display: flex; align-items: center; justify-content: space-between; }
  .iconbtn { width: 48px; height: 48px; }
  .iconbtn svg { width: 20px; height: 20px; }
  .iconbtn .fill { fill: currentColor; }
  .skip svg { width: 30px; height: 30px; stroke-width: 1.2; }
  .skip text { fill: currentColor; stroke: none; font: 600 6.8px var(--font); text-anchor: middle; }
  .play { flex: none; width: 64px; height: 64px; display: grid; place-items: center; border: 0; border-radius: 50%; background: var(--text); color: var(--bg); transition: transform 0.2s var(--ease-out); }
  .play:active:not(:disabled) { transform: scale(0.95); }
  .play svg { width: 24px; height: 24px; fill: currentColor; }
  .back { justify-self: center; display: inline-flex; align-items: center; gap: 6px; min-height: 44px; }
  /* A phone on its side: the cover beside the rest. */
  @media (max-height: 520px) and (orientation: landscape) {
    .card { width: min(720px, 100%); grid-template-columns: auto minmax(0, 1fr); gap: 8px 24px; align-items: center; }
    .art { grid-row: 1 / span 6; width: min(70dvh, 300px); }
    .line { min-height: 0; }
  }
  @media (prefers-reduced-motion: reduce) { .mini[open] { animation: none; } }
</style>
