<script lang="ts">
  import { jaLang, t } from '../lib/i18n.svelte'
  import { untrack } from 'svelte'
  import Sheet from './Sheet.svelte'
  import RowThumb from './RowThumb.svelte'
  import { actions } from '../lib/actions.svelte'
  import { nameOf, sfw } from '../lib/sfw.svelte'
  import { seriesApi, type Possible } from '../lib/series'

  // Folders that look like volumes of one series: each is made one, added to one, or refused.
  let { onClose }: { onClose: () => void } = $props()

  let groups = $state.raw<Possible[] | null>(null)
  let total = $state(0)
  let refused = $state(0)
  let error = $state('')
  let busy = $state(false)
  let said = $state('')

  let seq = 0
  async function load(more = false) {
    const n = ++seq
    try {
      const r = await seriesApi.possible(more ? (groups?.length ?? 0) : 0)
      await sfw.know(r.groups.flatMap((g) => g.entries))
      if (n !== seq) return
      groups = more ? [...(groups ?? []), ...r.groups.filter((g) => !groups?.some((h) => h.key === g.key))] : r.groups
      total = r.total
      refused = r.refused
      error = ''
    } catch (e) { if (n === seq) error = (e as Error).message || t('The server could not be reached.') }
  }
  $effect(() => { void actions.seriesChanged; untrack(() => void load()) })

  async function run(work: () => Promise<unknown>) {
    if (busy) return
    busy = true
    try { await work() } catch (e) { error = (e as Error).message || t('Could not save that. Try again.') }
    busy = false
  }
  const refuse = (g: Possible) => run(async () => {
    await seriesApi.refuse(g.key)
    groups = (groups ?? []).filter((x) => x !== g)
    total--
    refused++
    said = t('Hidden.')
    if (!groups.length) await load()
  })
  const add = (g: Possible) => run(async () => {
    await seriesApi.save(g.into!.id, g.into!.name, g.paths!) // in their places
    said = t('Added to {name}.', { name: g.into!.name })
    actions.seriesChanged++
  })
  const again = () => run(async () => { await seriesApi.askAgain(); await load() })
  const why = (g: Possible) => (g.into ? t('Missing from this series') : g.why === 'term' ? t('The shop lists them as one series') : g.why === 'numbers' ? t('Same name, different numbers') : t('Same circle and name, different subtitles'))
  const title = (g: Possible) => sfw.name(g.entries[0]?.path ?? '', g.into?.name ?? g.name)
</script>

<Sheet title={t('Possible series')} hint={t('Folders that look like parts of one series. Nothing is moved: a series is only a list.')} width={640} tall {onClose}>
  <p class="say" role="status">{said}</p>
  {#if error}<p class="err" role="alert">{error} <button class="btn" onclick={() => load()}>{t('Try again')}</button></p>{/if}
  {#if groups === null}
    {#if !error}<p class="note">{t('Loading…')}</p>{/if}
  {:else}
    {#if !groups.length}<p class="note">{t('Nothing new was found.')}</p>{/if}
    <ul>
      {#each groups as g (g.key)}
        <li>
          <h3 lang={jaLang(title(g))}>{title(g)}</h3>
          <p class="note">{t(g.entries.length === 1 ? '{n} folder' : '{n} folders', { n: g.entries.length })} · {why(g)}</p>
          <ol class:many={g.entries.length > 5}>
            {#each g.entries as e (e.path)}
              <li><RowThumb entry={e} /><span lang={jaLang(nameOf(e))} title={nameOf(e)}>{nameOf(e)}</span></li>
            {/each}
          </ol>
          <div class="acts">
            {#if g.into}<button class="btn primary" disabled={busy} onclick={() => add(g)}>{t('Add to series')}</button>
            {:else}<button class="btn primary" disabled={busy} onclick={() => (actions.series = { kind: 'make', entries: g.entries, name: g.name.slice(0, 100) })}>{t('Make series')}</button>{/if}
            <button class="btn" disabled={busy} onclick={() => refuse(g)}>{t('Not a series')}</button>
          </div>
        </li>
      {/each}
    </ul>
    {#if groups.length < total}<button class="btn more" disabled={busy} onclick={() => run(() => load(true))}>{t('Show more ({n} left)', { n: total - groups.length })}</button>{/if}
    {#if refused}<p class="note hid">{t('{n} hidden as not a series.', { n: refused })} <button class="btn" disabled={busy} onclick={again}>{t('Show them again')}</button></p>{/if}
  {/if}
</Sheet>

<style>
  ul, ol { list-style: none; margin: 0; padding: 0; }
  ul > li { padding: 16px 0; border-top: 1px solid var(--border); }
  ul > li:first-child { border-top: 0; padding-top: 4px; }
  h3 { margin: 0; font: 600 16px/1.35 var(--font-display); overflow-wrap: anywhere; }
  .note { margin: 2px 0 0; color: var(--muted); font-size: 13px; }
  ol { margin: 10px 0; display: grid; gap: 4px; }
  ol.many { max-height: 264px; overflow-y: auto; }
  ol li { display: flex; align-items: center; gap: 10px; min-width: 0; min-height: 44px; }
  ol span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; }
  .acts { display: flex; flex-wrap: wrap; gap: 8px; }
  .more { width: 100%; }
  .hid { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin-top: 14px; }
  .err { margin: 0 0 8px; color: var(--danger); font-size: 13px; }
  .say { position: absolute; width: 1px; height: 1px; margin: 0; overflow: hidden; clip-path: inset(50%); }
</style>
