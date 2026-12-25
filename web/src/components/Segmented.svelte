<script lang="ts" generics="T extends string">
  import { t } from '../lib/i18n.svelte'
  // One choice of a few, the same everywhere: the lists of My list, the periods of the ranking.
  let { options, value, label, onPick, links = false }: {
    options: { v: T; label: string }[]
    value: T
    label: string
    onPick: (v: T) => void
    links?: boolean // the values are places: a press starts fetching the page
  } = $props()
</script>

<div class="seg" role="group" aria-label={label}>
  {#each options as o (o.v)}<button type="button" aria-pressed={value === o.v} data-go={links ? o.v : undefined} onclick={() => { if (value !== o.v) onPick(o.v) }}>{t(o.label)}</button>{/each}
</div>

<style>
  .seg { flex: none; align-self: flex-start; display: flex; gap: 2px; padding: 3px; border-radius: 999px; background: var(--surface-3); }
  button { height: 30px; padding: 0 16px; border: 0; border-radius: 999px; background: none; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  button:hover { background: var(--hover); }
  button[aria-pressed='true'] { background: var(--bg); color: var(--text); box-shadow: var(--shadow-sm); }
  @media (max-width: 767px) {
    .seg { align-self: stretch; }
    button { flex: 1 1 auto; height: 38px; padding: 0 6px; font-size: 14px; }
  }
</style>
