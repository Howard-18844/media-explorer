<script lang="ts">
  import { msg, t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { keptLists } from '../lib/kept'
  import { homeApi, type Period, type Place } from '../lib/home'
  import { sfw } from '../lib/sfw.svelte'
  import WorkCard from './WorkCard.svelte'
  import Segmented from './Segmented.svelte'

  // DLsite's ranking: what is owned can be opened, the rest is a link to DLsite.
  let { onOpen }: { onOpen: (e: Entry) => void } = $props()

  const PERIODS: { v: Period; label: string }[] = [{ v: 'day', label: msg('Day') }, { v: 'week', label: msg('Week') }, { v: 'month', label: msg('Month') }, { v: 'year', label: msg('Year') }]
  let period = $state<Period>('week')
  let only = $state(false)
  let list = $state.raw<Place[] | null>(null)
  let failed = $state(false)
  let again = $state(0)

  $effect(() => {
    const p = period
    void again
    failed = false
    list = (keptLists.get('rank:' + p) as Place[] | undefined) ?? null
    let current = true
    homeApi.trending(p).then((r) => {
      if (!current) return
      keptLists.put('rank:' + p, r.works)
      list = r.works
    }, () => { if (current && !list) failed = true })
    return () => { current = false }
  })
  const shown = $derived(list?.filter((p) => !only || p.owned))
  const page = (code: string) => `https://www.dlsite.com/maniax/work/=/product_id/${code}.html`
</script>

<div class="rank" data-scroll>
  <h1>{t('DLsite ranking')}</h1>
  <div class="bar">
    <Segmented options={PERIODS} value={period} label={t('Period')} onPick={(v) => (period = v)} />
    <button class="toggle" aria-pressed={only} onclick={() => (only = !only)}>{t('Owned only')}</button>
  </div>
  {#if shown?.length}
    <ul>
      {#each shown as p (p.code)}
        <li>
          <span class="pos">{p.pos}</span>
          {#if p.entry}
            <WorkCard entry={p.entry} why="Owned" {onOpen} />
          {:else}
            <!-- In SFW mode a work that is not here may be anything: its names stay away. -->
            <a class="away" href={page(p.code)} target="_blank" rel="noreferrer noopener">
              <span class="t">{sfw.on ? p.code : p.title || p.code}</span>
              {#if p.circle && !sfw.on}<span class="c">{p.circle}</span>{/if}
              <span class="c">{p.owned ? t('Owned') : t('Open on DLsite')}</span>
            </a>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if list}
    <p>{list.length ? t('You own none of these. Turn off Owned only to see the list.') : t('No list yet. The server reads it from DLsite once a day, when looking up details is on.')}</p>
  {:else if failed}
    <p>{t('The ranking did not load.')} <button class="btn" onclick={() => again++}>{t('Try again')}</button></p>
  {:else}
    <p>{t('Loading…')}</p>
  {/if}
</div>

<style>
  .rank { height: 100%; overflow: hidden auto; padding: 24px clamp(18px, 4vw, 48px) 48px; }
  h1 { margin: 0 0 14px; font: 600 26px/1.2 var(--font-display); letter-spacing: -0.02em; }
  .bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px 18px; margin-bottom: 20px; }
  /* The same pill as "Hide watched" above a listing. */
  .toggle { height: 36px; padding: 0 14px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  .toggle:hover { background: var(--hover); }
  .toggle[aria-pressed='true'] { background: var(--accent-soft); color: var(--accent-strong); border-color: transparent; }
  @media (max-width: 767px) {
    .rank { padding-top: 12px; }
    h1 { display: none; } /* the top bar names the page */
    .bar > :global(.seg) { flex: 1 1 100%; }
    .toggle { height: 40px; }
  }
  ul { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 24px 16px; list-style: none; margin: 0; padding: 0; }
  li { min-width: 0; }
  .pos { display: block; margin-bottom: 4px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .away { display: flex; flex-direction: column; justify-content: flex-end; gap: 4px; aspect-ratio: 1; padding: 10px; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius); color: inherit; text-decoration: none; }
  .away:hover { background: var(--hover); }
  .t { font-size: 13px; font-weight: 500; line-height: 17px; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 4; line-clamp: 4; -webkit-box-orient: vertical; overflow: hidden; }
  .c { color: var(--muted); font-size: 12px; }
  p { color: var(--muted); line-height: 1.55; }
</style>
