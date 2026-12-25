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
  import { t as tx } from '../lib/i18n.svelte'
  import { files } from '../lib/files.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { untrack } from 'svelte'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import TagEditor from './TagEditor.svelte'
  import WorkDetails from './WorkDetails.svelte'
  import type { TermKind } from '../lib/api'
  import MarkButtons, { type OnMark } from './MarkButtons.svelte'
  import Stars from './Stars.svelte'
  import { actions, canQueue } from '../lib/actions.svelte'
  import { offlineMessage } from '../lib/library'
  import { player } from '../lib/player.svelte'
  import { resumeAt } from '../lib/progress'
  import { fmtTime } from '../lib/time'

  let { entry, selection, onPlay, onTagsChanged, onMark, onTerm, onWork }: {
    entry: Entry | null // the single entry to show
    selection: Entry[] // used for the multi-select summary
    onPlay: (e: Entry) => void // play a file, or open an item folder's page
    onTagsChanged: (path: string, tags: string[]) => void
    onMark: OnMark
    onTerm: (kind: TermKind, name: string) => void
    onWork: () => void
  } = $props()

  const isItem = $derived(!!entry && entry.kind === 'dir' && !!entry.item)
  // An entry on an offline drive never reaches the server's file routes: no mains fetch, no play.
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

  const isMedia = $derived(!!entry && (entry.kind === 'video' || entry.kind === 'audio'))
  const canPlay = $derived(!!entry && !offline && !entry.broken && (isMedia || isItem))
  const resume = $derived(entry && isMedia ? resumeAt(player.progressFor(entry)) : 0)
  const artKind = $derived(isItem ? (entry!.item!.mainKind ?? 'dir') : (entry?.kind ?? 'other'))

  const thumbUrl = $derived.by(() => {
    if (!entry) return ''
    if (isItem) return entry.item!.tile ? entry.item!.tile + '&v=512' : ''
    const pic = entry.thumb || entry.cover
    if (pic) return pic + '&v=512'
    if (entry.mosaic?.length) return '/api/thumb/' + entry.mosaic[0] + '?v=512'
    return ''
  })
  // An audio item's hover image is its best art; if it fails, the tile, then the icon.
  const hover = $derived(isItem ? entry!.item!.hover : undefined)
  let failedHover = $state('')
  const artUrl = $derived(hover?.kind === 'image' && hover.url !== failedHover ? hover.url : thumbUrl)
  function artFailed(url: string) {
    if (hover?.kind === 'image' && url === hover.url) failedHover = url
  }
  const typeLabel = $derived(
    !entry ? '' : isItem ? tx('Item folder') : entry.kind === 'dir' ? tx('Folder')
      : (entry.name.includes('.') ? entry.name.split('.').pop()!.toUpperCase() + ' ' : '') + 'file (' + entry.kind + ')',
  )
  const dim = $derived(entry?.width && entry?.height ? `${entry.width} × ${entry.height}` : '')
  const total = $derived(selection.reduce((s, e) => s + (e.kind === 'dir' ? 0 : e.size), 0))
  const playLabel = $derived(isItem ? tx('Open') : resume ? tx('Resume from ') + fmtTime(resume) : tx('Play'))
</script>

