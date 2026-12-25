<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onDestroy, untrack } from 'svelte'
  import Icon from './Icon.svelte'
  import Switch from './Switch.svelte'
  import { api } from '../lib/api'
  import { ruleOf, searchActive, type Filters } from '../lib/search'
  import { smart } from '../lib/smart.svelte'
  import { SORT_LABELS, firstOrder, type SortBy } from '../lib/sort'

  // Keep the search on screen as a playlist that fills itself, or save a changed rule back.
  let { q, filters, here, on }: { q: string; filters: Filters; here: string; on: boolean } = $props()

  let name = $state('')
  let sort = $state<SortBy>('added')
  let desc = $state(true)
  let limit = $state<number | null>(50)
  let shuffle = $state(false)
  let error = $state('')
  let busy = $state(false)
  $effect(() => {
    const e = smart.edit
    untrack(() => {
      name = e?.name ?? ''
      sort = e?.rule?.sort ?? (e?.rule ? 'name' : 'added')
      desc = e?.rule ? !!e.rule.desc : true
      limit = e?.rule?.limit ?? 50
      shuffle = !!e?.rule?.shuffle || e?.rule?.sort === 'random'
      error = ''
    })
  })
  // Choosing a filter takes this form away for a while: what was typed waits in smart.edit.
  let shown: typeof smart.edit = null
  $effect(() => { shown = smart.edit })
  onDestroy(() => {
    if (!shown || smart.edit !== shown) return // saved, called off, or another one by now
    smart.edit = { id: shown.id, name, rule: ruleOf(q, filters, here, { sort, desc, limit: fits ? limit! : 50, shuffle }) }
  })
  const holds = $derived(on || filters.kinds.length > 0) // "all audio" is a rule too
  const fits = $derived(limit !== null && Number.isInteger(limit) && limit >= 1 && limit <= 500)

  async function save(ev: SubmitEvent) {
    ev.preventDefault()
    const edit = smart.edit
    if (!edit || !name.trim() || !fits || !holds || busy) return
    busy = true
    error = ''
    try {
      const rule = ruleOf(q, filters, here, { sort: sort === 'random' ? 'added' : sort, desc, limit: limit!, shuffle })
      let id = edit.id
      if (id === null) id = (await api.createPlaylist(name, rule)).id
      else await api.setPlaylist(id, { name, rule })
      smart.saved(id)
    } catch (e) { error = (e as Error).message || t('It was not saved. Try again.') }
    busy = false
  }
</script>

{#if smart.edit}
  <form onsubmit={save}>
    <p class="title"><Icon name="wand" size={16} />{smart.edit.id === null ? t('New smart playlist') : t('Change the rule')}</p>
    <input class="field name" aria-label={t('Playlist name')} placeholder={t('Playlist name')} maxlength="100" autocomplete="off" bind:value={name} />
    <label>{t('Sort by')}
      <select class="field" disabled={shuffle} bind:value={sort} onchange={() => (desc = firstOrder(sort) === 'desc')}>
        {#each SORT_LABELS.filter((x) => x.by !== 'random') as s (s.by)}<option value={s.by}>{t(s.label)}</option>{/each}
      </select>
    </label>
    <label class="check">{t('Descending')}<Switch on={desc} label={t('Descending')} disabled={shuffle} onchange={(v) => (desc = v)} /></label>
    <label>{t('At most')}<input class="field num" type="number" inputmode="numeric" min="1" max="500" bind:value={limit} /></label>
    <label class="check">{t('Shuffle')}<Switch on={shuffle} label={t('Shuffle')} onchange={(v) => (shuffle = v)} /></label>
    <div class="acts">
      <button class="btn primary" disabled={busy || !name.trim() || !fits || !holds}>{t('Save')}</button>
      <button class="btn" type="button" onclick={() => (smart.edit = null)}>{t('Cancel')}</button>
    </div>
    {#if !holds}<p class="hint">{t('Choose what it should hold: a filter or a word to search for.')}</p>{/if}
    {#if error}<p class="err" role="alert">{error}</p>{/if}
  </form>
{:else if on}
  <p class="start"><button class="btn" type="button" onclick={() => (smart.edit = { id: null, name: q.trim(), rule: null })}><Icon name="wand" size={16} />{t('Keep as smart playlist')}</button></p>
{/if}

<style>
  form { flex: none; display: flex; flex-wrap: wrap; align-items: center; gap: 8px 16px; }
  p { margin: 0; }
  .title { flex-basis: 100%; display: flex; align-items: center; gap: 6px; font-weight: 600; }
  .name { flex: 0 1 280px; min-width: 0; }
  label { display: flex; align-items: center; gap: 8px; color: var(--muted); font-size: 13px; }
  .num { width: 80px; }
  .acts { display: flex; gap: 8px; }
  .hint { flex-basis: 100%; color: var(--muted); font-size: 13px; }
  .start { flex: none; }
  .start .btn { display: inline-flex; align-items: center; gap: 6px; }
  .btn { min-height: 34px; }
  @media (max-width: 767px), (max-height: 520px) {
    .name { flex: 1 1 100%; }
    .field { height: 40px; font-size: 16px; }
    .check { min-height: 40px; }
    .btn { min-height: 40px; }
  }
</style>
