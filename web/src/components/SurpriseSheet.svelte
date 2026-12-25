<script lang="ts">
  import { jaLang, t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import type { Entry } from '../lib/api'
  import { homeApi } from '../lib/home'
  import { cardFor, sfw } from '../lib/sfw.svelte'
  import { tr } from '../lib/translate.svelte'
  import { fmtTime } from '../lib/time'
  import Icon from './Icon.svelte'
  import Sheet from './Sheet.svelte'
  import WorkCard from './WorkCard.svelte'

  // "Surprise me": one thing at random, to play, open or pass over.
  let { from, onOpen, onPlay, onClose }: {
    from: string // the folder it draws from, '' for everywhere
    onOpen: (e: Entry) => void
    onPlay: (e: Entry) => void
    onClose: () => void
  } = $props()

  let entry = $state.raw<Entry | null>(null)
  let turn = $state(0) // counts what was shown, so the next one swaps in
  let busy = $state(true)
  let failed = $state(false)
  let seen: string[] = [] // what was offered; a new round starts when nothing is left

  async function draw() {
    busy = true
    failed = false
    try {
      const r = await homeApi.surprise(from, seen)
      const e = r.entry
      if (e) {
        await sfw.know([e])
        seen = r.left ? [...seen, e.path].slice(-200) : [e.path]
      }
      entry = e
      turn++
    } catch {
      failed = true
    } finally {
      busy = false
    }
  }
  onMount(() => { void draw() })

  // The length of a folder is on its card; a single file's is said below.
  const length = $derived(entry && !cardFor(entry).playMs ? (entry.durationMs ?? 0) : 0)
  const folder = $derived(from.slice(from.lastIndexOf('/') + 1))
</script>

<Sheet title={t('Surprise me')} hint={from ? t('Picking from {name}', { name: sfw.name(from, tr(folder)) }) : ''} width={420} tall {onClose}>
  <div class="stage" aria-live="polite" aria-busy={busy}>
    {#if failed}
      <p role="alert">{t('That did not work.')}</p>
      <button class="btn" onclick={draw}>{t('Try again')}</button>
    {:else if entry}
      {#key turn}
        <div class="one" lang={jaLang(cardFor(entry).title)}>
          <WorkCard {entry} onOpen={onOpen} />
          {#if length}<div class="len">{fmtTime(length)}</div>{/if}
        </div>
      {/key}
    {:else if busy}
      <div class="one wait" aria-hidden="true"></div>
      <p>{t('Looking…')}</p>
    {:else}
      <p>{t('There is nothing to play here yet.')}</p>
    {/if}
  </div>
  {#snippet foot()}
    <button class="btn primary" disabled={busy || failed || !entry || entry.offline} onclick={() => entry && onPlay(entry)}><Icon name="play" fill />{t('Play')}</button>
    <button class="btn" disabled={busy || failed || !entry} onclick={() => entry && onOpen(entry)}>{t('Open')}</button>
    <button class="btn" disabled={busy || !entry} onclick={draw}>{t('Another one')}</button>
  {/snippet}
</Sheet>

<style>
  .stage { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: safe center; gap: 12px; min-height: min-content; }
  p { margin: 0; color: var(--muted); line-height: 1.55; text-align: center; }
  /* As large as leaves its words in view above the buttons. */
  .one { width: min(300px, 100%, max(180px, calc(86dvh - 290px))); animation: in 0.24s var(--ease-out); }
  .one :global(.t) { font-size: 15px; line-height: 20px; }
  .len { margin-top: 2px; padding: 0 4px; color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .wait { flex: none; aspect-ratio: 1; border-radius: var(--radius); background: var(--surface-3); animation: pulse 1.4s ease-in-out infinite; }
  @keyframes in { from { opacity: 0; transform: translateY(10px) scale(0.98); } }
  @keyframes pulse { 50% { opacity: 0.5; } }
  @media (prefers-reduced-motion: reduce) { .one, .wait { animation: none; } }
</style>
