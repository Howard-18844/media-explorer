<script lang="ts" module>
  import { api, type Entry } from '../lib/api'

  // Main files of an item folder, cached per path for the session.
  const mainsCache = new Map<string, Promise<Entry[]>>()
  // Bumped when a cached path is invalidated so a shown item refetches its main files.
  const mainsVersion = $state({ n: 0 })
  // invalidateMains drops the cached main files of an item folder whose listing changed.
  export function invalidateMains(path: string) {
    if (mainsCache.delete(path)) mainsVersion.n++
  }
  function loadMains(e: Entry): Promise<Entry[]> {
    let p = mainsCache.get(e.path)
    if (!p) {
      const ids = e.item?.main ?? []
      p = api.ls(e.path).then((r) => ids.map((id) => r.entries.find((x) => x.id === id)).filter((x): x is Entry => !!x))
      p.catch(() => mainsCache.delete(e.path))
      mainsCache.set(e.path, p)
    }
    return p
  }

  export function fmtSize(n: number): string {
    if (n < 1024) return n + ' B'
    const u = ['KB', 'MB', 'GB', 'TB']
    let i = -1
    do { n /= 1024; i++ } while (n >= 1024 && i < u.length - 1)
    return n.toFixed(n >= 100 ? 0 : 1) + ' ' + u[i]
  }
  export function fmtDuration(ms: number): string {
    const s = Math.round(ms / 1000)
    const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = s % 60
    const pad = (x: number) => String(x).padStart(2, '0')
    return h ? `${h}:${pad(m)}:${pad(r)}` : `${m}:${pad(r)}`
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import { offlineMessage } from '../lib/library'

  let { entry, selection, autoplay, paused = false }: {
    entry: Entry | null // the single entry to show
    selection: Entry[] // used for the multi-select summary
    autoplay: number // bumped by "open item" to start playback
    paused?: boolean // pause playback (viewer open, drawer closed)
  } = $props()

  const isItem = $derived(!!entry && entry.kind === 'dir' && !!entry.item)
  // An entry on an offline drive never reaches the server's file routes: no mains fetch, no player.
  const offline = $derived(!!entry?.offline)
  // Keyed by path (a string), so a same-path refresh (new Entry object) neither refetches nor resets
  // mains; the list is only used while its path matches the current item.
  const itemPath = $derived(isItem && !offline ? entry!.path : '')
  let mainsState = $state<{ path: string; list: Entry[] }>({ path: '', list: [] })
  const mains = $derived(mainsState.path === itemPath ? mainsState.list : [])
  $effect(() => {
    const p = itemPath
    void mainsVersion.n // refetch after invalidateMains; the old list stays until the new one lands
    if (!p) return
    const e = untrack(() => entry!)
    loadMains(e).then((list) => { if (untrack(() => itemPath) === p) mainsState = { path: p, list } }, () => {})
  })

  // The playable file: the entry itself, or an item folder's first main file.
  const target = $derived.by(() => {
    if (!entry || offline) return null
    const t = isItem ? mains[0] : entry
    return t && (t.kind === 'video' || t.kind === 'audio') ? t : null
  })

  const thumbUrl = $derived.by(() => {
    if (!entry) return ''
    if (isItem) return entry.item!.tile ? entry.item!.tile + '&v=512' : ''
    if (entry.thumb && (entry.kind === 'image' || entry.kind === 'video')) return entry.thumb + '&v=512'
    return ''
  })
  const hover = $derived(isItem ? entry!.item!.hover : undefined)
  // An audio item's hover image that turned out unavailable falls back to the tile, then the icon.
  let failedHover = $state('')
  const typeLabel = $derived(
    !entry ? '' : isItem ? 'Item folder' : entry.kind === 'dir' ? 'Folder'
      : (entry.name.includes('.') ? entry.name.split('.').pop()!.toUpperCase() + ' ' : '') + 'file (' + entry.kind + ')',
  )
  const dim = $derived(entry?.width && entry?.height ? `${entry.width} × ${entry.height}` : '')
  const total = $derived(selection.reduce((s, e) => s + (e.kind === 'dir' ? 0 : e.size), 0))

  // Media lifecycle: pause + release on selection change / unmount.
  function media(node: HTMLMediaElement) {
    return {
      destroy() {
        node.pause()
        node.removeAttribute('src')
        node.load()
      },
    }
  }
  // "Open item" (double-click) requests playback of the entry shown at that moment; it fires once
  // the media element exists (the item's main files may still be loading).
  let mediaEl = $state<HTMLMediaElement | null>(null)
  $effect(() => { if (paused) mediaEl?.pause() })
  let playFor = $state<string | null>(null)
  let lastAutoplay = untrack(() => autoplay)
  $effect(() => {
    const a = autoplay
    if (a === lastAutoplay) return
    lastAutoplay = a
    playFor = untrack(() => entry?.path ?? null)
  })
  $effect(() => {
    if (playFor === null) return
    if (entry?.path !== playFor) { playFor = null; return }
    if (mediaEl) { mediaEl.play().catch(() => {}); playFor = null }
  })
</script>

<div class="pane">
  {#if entry}
    <div class="visual">
      {#if target?.kind === 'video'}
        {#key target.id}
          <!-- svelte-ignore a11y_media_has_caption -->
          <video controls preload="metadata" src={'/api/file/' + target.id} bind:this={mediaEl} use:media></video>
        {/key}
      {:else if target?.kind === 'audio'}
        {#if hover?.kind === 'video'}
          <video class="art" muted loop autoplay playsinline src={hover.url} use:media></video>
        {:else if hover?.kind === 'image' && hover.url !== failedHover}
          {@const url = hover.url}
          <div class="art"><ThumbImg {url} kind="audio" iconSize={64} onfail={() => (failedHover = url)} /></div>
        {:else if thumbUrl}
          <div class="art"><ThumbImg url={thumbUrl} kind="audio" iconSize={64} /></div>
        {:else}
          <div class="art icon"><KindIcon kind="audio" size={64} /></div>
        {/if}
        {#key target.id}
          <audio controls preload="metadata" src={'/api/file/' + target.id} bind:this={mediaEl} use:media></audio>
        {/key}
      {:else if thumbUrl}
        <div class="art"><ThumbImg url={thumbUrl} kind={entry.kind} iconSize={64} /></div>
      {:else}
        <div class="art icon"><KindIcon kind={entry.kind} size={64} /></div>
      {/if}
    </div>
    <dl>
      <dt>Name</dt><dd>{entry.name}</dd>
      <dt>Type</dt><dd>{typeLabel}</dd>
      {#if entry.kind !== 'dir'}<dt>Size</dt><dd>{fmtSize(entry.size)}</dd>{/if}
      {#if entry.mtime}<dt>Date modified</dt><dd>{new Date(entry.mtime).toLocaleString()}</dd>{/if}
      {#if dim}<dt>Resolution</dt><dd>{dim}</dd>{/if}
      {#if entry.durationMs}<dt>Duration</dt><dd>{fmtDuration(entry.durationMs)}</dd>{/if}
      <dt>Path</dt><dd>{entry.path}</dd>
    </dl>
    {#if offline}<p class="warn" role="status">{offlineMessage(entry.location || entry.path.split('/')[0])}</p>{/if}
    {#if entry.broken}<p class="warn" role="alert">⚠ {entry.broken}</p>{/if}
    {#if isItem && mains.length}
      <h3>Main files</h3>
      <ul class="mains">
        {#each mains as m (m.id)}
          <li><span class="mname">{m.name}</span>{#if m.durationMs}<span class="mdur">{fmtDuration(m.durationMs)}</span>{/if}</li>
        {/each}
      </ul>
    {/if}
  {:else if selection.length > 1}
    <div class="multi">
      <p class="big">{selection.length} items selected</p>
      <p class="muted">Total size: {fmtSize(total)}</p>
    </div>
  {/if}
</div>

<style>
  .pane { width: 100%; min-width: 0; padding: 12px; overflow: auto; height: 100%; user-select: text; -webkit-user-select: text; }
  .visual { display: grid; gap: 8px; margin-bottom: 12px; }
  .art, video, audio { width: 100%; }
  .art { aspect-ratio: 1; max-height: 276px; border-radius: var(--radius); overflow: hidden; background: var(--surface-2); display: grid; place-items: center; }
  .art :global(img) { object-fit: contain; }
  video { max-height: 276px; background: #000; border-radius: var(--radius); }
  video.art { object-fit: contain; }
  dl { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; margin: 0; font-size: 13px; }
  dt { color: var(--muted); white-space: nowrap; }
  dd { margin: 0; word-break: break-word; }
  .warn { color: var(--danger); font-size: 13px; margin: 12px 0 0; }
  h3 { font-size: 13px; margin: 16px 0 6px; }
  .mains { list-style: none; margin: 0; padding: 0; font-size: 13px; display: grid; gap: 4px; }
  .mains li { display: flex; gap: 8px; justify-content: space-between; }
  .mname { word-break: break-word; }
  .mdur { color: var(--muted); flex: none; }
  .multi { text-align: center; padding-top: 24px; }
  .big { font-size: 16px; margin: 0 0 6px; }
  .muted { color: var(--muted); margin: 0; }
</style>
