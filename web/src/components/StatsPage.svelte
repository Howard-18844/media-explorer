<script lang="ts">
  import { locale, msg, t } from '../lib/i18n.svelte'
  import type { Entry, TermKind } from '../lib/api'
  import { keptLists } from '../lib/kept'
  import { getStats, type Stats, type StatsRange } from '../lib/stats'
  import { barDate, spent } from '../lib/statsWords'
  import Segmented from './Segmented.svelte'
  import WorkCard from './WorkCard.svelte'
  import Empty from './Empty.svelte'
  import Icon from './Icon.svelte'
  import StatsBars from './StatsBars.svelte'
  import StatsTop from './StatsTop.svelte'

  // What the signed-in account listened to, and what it owns and never played.
  let { onOpen, onTerm }: { onOpen: (e: Entry) => void; onTerm: (kind: TermKind, name: string) => void } = $props()

  const RANGES: { v: StatsRange; label: string }[] = [{ v: 'week', label: msg('Week') }, { v: 'month', label: msg('Month') }, { v: 'year', label: msg('Year') }, { v: 'all', label: msg('All time') }]
  let range = $state<StatsRange>('week')
  let data = $state.raw<Stats | null>(null)
  let failed = $state(false)
  let again = $state(0)
  let drawing = $state(false)

  $effect(() => {
    const r = range
    void again
    failed = false
    data = (keptLists.get('stats:' + r) as Stats | undefined) ?? null
    let current = true
    getStats(r).then((s) => {
      if (!current) return
      keptLists.put('stats:' + r, s)
      data = s
    }, () => { if (current && !data) failed = true })
    return () => { current = false }
  })

  // Twelve others of what was never played; the rest of the page stays.
  async function shuffle() {
    const r = range
    drawing = true
    try {
      const s = await getStats(r)
      if (r !== range || !data) return
      data = { ...data, unplayed: s.unplayed }
      keptLists.put('stats:' + r, data)
    } catch { /* the ones shown stay */ } finally {
      drawing = false
    }
  }
  const count = (n: number) => n.toLocaleString(locale())
</script>

<div class="stats" data-scroll>
  <h1>{t('Statistics')}</h1>
  <Segmented options={RANGES} value={range} label={t('Period')} onPick={(v) => (range = v)} />

  {#if data}
    {#if data.totalMs}
      <p class="total">{spent(data.totalMs)}</p>
      <dl>
        <div><dt>{t('Works')}</dt><dd>{count(data.works)}</dd></div>
        <div><dt>{t('Files')}</dt><dd>{count(data.files)}</dd></div>
        <div><dt>{t('Longest run of days')}</dt><dd>{count(data.streak)}</dd></div>
      </dl>
      <StatsBars bars={data.bars} />
    {:else}
      <div class="none">
        <Empty icon="clock">
          <p>{t('Nothing played in this period')}</p>
          <p>{t('Time is counted while a song or video plays.')}</p>
        </Empty>
      </div>
    {/if}
    {#if data.since}
      <p class="since">{t('Hours are counted from {date}. Plays before that are only in History.', { date: barDate(data.since, locale(), true) })}</p>
    {/if}

    {#if data.top.length}
      <section>
        <h2>{t('Most played')}</h2>
        <ul class="cards">
          {#each data.top as w (w.entry.path)}
            <li><span class="time">{spent(w.ms)}</span><WorkCard entry={w.entry} onOpen={onOpen} /></li>
          {/each}
        </ul>
      </section>
    {/if}
    {#if data.voices.length || data.circles.length || data.tags.length}
      <div class="tops">
        {#if data.voices.length}<StatsTop title={t('Voices')} kind="actor" list={data.voices} {onTerm} />{/if}
        {#if data.circles.length}<StatsTop title={t('Circles')} kind="maker" list={data.circles} {onTerm} />{/if}
        {#if data.tags.length}<StatsTop title={t('Tags')} kind="tag" list={data.tags} {onTerm} />{/if}
      </div>
    {/if}

    {#if data.unplayed.count}
      <section>
        <div class="head">
          <h2>{t('Never played')} <span>{count(data.unplayed.count)}</span></h2>
          {#if data.unplayed.count > data.unplayed.works.length}
            <button type="button" class="btn" disabled={drawing} onclick={shuffle}><Icon name="shuffle" />{t('Show others')}</button>
          {/if}
        </div>
        <ul class="cards">
          {#each data.unplayed.works as e (e.path)}
            <li><WorkCard entry={e} onOpen={onOpen} /></li>
          {/each}
        </ul>
      </section>
    {/if}
  {:else if failed}
    <p class="since">{t('The statistics did not load.')} <button type="button" class="btn" onclick={() => again++}>{t('Try again')}</button></p>
  {:else}
    <p class="since">{t('Loading…')}</p>
  {/if}
</div>

<style>
  .stats { display: flex; flex-direction: column; gap: 20px; height: 100%; overflow: hidden auto; padding: 24px clamp(18px, 4vw, 48px) 48px; }
  .stats > :global(*) { flex: none; }
  .stats > :global(.seg) { align-self: flex-start; }
  h1 { margin: 0; font: 600 26px/1.2 var(--font-display); letter-spacing: -0.02em; }
  h2 { margin: 0 0 10px; font-size: 15px; font-weight: 600; }
  h2 span { color: var(--muted); font-weight: 500; font-variant-numeric: tabular-nums; }
  .total { margin: 0; font: 600 44px/1.1 var(--font-display); letter-spacing: -0.02em; font-variant-numeric: tabular-nums; }
  dl { display: flex; flex-wrap: wrap; gap: 8px 32px; margin: 0; }
  dt { color: var(--muted); font-size: 12px; }
  dd { margin: 0; font-size: 20px; font-weight: 600; font-variant-numeric: tabular-nums; }
  .since { margin: 0; color: var(--muted); font-size: 13px; line-height: 1.55; }
  .none { display: grid; min-height: 200px; }
  .head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 10px; }
  .head h2 { margin: 0; }
  .head .btn { display: inline-flex; align-items: center; gap: 6px; min-height: 40px; }
  .cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(140px, 1fr)); gap: 20px 14px; margin: 0; padding: 0; list-style: none; }
  .cards li { min-width: 0; }
  .time { display: block; margin-bottom: 4px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .tops { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(260px, 100%), 1fr)); gap: 24px 32px; }
  @media (max-width: 767px) {
    .stats { padding: 12px 14px 48px; }
    h1 { display: none; } /* the top bar names the page */
    .stats > :global(.seg) { align-self: stretch; }
  }
</style>
