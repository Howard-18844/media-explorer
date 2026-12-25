<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { msg, t as tx } from '../lib/i18n.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import { onMount } from 'svelte'
  import { player } from '../lib/player.svelte'
  import { playerText, say } from '../lib/playerText.svelte'
  import { keysBlocked } from '../lib/overlay'
  import KindIcon from './KindIcon.svelte'
  import MarkButtons, { type OnMark } from './MarkButtons.svelte'
  import { lyricIndex } from '../lib/subtitles'
  import { fmtTime } from '../lib/time'
  import { createGestures, type Hud, type Zoom } from '../lib/gestures'
  import { native } from '../lib/native'
  import { positionOf } from '../lib/covers'
  import { soundStore } from '../lib/soundStore.svelte'
  import { subsVars } from '../lib/subsLook'

  // Mounted while something is queued, so the element (and audio) survives closing the view.
  let { visible, onMark }: { visible: boolean; onMark: OnMark } = $props()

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

  // A converted video starts anew at every jump, and the element is black until it arrives. The last
  // picture stays in front meanwhile.
  let still: HTMLCanvasElement
  let held = $state(false)
  onMount(() => {
    let turn = 0
    const drop = () => (held = false)
    // The first picture of the new spot is drawn a moment after "loadeddata".
    const arrived = () => {
      const v = video as HTMLVideoElement & { requestVideoFrameCallback?: (f: () => void) => number }
      const mine = turn
      const shown = () => { if (mine === turn) drop() }
      if (v.requestVideoFrameCallback) v.requestVideoFrameCallback(shown)
      setTimeout(shown, 400) // no picture is reported, as may happen while paused
    }
    player.holdPicture = (on) => {
      turn++
      if (!on) { drop(); return }
      if (held || document.hidden || !visible || !video.videoWidth || video.readyState < 2) return
      still.width = video.videoWidth
      still.height = video.videoHeight
      still.getContext('2d')?.drawImage(video, 0, 0)
      held = true
    }
    video.addEventListener('loadeddata', arrived)
    video.addEventListener('playing', drop)
    return () => {
      player.holdPicture = null
      video.removeEventListener('loadeddata', arrived)
      video.removeEventListener('playing', drop)
    }
  })
  $effect(() => { if (player.error || !visible) held = false })

  // Opening the view moves focus onto it, so list shortcuts behind it no longer fire.
  let backBtn: HTMLButtonElement | undefined = $state()
  $effect(() => {
    if (visible) backBtn?.focus({ preventScroll: true })
  })

  const cur = $derived(player.current)
  const isAudio = $derived(cur?.kind === 'audio')
  // A cover chosen for this song's own folder goes before that of the work it is part of.
  const own = $derived(!!cur?.coverVideo || !!cur?.coverStill)
  const art = $derived((own ? '' : player.source.poster) || (cur?.thumb ? cur.thumb + '&v=512' : ''))
  const bg = $derived(sfw.pic(player.source.backdrop || player.source.poster))
  // A song plays over its folder's cover.mp4 when there is one (muted, looping, paused with the song).
  const reduceMotion = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
  const clip = $derived(isAudio && !reduceMotion ? sfw.pic(cur?.coverVideo || (own ? '' : player.source.coverVideo)) : '')
  let badClip = $state('') // one the browser can't play: the still stands in
  const coverVid = $derived(clip === badClip ? '' : clip)
  let coverEl: HTMLVideoElement | undefined = $state()
  $effect(() => {
    const v = coverEl
    if (!v || !coverVid) return
    if (visible && !player.paused) v.play().catch(() => {})
    else v.pause()
  })

  // Lyrics: the sung line stays in the middle unless the user scrolled the list a moment ago.
  const hasLyrics = $derived(isAudio && player.lyricsMode && player.cues.length > 0)
  const untimed = $derived(!!player.subTrack?.untimed)
  const lyricI = $derived(hasLyrics && !untimed ? lyricIndex(player.cues, player.time - player.subDelay) : -1)
  let lyricsEl: HTMLDivElement | undefined = $state()
  let userScrolled = 0
  $effect(() => {
    const i = lyricI
    if (!lyricsEl || !visible || Date.now() - userScrolled < 4000) return
    const line = lyricsEl.children[Math.max(0, i)] as HTMLElement | undefined
    if (!line) return
    lyricsEl.scrollTo({ top: line.offsetTop - lyricsEl.clientHeight / 2 + line.clientHeight / 2, behavior: 'smooth' })
  })

  // A finger uses the gestures below; a mouse click still plays/pauses and a double click goes fullscreen.
  let lastPointer = ''
  function videoClick() {
    if (lastPointer !== 'touch') player.toggle()
  }
  function videoDbl() {
    if (lastPointer !== 'touch') player.toggleFullscreen()
  }

  let stageEl: HTMLElement
  let hud = $state<Hud | null>(null)
  let lockShown = $state(false)
  let zoom = $state<Zoom>({ scale: 1, x: 0, y: 0 })
  // The page can't change the phone's brightness, so in a browser it dims the picture instead.
  let dim = $state(1)
  const FITS = ['contain', 'cover', 'fill'] as const
  const FIT_LABEL = { contain: msg('Fit'), cover: msg('Crop'), fill: msg('Stretch') }
  let fit = $state<(typeof FITS)[number]>('contain')
  let lockTimer: ReturnType<typeof setTimeout> | undefined
  function showUnlock() {
    lockShown = true
    clearTimeout(lockTimer)
    lockTimer = setTimeout(() => (lockShown = false), 2500)
  }
  $effect(() => { if (player.lockAsked) showUnlock() })
  let rate0 = 1
  const g = createGestures({
    size: () => { const r = stageEl.getBoundingClientRect(); return { w: r.width, h: r.height, left: r.left, top: r.top } },
    time: () => player.time,
    duration: () => player.duration,
    canSeek: () => !!player.info && player.info.mode !== 'unsupported' && player.duration > 0,
    volume: () => (native ? native.getVolume() : player.muted ? 0 : player.volume),
    brightness: () => (native ? native.getBrightness() : dim),
    zoom: () => zoom,
    locked: () => player.locked,
    seek: (t) => player.seek(t),
    seekBy: (d) => player.seekBy(d),
    skip: () => player.skip,
    setVolume: (v) => (native ? native.setVolume(v) : player.setVolume(v)),
    setBrightness: (v) => { if (native) native.setBrightness(v); else dim = Math.max(0.15, v) },
    setZoom: (z) => { if (!isAudio) zoom = z },
    tap: () => {
      if (player.locked) {
        showUnlock()
      } else if (!player.fullscreen) player.toggle()
      else if (player.controlsHidden) player.poke()
      else player.hideControls()
    },
    togglePlay: () => player.toggle(),
    fast: (on) => {
      if (on) { rate0 = player.rate; player.setRate(2) } else player.setRate(rate0)
    },
    hud: (h) => (hud = h),
    fmt: (s) => fmtTime(s * 1000),
  })
  onMount(() => () => { g.destroy(); clearTimeout(lockTimer) })
  // Buttons, the lyrics list and messages keep their own touches.
  const onPicture = (e: PointerEvent) => e.pointerType === 'touch' && !(e.target as Element).closest('button, a, .lyrics, .msg')
  const fingers = new Set<number>()
  function pdown(e: PointerEvent) {
    lastPointer = e.pointerType
    if (!onPicture(e)) return
    fingers.add(e.pointerId)
    try { stageEl.setPointerCapture(e.pointerId) } catch { /* the finger is already up */ }
    g.down(e.pointerId, e.clientX, e.clientY)
  }
  function pmove(e: PointerEvent) { if (fingers.has(e.pointerId)) g.move(e.pointerId, e.clientX, e.clientY) }
  function pup(e: PointerEvent) { if (fingers.delete(e.pointerId)) g.up(e.pointerId, e.clientX, e.clientY, e.timeStamp) }
  function pcancel(e: PointerEvent) { if (fingers.delete(e.pointerId)) g.cancel(e.pointerId) }
  function setLock(on: boolean) {
    player.locked = on
    lockShown = false
    if (on) player.hideControls()
    else player.poke()
  }
  // A new file, or leaving fullscreen, starts unzoomed and unlocked. Only the path counts: marks change the entry.
  const curPath = $derived(cur?.path)
  $effect(() => {
    void curPath
    void player.fullscreen
    zoom = { scale: 1, x: 0, y: 0 }
    player.locked = false
  })

  function onKey(e: KeyboardEvent) {
    if (player.fullscreen) player.poke()
    if (!visible || keysBlocked(e) || e.ctrlKey || e.metaKey || e.altKey) return
    const t = e.target as HTMLElement | null
    if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)) return
    // Space on a focused button already clicks it.
    if ((e.key === ' ' || e.key === 'Enter') && t && t.tagName === 'BUTTON') return
    const k = e.key
    if (k === ' ' || k === 'k') player.toggle()
    else if (k === 'ArrowLeft' || k === 'j') player.skipBack()
    else if (k === 'ArrowRight' || k === 'l') player.skipForward()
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

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section bind:this={stageEl} class="stage" class:locked={player.locked} onpointerdown={pdown} onpointermove={pmove} onpointerup={pup} onpointercancel={pcancel} class:visible class:audio={isAudio} class:fs={player.fullscreen} style={subsVars(soundStore.s.subs)} aria-label={say('Player')} aria-hidden={!visible}>
  {#if isAudio && bg}<div class="bg" style="background-image:url('{bg}')" style:background-position={positionOf(bg) || null} aria-hidden="true"></div>{/if}
  <div class="top">
    <button class="back" bind:this={backBtn} onclick={() => player.closeView()} aria-label={say('Back to folder')} title="{say('Back')} (Esc)">
      <svg viewBox="0 0 16 16"><path d="M13 8H3M7 4L3 8l4 4" /></svg>
    </button>
    <div class="titles">
      <span class="title" lang={jaLang(cur ? nameOf(cur) : '')} title={cur && tipOf(cur)}>{cur ? nameOf(cur) : ''}</span>
      {#if sfw.beside(cur?.path, player.source.title)}<span class="from">{player.source.title}</span>{/if}
    </div>
    {#if cur && !isAudio}
      <button class="fit" title={say('How the picture fills the screen')} onclick={() => (fit = FITS[(FITS.indexOf(fit) + 1) % FITS.length])}>{say(FIT_LABEL[fit])}</button>
    {/if}
    {#if native && cur && !isAudio && player.fullscreen}<button class="fit" title={say('Turn the picture')} aria-pressed={player.vertical} onclick={() => player.rotate()}>{say('Rotate')}</button>{/if}
    {#if cur && player.canMx}<button class="fit" title={say('Continue in MX Player Pro')} onclick={() => player.openMx()}>MX</button>{/if}
    <!-- It names the language it changes to, in that language. -->
    <button class="fit" lang={playerText.lang === 'zh' ? 'en' : 'zh-Hant'} title={playerText.lang === 'zh' ? 'Show the site in English' : '改用繁體中文'} onclick={() => playerText.toggle()}>{playerText.lang === 'zh' ? 'EN' : '中文'}</button>
    {#if cur}<div class="topmarks"><MarkButtons entry={cur} {onMark} {say} compact /></div>{/if}
  </div>

  <!-- svelte-ignore a11y_media_has_caption, a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <video bind:this={video} playsinline preload="auto" class:hidden={isAudio}
    style:object-fit={fit} style:transform={zoom.scale > 1 ? `translate(${zoom.x}px, ${zoom.y}px) scale(${zoom.scale})` : undefined}
    poster={!isAudio && cur?.thumb && !player.error && !sfw.hidesPic(cur.thumb) ? cur.thumb + '&v=512' : undefined}
    onclick={videoClick} ondblclick={videoDbl}></video>
  <canvas class="still" class:held bind:this={still} aria-hidden="true" style:object-fit={fit}
    style:transform={zoom.scale > 1 ? `translate(${zoom.x}px, ${zoom.y}px) scale(${zoom.scale})` : undefined}></canvas>
  {#if dim < 1}<div class="dim" style="opacity:{1 - dim}" aria-hidden="true"></div>{/if}
  {#if hud}
    <div class="hud" class:left={hud.side === 'left'} class:right={hud.side === 'right'} aria-hidden="true">
      <svg viewBox="0 0 16 16">
        {#if hud.icon === 'volume'}<path d="M2 6h3l4-3v10l-4-3H2zM11.5 5.5a3.5 3.5 0 010 5" />
        {:else if hud.icon === 'brightness'}<circle cx="8" cy="8" r="2.6" /><path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4" />
        {:else if hud.icon === 'zoom'}<circle cx="7" cy="7" r="4.5" /><path d="M10.5 10.5L14 14M5 7h4M7 5v4" />
        {:else if hud.side === 'left'}<path d="M8 4L3.5 8 8 12M13 4L8.5 8l4.5 4" />
        {:else}<path d="M3 4l4.5 4L3 12M8 4l4.5 4L8 12" />{/if}
      </svg>
      <span>{hud.text.replace(/ s$/, ' ' + say('s'))}</span>
      {#if hud.level !== undefined}<span class="lvl"><span style="width:{hud.level * 100}%"></span></span>{/if}
    </div>
  {/if}
  {#if player.locked}
    {#if lockShown}<button class="lock" onclick={() => setLock(false)}><svg viewBox="0 0 16 16"><path d="M3.5 7.5h9v6h-9zM5.5 7.5V5a2.5 2.5 0 015 0v2.5" /></svg>{say('Unlock')}</button>{/if}
  {:else if player.fullscreen && !player.controlsHidden}
    <button class="lock round" aria-label={say('Lock the screen')} title={say('Lock the screen')} onclick={() => setLock(true)}><svg viewBox="0 0 16 16"><path d="M3.5 7.5h9v6h-9zM5.5 7.5V5a2.5 2.5 0 014.9-.7" /></svg></button>
  {/if}

  {#if !hasLyrics && player.subLines.length}
    <div class="cc" aria-hidden="true">
      {#each player.subLines as l, i (i)}<div><span>{l}</span></div>{/each}
    </div>
  {/if}

  {#if isAudio}
    <div class="audiobox" class:withlyrics={hasLyrics}>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="art" class:vid={!!coverVid} onclick={videoClick} ondblclick={videoDbl}>
        {#if coverVid}
          <!-- Fetched only once the view shows it (the effect plays it); a new folder's clip starts afresh. -->
          {#key coverVid}
            <video class="covervid" bind:this={coverEl} src={coverVid} style:object-position={positionOf(coverVid) || null} onerror={() => (badClip = coverVid)} muted loop playsinline preload="none" aria-hidden="true"></video>
          {/key}
        {:else if art}<ThumbImg url={art} kind="audio" iconSize={96} />{:else}<KindIcon kind="audio" size={96} />{/if}
      </div>
      {#if hasLyrics}
        <div class="lyrics" class:tinted={player.fullscreen && soundStore.s.subs.color !== '#ffffff'} bind:this={lyricsEl} role="group" aria-label={say('Lyrics')}
          onwheel={() => (userScrolled = Date.now())} ontouchmove={() => (userScrolled = Date.now())}>
          {#each player.cues as c, i (i)}
            <button class="line" class:now={i === lyricI} class:past={i < lyricI} onclick={() => { if (untimed) return; userScrolled = 0; player.seek(c.start + player.subDelay) }}>{c.text}</button>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  {#if player.mxNote}
    <div class="msg" role="status">
      <KindIcon kind={cur?.kind ?? 'video'} size={40} />
      <p>{say(player.mxNote)}</p>
    </div>
  {:else if player.mxError}
    <div class="msg" role="alert">
      <KindIcon kind={cur?.kind ?? 'video'} size={40} />
      <p class="mtitle">{say(player.mxError)}</p>
      <div class="mact">
        <button class="btn" onclick={() => player.playHere()}>{say('Play here')}</button>
        <button class="btn" onclick={() => player.openMx()}>{say('Try MX again')}</button>
      </div>
    </div>
  {:else if player.error}
    <div class="msg" role="alert">
      <KindIcon kind={cur?.kind ?? 'video'} size={40} />
      <p class="mtitle">{say("Can't play this here yet")}</p>
      <p>{say(player.error)}</p>
      <div class="mact">
        {#if cur}<a class="btn" href={'/api/file/' + cur.id} download>{say('Download file')}</a>{/if}
        {#if player.hasNext}<button class="btn" onclick={() => player.next()}>{say('Next')}</button>{/if}
      </div>
    </div>
  {:else if player.loading}
    <div class="spin" aria-label={say('Loading')}></div>
  {/if}
</section>

<style>
  .stage {
    position: absolute; inset: 0; z-index: 30; background: #000; color: #fff; display: grid; place-items: center;
    grid-template: minmax(0, 1fr) / minmax(0, 1fr);
    visibility: hidden; opacity: 0; transition: opacity 0.22s var(--ease), transform 0.22s var(--ease), visibility 0s 0.22s;
  }
  /* The gestures own every touch on the picture; the lyrics still scroll. */
  .stage { touch-action: none; overflow: hidden; }
  .lyrics { touch-action: pan-y; }
  .titles { margin-right: auto; }
  .fit { flex: none; height: 32px; padding: 0 14px; border: 0; border-radius: 999px; background: rgba(255, 255, 255, 0.14); color: #fff; font-size: 13px; font-weight: 500; }
  .fit:hover { background: rgba(255, 255, 255, 0.24); }
  .fit[aria-pressed='true'] { background: #f2f0eb; color: #111110; }
  .dim { position: absolute; inset: 0; background: #000; pointer-events: none; z-index: 1; }
  .hud {
    position: absolute; left: 50%; top: 50%; transform: translate(-50%, -50%); z-index: 4; display: grid; justify-items: center; gap: 8px; min-width: 120px;
    padding: 14px 20px; border-radius: 16px; background: rgba(0, 0, 0, 0.72); color: #fff; font-size: 18px; font-weight: 600;
    font-variant-numeric: tabular-nums; white-space: pre; pointer-events: none;
  }
  .hud, .lock, .msg { animation: me-fade 0.16s var(--ease); }
  .hud.left { left: 20%; }
  .hud.right { left: 80%; }
  .hud svg { width: 28px; height: 28px; fill: none; stroke: currentColor; stroke-width: 1.5; stroke-linecap: round; stroke-linejoin: round; }
  .lvl { width: 140px; height: 4px; border-radius: 4px; background: rgba(255, 255, 255, 0.25); overflow: hidden; }
  .lvl span { display: block; height: 100%; background: var(--accent); }
  .lock svg { width: 20px; height: 20px; fill: none; stroke: currentColor; stroke-width: 1.5; stroke-linecap: round; stroke-linejoin: round; }
  .lock { display: inline-flex; align-items: center; justify-content: center; gap: 8px; position: absolute; left: 20px; top: 50%; transform: translateY(-50%); z-index: 5; height: 44px; padding: 0 18px; border: 0; border-radius: 999px; background: rgba(0, 0, 0, 0.6); color: #fff; font-weight: 600; }
  .lock.round { width: 44px; padding: 0; }
  .stage.locked .top { visibility: hidden; }
  .topmarks { flex: none; }
  /* A song's cover travels by itself; a picture that moves comes up from the bar. */
  .stage:not(.audio):not(.visible) { transform: translateY(28px); }
  .stage.visible { visibility: visible; opacity: 1; transform: none; transition: opacity 0.3s var(--ease-out), transform 0.36s var(--ease-out); }
  .stage.audio { background: var(--bg); color: var(--text); }
  .stage.audio.fs { background: #000; color: #fff; --text: #fff; --hover: rgba(255, 255, 255, 0.12); }
  .bg { position: absolute; inset: 0; background-size: cover; background-position: center; filter: blur(40px) saturate(1.3) brightness(0.55); transform: scale(1.2); }
  /* The glow lights up once the cover has landed: drawing it is work, and would hold the flight up. */
  .stage.visible .bg { animation: me-fade 0.6s 0.36s var(--ease) backwards; }
  video { width: 100%; height: 100%; object-fit: contain; background: #000; grid-area: 1 / 1; }
  video.hidden { display: none; }
  .still { grid-area: 1 / 1; width: 100%; height: 100%; pointer-events: none; visibility: hidden; }
  .still.held { visibility: visible; }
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
    font-size: calc(clamp(17px, 2.2vw, 26px) * var(--cc-size)); font-weight: 600; line-height: 1.35; color: var(--text); opacity: 0.38; white-space: pre-line;
    transition: opacity 0.2s var(--ease), transform 0.2s var(--ease); transform-origin: left center;
  }
  .stage.audio:has(> .bg) .lyrics { --text: #fff; } /* the glow behind them is dark in both themes */
  .line.past { opacity: 0.55; }
  .line.now { opacity: 1; transform: scale(1.04); }
  .lyrics.tinted .line.now { color: var(--cc-color); }
  .line:hover { opacity: 0.85; background: var(--hover); }
  @media (max-width: 767px) {
    .audiobox.withlyrics { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); gap: 12px; padding: 64px 16px 12px; }
    .withlyrics .art { width: min(150px, 40vw); }
    .lyrics { max-height: none; padding: 20vh 0; }
    .line { text-align: center; transform-origin: center; }
    .fit { padding: 0 9px; font-size: 12px; }
  }
  /* Subtitles sit low on the picture; Layout lifts them above the controls in fullscreen. */
  .cc {
    position: absolute; left: 4%; right: 4%; bottom: var(--cc-pos); transform: translateY(var(--cc-shift)); z-index: 1; display: grid; gap: 4px; justify-items: center;
    pointer-events: none; transition: bottom 0.25s var(--ease);
  }
  .cc span {
    display: inline-block; padding: 2px 10px; border-radius: 4px; background: rgba(0, 0, 0, var(--cc-back)); color: var(--cc-color); text-align: center;
    font-size: calc(clamp(15px, 2.4vw, 34px) * var(--cc-size)); font-weight: 600; line-height: 1.3; white-space: pre-line; text-shadow: 0 1px 2px #000, 0 0 3px rgba(0, 0, 0, 0.7);
  }
  .art { position: relative; width: min(420px, 70%); aspect-ratio: 1; border-radius: var(--radius-lg); overflow: hidden; display: grid; place-items: center; background: var(--surface-3); box-shadow: var(--shadow-lg); }
  .art :global(img) { width: 100%; height: 100%; object-fit: cover; }
  .top {
    position: absolute; top: 0; left: 0; right: 0; z-index: 2; display: flex; align-items: center; gap: 12px; padding: 14px 16px;
    background: linear-gradient(180deg, rgba(0, 0, 0, 0.65), transparent); color: #fff; pointer-events: none;
  }
  .top > * { pointer-events: auto; }
  @media (max-width: 767px) { .top { gap: 7px; padding: 14px 8px; } }
  .back {
    width: 40px; height: 40px; flex: none; display: grid; place-items: center; border-radius: 50%;
    background: rgba(255, 255, 255, 0.12); border: 0; color: #fff; backdrop-filter: blur(8px);
  }
  .back:hover { background: rgba(255, 255, 255, 0.24); }
  .back svg { width: 18px; height: 18px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
  .titles { display: grid; min-width: 0; }
  .title { font-weight: 600; font-size: 16px; letter-spacing: -0.01em; line-height: 1.35; overflow-wrap: anywhere; }
  .from { font-size: 12px; opacity: 0.75; line-height: 1.4; overflow-wrap: anywhere; }
  /* Upright on a phone the title has a line of its own, under the buttons: all of it shows. */
  @media (max-width: 767px) and (orientation: portrait) {
    .top { flex-wrap: wrap; }
    .back { margin-inline-end: auto; }
    .titles { order: 1; flex: 1 0 100%; padding: 0 8px; }
  }
  .msg {
    grid-area: 1 / 1; z-index: 1; max-width: 420px; margin: 16px; padding: 24px; text-align: center; display: grid; justify-items: center; gap: 6px;
    background: var(--surface); color: var(--text); border: 1px solid var(--border); border-radius: var(--radius-lg); box-shadow: var(--shadow-lg);
  }
  .msg p { margin: 0; color: var(--muted); }
  .msg .mtitle { color: var(--text); font-weight: 600; font-size: 16px; margin-top: 6px; }
  .mact { display: flex; gap: 8px; margin-top: 12px; }
  .mact a { text-decoration: none; }
  .spin { grid-area: 1 / 1; z-index: 1; width: 44px; height: 44px; border-radius: 50%; border: 3px solid rgba(255, 255, 255, 0.2); border-top-color: var(--accent); animation: spin 0.8s linear infinite; pointer-events: none; }
  @keyframes spin { to { transform: rotate(360deg); } }
</style>
