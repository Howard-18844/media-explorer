<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount, untrack } from 'svelte'
  import { api, type Entry } from '../lib/api'
  import { canLoop, coverApi, refusal, sized, upload, type CoverChange, type CoverState } from '../lib/covers'
  import { debounce } from '../lib/debounce'
  import { native } from '../lib/native'
  import { near } from '../lib/near'
  import { sfw } from '../lib/sfw.svelte'
  import CoverFrame from './CoverFrame.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import Icon from './Icon.svelte'

  // Choosing the cover of a folder: from the folder, from DLsite, from anywhere on the drives, or
  // a file of this device. A pick is only marked; "Use as cover" makes it count, once it is said
  // whether the folders inside get it too.
  let { path, now, dropped, onTaken, onChanged, onDone, onDlsite, onBusy }: {
    path: string
    now: CoverState
    dropped: File | null // let go anywhere over the window
    onTaken: () => void
    onChanged: (s: CoverState) => void
    onDone: (s: CoverState) => void
    onDlsite: () => Promise<void>
    onBusy: (stop: (() => void) | null) => void // an upload runs; closing the window stops it
  } = $props()

  type From = 'here' | 'frame' | 'dlsite' | 'drives' | 'upload'
  type Pick = { key: string; change?: CoverChange; file?: File }
  // Android apps before 1.3.0 have no file chooser.
  const canUpload = $derived(now.canSave && (!native || !!native.picksFiles?.()))
  const videos = $derived(now.files.map((f) => f.entry).filter((e) => e.kind === 'video' && !e.offline && !e.broken))
  const hasFolderJpg = $derived(now.files.some((f) => f.entry.path.toLowerCase() === (path + '/folder.jpg').toLowerCase()))
  const sources = $derived<{ v: From; label: string }[]>([
    { v: 'here', label: t('This folder') },
    ...(now.canSave && videos.length ? [{ v: 'frame' as const, label: t('From the video') }] : []),
    ...(now.dlsite ? [{ v: 'dlsite' as const, label: 'DLsite' }] : []),
    { v: 'drives', label: t('All drives') },
    ...(canUpload ? [{ v: 'upload' as const, label: t('Upload') }] : []),
  ])
  let from = $state<From>('here')
  let pick = $state<Pick | null>(null)
  let below = $state(false)
  let save = $state(false)
  let busy = $state(false)
  let part = $state(0) // of an upload
  let err = $state('')
  let seen = $state<Record<string, boolean>>({}) // pictures load once they are near, and stay
  onMount(() => {
    below = !!now.below
    if (!now.files.length && now.dlsite) go('dlsite')
    // Nothing but videos, and no cover of its own: one is taken from them.
    else if (now.canSave && videos.length && videos.length === now.files.length && (now.source === '' || now.source === 'folder')) go('frame')
  })

  const inside = (p: string) => p.slice(path.length + 1)
  const about = $derived(
    now.missing ? t('The chosen file is not there now, so the normal cover shows')
    : now.source === 'chosen' ? t('Chosen for this folder')
    : now.source === 'above' ? t('Chosen for a folder above')
    : now.source === 'dlsite' ? t('From DLsite, kept in the app')
    : now.source === 'folder' ? t('The normal cover')
    : t('No cover yet'))
  const chosen = $derived(now.source === 'chosen' || !!now.missing)

  function go(to: From) {
    from = to
    pick = null
    err = ''
    if (to === 'dlsite' && !now.pictures?.length) void ask()
    if (to === 'drives' && !list) void browse('')
  }

  // ---- DLsite ----
  let asking = $state(false)
  async function ask() {
    asking = true
    err = ''
    try { await onDlsite() } catch (e) { err = (e as Error).message }
    asking = false
  }

  // ---- anywhere on the drives ----
  let at = $state('') // '' = the list of media folders
  let list = $state.raw<Entry[] | null>(null)
  let words = $state('')
  let loading = $state(false)
  let seq = 0
  let stop: AbortController | undefined
  const usable = (e: Entry) => e.kind === 'dir' || e.kind === 'image' || e.kind === 'video'
  async function show(load: (signal: AbortSignal) => Promise<Entry[]>) {
    const mine = ++seq
    stop?.abort()
    stop = new AbortController()
    loading = true
    err = ''
    try {
      const l = (await load(stop.signal)).filter(usable)
      if (mine === seq) list = l
    } catch (e) {
      if (mine === seq) { err = (e as Error).message === 'offline' ? t('That drive is offline.') : (e as Error).message; list ??= [] }
    }
    if (mine === seq) loading = false
  }
  function browse(to: string) {
    at = to
    words = ''
    pick = null
    return show(async () => to ? (await api.ls(to)).entries
      : (await api.roots()).map((r, i) => ({ id: -1 - i, name: r.name, path: r.name, kind: 'dir', size: 0, mtime: 0 }) as Entry))
  }
  const search = debounce(() => {
    const q = words.trim()
    if (q) void show(async (signal) => (await api.search({ q, kinds: ['image', 'video'], limit: 120 }, signal)).entries)
    else void browse(at)
  }, 250)
  const dirs = $derived((list ?? []).filter((e) => e.kind === 'dir'))
  const files = $derived((list ?? []).filter((e) => e.kind !== 'dir'))
  const crumbs = $derived(at ? at.split('/').map((name, i, all) => ({ name, path: all.slice(0, i + 1).join('/') })) : [])

  // ---- from this device ----
  let input: HTMLInputElement | undefined = $state()
  let over = $state(false)
  let local = $state<{ url: string; clip: boolean; name: string } | null>(null)
  function take(f: File | null | undefined) {
    if (!f) return
    from = 'upload'
    drop()
    err = refusal(f)
    if (err) return
    local = { url: URL.createObjectURL(f), clip: canLoop(f.name), name: f.name }
    pick = { key: 'file', file: f }
  }
  function drop() {
    if (local) URL.revokeObjectURL(local.url)
    local = null
    pick = null
  }
  $effect(() => { if (dropped && canUpload) untrack(() => { take(dropped); onTaken() }) })
  let running: AbortController | undefined
  $effect(() => () => { stop?.abort(); running?.abort(); search.cancel(); if (local) URL.revokeObjectURL(local.url) })

  async function apply(change: CoverChange, done: (s: CoverState) => void) {
    busy = true
    err = ''
    try { done(await coverApi.set(path, change)) } catch (e) { err = (e as Error).message === 'offline' ? t('That drive is offline.') : (e as Error).message }
    busy = false
  }
  async function use() {
    const p = pick
    if (!p || busy) return
    if (p.change) return apply({ ...p.change, below, ...(from === 'dlsite' ? { save } : {}) }, onDone)
    if (!p.file) return
    busy = true
    err = ''
    part = 0
    running = new AbortController()
    onBusy(() => running?.abort())
    try {
      const s = await upload(path, p.file, below, (n) => (part = n), running.signal)
      onBusy(null)
      onDone(s)
    } catch (e) {
      onBusy(null)
      if ((e as Error).name !== 'AbortError') err = (e as Error).message
    }
    busy = false
  }
  // With nothing picked the box speaks of the cover that is chosen already.
  function toggleBelow(v: boolean) {
    below = v
    if (!pick && chosen) void apply({ below: v }, onChanged)
  }
