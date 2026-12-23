<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onDestroy, untrack } from 'svelte'
  import type { Entry } from '../lib/api'
  import { imageSrc } from '../lib/viewer'
  import { tracker } from '../lib/thumbs'
  import ThumbImg from './ThumbImg.svelte'

  // One image in the viewer. Browser-native files load directly; heic/raw come from /api/preview,
  // which may answer 202 (generating): show the 512 thumb until the SSE "thumb" 2048 event, then swap.
  let { entry }: { entry: Entry } = $props()

  const base = untrack(() => imageSrc(entry))
  const isPreview = base.startsWith('/api/preview/')
  let n = $state(0)
  let phase = $state<'ok' | 'pending' | 'fail'>('ok')
  let tries = 0
  let alive = true
  let unwant: (() => void) | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  const src = $derived(n ? base + '?r=' + n : base)
  const thumbUrl = $derived(entry.thumb ? entry.thumb + '&v=512' : '')

  function retry() {
    if (!alive) return
    n++
    phase = 'ok'
  }
  async function failed() {
    const u = src
    let status = 0
    if (isPreview) {
      try { status = (await fetch(u)).status } catch { /* network error */ }
    }
    if (!alive || u !== src) return
    if (status === 202) {
      phase = 'pending'
      unwant?.()
      unwant = tracker.want(entry.id, '2048', retry)
      clearTimeout(timer)
      if (tries++ < 4) timer = setTimeout(() => { if (phase === 'pending') retry() }, 15000)
    } else phase = 'fail'
  }
  onDestroy(() => { alive = false; clearTimeout(timer); unwant?.() })
</script>

<div class="wrap">
  {#if phase === 'ok'}
    <img class="full" {src} alt={entry.name} draggable="false" onerror={failed} />
  {:else}
    {#if thumbUrl}
      <div class="thumb"><ThumbImg url={thumbUrl} kind="image" iconSize={64} /></div>
    {/if}
    {#if phase === 'pending'}
      <div class="note" role="status">{t('Generating full preview…')}</div>
    {:else}
      <div class="note" role="status">{t('Full preview unavailable')}</div>
    {/if}
  {/if}
</div>

<style>
  .wrap { position: absolute; inset: 0; display: grid; place-items: center; pointer-events: none; }
  .full, .thumb { max-width: 100%; max-height: 100%; user-select: none; -webkit-user-drag: none; }
  .thumb { width: 100%; height: 100%; display: grid; place-items: center; }
  .thumb :global(img) { object-fit: contain; }
  .note {
    position: absolute; bottom: 16px; left: 50%; transform: translateX(-50%); font-size: 12px;
    background: rgba(0, 0, 0, 0.6); color: #eee; padding: 4px 10px; border-radius: 12px;
  }
</style>
