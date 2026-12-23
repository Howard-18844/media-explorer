<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { api, type Entry } from '../lib/api'
  import { nameOf, tipOf } from '../lib/sfw.svelte'
  import DocShell from './DocShell.svelte'
  import DocSteps from './DocSteps.svelte'
  import Icon from './Icon.svelte'

  let { entry, place, onStep, onClose }: {
    entry: Entry
    place: { index: number; count: number }
    onStep: (by: number) => void
    onClose: () => void
  } = $props()

  // Android's web view has no PDF viewer of its own: the file goes to another app there.
  const here = navigator.pdfViewerEnabled !== false
  const url = $derived('/api/file/' + entry.id)
  let failed = $state(false)
  async function elsewhere() {
    failed = false
    try { location.assign((await api.ticket(entry.id)).url) } catch { failed = true }
  }
</script>

<DocShell title={nameOf(entry)} tip={tipOf(entry)} {onClose}>
  {#snippet tools()}
    {#if here}<a class="btn" href={url} download={entry.name}><Icon name="download" />{t('Download')}</a>{/if}
    <DocSteps {place} {onStep} />
  {/snippet}
  {#if here}
    {#key url}<iframe src={url} title={nameOf(entry)}></iframe>{/key}
  {:else}
    <div class="none">
      <p>{failed ? t('Could not open this file. Try again, or download it.') : t('This app cannot show PDF files itself.')}</p>
      <button class="btn primary" onclick={elsewhere}><Icon name="out" />{t('Open in another app')}</button>
      <a class="btn" href={url} download={entry.name}><Icon name="download" />{t('Download')}</a>
    </div>
  {/if}
</DocShell>

<style>
  iframe { flex: 1; min-height: 0; width: 100%; border: 0; }
  .none { display: flex; flex-direction: column; align-items: center; gap: 10px; padding: 48px 20px; text-align: center; }
  p { margin: 0 0 8px; color: var(--muted); }
  .btn { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 40px; }
</style>
