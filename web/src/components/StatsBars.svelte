<script lang="ts">
  import { locale, t } from '../lib/i18n.svelte'
  import { barDate, spent } from '../lib/statsWords'

  // A bar for each day or month. Each says what it stands for.
  let { bars }: { bars: { at: string; ms: number }[] } = $props()
  const most = $derived(Math.max(1, ...bars.map((b) => b.ms)))
</script>

<figure>
  <ul aria-label={t('Time played')} style="--gap:{bars.length > 40 ? 1 : 3}px">
    {#each bars as b (b.at)}
      {@const words = `${barDate(b.at, locale(), true)}: ${spent(b.ms)}`}
      <li title={words}>
        <i class:none={!b.ms} style="height:{(b.ms / most) * 100}%"></i>
        <span class="sr">{words}</span>
      </li>
    {/each}
  </ul>
  <figcaption aria-hidden="true">
    <span>{bars.length ? barDate(bars[0].at, locale()) : ''}</span>
    <span>{t('Most: {time}', { time: spent(bars.reduce((m, b) => Math.max(m, b.ms), 0)) })}</span>
    <span>{bars.length > 1 ? barDate(bars[bars.length - 1].at, locale()) : ''}</span>
  </figcaption>
</figure>

<style>
  figure { margin: 0; }
  ul { display: flex; align-items: stretch; gap: var(--gap); height: 120px; margin: 0; padding: 0; list-style: none; border-bottom: 1px solid var(--border-strong); overflow: hidden; }
  li { position: relative; display: flex; flex: 1 1 0; min-width: 0; align-items: flex-end; justify-content: center; }
  i { width: 100%; max-width: 36px; min-height: 2px; border-radius: 3px 3px 0 0; background: var(--accent); }
  i.none { min-height: 0; }
  li:hover i { background: var(--accent-strong); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  figcaption { display: flex; justify-content: space-between; gap: 8px; margin-top: 6px; color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
</style>
