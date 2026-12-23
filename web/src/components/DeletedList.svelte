<script lang="ts">
  import { t, msg, locale } from '../lib/i18n.svelte'
  import { ApiError } from '../lib/api'
  import { filesApi, type Deleted, type Purging } from '../lib/files'
  import { files, LOST } from '../lib/files.svelte'
  import { shown } from '../lib/shown'
  import { humanSize } from './Details.svelte'
  import Icon from './Icon.svelte'
  import KindIcon from './KindIcon.svelte'

  let items = $state.raw<Deleted[] | null>(null)
  let error = $state('')
  let picked = $state.raw<Set<string>>(new Set())
  let asked = $state.raw<Purging[] | null>(null) // asking before removing exactly these for good
  let left = $state('') // why some of them stay
  let counting = $state(false)
  let going = $state(false)

  async function load() {
    try {
      const l = (await filesApi.deleted()).items
      items = l
      error = ''
      picked = new Set([...picked].filter((p) => l.some((d) => d.path === p)))
      if (!going && asked?.some((a) => !l.some((d) => d.path === a.path && a.stamp.startsWith(d.stamp + '.')))) asked = null
    } catch (e) { error = (e as Error).message || t('The server could not be reached.') }
  }
  $effect(() => { void files.changes; void load() })

  const free = $derived((items ?? []).filter((d) => !d.offline && d.id))
  const chosen = $derived(free.filter((d) => picked.has(d.path)))
  const back = $derived(chosen.filter((d) => !d.partial))
  // Only what this app put there can go; the rest is somebody else's.
  const doomed = $derived(chosen.length ? chosen : free)
  const size = (l: Deleted[]) => l.reduce((s, d) => s + d.size, 0)
  const DAY = $derived(new Intl.DateTimeFormat(locale(), { year: 'numeric', month: '2-digit', day: '2-digit' }))

  function toggle(p: string) {
    const n = new Set(picked)
    if (!n.delete(p)) n.add(p)
    picked = n
    asked = null
  }
  async function restore() {
    const ids = back.map((d) => d.id!)
    await files.run('restore', () => filesApi.restore(ids))
  }
  // ask counts everything in them first: that is what goes, and nothing that comes later.
  async function ask() {
    counting = true
    try {
      const l = (await filesApi.purgePlan(doomed)).items
      const ok = l.filter((p) => !p.error), bad = l.filter((p) => p.error)
      left = bad.length ? `${bad.length === 1 ? t('“{name}” stays', { name: title(bad[0].path) }) : t('{n} stay', { n: bad.length })}: ${t(bad[0].error ?? '')}` : ''
      if (ok.length) asked = ok
      else files.say(msg('Nothing can be removed'), bad[0]?.error ?? '')
    } catch (e) { files.say(msg('Nothing was removed'), (e as Error).message) }
    counting = false
  }
  const askFiles = $derived((asked ?? []).reduce((s, p) => s + p.files, 0))
  const askBytes = $derived((asked ?? []).reduce((s, p) => s + p.bytes, 0))
  async function purge() {
    if (!asked || going) return
    const list = asked, n = list.length, bytes = askBytes
    going = true
    try {
      const r = await filesApi.purge(list)
      const bad = r.failed.length
      files.say(r.done.length ? t(r.done.length === 1 ? 'Removed {n} item for good' : 'Removed {n} items for good', { n: r.done.length }) : msg('Nothing was removed'),
        bad ? t('{bad} of {n} could not be removed. {error}', { bad, n, error: t(r.failed[0].error) }) : bytes ? t('{size} freed.', { size: humanSize(bytes) }) : '')
    } catch (e) { files.say(e instanceof ApiError ? msg('Nothing was removed') : msg('No answer from the server'), e instanceof ApiError ? e.message : LOST) }
    going = false
    files.working = null
    asked = null
    picked = new Set()
    void load()
  }
  // Where it was says what it is, too.
  const was = (d: Deleted) => (d.from === undefined ? undefined : `${d.from}/${d.name}`)
  const title = (path: string, words?: string) => {
    const d = items?.find((x) => x.path === path)
    return shown(path, words, d && was(d))
  }
  const about = (d: Deleted) => [
    d.partial ? t('Partly removed. What is left can only be removed too') : d.from !== undefined ? t('From {name}', { name: title(d.path, d.from) }) : t('Not put there by this app, so it is left alone'), d.at ? DAY.format(d.at) : '', d.dir && d.id ? t(d.files === 1 ? '{n} file' : '{n} files', { n: d.files }) : '',
    d.offline ? t('{drive} is not connected', { drive: d.drive }) : '',
  ].filter(Boolean).join(' · ')
</script>

<header>
  <h3>{t('Deleted files')}</h3>
  <p>{t('They stay in the Delete folder of their drive until you remove them for good.')}</p>
