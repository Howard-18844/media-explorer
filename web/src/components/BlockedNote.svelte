<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  // How many a list leaves out for a blocked tag, and the way to see them all the same.
  let { count }: { count: number } = $props()
</script>

{#if count || blockedTags.show}
  <button class="note" aria-pressed={blockedTags.show} title={blockedTags.show ? t('Leave out works with a tag you never want to see') : t('Left out for a tag you never want to see. Click to show them.')}
    onclick={() => (blockedTags.show = !blockedTags.show)}>{blockedTags.show ? t('Showing blocked') : t('{n} blocked', { n: count.toLocaleString() })}</button>
{/if}

<style>
  .note { height: 30px; padding: 0 12px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; font-variant-numeric: tabular-nums; }
  .note:hover { background: var(--hover); }
  .note[aria-pressed='true'] { background: var(--accent-soft); color: var(--accent-strong); border-color: transparent; }
</style>
