<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { api, type Entry } from '../lib/api'
  import { nameOf, tipOf } from '../lib/sfw.svelte'
  import DocShell from './DocShell.svelte'
  import DocSteps from './DocSteps.svelte'
  import Icon from './Icon.svelte'
  import PdfPages from './PdfPages.svelte'

  let { entry, place, onStep, onClose }: {
    entry: Entry
    place: { index: number; count: number }
    onStep: (by: number) => void
    onClose: () => void
  } = $props()

  // Android's web view has no PDF viewer of its own: pdf.js draws the pages there.
  const here = navigator.pdfViewerEnabled !== false
  const url = $derived('/api/file/' + entry.id)
  let failed = $state(false)
  // Opened again after a failure: where, and which time.
  let again = $state({ url: '', page: 1, n: 0 })
  async function elsewhere() {
    failed = false
    try { location.assign((await api.ticket(entry.id)).url) } catch { failed = true }
  }
</script>

{#snippet buttons()}
  <button class="btn primary" onclick={elsewhere}><Icon name="out" />{t('Open in another app')}</button>
  <a class="btn" href={url} download={entry.name}><Icon name="download" />{t('Download')}</a>
{/snippet}

<DocShell title={nameOf(entry)} tip={tipOf(entry)} {onClose}>
  {#snippet tools()}
    <a class="btn" href={url} download={entry.name}><Icon name="download" />{t('Download')}</a>
    {#if !here}<button class="iconbtn" aria-label={t('Open in another app')} title={t('Open in another app')} onclick={elsewhere}><Icon name="out" /></button>{/if}
    <DocSteps {place} {onStep} />
  {/snippet}
  {#if here}
    {#key url}<iframe src={url} title={nameOf(entry)}></iframe>{/key}
  {:else}
    {#if failed}<p role="alert">{t('Could not open this file. Try again, or download it.')}</p>{/if}
    {#key url + ' ' + again.n}<PdfPages {url} start={again.url === url ? again.page : 1} actions={buttons} onRetry={(page) => (again = { url, page, n: again.n + 1 })} />{/key}
  {/if}
</DocShell>

<style>
  iframe { flex: 1; min-height: 0; width: 100%; border: 0; }
  p { margin: 0; padding: 8px 20px; text-align: center; color: var(--danger); }
  .btn { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 40px; }
  .iconbtn { width: 40px; height: 40px; }
</style>
