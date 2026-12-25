<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { t } from '../lib/i18n.svelte'
  import { actions } from '../lib/actions.svelte'
  import { seriesLoc } from '../lib/nav'
  import { sfw } from '../lib/sfw.svelte'
  import { seriesApi, type SeriesCard } from '../lib/series'
  import RowThumb from './RowThumb.svelte'
  import Icon from './Icon.svelte'
  import PossibleSeries from './PossibleSeries.svelte'
  import { files } from '../lib/files.svelte'

  // The series made by hand, above a listing: all of them (parent null, in My list), or those
  // whose folders all lie in this one.
  let { parent, onGo, count = $bindable(-1) }: {
    parent: string | null
    onGo: (loc: string) => void
    count?: number // how many are shown; -1 until they are known
  } = $props()
  let known = $state(false)

  let all = $state.raw<SeriesCard[]>([])
  $effect(() => {
    void actions.seriesChanged
    void parent
    seriesApi.list().then(async (l) => {
      await sfw.know(l.flatMap((s) => (s.cover ? [s.cover] : [])))
      all = l
      known = true
    }, () => { all = []; known = true })
  })
  const shown = $derived(parent === null ? all : all.filter((s) => s.parent === parent))
  // What may be a series too, for admins in My list.
  let possible = $state(0)
  let asking = $state(false)
  $effect(() => {
    void actions.seriesChanged
    if (parent !== null || !files.allowed || asking) return
    seriesApi.possibleCount().then((p) => (possible = p.total + p.refused), () => {})
  })
  $effect(() => { count = known ? shown.length : -1 })
</script>

{#if shown.length || possible}
  <section aria-label={t('Series')}>
    <div class="top"><h2>{t('Series')}</h2>{#if possible}<button class="find" onclick={() => (asking = true)}><Icon name="wand" size={16} />{t('Possible series')}</button>{/if}</div>
    <ul>
      {#each shown as s (s.id)}
        <li>
          <button onclick={() => onGo(seriesLoc(s.id))}>
            {#if s.cover}<RowThumb entry={s.cover} />{/if}
            <span class="what"><span class="name" lang={jaLang(s.name)}>{s.cover ? sfw.name(s.cover.path, s.name) : s.name}</span><small>{t('{n} episodes', { n: s.count })}</small></span>
          </button>
        </li>
      {/each}
    </ul>
  </section>
{/if}
{#if asking}<PossibleSeries onClose={() => (asking = false)} />{/if}

<style>
  section { padding: 8px 16px 0; }
  .top { display: flex; align-items: center; gap: 12px; min-height: 40px; }
  .find { width: auto; min-height: 32px; gap: 6px; padding: 0 12px; border-radius: 999px; font-size: 13px; font-weight: 500; }
  @media (pointer: coarse) { .find { min-height: 40px; } }
  h2 { margin: 0; font: 600 14px/1.4 var(--font-display); color: var(--muted); }
  ul { display: flex; gap: 8px; list-style: none; margin: 0; padding: 0 0 8px; overflow-x: auto; }
  @media (pointer: coarse) { ul { scrollbar-width: none; } ul::-webkit-scrollbar { display: none; } }
  li { flex: none; max-width: 280px; }
  button { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 56px; padding: 6px 12px 6px 6px; border: 1px solid var(--border); border-radius: var(--radius); background: var(--surface); color: inherit; text-align: left; }
  button:hover { background: var(--hover); }
  .what { min-width: 0; display: grid; }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { color: var(--muted); }
</style>
