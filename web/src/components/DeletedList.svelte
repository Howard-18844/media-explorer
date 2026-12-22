<script lang="ts">
  import { ApiError } from '../lib/api'
  import { filesApi, type Deleted } from '../lib/files'
  import { files, LOST } from '../lib/files.svelte'
  import { humanSize } from './Details.svelte'
  import Icon from './Icon.svelte'
  import KindIcon from './KindIcon.svelte'

  let items = $state.raw<Deleted[] | null>(null)
  let error = $state('')
  let picked = $state.raw<Set<string>>(new Set())
  let asked = $state.raw<Deleted[] | null>(null) // asking before removing exactly these for good
  let going = $state(false)

  async function load() {
    try {
      const l = (await filesApi.deleted()).items
      items = l
      error = ''
      picked = new Set([...picked].filter((p) => l.some((d) => d.path === p)))
      if (!going && asked?.some((a) => !l.some((d) => d.path === a.path && d.stamp === a.stamp))) asked = null
    } catch (e) { error = (e as Error).message || 'The server could not be reached.' }
  }
  $effect(() => { void files.changes; void load() })

  const free = $derived((items ?? []).filter((d) => !d.offline))
  const chosen = $derived(free.filter((d) => picked.has(d.path)))
  const back = $derived(chosen.filter((d) => d.id))
  // "Empty Delete" is only what this app put there; what somebody else did is chosen by hand.
  const mine = $derived(free.filter((d) => d.id))
  const doomed = $derived(chosen.length ? chosen : mine)
  const size = (l: Deleted[]) => l.reduce((s, d) => s + d.size, 0)
  const DAY = new Intl.DateTimeFormat(undefined, { year: 'numeric', month: '2-digit', day: '2-digit' })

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
  async function purge() {
    if (!asked || going) return
    const list = asked, n = list.length, bytes = size(list)
    going = true
    try {
      const r = await filesApi.purge(list)
      const bad = r.failed.length
      files.say(r.done.length ? `Removed ${r.done.length === 1 ? '1 item' : r.done.length + ' items'} for good` : 'Nothing was removed',
        bad ? `${bad} of ${n} could not be removed. ${r.failed[0].error}` : bytes ? `${humanSize(bytes)} freed.` : '')
    } catch (e) { files.say(e instanceof ApiError ? 'Nothing was removed' : 'No answer from the server', e instanceof ApiError ? e.message : LOST) }
    going = false
    asked = null
    picked = new Set()
    void load()
  }
  const about = (d: Deleted) => [
    d.from !== undefined ? `From ${d.from}` : 'Put there outside this app', d.at ? DAY.format(d.at) : '', d.dir && d.id ? `${d.files} ${d.files === 1 ? 'file' : 'files'}` : '',
    d.offline ? `${d.drive} is not connected` : '',
  ].filter(Boolean).join(' · ')
</script>

<header>
  <h3>Deleted files</h3>
  <p>They stay in the Delete folder of their drive until you remove them for good.</p>
</header>
<div class="list" aria-busy={items === null}>
  {#if error}<p class="empty bad" role="alert">{error} <button class="btn" onclick={load}>Try again</button></p>
  {:else if items === null}{#each [1, 2, 3, 4] as i (i)}<div class="ghost"></div>{/each}
  {:else if !items.length}<div class="empty"><Icon name="trash" size={28} /><b>Nothing here</b><span>Select files in a list and press Delete. They wait here in case you want them back.</span></div>
  {:else}
    <ul>
      {#each items as d (d.path)}
        <li class:off={d.offline}>
          <label>
            <input class="tick" type="checkbox" checked={picked.has(d.path)} disabled={d.offline} onchange={() => toggle(d.path)} />
            <span class="ic"><KindIcon kind={d.kind} size={18} /></span>
            <span class="w"><span class="t" title={d.name}>{d.name}</span><small title={d.path}>{about(d)}</small></span>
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
      <p role="alert"><b>Remove {asked.length === 1 ? `“${asked[0].name}”` : `${asked.length.toLocaleString()} items`} for good?</b> This can't be undone.</p>
      <button class="btn" onclick={() => (asked = null)} disabled={going}>Keep them</button>
      <button class="btn danger" onclick={purge} disabled={going || files.busy}>{going ? 'Removing…' : 'Remove for good'}</button>
    {:else}
      <span class="sum">{chosen.length ? `${chosen.length.toLocaleString()} chosen · ${humanSize(size(chosen))}` : `${items.length.toLocaleString()} ${items.length === 1 ? 'item' : 'items'} · ${humanSize(size(items))}`}</span>
      <button class="btn" disabled={!doomed.length || files.busy} onclick={() => (asked = doomed)}>{chosen.length ? 'Remove for good…' : 'Empty Delete…'}</button>
      <button class="btn primary" disabled={!back.length || files.busy} onclick={restore}>Put back</button>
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
