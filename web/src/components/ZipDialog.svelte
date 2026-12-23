<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  // What a ZIP would hold, before it is downloaded.
  import { untrack } from 'svelte'
  import { formatBytes } from '../lib/library'
  import { sfw } from '../lib/sfw.svelte'
  import { download, planZip, zip, type ZipPlan } from '../lib/zip.svelte'
  import Sheet from './Sheet.svelte'

  let plan = $state.raw<ZipPlan | null>(null)
  let problem = $state('')
  async function ask() {
    plan = null
    problem = ''
    try { plan = await planZip(zip.asked!) } catch (e) {
      const status = (e as { status?: number }).status
      problem = status === 429 || status === 413 ? (e as Error).message : t('Could not work out what to download. Try again.')
    }
  }
  untrack(() => void ask())
  const named = (path: string) => sfw.name(path, path.slice(path.lastIndexOf('/') + 1))
</script>

<Sheet title={t('Download as ZIP')} onClose={() => (zip.asked = null)}>
  <div role="status">
    {#if problem}
      <p>{problem}</p>
    {:else if !plan}
      <p class="muted">{t('Working out the size…')}</p>
    {:else}
      <p><strong>{formatBytes(plan.size) || t('0 B')}</strong>, {plan.files} {plan.files === 1 ? t('file') : t('files')}</p>
      {#if plan.missing.length}
        <p class="muted">{t(plan.missing.length === 1 ? '{n} file is offline or gone and will be left out. Connect the drive to include them.' : '{n} files are offline or gone and will be left out. Connect the drive to include them.', { n: plan.missing.length })}</p>
        <ul>{#each plan.missing.slice(0, 50) as p (p)}<li>{named(p)}</li>{/each}</ul>
      {/if}
    {/if}
  </div>
  {#snippet foot(close)}
    <button class="btn" onclick={close}>{t('Cancel')}</button>
    {#if problem}
      <button class="btn primary" onclick={ask}>{t('Try again')}</button>
    {:else}
      <button class="btn primary" disabled={!plan || !plan.files} onclick={() => { download(plan!.url, plan!.name); close() }}>{t('Download')}</button>
    {/if}
  {/snippet}
</Sheet>

<style>
  p { margin: 4px 0 8px; }
  .muted { color: var(--muted); }
  ul { margin: 0; padding-left: 18px; color: var(--muted); font-size: 13px; overflow-wrap: anywhere; }
</style>
