<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import type { Entry, Library } from '../lib/api'
  import { keptLists } from '../lib/kept'
  import { homeApi, type HomeRow as Row } from '../lib/home'
  import HomeRow from './HomeRow.svelte'
  import HomeFolders from './HomeFolders.svelte'
  import { TRENDING } from '../lib/nav'

  // The rows below what was in progress, and the folders they are taken from.
  let { libs, choosing = $bindable(false), onOpen, onGo }: {
    libs: Library[]
    choosing?: boolean
    onOpen: (e: Entry) => void
    onGo: (loc: string) => void
  } = $props()

  let rows = $state.raw<Row[] | null>((keptLists.get('home-rows') as Row[] | undefined) ?? null)
  let failed = $state(false)
  let alive = true

  function load() {
    failed = false
    homeApi.rows().then((r) => {
      if (!alive) return
      keptLists.put('home-rows', r.rows)
      if (JSON.stringify(r.rows) !== JSON.stringify(rows)) rows = r.rows
    }, () => { if (alive && !rows) failed = true })
  }
  onMount(() => { load(); return () => { alive = false } })
</script>

{#if rows}
  {#each rows as r (r.id)}
    <HomeRow row={r} {onOpen} onAll={r.kind === 'trending' ? () => onGo(TRENDING) : undefined} />
  {/each}
  {#if !rows.length}
    <p class="none">{t('No suggestions yet. They appear once at least four works are found, in the folders chosen under Folders.')}</p>
  {/if}
{:else if failed}
  <p class="none">{t('Suggestions did not load.')} <button class="btn" onclick={load}>{t('Try again')}</button></p>
{:else}
  <div class="wait" aria-hidden="true"></div>
{/if}

{#if choosing}
  <HomeFolders {libs} rows={rows ?? []} onSaved={load} onClose={() => (choosing = false)} />
{/if}

<style>
  .none { margin: 0 0 40px; color: var(--muted); line-height: 1.55; }
  .none .btn { height: 40px; margin-left: 8px; }
  .wait { height: 292px; }
</style>
