<script lang="ts">
  import { msg, t as tx } from '../lib/i18n.svelte'
  import { onMount, untrack } from 'svelte'
  import type { Entry } from '../lib/api'
  import { filesApi, type NamePreview } from '../lib/files'
  import { files } from '../lib/files.svelte'
  import { shown } from '../lib/shown'
  import Icon from './Icon.svelte'
  import Sheet from './Sheet.svelte'

  // Names made of what is known about each work, seen before anything is renamed.
  let { entries, onClose }: { entries: Entry[]; onClose: () => void } = $props()
  const paths = untrack(() => entries.map((e) => e.path))

  const KEY = 'me.nameTemplate'
  const PARTS = [
    { v: 'rj', label: msg('Code') }, { v: 'title', label: msg('Title') }, { v: 'circle', label: msg('Circle') }, { v: 'cv', label: 'CV' }, { v: 'date', label: msg('Date') },
    { v: 'series', label: msg('Series') }, { v: 'author', label: msg('Author') }, { v: 'year', label: msg('Year') }, { v: msg('original title'), label: msg('Original title') }, { v: 'name', label: msg('Name now') }, { v: msg('first name'), label: msg('First name') },
  ]
  const WORDS = Object.fromEntries(PARTS.map((p) => [p.v, p.label]))
  let template = $state(read())
  function read(): string { try { return localStorage.getItem(KEY) || '{rj} {title} [{circle}]' } catch { return '{rj} {title} [{circle}]' } }
  let input: HTMLInputElement
  let list = $state.raw<NamePreview[] | null>(null)
  let error = $state('')
  let left = $state<Set<string>>(new Set()) // taken out by hand
  let more = $state(false)

  let call: AbortController | undefined
  async function look(t: string) {
    call?.abort()
    call = new AbortController()
    try {
      list = (await filesApi.names(paths, t, call.signal)).items
      error = ''
    } catch (e) {
      if ((e as Error).name !== 'AbortError') error = (e as Error).message
    }
  }
  let timer: ReturnType<typeof setTimeout> | undefined
  function typed() {
    clearTimeout(timer)
    timer = setTimeout(() => look(template), 200)
  }
  onMount(() => { void look(template); return () => { clearTimeout(timer); call?.abort() } })
  function add(v: string) {
    const at = input.selectionStart ?? template.length, to = input.selectionEnd ?? at
    const before = template.slice(0, at)
    const put = (before && !/[\s[({【]$/.test(before) ? ' ' : '') + `{${v}}`
    template = before + put + template.slice(to)
    typed()
    queueMicrotask(() => { input.focus(); input.setSelectionRange(at + put.length, at + put.length) })
  }

  const same = (p: NamePreview) => p.newName === p.name
  const fit = (p: NamePreview) => !p.error && !!p.newName && !same(p)
  const chosen = $derived((list ?? []).filter((p) => fit(p) && !left.has(p.path)))
  const counts = $derived.by(() => {
    const l = list ?? []
    const c = { bad: l.filter((p) => p.error).length, same: l.filter((p) => !p.error && same(p)).length, missing: l.filter((p) => fit(p) && p.missing?.length).length }
    return [c.missing && tx('{n} with something missing', { n: c.missing }), c.same && tx('{n} named so already', { n: c.same }), c.bad && tx('{n} can\'t be', { n: c.bad })].filter(Boolean).join(' · ')
  })
  function toggle(p: string) {
    const n = new Set(left)
    if (!n.delete(p)) n.add(p)
    left = n
  }
  function go() {
    const items = chosen.map((p) => ({ path: p.path, name: p.newName! }))
    try { localStorage.setItem(KEY, template) } catch { /* storage unavailable */ }
    const guess = items.map((i) => ({ from: i.path, to: i.path.slice(0, i.path.lastIndexOf('/') + 1) + i.name }))
    onClose()
    void files.run('rename', () => filesApi.rename(items), guess)
  }
</script>

<Sheet title={paths.length === 1 ? tx('Name from details') : tx('Rename {n} items from details', { n: paths.length.toLocaleString() })} width={760} {onClose}>
  <div class="make">
    <input bind:this={input} data-first class="field" bind:value={template} oninput={typed} aria-label={tx('How the names are made')} aria-invalid={!!error} autocomplete="off" spellcheck="false" />
    <div class="parts" aria-label={tx('Add to the name')} role="group">
      {#each more ? PARTS : PARTS.slice(0, 5) as p (p.v)}<button class="part" onclick={() => add(p.v)}><Icon name="plus" size={11} />{tx(p.label)}</button>{/each}
      {#if !more}<button class="part plain" onclick={() => (more = true)}>{tx('More')}</button>{/if}
    </div>
  </div>
  {#if error}<p class="bad" role="alert">{error}</p>{/if}
  <ul class:old={!!error} aria-label={tx('New names')}>
    {#if list}
      {#each list as p (p.path)}
        {@const ok = fit(p)}
        <li class:off={!ok || left.has(p.path)}>
          <label>
            <input class="tick" type="checkbox" checked={ok && !left.has(p.path)} disabled={!ok} onchange={() => toggle(p.path)} aria-label={tx('Rename {name}', { name: shown(p.path, p.name) })} />
            <span class="w">
              <span class="new" title={shown(p.path, p.newName ?? p.name)}>{shown(p.path, p.newName || p.name)}</span>
              {#if ok}<span class="was" title={shown(p.path, p.name)}>{shown(p.path, p.name)}</span>{/if}
              {#if p.error}<span class="why bad">{tx(p.error)}</span>
              {:else if same(p)}<span class="why">{tx('Named so already')}</span>
              {:else if p.missing?.length}<span class="why warn">{tx('Not known: {list}', { list: p.missing.map((m) => tx(WORDS[m] ?? m).toLowerCase()).join(tx(', ')) })}</span>{/if}
              {#if p.cut && ok}<span class="why">{tx('Shortened to fit')}</span>{/if}
            </span>
          </label>
        </li>
      {/each}
    {:else if !error}
      {#each entries.slice(0, 6) as e (e.path)}<li class="off"><label><input class="tick" type="checkbox" disabled aria-hidden="true" /><span class="w"><span class="new">{shown(e.path, e.name)}</span><span class="was">&nbsp;</span></span></label></li>{/each}
    {/if}
  </ul>
  {#snippet foot(close)}
    <span class="sum">{counts}</span>
    <button class="btn" onclick={close}>{tx('Cancel')}</button>
    <button class="btn primary" disabled={!chosen.length || !!error} onclick={go}>{chosen.length > 1 ? tx('Rename {n}', { n: chosen.length.toLocaleString() }) : tx('Rename')}</button>
  {/snippet}
</Sheet>

<style>
  .make { position: sticky; top: -2px; z-index: 1; display: grid; gap: 10px; padding: 2px 0 14px; background: var(--surface); }
  .field { width: 100%; height: 42px; font-size: 15px; }
  .field[aria-invalid='true'] { border-color: var(--danger); }
  .parts { display: flex; flex-wrap: wrap; gap: 6px; }
  .part { display: inline-flex; align-items: center; gap: 5px; height: 30px; padding: 0 12px 0 9px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--muted); font-size: 13px; }
  .part:hover { background: var(--hover); color: var(--text); }
  .plain { border-color: transparent; padding: 0 9px; }
  ul { list-style: none; margin: 0; padding: 0; min-height: 200px; }
  ul.old { opacity: 0.45; }
  li + li { border-top: 1px solid var(--border); }
  label { display: flex; align-items: flex-start; gap: 14px; padding: 11px 0; cursor: pointer; }
  .tick { margin-top: 1px; }
  .w { display: grid; gap: 2px; min-width: 0; flex: 1; }
  .new { font-weight: 500; overflow-wrap: anywhere; line-height: 1.4; }
  .was { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .why { font-size: 12px; color: var(--muted); }
  .warn { color: var(--accent-strong); }
  .off .new { font-weight: 400; color: var(--muted); }
  .bad { color: var(--danger); }
  p.bad { margin: 0 0 10px; font-size: 13px; }
  .sum { flex: 1; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  @media (max-width: 639px) {
    .sum { display: none; }
    .part { height: 40px; padding: 0 14px 0 11px; }
    label { padding: 13px 0; }
  }
</style>
