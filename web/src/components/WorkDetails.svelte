<script lang="ts">
  import { api, type TermKind, type Work } from '../lib/api'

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
    { kind: 'actor', label: 'Cast' }, { kind: 'music', label: 'Music' }, { kind: 'tag', label: 'Tags' },
  ]
  const link = $derived(
    !work ? '' : work.source === 'dlsite' ? 'https://www.dlsite.com/maniax/work/=/product_id/' + work.code + '.html' : 'https://r18.dev/videos/vod/movies/list/?dvd_id=' + work.code,
  )
  const rowLabel = (r: (typeof ROWS)[number]) => (work?.source === 'r18' && r.kind === 'maker' ? 'Studio' : work?.source === 'dlsite' && r.kind === 'actor' ? 'Voice' : r.label)

  let editing = $state(false)
  let code = $state('')
  let busy = $state(false)
  let err = $state('')
  $effect(() => {
    void path
    editing = false
    err = ''
  })
  async function save(c: string) {
    busy = true
    err = ''
    try {
      await api.setWork(path, c)
      editing = false
      onChanged()
    } catch (e) {
      err = (e as Error).message
    } finally {
      busy = false
    }
  }
</script>

<div class="work">
  {#if work}
    {#if work.title !== shown}<p class="wt">{work.title}</p>{/if}
    {#if work.altTitle}<p class="alt">{work.altTitle}</p>{/if}
    <p class="facts">
      <a href={link} target="_blank" rel="noopener noreferrer">{work.code}</a>
      {#if work.rating}<span>★ {work.rating.toFixed(1)}</span>{/if}
    </p>
    {#each ROWS as r (r.kind)}
      {@const list = r.kind === 'month' ? (work.released ? [{ kind: r.kind, name: work.released, alt: '' }] : []) : (work.terms ?? []).filter((t) => t.kind === r.kind)}
      {#if list.length}
        <div class="row">
          <span class="lab">{rowLabel(r)}</span>
          <span class="terms">
            {#each list as t (t.name)}
              <button class="term" title={t.alt ? t.alt + ': show everything' : r.kind === 'month' ? 'Show everything from this month' : 'Show everything'}
                onclick={() => onTerm(t.kind, r.kind === 'month' ? t.name.slice(0, 7) : t.name)}>{t.name}</button>
            {/each}
          </span>
        </div>
      {/if}
    {/each}
  {/if}
  {#if own}
    {#if editing}
      <form class="edit" onsubmit={(e) => { e.preventDefault(); if (code.trim()) save(code) }}>
        <input class="field" aria-label="Code" placeholder="RJ01394299 or SSIS-001" bind:value={code} disabled={busy} spellcheck="false" autocapitalize="characters" />
        <button class="btn primary" disabled={busy || !code.trim()}>{busy ? 'Looking up…' : 'Look up'}</button>
        {#if work}<button type="button" class="btn" disabled={busy} onclick={() => save('')}>Remove details</button>{/if}
        <button type="button" class="btn" disabled={busy} onclick={() => (editing = false)}>Cancel</button>
      </form>
    {:else}
      <button class="fix" onclick={() => { code = work?.code ?? ''; err = ''; editing = true }}>{work ? 'Wrong details? Change the code' : 'Add details by code'}</button>
    {/if}
    {#if err}<p class="err" role="alert">{err}</p>{/if}
  {/if}
</div>

<style>
  .work { display: grid; gap: 8px; font-size: 13px; }
  p { margin: 0; }
  .wt { font-weight: 600; font-size: 14px; word-break: break-word; }
  .alt { color: var(--muted); word-break: break-word; }
  .facts { display: flex; flex-wrap: wrap; gap: 4px 12px; color: var(--muted); }
  .facts a { color: var(--accent-strong); font-weight: 600; }
  .row { display: grid; grid-template-columns: 72px 1fr; gap: 8px; align-items: baseline; }
  .lab { color: var(--muted); font-size: 12px; }
  .terms { display: flex; flex-wrap: wrap; gap: 5px; }
  .term { min-height: 26px; padding: 2px 10px; border: 0; border-radius: 999px; background: var(--accent-soft); color: var(--accent-strong); font-size: 12px; font-weight: 600; text-align: left; }
  .term:hover { background: var(--selected); }
  .fix { justify-self: start; padding: 0; background: none; border: 0; color: var(--muted); font-size: 12px; text-decoration: underline; }
  .edit { display: flex; flex-wrap: wrap; gap: 6px; }
  .edit .field { flex: 1 1 150px; min-width: 0; }
  .edit .btn { height: 34px; padding: 0 12px; }
</style>