</script>

{#snippet option(key: string, change: CoverChange, url: string, name: string, kind: Entry['kind'], hint: string, no = '')}
  <li>
    <button class="opt" aria-pressed={pick?.key === key} disabled={!!no || busy} title={no ? `${name}: ${no}` : name} onclick={() => (pick = pick?.key === key ? null : { key, change })} ondblclick={() => { pick = { key, change }; void use() }}>
      <span class="pic" use:near={() => (seen = { ...seen, [key]: true })}>
        {#if url && seen[key]}<ThumbImg {url} {kind} iconSize={32} />{:else}<KindIcon {kind} size={32} />{/if}
        {#if kind === 'video'}<span class="clip"><Icon name="play" size={11} fill />{no ? t('Can’t loop') : t('Loops')}</span>{/if}
        {#if pick?.key === key}<span class="tick"><Icon name="check" size={14} /></span>{/if}
      </span>
      {#if name}<span class="n">{name}</span>{/if}
      {#if hint}<span class="h">{hint}</span>{/if}
    </button>
  </li>
{/snippet}

<div class="scroll">
  <div class="now">
    <span class="nowpic">{#if now.cover}{#key now.cover}<ThumbImg url={sized(now.cover, 256)} kind="dir" iconSize={32} />{/key}{:else}<KindIcon kind="dir" size={32} />{/if}</span>
    <div class="nowtxt">
      <p>{about}{now.clip ? '. It loops while its audio plays' : ''}.</p>
      {#if now.file && chosen && !sfw.hides(now.file)}<p class="file" title={now.file}>{now.file.startsWith(path + '/') ? inside(now.file) : now.file}</p>{/if}
    </div>
    {#if chosen}<button class="btn" disabled={busy} onclick={() => apply({ source: '' }, onChanged)}>{t('Use the normal cover')}</button>{/if}
  </div>

  <div class="seg" role="group" aria-label={t('Choose from')}>
    {#each sources as s (s.v)}<button aria-pressed={from === s.v} disabled={busy} onclick={() => { if (from !== s.v) go(s.v) }}>{s.label}</button>{/each}
  </div>
  {#if err}<p class="err" role="alert">{err}</p>{/if}

  {#if from === 'here'}
    {#if now.files.length}
      <ul class="grid">
        {#each now.files as f (f.entry.path)}
          {@render option(f.entry.path, { source: 'file', file: f.entry.path }, f.entry.thumb ? sized(f.entry.thumb, 256) : '', sfw.name(f.entry.path, f.entry.name), f.entry.kind, '', f.entry.kind === 'video' && !f.loops ? t('browsers can’t loop this format') : '')}
        {/each}
      </ul>
    {:else}
      <p class="none">{canUpload ? t('No pictures or videos in this folder. Look on all drives, or upload one.') : t('No pictures or videos in this folder. Look on all drives.')}</p>
    {/if}
  {:else if from === 'frame'}
    <CoverFrame {videos} {busy} onPick={(p) => (pick = p && { key: 'frame', change: { source: 'frame', ...p } })} />
  {:else if from === 'dlsite'}
    {#if asking}
      <p class="none" role="status">{t('Asking DLsite. This can take a few seconds.')}</p>
    {:else if now.pictures?.length}
      <ul class="grid">
        {#each now.pictures as p, i (p.picture)}
          {@render option(p.picture, { source: 'dlsite', picture: p.picture }, p.url, i ? t('Picture {n}', { n: i + 1 }) : t('Cover'), 'image', '')}
        {/each}
      </ul>
    {:else if now.pictures}
      <p class="none">{t('DLsite has no pictures of this work any more.')}</p>
    {:else}
      <p class="none"><button class="btn" onclick={ask}>{t('Try again')}</button></p>
    {/if}
  {:else if from === 'drives'}
    <input class="field find" type="search" placeholder={t('Search pictures and videos by name')} aria-label={t('Search pictures and videos by name')} bind:value={words} oninput={() => search()} spellcheck="false" autocomplete="off" />
    {#if !words.trim()}
      <nav class="crumbs" aria-label={t('Folder')}>
        <button onclick={() => browse('')} disabled={!at}>{t('All drives')}</button>
        {#each crumbs as c (c.path)}<Icon name="chevron" size={12} /><button onclick={() => browse(c.path)} disabled={c.path === at}>{sfw.name(c.path, c.name)}</button>{/each}
      </nav>
    {/if}
    <div class:dim={loading} aria-busy={loading}>
      {#if dirs.length}
        <ul class="dirs">
          {#each dirs as d (d.path)}
            <li><button disabled={d.offline} onclick={() => browse(d.path)}><KindIcon kind="dir" size={20} /><span>{sfw.name(d.path, d.name)}</span>{#if d.offline}<small>{t('Offline')}</small>{/if}<Icon name="chevron" size={12} /></button></li>
          {/each}
        </ul>
      {/if}
      {#if files.length}
        <ul class="grid">
          {#each files as f (f.path)}
            {@render option(f.path, { source: 'file', file: f.path }, f.thumb ? sized(f.thumb, 256) : '', sfw.name(f.path, f.name), f.kind, words.trim() ? sfw.beside(f.path, f.path.slice(0, -f.name.length - 1)) : '', f.offline ? t('its drive is offline') : f.kind === 'video' && !canLoop(f.name) ? t('browsers can’t loop this format') : '')}
          {/each}
        </ul>
      {:else if list && !dirs.length && !loading && !err}
        <p class="none">{words.trim() ? t('Nothing matches.') : t('No pictures or videos here.')}</p>
      {/if}
    </div>
  {:else}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div class="zone" class:over ondragover={(e) => { e.preventDefault(); over = true }} ondragleave={() => (over = false)} ondrop={() => (over = false)}>
      {#if local}
        <div class="mine">
          <!-- svelte-ignore a11y_media_has_caption -->
          {#if local.clip}<video src={local.url} muted loop autoplay playsinline></video>{:else}<img src={local.url} alt="" />{/if}
        </div>
        <p class="n">{local.name}</p>
        <button class="btn" disabled={busy} onclick={() => input?.click()}>{t('Choose another')}</button>
      {:else}
        <Icon name="upload" size={28} />
        <p>{t('Drop a picture or video here')}</p>
        <button class="btn" onclick={() => input?.click()}>{t('Choose a file')}</button>
        <p class="hint">{t('JPG, PNG, WebP or GIF up to 32 MB, MP4 or WebM up to 512 MB. It is saved in the folder, and never replaces a file.')}</p>
      {/if}
    </div>
    <input class="hid" type="file" accept="image/jpeg,image/png,image/webp,image/gif,video/mp4,video/webm,video/quicktime" tabindex="-1" aria-hidden="true" bind:this={input}
      onchange={(e) => { take(e.currentTarget.files?.[0]); e.currentTarget.value = '' }} />
  {/if}
</div>

<div class="foot">
  {#if busy && pick?.file}<div class="bar" role="progressbar" aria-label={t('Upload')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round(part * 100)}><span style:transform="scaleX({part})"></span></div>{/if}
  <div class="opts">
    {#if now.folders && (pick || chosen)}
      <label><input type="checkbox" checked={below} disabled={busy} onchange={(e) => toggleBelow(e.currentTarget.checked)} />{now.folders === 1 ? t('Also for the folder inside') : t('Also for the {n} folders inside', { n: now.folders })}</label>
    {/if}
    {#if from === 'dlsite' && now.canSave && now.pictures?.length}
      <label><input type="checkbox" bind:checked={save} disabled={busy} />{t('Save as folder.jpg in the folder')}</label>
    {/if}
    {#if from === 'frame'}<span class="saved">{hasFolderJpg ? t('Saved as a new file beside folder.jpg, which is not replaced') : t('Saved as folder.jpg in the folder')}</span>{/if}
  </div>
  <button class="btn primary" disabled={!pick || busy} onclick={use}>{busy ? (pick?.file ? t('Uploading {n}%', { n: Math.round(part * 100) }) : t('Saving…')) : t('Use as cover')}</button>
</div>

<style>
  .scroll { flex: 1; min-height: 0; overflow: auto; padding: 0 22px 18px; }
  p { margin: 0; }
  .now { display: flex; align-items: center; gap: 14px; margin-bottom: 18px; }
  .nowpic { flex: none; width: 64px; height: 64px; display: grid; place-items: center; overflow: hidden; border-radius: var(--radius); background: var(--surface-3); color: var(--muted); }
  .nowtxt { flex: 1; min-width: 0; display: grid; gap: 3px; }
  .file { color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .now .btn { flex: none; }
  .seg { display: inline-flex; max-width: 100%; padding: 3px; gap: 2px; margin-bottom: 16px; border-radius: 999px; background: var(--surface-3); }
  .seg button { height: 30px; padding: 0 14px; border-radius: 999px; background: transparent; border: 0; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  .seg button:hover:not(:disabled) { background: var(--hover); }
  .seg button[aria-pressed='true'] { background: var(--bg); color: var(--text); box-shadow: var(--shadow-sm); }
  .err { margin-bottom: 12px; color: var(--danger); font-size: 13px; }
  ul { list-style: none; margin: 0; padding: 0; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(132px, 1fr)); gap: 14px 12px; }
  .opt { width: 100%; display: grid; gap: 5px; padding: 0; border: 0; background: none; text-align: left; border-radius: var(--radius); }
  .opt:disabled { opacity: 0.5; }
  .pic { position: relative; display: grid; place-items: center; aspect-ratio: 4 / 3; overflow: hidden; border-radius: var(--radius); background: var(--surface-3); color: var(--muted); }
  .pic::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); transition: box-shadow 0.15s var(--ease); }
  .opt:hover:not(:disabled) .pic::after { box-shadow: inset 0 0 0 1px var(--faint); }
  .opt[aria-pressed='true']:not(:disabled) .pic::after, .opt[aria-pressed='true']:disabled .pic::after { box-shadow: inset 0 0 0 2.5px var(--accent); }
  .tick { position: absolute; top: 7px; right: 7px; width: 22px; height: 22px; display: grid; place-items: center; border-radius: 50%; background: var(--accent); color: var(--accent-fg); }
  .clip { position: absolute; left: 6px; bottom: 6px; display: inline-flex; align-items: center; gap: 4px; padding: 0 7px; border-radius: 6px; background: rgba(0, 0, 0, 0.66); color: #fff; font-size: 11px; line-height: 20px; font-weight: 500; }
  .n { padding: 0 2px; font-size: 12.5px; line-height: 1.35; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .h { padding: 0 2px; margin-top: -3px; color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; direction: rtl; }
  .none { padding: 36px 12px; text-align: center; color: var(--muted); }
  .find { width: 100%; height: 38px; margin-bottom: 10px; }
  .crumbs { display: flex; flex-wrap: wrap; align-items: center; gap: 2px; margin: 0 0 8px -8px; color: var(--faint); }
  .crumbs button { min-height: 30px; max-width: 100%; padding: 0 8px; border: 0; border-radius: var(--radius-sm); background: none; color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .crumbs button:disabled { opacity: 1; color: var(--text); font-weight: 500; }
  .crumbs button:hover:not(:disabled) { background: var(--hover); }
  .dirs { margin: 0 -8px 14px; }
  .dirs button { width: 100%; min-height: 40px; display: flex; align-items: center; gap: 10px; padding: 0 10px; border: 0; border-radius: var(--radius-sm); background: none; text-align: left; }
  .dirs button:hover:not(:disabled) { background: var(--hover); }
  .dirs span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .dirs small { color: var(--muted); }
  .dirs :global(svg) { color: var(--muted); }
  .dim { opacity: 0.6; transition: opacity 0.2s 0.3s var(--ease); }
  .zone { display: grid; justify-items: center; align-content: center; gap: 12px; min-height: 260px; padding: 22px; border: 1.5px dashed var(--border-strong); border-radius: var(--radius); text-align: center; color: var(--text); transition: border-color 0.15s, background-color 0.15s; }
  .zone.over { border-color: var(--accent); background: var(--accent-soft); }
  .zone > :global(.ic) { color: var(--muted); }
  .zone .hint { max-width: 44ch; color: var(--muted); font-size: 13px; line-height: 1.5; }
  .zone .n { max-width: 100%; }
  .mine { max-width: 100%; height: 170px; }
  .mine img, .mine video { display: block; max-width: 100%; height: 100%; object-fit: contain; border-radius: var(--radius-sm); }
  .hid { display: none; }
  .foot { position: relative; flex: none; display: flex; align-items: center; justify-content: space-between; gap: 14px; padding: 14px 22px calc(14px + env(safe-area-inset-bottom)); border-top: 1px solid var(--border); }
  .foot .btn { flex: none; font-variant-numeric: tabular-nums; }
  .opts { display: flex; flex-wrap: wrap; gap: 4px 20px; min-width: 0; font-size: 13px; }
  .saved { align-self: center; color: var(--muted); }
  .opts label { display: flex; align-items: center; gap: 8px; min-height: 28px; cursor: pointer; }
  .opts input { width: 16px; height: 16px; margin: 0; flex: none; }
  .bar { position: absolute; left: 0; right: 0; top: -1px; height: 2px; overflow: hidden; }
  .bar span { display: block; height: 100%; background: var(--accent); transform-origin: 0 0; transition: transform 0.2s linear; }
  @media (max-width: 767px) {
    .scroll { padding: 0 16px 16px; }
    .now { flex-wrap: wrap; }
    .now .btn { margin-left: 78px; margin-top: -6px; }
    .seg { display: flex; }
    .seg button { flex: 1; padding: 0 6px; }
    .grid { grid-template-columns: repeat(auto-fill, minmax(104px, 1fr)); gap: 12px 10px; }
    .foot { flex-direction: column; align-items: stretch; gap: 8px; padding: 12px 16px calc(12px + env(safe-area-inset-bottom)); }
    .opts:empty { display: none; }
    .foot .btn { justify-content: center; }
  }
  @media (pointer: coarse) { .seg button { height: 38px; } .opts label { min-height: 40px; } .foot .btn, .now .btn, .zone .btn { height: 42px; } .crumbs button { min-height: 40px; } .dirs button { min-height: 46px; } }
</style>
