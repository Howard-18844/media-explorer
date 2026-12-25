<script lang="ts">
  import { jaLang, t } from '../lib/i18n.svelte'
  import type { TermKind } from '../lib/api'
  import type { StatsName } from '../lib/stats'
  import { spent } from '../lib/statsWords'
  import { tagName } from '../lib/tagWords.svelte'
  import { sfw } from '../lib/sfw.svelte'

  // The voices, circles or tags played most; a row opens everything with it.
  let { title, kind, list, onTerm }: {
    title: string
    kind: TermKind
    list: StatsName[]
    onTerm: (kind: TermKind, name: string) => void
  } = $props()
  const label = (n: string) => (kind === 'tag' ? tagName(n) : n)
  const most = $derived(list[0]?.ms || 1)
</script>

<section>
  <h2>{title}</h2>
  {#if sfw.on}
    <p>{t('Names are not shown in SFW mode.')}</p>
  {:else}
    <ol>
      {#each list as n, i (n.name)}
        <li>
          <button type="button" title={t('Show everything with this')} onclick={() => onTerm(kind, n.name)}>
            <span class="pos">{i + 1}</span>
            <span class="name" lang={jaLang(label(n.name))}>{label(n.name)}</span>
            <span class="time">{spent(n.ms)}</span>
            <span class="line" style="width:{(n.ms / most) * 100}%"></span>
          </button>
        </li>
      {/each}
    </ol>
  {/if}
</section>

<style>
  section { min-width: 0; }
  h2 { margin: 0 0 6px; font-size: 15px; font-weight: 600; }
  ol { margin: 0; padding: 0; list-style: none; }
  button { position: relative; display: grid; grid-template-columns: 2ch 1fr auto; align-items: center; gap: 10px; width: 100%; min-height: 40px; padding: 6px 8px; border: 0; border-radius: var(--radius-sm); background: none; color: inherit; text-align: left; font-size: 14px; }
  button:hover { background: var(--hover); }
  .pos, .time { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .name { min-width: 0; overflow-wrap: anywhere; }
  .line { position: absolute; left: 8px; bottom: 1px; max-width: calc(100% - 16px); height: 2px; border-radius: 1px; background: var(--accent); opacity: 0.5; }
  p { margin: 0; color: var(--muted); font-size: 13px; }
</style>
