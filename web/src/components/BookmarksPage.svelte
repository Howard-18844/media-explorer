<script lang="ts">
  import { onMount } from 'svelte'
  import type { Entry } from '../lib/api'
  import { paired, type Bookmark } from '../lib/bookmarks'
  import { bookmarks, bookmarksOf } from '../lib/bookmarks.svelte'
  import { jaLang, t } from '../lib/i18n.svelte'
  import { player } from '../lib/player.svelte'
  import { playable } from '../lib/playlist'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { fmtTime } from '../lib/time'
  import Empty from './Empty.svelte'
  import KindIcon from './KindIcon.svelte'
  import ThumbImg from './ThumbImg.svelte'

  // The latest bookmarks, in My list.
  let { onOffline }: { onOffline: (location: string) => void } = $props()
  let rows = $state.raw<{ entry: Entry; mark: Bookmark }[]>([])
  let ready = $state(false)
  let error = $state(false)
  let seq = 0
  async function load() {
    const s = ++seq
    try {
      const r = await bookmarksOf('')
      await sfw.know(r.entries)
      if (s !== seq) return
      rows = paired(r.bookmarks, r.entries)
      error = false
    } catch {
      if (s === seq) error = true
    }
    if (s === seq) ready = true
  }
  onMount(() => void load())
  let seen = bookmarks.changed
  $effect(() => { if (bookmarks.changed !== seen) { seen = bookmarks.changed; void load() } })

  function play(e: Entry, ms: number) {
    const queue = playable([...new Map(rows.map((r) => [r.entry.path, r.entry])).values()])
    const i = queue.findIndex((x) => x.path === e.path)
    if (i >= 0) void player.play(queue, i, { folder: '', title: t('Bookmarks') }, { startMs: ms })
    else onOffline(e.location || e.path.split('/')[0])
  }
</script>

<div class="page" data-scroll>
  {#if error}<p class="none" role="alert">{t('Could not load this list.')}</p>
  {:else if ready && !rows.length}
    <Empty icon="clock"><p>{t('No bookmarks yet. While a song or video plays, keep a moment with the bookmark button or the key B.')}</p></Empty>
  {/if}
  <ol>
    {#each rows as { entry: e, mark: b } (b.id)}
      <li class:off={e.offline}>
        <button type="button" class="row" onclick={() => play(e, b.atMs)}>
          <span class="th">{#if e.thumb}<ThumbImg url={e.thumb + '&v=256'} kind={e.kind} iconSize={20} />{:else}<KindIcon kind={e.kind} size={20} />{/if}</span>
          <span class="txt">
            <span class="note">{b.note || nameOf(e)}</span>
            {#if b.note}<span class="sub" lang={jaLang(nameOf(e))} title={tipOf(e)}>{nameOf(e)}</span>
            {:else}<span class="sub" title={sfw.beside(e.path, e.location)}>{sfw.beside(e.path, e.location?.split('/').pop())}</span>{/if}
          </span>
          <span class="time">{fmtTime(b.atMs)}</span>
        </button>
      </li>
    {/each}
  </ol>
</div>

<style>
  .page { height: 100%; overflow: hidden auto; padding: 16px clamp(16px, 4vw, 40px) 40px; }
  ol { list-style: none; margin: 0; padding: 0; max-width: 900px; }
  li.off { opacity: 0.55; }
  .row { width: 100%; min-height: 56px; display: flex; align-items: center; gap: 12px; padding: 6px 8px; border: 0; border-radius: var(--radius-sm); background: transparent; color: inherit; text-align: left; }
  .row:hover { background: var(--hover); }
  .th { flex: none; width: 56px; aspect-ratio: 4 / 3; border-radius: 5px; overflow: hidden; background: var(--surface-3); display: grid; place-items: center; }
  .th :global(img) { object-fit: cover; }
  .txt { flex: 1; min-width: 0; display: grid; }
  .note { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sub { color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .time { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .none { color: var(--muted); }
</style>
