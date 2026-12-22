<script lang="ts">
  import Icon from './Icon.svelte'
  import type { TermKind, Work } from '../lib/api'
  import WorkFinder from './WorkFinder.svelte'
  import { tr } from '../lib/translate.svelte'
  import { sfw } from '../lib/sfw.svelte'
  import BlockTags from './BlockTags.svelte'

  // What was looked up about a folder or file, and a way to correct it.
  let { work, path, own = true, shown = '', onTerm, onChanged }: {
    work: Work | undefined
    path: string
    own?: boolean // false: the details belong to a folder above, where they are corrected
    shown?: string // the title already on screen, not repeated here
    onTerm: (kind: TermKind, name: string) => void
    onChanged: () => void
  } = $props()

  const ROWS: { kind: TermKind; label: string }[] = [
    { kind: 'maker', label: 'Circle' }, { kind: 'month', label: 'Released' }, { kind: 'series', label: 'Series' },
    { kind: 'author', label: 'Author' }, { kind: 'scenario', label: 'Scenario' }, { kind: 'illust', label: 'Illustration' },
    { kind: 'actor', label: 'Cast' }, { kind: 'music', label: 'Music' }, { kind: 'tag', label: 'ジャンル' },
  ]
  const link = $derived(
    !work ? '' : work.source === 'dlsite' ? 'https://www.dlsite.com/maniax/work/=/product_id/' + work.code + '.html' : 'https://r18.dev/videos/vod/movies/list/?dvd_id=' + work.code,
  )
  const rowLabel = (r: (typeof ROWS)[number]) => (work?.source === 'r18' && r.kind === 'maker' ? 'Studio' : work?.source === 'dlsite' && r.kind === 'actor' ? 'Voice' : r.label)

  let finding = $state(false)
  // The value, not the prop: that also changes when the same folder is merely loaded again, which
  // must not close the window.
  const at = $derived(path)
  $effect(() => {
    void at
    finding = false
  })
</script>

<div class="work">
  {#if work}
    {#if !sfw.hides(path)}
    {#if work.title !== shown}<p class="wt">{tr(work.title)}</p>{/if}
    {#if work.original}<p class="alt" lang="ja">{work.original}</p>{:else if tr(work.title) !== work.title}<p class="alt" lang="ja">{work.title}</p>{/if}
    {#if work.altTitle}<p class="alt">{work.altTitle}</p>{/if}
    {/if}
    <p class="facts">
      {#if !sfw.hides(path)}<a href={link} target="_blank" rel="noopener noreferrer">{work.code}</a>{/if}
      {#if work.rating}<span class="rate"><Icon name="star" size={13} fill />{work.rating.toFixed(1)}</span>{/if}
    </p>
    {#each ROWS as r (r.kind)}
      {@const list = r.kind === 'month' ? (work.released ? [{ kind: r.kind, name: work.released, alt: '' }] : []) : (work.terms ?? []).filter((t) => t.kind === r.kind)}
      {#if list.length && !((r.kind === 'tag' || r.kind === 'series') && sfw.hides(path))}
        <div class="row">
          <span class="lab">{rowLabel(r)}</span>
          <span class="terms">
            {#each list as t (t.name)}
              <button class="term" title={t.alt ? t.alt + ': show everything' : r.kind === 'month' ? 'Show everything from this month' : 'Show everything'}
                onclick={() => onTerm(t.kind, r.kind === 'month' ? t.name.slice(0, 7) : t.name)}>{t.name}</button>
            {/each}
            {#if r.kind === 'tag'}<span class="never"><BlockTags tags={list.map((t) => t.name)} /></span>{/if}
          </span>
        </div>
      {/if}
    {/each}
  {/if}
  {#if own}
    <button class="fix" onclick={() => (finding = true)}>{work ? 'Wrong details? Find the right ones' : 'Find details by title or code'}</button>
    {#if finding}<WorkFinder {path} {work} {onChanged} onClose={() => (finding = false)} />{/if}
  {/if}
</div>

<style>
  .work { display: grid; gap: 8px; font-size: 13px; }
  p { margin: 0; }
  .wt { font-weight: 600; font-size: 14px; word-break: break-word; }
  .alt { color: var(--muted); word-break: break-word; }
  .facts { display: flex; flex-wrap: wrap; gap: 4px 12px; color: var(--muted); }
  .facts a { color: var(--accent-strong); font-weight: 600; }
  .rate { display: inline-flex; align-items: center; gap: 4px; color: var(--accent); font-variant-numeric: tabular-nums; }
  .row { display: grid; grid-template-columns: 72px 1fr; gap: 8px; align-items: baseline; }
  .lab { color: var(--muted); font-size: 12px; }
  .terms { display: flex; flex-wrap: wrap; gap: 5px; }
  .term { min-height: 26px; padding: 2px 10px; border: 0; border-radius: 999px; background: var(--hover); color: var(--text); font-size: 13px; font-weight: 500; text-align: left; }
  .term:hover { background: var(--selected); }
  .never { align-self: center; margin-left: 4px; font-size: 12px; }
  .fix { justify-self: start; padding: 0; background: none; border: 0; color: var(--muted); font-size: 12px; text-decoration: underline; }
</style>
