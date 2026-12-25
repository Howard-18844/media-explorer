<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '../lib/api'
  import { t } from '../lib/i18n.svelte'
  import { files } from '../lib/files.svelte'
  import { keysBlocked } from '../lib/overlay'
  import { uploads, type Upload } from '../lib/uploads.svelte'
  import { canUploadTo, secondsLeft } from '../lib/uploadPlan'
  import Icon from './Icon.svelte'

  // Choosing or dropping files, and the panel that shows them going.
  let { path, onGo, onUploaded }: { path: string; onGo: (p: string) => void; onUploaded: (dir: string) => void } = $props() // path: the folder shown, '' when it is none
  let input: HTMLInputElement
  let into = '' // the folder shown when the chooser was opened
  let folded = $state(false)
  let over = $state(false)
  let note = $state('')
  let ours = false // a drag that began in this page: a picture dragged is not a file to add
  const phone = matchMedia('(pointer: coarse)').matches

  $effect(() => {
    const p = files.allowed ? path : ''
    uploads.target = ''
    if (!p) return
    let stale = false
    api.volumes().then((v) => { if (!stale && canUploadTo(p, v)) uploads.target = p }, () => {})
    return () => { stale = true }
  })

  onMount(() => {
    uploads.pick = () => { into = uploads.target; input.click() }
    // Said here too: the live news may be away just after a lost connection.
    uploads.finished = (dir) => onUploaded(dir)
    return () => { uploads.stop(); uploads.pick = uploads.finished = () => {}; uploads.target = '' }
  })

  function picked() {
    if (into && input.files?.length) { folded = false; note = ''; uploads.add([...input.files], into) }
    input.value = ''
  }

  const takes = (e: DragEvent) => !ours && !!uploads.target && !e.defaultPrevented && !!e.dataTransfer?.types.includes('Files') &&
    !(e.target as Element).closest?.('dialog') && !keysBlocked(e)
  function dragover(e: DragEvent) {
    over = takes(e)
    if (over) e.preventDefault()
  }
  function drop(e: DragEvent) {
    over = false
    if (!takes(e)) return
    e.preventDefault()
    const dropped: File[] = []
    let folders = false
    for (const item of e.dataTransfer!.items) {
      if (item.kind !== 'file') continue
      if (item.webkitGetAsEntry?.()?.isDirectory) folders = true
      else { const f = item.getAsFile(); if (f) dropped.push(f) }
    }
    note = folders ? t('Folders can’t be uploaded, only files.') : ''
    folded = false
    if (dropped.length) uploads.add(dropped, uploads.target)
  }

  const size = (n: number) => (n >= 1e9 ? (n / 1e9).toFixed(1) + ' GB' : n >= 1e6 ? (n / 1e6).toFixed(1) + ' MB' : Math.ceil(n / 1e3) + ' KB')
  const left = (s: number) => (s >= 3600 ? t('{n} h left', { n: Math.round(s / 3600) }) : s >= 60 ? t('{n} min left', { n: Math.round(s / 60) }) : t('{n} s left', { n: s }))
  function status(u: Upload): string {
    if (u.state === 'waiting') return t('Waiting')
    if (u.state === 'retrying') return t(u.error)
    if (u.state === 'finishing') return t('Finishing…')
    if (u.state === 'failed') return t(u.error)
    if (u.state === 'done') return size(u.file.size)
    const s = secondsLeft(u.file.size, u.sent, u.speed)
    return [size(u.sent) + ' / ' + size(u.file.size), u.speed ? size(u.speed) + '/s' : '', s === null ? '' : left(s)].filter(Boolean).join(' · ')
  }
  const done = $derived(uploads.items.filter((u) => u.state === 'done'))
  const failed = $derived(uploads.items.filter((u) => u.state === 'failed').length)
  const title = $derived(uploads.busy
    ? t('Uploading {done} of {n}', { done: done.length, n: uploads.items.length })
    : failed ? t('{n} not uploaded', { n: failed }) : t(done.length === 1 ? 'Uploaded {n} file' : 'Uploaded {n} files', { n: done.length }))
  // All there: after a moment only the line that says so stays, out of the way of the page.
  const settled = $derived(!uploads.busy && !failed && done.length > 0)
  $effect(() => {
    if (!settled) return
    const wait = setTimeout(() => (folded = true), 5000)
    return () => clearTimeout(wait)
  })
</script>

<svelte:window
  onbeforeunload={(e) => { if (uploads.busy) e.preventDefault() }}
  ononline={() => uploads.wake()}
  ondragstart={() => (ours = true)}
  ondragend={() => (ours = false)}
  onpointerdown={() => (ours = false)}
  ondragover={dragover}
  ondragleave={(e) => { if (!e.relatedTarget) over = false }}
  ondrop={drop} />

