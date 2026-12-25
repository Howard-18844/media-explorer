<script lang="ts">
  // The lines of subtitles and lyrics that have the words typed, file by file.
  import type { Entry } from '../lib/api'
  import { t } from '../lib/i18n.svelte'
  import { byFile, parts, searchLines, type Line, type Lines } from '../lib/lines'
  import { blockedTags } from '../lib/blocked.svelte'
  import { nameOf, sfw } from '../lib/sfw.svelte'
  import { fmtTime } from '../lib/time'
  import KindIcon from './KindIcon.svelte'
  import ThumbImg from './ThumbImg.svelte'

  let { q, folder, onPlay }: { q: string; folder: string; onPlay: (entry: Entry, startMs: number, track: string) => void } = $props()

  let found = $state.raw<(Lines & { q: string }) | null>(null)
  let error = $state('')
  let again = $state(0) // while subtitles are still being read, ask again now and then
  let asked = ''
  $effect(() => {
    void again
    const words = q.trim()
    const where = folder
    const all = blockedTags.show
    const key = JSON.stringify([words, where, all])
    const typed = key !== asked
    const stop = new AbortController()
    let next: ReturnType<typeof setTimeout> | undefined
    const wait = setTimeout(async () => {
      try {
        const r = await searchLines(words, where, all, stop.signal)
        await sfw.know(r.results.map((l) => l.entry))
        if (stop.signal.aborted) return
        asked = key
        found = { ...r, q: words }
        error = ''
        if (r.left > 0) next = setTimeout(() => again++, 15000)
      } catch (e) {
        if (!stop.signal.aborted) error = (e as Error).message || t('Search failed')
      }
    }, typed ? 300 : 0)
    return () => {
      stop.abort()
      clearTimeout(wait)
      clearTimeout(next)
    }
  })
  const stale = $derived(found?.q !== q.trim())
  const groups = $derived(byFile(found?.results ?? []))
  const hint = (l: Line) => (l.text + ' ' + fmtTime(l.startMs)).trim()
  // A second before, so the first word is not cut off.
  const play = (l: Line) => onPlay(l.entry, Math.max(0, l.startMs - 1000), l.track)
</script>

<div class="lines" data-scroll aria-busy={stale}>
  <p class="status" role="status">
    {#if error}<span class="bad">{error}</span>
    {:else if !found || (stale && !found.results.length)}{t('Searching…')}
    {:else}
      {#if !found.results.length}<span class="none">{t('No line with these words was found.')}</span>
      {:else if found.more || found.total > found.results.length}<span>{t('Not all lines are shown. Type more to narrow it down.')}</span>
      {:else}<span>{t(found.total === 1 ? '{n} line' : '{n} lines', { n: found.total.toLocaleString() })}</span>{/if}
      {#if found.left > 0}<span class="left">{t('Still reading subtitles: {n} left', { n: found.left.toLocaleString() })}</span>{/if}
    {/if}
  </p>
  <ul class:stale>
    {#each groups as g (g.entry.id)}
      {@const hidden = sfw.hides(g.entry.path)}
      {@const pic = g.entry.thumb || g.entry.cover}
      <li class="file">
        <div class="head">
          <span class="cover">{#if pic}<ThumbImg url={pic + (pic.includes('?') ? '&' : '?') + 'v=256'} kind={g.entry.kind} iconSize={22} />{:else}<KindIcon kind={g.entry.kind} size={22} />{/if}</span>
          <span class="name">{nameOf(g.entry)}</span>
        </div>
        {#each g.lines as l (l.track + ' ' + l.startMs + ' ' + l.text)}
          <button type="button" class="line" aria-label={hidden ? t('Play from {time}', { time: fmtTime(l.startMs) }) : t('Play from {time}', { time: hint(l) })} onclick={() => play(l)}>
            <span class="time">{fmtTime(l.startMs)}</span>
            <span class="words">
              {#if hidden}<span class="near">{t('Hidden title')}</span>
              {:else}
                {#if l.before}<span class="near">{l.before}</span>{/if}
                <span class="text">{#each parts(l.text, l.marks) as p, i (i)}{#if i % 2}<mark>{p}</mark>{:else}{p}{/if}{/each}</span>
                {#if l.after}<span class="near">{l.after}</span>{/if}
              {/if}
            </span>
          </button>
        {/each}
      </li>
    {/each}
  </ul>
</div>

<style>
  .lines { flex: 1; min-height: 0; overflow: auto; padding: 0 16px 24px; }
  .status { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 4px 16px; margin: 4px 0 12px; font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .none { font-size: 14px; }
  .bad { color: var(--danger); }
  ul { list-style: none; margin: 0 auto; padding: 0; max-width: 760px; }
  ul.stale { opacity: 0.6; }
  .file { margin-bottom: 20px; content-visibility: auto; contain-intrinsic-size: auto 220px; }
  .head { display: flex; align-items: center; gap: 12px; margin-bottom: 6px; }
  .cover { flex: none; width: 48px; height: 48px; display: grid; place-items: center; overflow: hidden; border-radius: var(--radius-sm); background: var(--surface-3); color: var(--muted); }
  .cover :global(img) { width: 100%; height: 100%; object-fit: cover; }
  .name { min-width: 0; font-weight: 600; font-size: 14px; overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow-wrap: anywhere; }
  .line { display: flex; gap: 12px; width: 100%; min-height: 44px; padding: 8px; text-align: left; background: none; border: 0; border-radius: var(--radius-sm); color: var(--text); }
  .line:hover { background: var(--hover); }
  .time { flex: none; min-width: 48px; font-size: 12px; font-weight: 600; line-height: 21px; color: var(--accent-strong); font-variant-numeric: tabular-nums; }
  .words { min-width: 0; display: grid; gap: 2px; font-size: 14px; line-height: 1.5; overflow-wrap: anywhere; }
  .near { color: var(--muted); font-size: 13px; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .text { white-space: pre-line; }
  mark { background: var(--accent-soft); color: var(--accent-strong); font-weight: 600; border-radius: 3px; }
</style>
