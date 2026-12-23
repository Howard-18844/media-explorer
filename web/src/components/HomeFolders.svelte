<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import type { Library } from '../lib/api'
  import { homeApi, rowTitle, type HomeFilter, type HomeRow } from '../lib/home'
  import { debounce } from '../lib/debounce'
  import { sfw } from '../lib/sfw.svelte'
  import Sheet from './Sheet.svelte'

  // Which folders and libraries Home takes works from, over all drives; each row may have its own.
  let { libs, rows, onSaved, onClose }: {
    libs: Library[]
    rows: HomeRow[]
    onSaved: () => void
    onClose: () => void
  } = $props()

  let filter = $state<HomeFilter | null>(null)
  let target = $state('') // '' for all of Home, else a row's id
  let q = $state('')
  let top = $state(true)
  let found = $state.raw<string[]>([])
  let error = $state('')

  const own = $derived(!!target && !!filter?.rows[target])
  const list = $derived(!filter ? [] : target ? (filter.rows[target] ?? filter.default) : filter.default)
  const locked = $derived(!!target && !own)
  const label = (p: string) => (p.startsWith('lib:') ? (libs.find((l) => 'lib:' + l.id === p)?.name ?? t('A removed library')) : sfw.name(p, p))

  let asked = 0
  function find() {
    const n = ++asked
    homeApi.folders(q.trim(), top).then((r) => { if (n === asked) found = r.folders }, () => { if (n === asked) error = t('The folders did not load. Close this and try again.') })
  }
  const later = debounce(find, 250)
  onMount(() => {
    homeApi.filter().then((f) => (filter = { default: f.default ?? [], rows: f.rows ?? {} }), () => (error = t('The choice did not load. Close this and try again.')))
    find()
  })

  function set(next: string[]) {
    if (!filter) return
    if (target) filter.rows[target] = next
    else filter.default = next
  }
  const toggle = (p: string) => set(list.includes(p) ? list.filter((x) => x !== p) : [...list, p])
  function same(on: boolean) {
    if (!filter) return
    if (on) delete filter.rows[target]
    else filter.rows[target] = [...filter.default]
  }
  async function save(close: () => void) {
    if (!filter) return
    try {
      await homeApi.setFilter($state.snapshot(filter))
    } catch (e) {
      error = (e as Error).message
      return
    }
    onSaved()
    close()
  }
</script>

<Sheet title={t('Folders on Home')} tall {onClose}>
  {#if error}<p class="err" role="alert">{error}</p>{/if}
  <label class="for">{t('Choose for')}
    <select class="field" bind:value={target}>
      <option value="">{t('All of Home')}</option>
      {#each rows as r (r.id)}<option value={r.id}>{rowTitle(r, r.entries.some((e) => sfw.hides(e.path)), 'a work')}</option>{/each}
    </select>
  </label>
  {#if target}
    <label class="check"><input type="checkbox" checked={!own} onchange={(e) => same(e.currentTarget.checked)} />{t('Same as Home')}</label>
  {/if}
  <p class="note">{list.length ? t('Only works inside:') : t('Works from everywhere.')}</p>
  {#if list.length}
    <ul>
      {#each list as p (p)}<li><label class="check"><input type="checkbox" checked disabled={locked} onchange={() => toggle(p)} />{label(p)}</label></li>{/each}
    </ul>
  {/if}
  {#if !locked}
    {#if libs.length}
      <h3>{t('Libraries')}</h3>
      <ul>
        {#each libs as l (l.id)}<li><label class="check"><input type="checkbox" checked={list.includes('lib:' + l.id)} onchange={() => toggle('lib:' + l.id)} />{l.name}</label></li>{/each}
      </ul>
    {/if}
    <h3>{t('Folders')}</h3>
    <input class="field" type="search" placeholder={t('Find a folder')} aria-label={t('Find a folder')} bind:value={q} oninput={() => later()} />
    <label class="check"><input type="checkbox" bind:checked={top} onchange={find} />{t('Top-level folders only')}</label>
    <ul>
      {#each found as p (p)}<li><label class="check"><input type="checkbox" checked={list.includes(p)} onchange={() => toggle(p)} />{label(p)}</label></li>{:else}<li class="note">{t('No folder matches.')}</li>{/each}
    </ul>
  {/if}
  {#snippet foot(close)}
    <button class="btn" onclick={close}>{t('Cancel')}</button>
    <button class="btn primary" disabled={!filter} onclick={() => save(close)}>{t('Save')}</button>
  {/snippet}
</Sheet>

<style>
  .for { display: grid; gap: 6px; font-size: 13px; color: var(--muted); }
  .field { flex: none; width: 100%; height: 40px; }
  h3 { margin: 18px 0 6px; font-size: 14px; }
  ul { list-style: none; margin: 0; padding: 0; }
  .check { display: flex; align-items: center; gap: 10px; min-height: 40px; overflow-wrap: anywhere; }
  .check input { flex: none; width: 18px; height: 18px; }
  .note { margin: 10px 0 2px; color: var(--muted); font-size: 13px; }
  .err { margin: 0 0 10px; color: var(--danger, var(--text)); }
</style>
