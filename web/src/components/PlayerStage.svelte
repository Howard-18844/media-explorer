<script lang="ts">
  import ThumbImg from './ThumbImg.svelte'
  import { onMount } from 'svelte'
  import { player } from '../lib/player.svelte'
  import { keysBlocked } from '../lib/overlay'
  import KindIcon from './KindIcon.svelte'

  // Mounted while something is queued, so the element (and audio) survives closing the view.
  let { visible }: { visible: boolean } = $props()

  let video: HTMLVideoElement
  onMount(() => {
    player.attach(video)
    const fs = () => player.syncFullscreen()
    document.addEventListener('fullscreenchange', fs)
    document.addEventListener('webkitfullscreenchange', fs)
    return () => {
      document.removeEventListener('fullscreenchange', fs)
      document.removeEventListener('webkitfullscreenchange', fs)
      player.release(video)
      video.pause()
      video.removeAttribute('src')
      video.load()
    }
  })

  // Opening the view moves focus onto it, so list shortcuts behind it no longer fire.
  let backBtn: HTMLButtonElement | undefined = $state()
  $effect(() => {
    if (visible) backBtn?.focus({ preventScroll: true })
  })

  const cur = $derived(player.current)
  const isAudio = $derived(cur?.kind === 'audio')
  const art = $derived(player.source.poster || (cur?.thumb ? cur.thumb + '&v=512' : ''))
  const bg = $derived(player.source.backdrop || player.source.poster || '')

  // In fullscreen a finger tap shows or hides the controls (like Jellyfin); a mouse click still plays/pauses.
  let lastPointer = ''
  function videoClick() {
    if (player.fullscreen && lastPointer === 'touch') {
      if (!player.controlsHidden) player.hideControls()
      else player.poke()
    } else player.toggle()
  }

  function onKey(e: KeyboardEvent) {
    if (player.fullscreen) player.poke()
    if (!visible || keysBlocked(e) || e.ctrlKey || e.metaKey || e.altKey) return
    const t = e.target as HTMLElement | null
    if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)) return
    // Space on a focused button already clicks it.
    if ((e.key === ' ' || e.key === 'Enter') && t && t.tagName === 'BUTTON') return
    const k = e.key
    if (k === ' ' || k === 'k') player.toggle()
    else if (k === 'ArrowLeft' || k === 'j') player.seekBy(-10)
    else if (k === 'ArrowRight' || k === 'l') player.seekBy(10)
    else if (k === 'ArrowUp') player.setVolume(player.volume + 0.05)
    else if (k === 'ArrowDown') player.setVolume(player.volume - 0.05)
    else if (k === 'f') player.toggleFullscreen()
    else if (k === 'm') player.toggleMute()
    else if (k === 'N' && e.shiftKey) player.next()
    else if (k === 'P' && e.shiftKey) player.prev()
    else if (k === 'Escape' && !document.fullscreenElement) {
      if (player.fullscreen) player.exitFullscreen()
      else player.closeView()
    }
    else return
    e.preventDefault()
  }
</script>

<svelte:window onkeydown={onKey} />

