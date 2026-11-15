<script lang="ts">
  import ThumbImg from './ThumbImg.svelte'
  import { onMount } from 'svelte'
  import { player } from '../lib/player.svelte'
  import { keysBlocked } from '../lib/overlay'
  import KindIcon from './KindIcon.svelte'
  import { lyricIndex } from '../lib/subtitles'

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
  // A song plays over its folder's cover.mp4 when there is one (muted, looping, paused with the song).
  const reduceMotion = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
  const coverVid = $derived(isAudio && !reduceMotion ? player.source.coverVideo || '' : '')
  let coverEl: HTMLVideoElement | undefined = $state()
  $effect(() => {
    const v = coverEl
    if (!v || !coverVid) return
    if (visible && !player.paused) v.play().catch(() => {})
    else v.pause()
  })

  // Lyrics: the sung line stays in the middle unless the user scrolled the list a moment ago.
  const hasLyrics = $derived(isAudio && player.lyricsMode && player.cues.length > 0)
  const lyricI = $derived(hasLyrics ? lyricIndex(player.cues, player.time) : -1)
  let lyricsEl: HTMLDivElement | undefined = $state()
  let userScrolled = 0
  $effect(() => {
    const i = lyricI
    if (!lyricsEl || !visible || Date.now() - userScrolled < 4000) return
    const line = lyricsEl.children[Math.max(0, i)] as HTMLElement | undefined
    if (!line) return
    lyricsEl.scrollTo({ top: line.offsetTop - lyricsEl.clientHeight / 2 + line.clientHeight / 2, behavior: 'smooth' })
  })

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

<section class="stage" class:visible class:audio={isAudio} class:fs={player.fullscreen} aria-label="Player" aria-hidden={!visible}>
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

  {#if !hasLyrics && player.subLines.length}
    <div class="cc" aria-hidden="true">
      {#each player.subLines as l, i (i)}<div><span>{l}</span></div>{/each}
    </div>
  {/if}

  {#if isAudio}
    <div class="audiobox" class:withlyrics={hasLyrics}>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="art" class:vid={!!coverVid} onpointerdown={(e) => (lastPointer = e.pointerType)} onclick={videoClick}
        ondblclick={() => player.toggleFullscreen()}>
        {#if coverVid}
          <!-- Fetched only once the view shows it (the effect plays it); a new folder's clip starts afresh. -->
          {#key coverVid}
            <video class="covervid" bind:this={coverEl} src={coverVid} muted loop playsinline preload="none" aria-hidden="true"></video>
          {/key}
        {:else if art}<ThumbImg url={art} kind="audio" iconSize={96} />{:else}<KindIcon kind="audio" size={96} />{/if}
      </div>
      {#if hasLyrics}
        <div class="lyrics" bind:this={lyricsEl} role="group" aria-label="Lyrics"
          onwheel={() => (userScrolled = Date.now())} ontouchmove={() => (userScrolled = Date.now())}>
          {#each player.cues as c, i (i)}
            <button class="line" class:now={i === lyricI} class:past={i < lyricI} onclick={() => { userScrolled = 0; player.seek(c.start) }}>{c.text}</button>
          {/each}
        </div>
      {/if}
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
  .stage.audio.fs { background: #000; color: #fff; --text: #fff; --hover: rgba(255, 255, 255, 0.12); }
  .bg { position: absolute; inset: 0; background-size: cover; background-position: center; filter: blur(40px) saturate(1.3) brightness(0.55); transform: scale(1.2); }
  video { width: 100%; height: 100%; object-fit: contain; background: #000; grid-area: 1 / 1; }
  video.hidden { display: none; }
  .audiobox { grid-area: 1 / 1; width: 100%; height: 100%; display: grid; place-items: center; grid-template: minmax(0, 1fr) / minmax(0, 1fr); padding: 72px 24px 24px; min-height: 0; }
  /* Without lyrics the cover takes the whole stage, the way a video would. */
  .audiobox:not(.withlyrics) { container-type: size; }
  .audiobox:not(.withlyrics) .art { width: min(100cqw, 100cqh); }
  .stage.fs .audiobox:not(.withlyrics) { padding: 0; }
  .stage.fs .audiobox:not(.withlyrics) .art { border-radius: 0; box-shadow: none; }
  .audiobox:not(.withlyrics) .art.vid { aspect-ratio: auto; width: 100%; height: 100%; background: none; box-shadow: none; }
  .covervid { width: 100%; height: 100%; object-fit: cover; display: block; background: transparent; }
  .audiobox:not(.withlyrics) .covervid { object-fit: contain; }
  .audiobox.withlyrics { grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr); gap: 32px; max-width: 1100px; }
  .withlyrics .art { width: min(380px, 100%); }
  .lyrics {
    position: relative; width: 100%; height: 100%; max-height: 70vh; overflow-y: auto; padding: 30vh 0; scrollbar-width: none;
    mask-image: linear-gradient(transparent, #000 18%, #000 82%, transparent);
  }
  .lyrics::-webkit-scrollbar { display: none; }
  .line {
    display: block; width: 100%; text-align: left; background: none; border: 0; padding: 6px 4px; border-radius: var(--radius-sm);
    font-size: clamp(17px, 2.2vw, 26px); font-weight: 700; line-height: 1.35; color: var(--text); opacity: 0.38; white-space: pre-line;
    transition: opacity 0.2s var(--ease), transform 0.2s var(--ease); transform-origin: left center;
  }
  .line.past { opacity: 0.55; }
  .line.now { opacity: 1; transform: scale(1.04); }
  .line:hover { opacity: 0.85; background: var(--hover); }
  @media (max-width: 767px) {
    .audiobox.withlyrics { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); gap: 12px; padding: 64px 16px 12px; }
    .withlyrics .art { width: min(150px, 40vw); }
    .lyrics { max-height: none; padding: 20vh 0; }
    .line { text-align: center; transform-origin: center; }
  }
  /* Subtitles sit low on the picture; Layout lifts them above the controls in fullscreen. */
  .cc {
    position: absolute; left: 4%; right: 4%; bottom: 7%; z-index: 1; display: grid; gap: 4px; justify-items: center;
    pointer-events: none; transition: bottom 0.25s var(--ease);
  }
  .cc span {
    display: inline-block; padding: 2px 10px; border-radius: 4px; background: rgba(0, 0, 0, 0.62); color: #fff; text-align: center;
    font-size: clamp(15px, 2.4vw, 34px); font-weight: 600; line-height: 1.3; white-space: pre-line; text-shadow: 0 1px 2px #000;
  }
  .art { position: relative; width: min(420px, 70%); aspect-ratio: 1; border-radius: var(--radius-lg); overflow: hidden; display: grid; place-items: center; background: var(--surface-3); box-shadow: var(--shadow-lg); }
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
