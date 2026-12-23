<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount, untrack } from 'svelte'
  import type { Entry } from '../lib/api'
  import { filesApi, nameParts } from '../lib/files'
  import { files } from '../lib/files.svelte'
  import Sheet from './Sheet.svelte'

  let { entry, onClose }: { entry: Entry; onClose: () => void } = $props()

  const isDir = untrack(() => entry.kind === 'dir')
  let name = $state(untrack(() => entry.name))
  let first = $state('')
  let beside = $state<string[]>([])
  let withThem = $state(true)
  let input: HTMLInputElement
  onMount(() => {
    // The ending stays unless it is meant: only what is before it is selected.
    input.focus()
    input.setSelectionRange(0, nameParts(entry.name, isDir).stem.length)
    filesApi.about(entry.path).then((a) => { first = a.first ?? ''; beside = a.beside }, () => {})
  })
  // What the server would refuse anyway, said while typing.
  const wrong = $derived.by(() => {
    const bad = [...name].find((c) => '\\/:*?"<>|'.includes(c) && !entry.name.includes(c))
    if (bad) return t('A name can\'t contain {bad}', { bad })
    if (name.startsWith('.')) return t('A name starting with a dot would hide it.')
    return ''
  })
  const newExt = $derived(!isDir && !!name.trim() && nameParts(name, false).ext.toLowerCase() !== nameParts(entry.name, false).ext.toLowerCase())
  const ready = $derived(!!name.trim() && name.trim() !== entry.name && !wrong)

  function save(e: SubmitEvent) {
    e.preventDefault()
    if (!ready) return
    const to = name.trim(), path = entry.path, both = withThem && beside.length > 0
    const guess = [{ from: entry.path, to: entry.path.slice(0, entry.path.length - entry.name.length) + to }]
    onClose()
    void files.run('rename', () => filesApi.rename([{ path, name: to }], both), guess)
  }
</script>

<Sheet title={isDir ? t('Rename folder') : t('Rename file')} {onClose}>
  <form id="rename" onsubmit={save}>
    <input bind:this={input} class="field" bind:value={name} aria-label={t('Name')} aria-invalid={!!wrong} aria-describedby="rename-note" autocomplete="off" spellcheck="false" maxlength="255" />
    <p id="rename-note" class:bad={!!wrong} role={wrong ? 'alert' : undefined}>
      {#if wrong}{wrong}{:else if newExt}{t('The ending changes, so it may no longer open.')}{:else}&nbsp;{/if}
    </p>
    {#if first && first !== name}
      <div class="line"><span class="l"><small>{t('First name')}</small><span class="o" title={first}>{first}</span></span><button type="button" class="btn" onclick={() => { name = first; input.focus() }}>{t('Use it')}</button></div>
    {/if}
    {#if beside.length}
      <label class="line"><span class="l"><span>{t('Rename its subtitles too')}</span><small class="o" title={beside.join('\n')}>{beside.length === 1 ? beside[0] : t('{n} files', { n: beside.length })}</small></span><input class="tick" type="checkbox" bind:checked={withThem} /></label>
    {/if}
  </form>
  {#snippet foot(close)}
    {#if entry.work}<button class="btn quiet" onclick={() => { const e = entry; onClose(); files.start('names', [e]) }}>{t('Name from details…')}</button><span class="gap"></span>{/if}
    <button class="btn" onclick={close}>{t('Cancel')}</button>
    <button class="btn primary" form="rename" disabled={!ready}>{t('Rename')}</button>
  {/snippet}
</Sheet>

<style>
  .field { width: 100%; height: 42px; font-size: 15px; }
  .field[aria-invalid='true'] { border-color: var(--danger); }
  p { margin: 6px 0 0; min-height: 18px; font-size: 13px; line-height: 18px; color: var(--muted); }
  .bad { color: var(--danger); }
  .line { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-height: 52px; margin-top: 8px; }
  .l { display: grid; min-width: 0; }
  small { color: var(--muted); font-size: 12px; }
  .o { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .gap { flex: 1; }
  .quiet { border-color: transparent; padding: 0 4px; color: var(--muted); }
  @media (max-width: 639px) { .quiet { display: none; } .gap { display: none; } }
</style>