<section class="stage" class:visible class:audio={isAudio} aria-label="Player" aria-hidden={!visible}>
  {#if isAudio && bg}<div class="bg" style="background-image:url('{bg}')" aria-hidden="true"></div>{/if}
  <div class="top">
    <button class="back" bind:this={backBtn} onclick={() => player.closeView()} aria-label="Back to folder" title="Back (Esc)">
      <svg viewBox="0 0 16 16"><path d="M13 8H3M7 4L3 8l4 4" /></svg>
    </button>
    <div class="titles">
      <span class="title" title={cur?.name}>{cur?.name ?? ''}</span>
      {#if player.source.title}<span class="from">{player.source.title}</span>{/if}
    </div>
  </div>

  <!-- svelte-ignore a11y_media_has_caption, a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <video bind:this={video} playsinline preload="auto" class:hidden={isAudio}
    onpointerdown={(e) => (lastPointer = e.pointerType)} onclick={videoClick} ondblclick={() => player.toggleFullscreen()}></video>

  {#if isAudio}
    <div class="art">
      {#if art}<ThumbImg url={art} kind="audio" iconSize={96} />{:else}<KindIcon kind="audio" size={96} />{/if}
    </div>
  {/if}

  {#if player.error}
    <div class="msg" role="alert">
      <KindIcon kind={cur?.kind ?? 'video'} size={40} />
      <p class="mtitle">Can't play this here yet</p>
      <p>{player.error}</p>
      <div class="mact">
        {#if cur}<a class="btn" href={'/api/file/' + cur.id} download>Download file</a>{/if}
        {#if player.hasNext}<button class="btn" onclick={() => player.next()}>Next</button>{/if}
      </div>
    </div>
  {:else if player.loading}
    <div class="spin" aria-label="Loading"></div>
  {/if}
</section>

<style>
  .stage {
    position: absolute; inset: 0; z-index: 30; background: #000; color: #fff; display: grid; place-items: center;
    grid-template: minmax(0, 1fr) / minmax(0, 1fr);
    visibility: hidden; opacity: 0; transform: scale(0.985); transition: opacity 0.2s var(--ease), transform 0.2s var(--ease), visibility 0s 0.2s;
  }
  .stage.visible { visibility: visible; opacity: 1; transform: none; transition: opacity 0.2s var(--ease), transform 0.2s var(--ease); }
  .stage.audio { background: var(--bg); color: var(--text); }
  .bg { position: absolute; inset: 0; background-size: cover; background-position: center; filter: blur(40px) saturate(1.3) brightness(0.55); transform: scale(1.2); }
  video { width: 100%; height: 100%; object-fit: contain; background: #000; grid-area: 1 / 1; }
  video.hidden { display: none; }
  .art { grid-area: 1 / 1; position: relative; width: min(420px, 70%); aspect-ratio: 1; border-radius: var(--radius-lg); overflow: hidden; display: grid; place-items: center; background: var(--surface-3); box-shadow: var(--shadow-lg); }
  .art :global(img) { width: 100%; height: 100%; object-fit: cover; }
  .top {
    position: absolute; top: 0; left: 0; right: 0; z-index: 2; display: flex; align-items: center; gap: 12px; padding: 14px 16px;
    background: linear-gradient(180deg, rgba(0, 0, 0, 0.65), transparent); color: #fff; pointer-events: none;
  }
  .top > * { pointer-events: auto; }
  .back {
    width: 40px; height: 40px; flex: none; display: grid; place-items: center; border-radius: 50%;
    background: rgba(255, 255, 255, 0.12); border: 0; color: #fff; backdrop-filter: blur(8px);
  }
  .back:hover { background: rgba(255, 255, 255, 0.24); }
  .back svg { width: 18px; height: 18px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
  .titles { display: grid; min-width: 0; }
  .title { font-weight: 700; font-size: 16px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .from { font-size: 12px; opacity: 0.75; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .msg {
    grid-area: 1 / 1; z-index: 1; max-width: 420px; margin: 16px; padding: 24px; text-align: center; display: grid; justify-items: center; gap: 6px;
    background: var(--surface); color: var(--text); border: 1px solid var(--border); border-radius: var(--radius-lg); box-shadow: var(--shadow-lg);
  }
  .msg p { margin: 0; color: var(--muted); }
  .msg .mtitle { color: var(--text); font-weight: 700; font-size: 16px; margin-top: 6px; }
  .mact { display: flex; gap: 8px; margin-top: 12px; }
  .mact a { text-decoration: none; }
  .spin { grid-area: 1 / 1; z-index: 1; width: 44px; height: 44px; border-radius: 50%; border: 3px solid rgba(255, 255, 255, 0.2); border-top-color: var(--accent); animation: spin 0.8s linear infinite; pointer-events: none; }
  @keyframes spin { to { transform: rotate(360deg); } }
</style>