</header>
<div class="list" aria-busy={items === null}>
  {#if error}<p class="empty bad" role="alert">{error} <button class="btn" onclick={load}>{t('Try again')}</button></p>
  {:else if items === null}{#each [1, 2, 3, 4] as i (i)}<div class="ghost"></div>{/each}
  {:else if !items.length}<div class="empty"><Icon name="trash" size={28} /><b>{t('Nothing here')}</b><span>{t('Select files in a list and press Delete. They wait here in case you want them back.')}</span></div>
  {:else}
    <ul>
      {#each items as d (d.path)}
        <li class:off={d.offline || !d.id}>
          <label>
            <input class="tick" type="checkbox" checked={picked.has(d.path)} disabled={d.offline || !d.id} onchange={() => toggle(d.path)} />
            <span class="ic"><KindIcon kind={d.kind} size={18} /></span>
            <span class="w"><span class="t" title={title(d.path, d.name)}>{title(d.path, d.name)}</span><small title={title(d.path, d.path)}>{about(d)}</small></span>
            <span class="s">{d.size || d.id ? humanSize(d.size) : ''}</span>
          </label>
        </li>
      {/each}
    </ul>
  {/if}
</div>
{#if items?.length}
  <footer class:ask={asked}>
    {#if asked}
      <p role="alert"><b>{asked.length === 1 ? t('Remove “{name}” for good?', { name: title(asked[0].path) }) : t('Remove {n} items for good?', { n: asked.length.toLocaleString() })}</b> {t(askFiles === 1 ? '{n} file, {size}. This can\'t be undone.' : '{n} files, {size}. This can\'t be undone.', { n: askFiles.toLocaleString(), size: humanSize(askBytes) })}{#if left} {left}{/if}</p>
      <button class="btn" onclick={() => (asked = null)} disabled={going}>{t('Keep them')}</button>
      <button class="btn danger" onclick={purge} disabled={going || files.busy}>{going ? t('Removing…') : t('Remove for good')}</button>
    {:else}
      <span class="sum">{chosen.length ? t('{n} chosen · {size}', { n: chosen.length.toLocaleString(), size: humanSize(size(chosen)) }) : t(items.length === 1 ? '{n} item · {size}' : '{n} items · {size}', { n: items.length.toLocaleString(), size: humanSize(size(items)) })}</span>
      <button class="btn" disabled={!doomed.length || files.busy || counting} onclick={ask}>{counting ? t('Counting…') : chosen.length ? t('Remove for good…') : t('Empty Delete…')}</button>
      <button class="btn primary" disabled={!back.length || files.busy} onclick={restore}>{t('Put back')}</button>
    {/if}
  </footer>
{/if}

<style>
  header { padding: 22px 64px 14px 24px; }
  h3 { margin: 0; font: 600 20px/1.25 var(--font-display); }
  header p { margin: 4px 0 0; color: var(--muted); font-size: 13px; }
  .list { flex: 1; min-height: 0; overflow: auto; padding: 0 12px 12px; }
  ul { list-style: none; margin: 0; padding: 0; }
  label { display: flex; align-items: center; gap: 12px; min-height: 56px; padding: 6px 12px; border-radius: var(--radius-sm); cursor: pointer; }
  label:hover { background: var(--hover); }
  li:has(input:checked) label { background: var(--accent-soft); }
  .off label { opacity: 0.5; cursor: default; }
  .ic { flex: none; display: grid; place-items: center; width: 36px; height: 36px; border-radius: var(--radius-sm); background: var(--hover); }
  .w { flex: 1; min-width: 0; display: grid; gap: 2px; }
  .t, small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { color: var(--muted); font-size: 12px; }
  .s { flex: none; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .ghost { height: 44px; margin: 6px 12px; border-radius: var(--radius-sm); background: var(--hover); }
  .empty { height: 100%; min-height: 220px; margin: 0; display: grid; place-content: center; justify-items: center; gap: 8px; padding: 0 24px; text-align: center; color: var(--muted); font-size: 13px; }
  .empty b { color: var(--text); font-size: 15px; font-weight: 600; }
  .empty span { max-width: 42ch; }
  .bad { color: var(--danger); }
  footer { display: flex; align-items: center; gap: 10px; min-height: 69px; padding: 14px 24px; border-top: 1px solid var(--border); }
  .sum, footer p { flex: 1; margin: 0; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  footer b { color: var(--text); font-weight: 600; }
  .danger { color: var(--danger); }
  @media (max-width: 639px) {
    header { padding: 18px 18px 12px; }
    .list { padding: 0 6px 12px; }
    footer { flex-wrap: wrap; padding: 12px 18px calc(12px + env(safe-area-inset-bottom)); }
    .sum, footer p { flex: 1 0 100%; }
    footer .btn { flex: 1; justify-content: center; height: 44px; }
  }
</style>
