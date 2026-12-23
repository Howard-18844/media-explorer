<script lang="ts">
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
    return to.length === 1 ? `“${shown(to[0])}”` : `${to.length} folders`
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

<Sheet title="Move up one level" hint={one ? shown(entries[0].path, entries[0].name) : `${entries.length.toLocaleString()} items`} {onClose}>
  {#if error}<p class="bad" role="alert">{error}</p>
  {:else if folders}
    <div class="choices" role="radiogroup" aria-label="What to move">
      {@render choice(false, one ? 'The folder itself' : 'The folders themselves', !self ? 'Looking…' : can(self) ? `${one ? 'Goes' : 'Go'} to ${target(self)}, with everything in ${one ? 'it' : 'them'}.` : self[0]?.error ?? '', can(self))}
      {@render choice(true, one ? 'What is in the folder' : 'What is in the folders', !inside ? 'Looking…' : can(inside) ? (count ? `${count.toLocaleString()} ${count === 1 ? 'item goes' : 'items go'} to ${target(inside)}. ${one ? 'The empty folder goes' : 'The empty folders go'} to Delete.` : `${one ? 'It is empty and goes' : 'They are empty and go'} to Delete.`) : inside[0]?.error ?? '', can(inside))}
    </div>
  {:else}
    <p class="say">{!self ? 'Looking…' : can(self) ? `${one ? 'It goes' : 'They go'} to ${target(self)}.` : self[0]?.error}</p>
  {/if}
  {#if numbered.length}
    <div class="note">
      <p>{numbered.length === 1 ? 'One name is' : `${numbered.length} names are`} taken there. Nothing is replaced:</p>
      <ul>{#each numbered.slice(0, 4) as [a, b], i (i)}<li>{a} <span>→</span> <b>{b}</b></li>{/each}</ul>
    </div>
  {/if}
  {#if refused.length && can(plan)}<p class="note">{refused.length === 1 ? `“${shown(refused[0].path, refused[0].name)}” stays: ${refused[0].error}` : `${refused.length} stay where they are. ${refused[0].error}`}</p>{/if}
  {#snippet footer(close)}
    <button class="btn" onclick={close}>Cancel</button>
    <button class="btn primary" data-first disabled={!can(plan)} onclick={go}>Move up</button>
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