<div class="pane">
  {#if entry}
    <div class="visual">
      <div class="art" class:wide={artKind === 'video'}>
        {#if artUrl}
          {#key artUrl}
            <ThumbImg url={artUrl} kind={artKind} iconSize={64} onfail={() => artFailed(artUrl)} />
          {/key}
        {:else}
          <KindIcon kind={artKind} size={64} />
        {/if}
        {#if canPlay}
          <button class="play" aria-label={(isItem ? tx('Open ') : tx('Play ')) + nameOf(entry)} onclick={() => onPlay(entry!)}>
            <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>
          </button>
        {/if}
      </div>
      {#if canPlay}
        <button class="btn primary wide-btn" onclick={() => onPlay(entry!)}>
          <svg viewBox="0 0 16 16"><path d="M5 3.5v9l7-4.5z" /></svg>{playLabel}
        </button>
      {/if}
    </div>
    <h2 class="title" title={tipOf(entry)}>{nameOf(entry)}</h2>
    <MarkButtons {entry} {onMark} />
    <div class="own"><Stars {entry} />{#if canQueue(entry)}<button class="btn" onclick={() => (actions.addTo = [entry])}>{tx('Add to playlist')}</button>{/if}</div>
    {#if entry.work || entry.kind === 'dir' || entry.kind === 'video' || entry.kind === 'audio'}
      <h3>{tx('Details')}</h3>
      <WorkDetails work={entry.work} path={entry.path} {onTerm} onChanged={onWork} />
    {/if}
    <h3>{tx('File')}</h3>
    <dl>
      <dt>{tx('Type')}</dt><dd>{typeLabel}</dd>
      {#if entry.kind !== 'dir'}<dt>{tx('Size')}</dt><dd>{fmtSize(entry.size)}</dd>{/if}
      {#if entry.kind === 'dir' && entry.count !== undefined}<dt>{tx('Items')}</dt><dd>{entry.count}</dd>{/if}
      {#if entry.mtime}<dt>{tx('Modified')}</dt><dd>{new Date(entry.mtime).toLocaleString()}</dd>{/if}
      {#if entry.added}<dt>{tx('Added')}</dt><dd>{new Date(entry.added).toLocaleString()}</dd>{/if}
      {#if dim}<dt>{tx('Resolution')}</dt><dd>{dim}</dd>{/if}
      {#if entry.durationMs}<dt>{tx('Duration')}</dt><dd>{fmtDuration(entry.durationMs)}</dd>{/if}
      {#if !sfw.hides(entry.path)}<dt>{tx('Path')}</dt><dd class="path">{entry.path}</dd>{/if}
    </dl>
    {#if offline}<p class="warn" role="status">{offlineMessage(entry.location || entry.path.split('/')[0])}</p>{/if}
    {#if entry.broken}<p class="warn" role="alert">{entry.broken}</p>{/if}
    <h3>{tx('Tags')}</h3>
    <TagEditor path={entry.path} tags={entry.tags ?? []} disabled={offline || !files.allowed} onChanged={(t) => onTagsChanged(entry!.path, t)} />
    {#if isItem && mains.length}
      <h3>{tx('Main files')}</h3>
      <ul class="mains">
        {#each mains as m (m.id)}
          <li><span class="mname">{sfw.name(m.path, m.name)}</span>{#if m.durationMs}<span class="mdur">{fmtDuration(m.durationMs)}</span>{/if}</li>
        {/each}
      </ul>
    {/if}
  {:else if selection.length > 1}
    <div class="multi">
      <KindIcon kind="dir" size={48} />
      <p class="big">{tx('{n} items selected', { n: selection.length })}</p>
      <p class="muted">{tx('Total size: {size}', { size: fmtSize(total) })}</p>
    </div>
  {:else}
    <div class="placeholder">
      <svg viewBox="0 0 48 48" aria-hidden="true"><rect x="7" y="10" width="34" height="28" rx="4" /><path d="M7 30l9-8 8 7 6-5 11 9" /><circle cx="31" cy="19" r="3" /></svg>
      <p>{tx('Select a file or folder to see its details here.')}</p>
    </div>
  {/if}
</div>

<style>
  .own { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; margin-top: 8px; }
  .pane { width: 100%; min-width: 0; padding: 16px; overflow: auto; height: 100%; user-select: text; -webkit-user-select: text; }
  .visual { display: grid; gap: 10px; margin-bottom: 14px; }
  .art { position: relative; width: 100%; min-height: 120px; max-height: 320px; border-radius: var(--radius); overflow: hidden; background: var(--surface-3); display: grid; place-items: center; box-shadow: var(--shadow); }
  .art.wide { aspect-ratio: 16 / 9; }
  .art :global(img) { object-fit: contain; }
  .art:not(.wide) :global(img) { height: auto; max-height: 320px; }
  .play {
    position: absolute; width: 52px; height: 52px; border-radius: 50%; border: 0; display: grid; place-items: center;
    background: rgba(0, 0, 0, 0.55); color: #fff; backdrop-filter: blur(6px); opacity: 0; transition: opacity 0.15s, transform 0.15s;
  }
  .art:hover .play, .play:focus-visible { opacity: 1; }
  .play:hover { transform: scale(1.06); }
  .play svg { width: 20px; height: 20px; fill: currentColor; margin-left: 2px; }
  .wide-btn { justify-content: center; }
  .title { margin: 0 0 10px; font: 600 17px/1.35 var(--font-display); letter-spacing: -0.01em; word-break: break-word; }
  dl { display: grid; grid-template-columns: auto 1fr; gap: 6px 14px; margin: 0; font-size: 13px; }
  dt { color: var(--muted); white-space: nowrap; }
  dd { margin: 0; word-break: break-word; }
  .path { color: var(--muted); font-size: 12px; }
  .warn { color: var(--danger); font-size: 13px; margin: 12px 0 0; }
  h3 { font-size: 13px; font-weight: 500; color: var(--faint); margin: 22px 0 8px; }
  .mains { list-style: none; margin: 0; padding: 0; font-size: 13px; display: grid; gap: 4px; }
  .mains li { display: flex; gap: 8px; justify-content: space-between; }
  .mname { word-break: break-word; }
  .mdur { color: var(--muted); flex: none; }
  .multi { text-align: center; padding-top: 32px; display: grid; justify-items: center; gap: 4px; color: var(--muted); }
  .big { font-size: 16px; margin: 8px 0 2px; color: var(--text); font-weight: 600; }
  .muted { color: var(--muted); margin: 0; }
  .placeholder { height: 100%; min-height: 240px; display: grid; place-content: center; justify-items: center; gap: 12px; text-align: center; color: var(--faint); padding: 0 12px; }
  .placeholder svg { width: 56px; height: 56px; fill: none; stroke: currentColor; stroke-width: 1.5; stroke-linejoin: round; }
  .placeholder p { margin: 0; font-size: 13px; max-width: 200px; }
</style>
