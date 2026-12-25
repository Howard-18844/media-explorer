<script lang="ts">
  import { untrack } from 'svelte'
  import type { Entry } from '../lib/api'
  import { byTrack, type Marked } from '../lib/bookmarks'
  import { bookmarks, bookmarksOf } from '../lib/bookmarks.svelte'
  import { jaLang, t } from '../lib/i18n.svelte'
  import { player } from '../lib/player.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { fmtTime } from '../lib/time'

  // The bookmarks of a folder's files, under their tracks; a tap plays from there.
  let { path, tracks, onPlay }: { path: string; tracks: Entry[]; onPlay: (track: Entry, startMs: number) => void } = $props()
  let groups = $state.raw<Marked[]>([])
  let seq = 0
  $effect(() => {
    void bookmarks.changed
    const at = path
    untrack(async () => {
      const s = ++seq
      try {
        const r = await bookmarksOf(at)
        await sfw.know(r.entries)
        if (s === seq) groups = byTrack(r.bookmarks, r.entries)
      } catch { /* offline: no section */ }
    })
  })
  function play(e: Entry, ms: number) {
    const track = tracks.find((x) => x.path === e.path)
    if (track) onPlay(track, ms)
    // In a folder further down, which the page does not list.
    else if (!e.offline) void player.play([e], 0, { folder: path, title: t('Bookmarks') }, { startMs: ms })
  }
</script>

{#if groups.length}
  <section>
    <h2>{t('Bookmarks')}</h2>
    {#each groups as g (g.entry.path)}
      <h3 lang={jaLang(nameOf(g.entry))} title={tipOf(g.entry)}>{nameOf(g.entry)}</h3>
      <ul>
        {#each g.marks as b (b.id)}
          <li><button type="button" disabled={!!g.entry.offline} onclick={() => play(g.entry, b.atMs)}>
            <span class="time">{fmtTime(b.atMs)}</span><span class="note">{b.note}</span>
          </button></li>
        {/each}
      </ul>
    {/each}
  </section>
{/if}

<style>
  section { margin-top: 28px; }
  h2 { margin: 0 0 4px; font: 600 18px/1.3 var(--font-display); }
  h3 { margin: 12px 0 2px; font-size: 13px; font-weight: 500; color: var(--muted); overflow-wrap: anywhere; }
  ul { list-style: none; margin: 0; padding: 0; }
  button { display: flex; align-items: center; gap: 14px; width: 100%; min-height: 40px; padding: 6px 4px; border: 0; border-bottom: 1px solid var(--border); background: transparent; color: inherit; text-align: left; }
  button:hover:not(:disabled) { background: var(--hover); }
  button:disabled { opacity: 0.55; }
  .time { flex: none; min-width: 56px; color: var(--accent-strong); font-weight: 600; font-size: 13px; font-variant-numeric: tabular-nums; }
  .note { min-width: 0; overflow-wrap: anywhere; }
</style>
