<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import type { Entry } from '../lib/api'
  import { filesApi, nameOf, type UpPlan } from '../lib/files'
  import { files } from '../lib/files.svelte'
  import { shown } from '../lib/shown'
  import Sheet from './Sheet.svelte'

  // Moving up one level means one of two things for a folder. Both are shown with what they would do.
  let { entries, onClose }: { entries: Entry[]; onClose: () => void } = $props()
  const paths = $derived(entries.map((e) => e.path))
  const folders = $derived(entries.every((e) => e.kind === 'dir'))
  const one = $derived(entries.length === 1)

  let self = $state<UpPlan[] | null>(null)
  let inside = $state<UpPlan[] | null>(null)
  let error = $state('')
  let contents = $state(false)
  const can = (l: UpPlan[] | null) => !!l && l.some((p) => !p.error)
  onMount(async () => {
    try {
      const [a, b] = await Promise.all([filesApi.planUp(paths, false), folders ? filesApi.planUp(paths, true) : null])
      self = a.items
      inside = b?.items ?? null
      if (!can(self) && can(inside)) contents = true
    } catch (e) { error = (e as Error).message }
  })
  const plan = $derived(contents ? inside : self)
  const numbered = $derived((plan ?? []).flatMap((p) => (p.error ? [] : contents ? (p.renamed ?? []).map((r) => [shown(r.path), shown(r.path, r.name)]) : p.newName ? [[shown(p.path, p.name), shown(p.path, p.newName)]] : [])))
  const refused = $derived((plan ?? []).filter((p) => p.error))
  const count = $derived((inside ?? []).reduce((s, p) => s + (p.error ? 0 : p.count), 0))
  const target = (l: UpPlan[] | null) => {
    const to = [...new Set((l ?? []).filter((p) => !p.error).map((p) => p.to))]
    return to.length === 1 ? `“${shown(to[0])}”` : t('{n} folders', { n: to.length })
  }
  function go() {
    const p = paths, c = contents
    onClose()
    void files.run('move', () => filesApi.up(p, c))
  }
</script>

{#snippet choice(value: boolean, title: string, text: string, ok: boolean)}
  <label class:off={!ok}>
    <input type="radio" name="up" checked={contents === value} disabled={!ok} onchange={() => (contents = value)} />
    <span class="txt"><b>{title}</b><span>{text}</span></span>
  </label>
{/snippet}

<Sheet title={t('Move up one level')} hint={one ? shown(entries[0].path, entries[0].name) : t('{n} items', { n: entries.length.toLocaleString() })} {onClose}>
  {#if error}<p class="bad" role="alert">{error}</p>
  {:else if folders}
    <div class="choices" role="radiogroup" aria-label={t('What to move')}>
      {@render choice(false, one ? t('The folder itself') : t('The folders themselves'), !self ? t('Looking…') : can(self) ? t(one ? 'Goes to {to}, with everything in it.' : 'Go to {to}, with everything in them.', { to: target(self) }) : self[0]?.error ?? '', can(self))}
      {@render choice(true, one ? t('What is in the folder') : t('What is in the folders'), !inside ? t('Looking…') : can(inside) ? (count ? t(count === 1 ? '{n} item goes to {to}.' : '{n} items go to {to}.', { n: count.toLocaleString(), to: target(inside) }) + ' ' + t(one ? 'The empty folder goes to Delete.' : 'The empty folders go to Delete.') : t(one ? 'It is empty and goes to Delete.' : 'They are empty and go to Delete.')) : inside[0]?.error ?? '', can(inside))}
    </div>
  {:else}
    <p class="say">{!self ? t('Looking…') : can(self) ? t(one ? 'It goes to {to}.' : 'They go to {to}.', { to: target(self) }) : t(self[0]?.error ?? '')}</p>
  {/if}
  {#if numbered.length}
    <div class="note">
      <p>{t(numbered.length === 1 ? 'One name is taken there. Nothing is replaced:' : '{n} names are taken there. Nothing is replaced:', { n: numbered.length })}</p>
      <ul>{#each numbered.slice(0, 4) as [a, b], i (i)}<li>{a} <span>→</span> <b>{b}</b></li>{/each}</ul>
    </div>
  {/if}
  {#if refused.length && can(plan)}<p class="note">{refused.length === 1 ? `${t('“{name}” stays', { name: shown(refused[0].path, refused[0].name) })}: ${t(refused[0].error ?? '')}` : t('{n} stay where they are. {error}', { n: refused.length, error: t(refused[0].error ?? '') })}</p>{/if}
  {#snippet foot(close)}
    <button class="btn" onclick={close}>{t('Cancel')}</button>
    <button class="btn primary" data-first disabled={!can(plan)} onclick={go}>{t('Move up')}</button>
  {/snippet}
</Sheet>

<style>
  .choices { display: grid; gap: 8px; }
  label { display: flex; gap: 12px; padding: 14px; border: 1px solid var(--border); border-radius: var(--radius); cursor: pointer; }
  label:hover:not(.off) { background: var(--hover); }
  label:has(input:checked) { border-color: var(--accent); background: var(--accent-soft); }
  label.off { cursor: default; }
  label.off .txt { color: var(--faint); }
  input { flex: none; width: 18px; height: 18px; margin: 1px 0 0; }
  .txt { display: grid; gap: 2px; min-height: 41px; align-content: start; }
  .txt span { color: var(--muted); font-size: 13px; }
  b { font-weight: 600; }
  .say { margin: 0; }
  .note { margin: 14px 0 0; color: var(--muted); font-size: 13px; }
  .note p { margin: 0 0 6px; }
  ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 4px; }
  li { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  li b { color: var(--text); font-weight: 500; }
  .bad { color: var(--danger); margin: 0; }
</style>