<input bind:this={input} type="file" multiple hidden onchange={picked} aria-label={t('Upload files')} />

{#if over}<div class="veil" aria-hidden="true"><p>{t('Drop files to upload here')}</p></div>{/if}

{#if uploads.items.length || note}
  <section class="up" aria-label={t('Uploads')}>
    <header>
      <strong role="status">{uploads.items.length ? title : t('Uploads')}</strong>
      <button class="iconbtn" aria-label={folded ? t('Show the list') : t('Hide the list')} aria-expanded={!folded} onclick={() => (folded = !folded)}><Icon name={folded ? 'up' : 'down'} /></button>
      {#if !uploads.busy}<button class="iconbtn" aria-label={t('Close')} onclick={() => { uploads.stop(); note = '' }}><Icon name="close" /></button>{/if}
    </header>
    {#if !folded}
      {#if note}<p class="hint">{note}</p>{/if}
      {#if phone && uploads.busy}<p class="hint">{t('Keep the app open while uploading.')}</p>{/if}
      <ul>
        {#each uploads.items as u (u.key)}
          <li class:bad={u.state === 'failed'}>
            <div class="row">
              <span class="name" title={u.file.name}>{u.file.name}</span>
              {#if u.state === 'failed'}<button class="btn" onclick={() => uploads.retry(u)}>{t('Try again')}</button>{/if}
              {#if u.state === 'done'}<span class="ok"><Icon name="check" /></span>
              {:else}<button class="iconbtn" aria-label={t('Cancel') + ': ' + u.file.name} title={t('Cancel')} onclick={() => uploads.cancel(u)}><Icon name="close" /></button>{/if}
            </div>
            {#if u.state !== 'done' && u.state !== 'failed'}<progress max={u.file.size || 1} value={u.sent} aria-label={u.file.name}></progress>{/if}
            <small>{status(u)}</small>
          </li>
        {/each}
      </ul>
    {/if}
    {#if !folded && !uploads.busy && done.length}
      <footer><button class="btn primary" onclick={() => { const d = done[done.length - 1].dir; uploads.clearDone(); onGo(d) }}>{t('Open folder')}</button></footer>
    {/if}
  </section>
{/if}

<style>
  .veil { position: fixed; inset: 0; z-index: 64; display: grid; place-items: center; background: color-mix(in srgb, var(--bg) 70%, transparent); border: 2px dashed var(--accent); pointer-events: none; }
  .veil p { margin: 0; padding: 12px 20px; border-radius: 999px; background: var(--accent); color: var(--accent-fg); font-weight: 600; }
  .up {
    position: fixed; z-index: 65; right: 16px; bottom: calc(var(--bar-h) + 14px); width: min(380px, calc(100vw - 24px)); max-height: min(420px, 50dvh);
    display: flex; flex-direction: column; border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--surface-3); box-shadow: var(--shadow-lg);
  }
  header { display: flex; align-items: center; gap: 4px; padding: 6px 6px 6px 16px; }
  header strong { flex: 1; font-weight: 600; }
  .up .iconbtn { width: 40px; height: 40px; }
  .hint { margin: 0; padding: 0 16px 8px; color: var(--muted); font-size: 13px; }
  ul { list-style: none; margin: 0; padding: 0 6px 8px 16px; overflow: auto; min-height: 0; }
  li { padding: 4px 0; border-top: 1px solid var(--border); }
  .row { display: flex; align-items: center; gap: 8px; }
  .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
  .ok { display: grid; place-items: center; width: 40px; height: 40px; color: var(--ok); }
  progress { display: block; width: calc(100% - 10px); height: 4px; margin: 0 0 4px; appearance: none; border: 0; border-radius: 4px; overflow: hidden; background: var(--selected); }
  progress::-webkit-progress-bar { background: var(--selected); }
  progress::-webkit-progress-value { background: var(--accent); }
  progress::-moz-progress-bar { background: var(--accent); }
  small { display: block; color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .bad small { color: var(--danger); }
  footer { display: flex; justify-content: flex-end; padding: 8px 12px 12px; }
  .btn { height: 40px; }
  @media (max-width: 767px) {
    .up { left: 8px; right: 8px; width: auto; bottom: calc(76px + env(safe-area-inset-bottom)); }
    :global(.app:has(> footer.bar:not(.idle))) .up { bottom: calc(168px + env(safe-area-inset-bottom)); }
  }
</style>
