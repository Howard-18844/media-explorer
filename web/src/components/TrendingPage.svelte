<script lang="ts">
  import type { Entry } from '../lib/api'
  import { keptLists } from '../lib/kept'
  import { homeApi, type Period, type Place } from '../lib/home'
  import { sfw } from '../lib/sfw.svelte'
  import WorkCard from './WorkCard.svelte'

  // DLsite's ranking: what is owned can be opened, the rest is a link to DLsite.
  let { onOpen }: { onOpen: (e: Entry) => void } = $props()

  const PERIODS: [Period, string][] = [['day', 'Day'], ['week', 'Week'], ['month', 'Month'], ['year', 'Year']]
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
  <h1>DLsite ranking</h1>
  <div class="bar">
    <div class="periods" role="group" aria-label="Period">
      {#each PERIODS as [v, name] (v)}<button class="btn" class:on={period === v} aria-pressed={period === v} onclick={() => (period = v)}>{name}</button>{/each}
    </div>
    <label><input type="checkbox" bind:checked={only} />Owned only</label>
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
              <span class="c">{p.owned ? 'Owned' : 'Open on DLsite'}</span>
            </a>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if list}
    <p>{list.length ? 'You own none of these. Turn off Owned only to see the list.' : 'No list yet. The server reads it from DLsite once a day, when looking up details is on.'}</p>
  {:else if failed}
    <p>The ranking did not load. <button class="btn" onclick={() => again++}>Try again</button></p>
  {:else}
    <p>Loading…</p>
  {/if}
</div>

<style>
  .rank { height: 100%; overflow: hidden auto; padding: 24px clamp(18px, 4vw, 48px) 48px; }
  h1 { margin: 0 0 14px; font: 600 26px/1.2 var(--font-display); letter-spacing: -0.02em; }
  .bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px 18px; margin-bottom: 20px; }
  .periods { display: flex; gap: 6px; }
  .periods .btn { height: 40px; }
  .on { background: var(--selected); color: var(--accent-strong); }
  label { display: flex; align-items: center; gap: 8px; min-height: 40px; }
  label input { width: 18px; height: 18px; }
  ul { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 24px 16px; list-style: none; margin: 0; padding: 0; }
  li { min-width: 0; }
  .pos { display: block; margin-bottom: 4px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .away { display: flex; flex-direction: column; justify-content: flex-end; gap: 4px; aspect-ratio: 1; padding: 10px; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius); color: inherit; text-decoration: none; }
  .away:hover { background: var(--hover); }
  .t { font-size: 13px; font-weight: 500; line-height: 17px; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 4; line-clamp: 4; -webkit-box-orient: vertical; overflow: hidden; }
  .c { color: var(--muted); font-size: 12px; }
  p { color: var(--muted); line-height: 1.55; }
</style>
