<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { msg, t, locale } from '../lib/i18n.svelte'
  import { onMount, untrack } from 'svelte'
  import { canChoose, chosenSize, pick, type Keep } from '../lib/dupes'
  import { dirOf, filesApi, onDrive, nameOf, type DupeGroup, type DupeStatus, type Smaller } from '../lib/files'
  import { files } from '../lib/files.svelte'
  import { shown } from '../lib/shown'
  import { tr } from '../lib/translate.svelte'
  import { humanSize } from './Details.svelte'
  import Icon from './Icon.svelte'
  import Sheet from './Sheet.svelte'
  import RowThumb from './RowThumb.svelte'

  const MB = 1 << 20
  const SIZES = [{ v: 0, label: msg('All files') }, { v: MB, label: msg('Over 1 MB') }, { v: 100 * MB, label: msg('Over 100 MB') }]
  let works = $state(false) // the same work twice, instead of the same file
  let st = $state.raw<DupeStatus | null>(null)
  let groups = $state.raw<DupeGroup[] | null>(null)
  let total = $state(0)
  let wasted = $state(0)
  let error = $state('')
  let chosen = $state.raw<Set<string>>(new Set())
  let minSize = $state(MB)
  let now = $state(false)
  let loading = $state(false)

  let seq = 0
  async function load(more = false) {
    const n = ++seq
    loading = true
    try {
      const r = await filesApi.dupeGroups(works, more ? (groups?.length ?? 0) : 0)
      if (n !== seq) return
      groups = more ? [...(groups ?? []), ...r.groups.filter((g) => !groups?.some((h) => h.key === g.key))] : r.groups
      total = r.total
      wasted = r.wasted
      error = ''
      const all = new Set(groups.flatMap((g) => g.copies.map((c) => c.path)))
      chosen = new Set([...chosen].filter((p) => all.has(p)))
    } catch (e) { if (n === seq) error = (e as Error).message || t('The server could not be reached.') }
    if (n === seq) loading = false
  }
  $effect(() => { void files.changes; void works; untrack(() => void load()) })
  function show(w: boolean) {
    if (w === works) return
    works = w
    groups = null
    chosen = new Set()
  }

  let timer: ReturnType<typeof setTimeout> | undefined
  let alive = true
  let found = 0 // files finished when the groups were last read
  async function watch() {
    clearTimeout(timer)
    try {
      const was = st?.state
      const s = await filesApi.dupes()
      if (!alive) return
      st = s
      if (!was) { if (s.state) { minSize = SIZES.some((x) => x.v === s.minSize) ? s.minSize : s.minSize <= 1 ? 0 : MB; now = s.now } }
      const ended = was === 'running' && s.state !== 'running'
      if (!works && (ended || (s.stage === 'full' && s.filesDone >= found + 25))) { found = ended ? 0 : s.filesDone; void load() }
    } catch { /* tried again below */ }
    if (alive && st?.state === 'running') timer = setTimeout(watch, 1500)
  }
  onMount(() => { void watch(); return () => { alive = false; clearTimeout(timer) } })
  async function start() {
    try { found = 0; st = await filesApi.dupesStart(minSize, now); void watch() } catch (e) { files.say(msg('The search did not start'), (e as Error).message) }
  }
  async function stop() { try { st = await filesApi.dupesStop() } catch { void watch() } }

  const running = $derived(st?.state === 'running')
  const pct = $derived.by(() => {
    if (!st || !running) return 0
    if (st.stage === 'full') return st.bytesAll ? st.bytesDone / st.bytesAll : 1
    return st.filesAll ? st.filesDone / st.filesAll : 0
  })
  const DAY = $derived(new Intl.DateTimeFormat(locale(), { year: 'numeric', month: '2-digit', day: '2-digit' }))
  const progress = $derived.by(() => {
    if (!st) return ''
    if (running) {
      if (st.waiting) return t('Waiting until nobody uses the app')
      if (st.stage === 'full') return t('Comparing whole files: {done} of {total}', { done: humanSize(st.bytesDone), total: humanSize(st.bytesAll) })
      return st.filesAll ? t('Looking for likely ones: {done} of {total} files', { done: st.filesDone.toLocaleString(), total: st.filesAll.toLocaleString() }) : t('Starting')
    }
    const left = st.skipped ? ' ' + t(st.skipped === 1 ? '{n} file was left out: drive not connected, or not readable.' : '{n} files were left out: drive not connected, or not readable.', { n: st.skipped.toLocaleString() }) : ''
    if (st.state === 'done') return t('Last searched {date}.', { date: DAY.format(st.endedAt) }) + left
    if (st.state === 'stopped') return t('Stopped. Searching again goes on where it was.')
    if (st.state === 'failed') return t('The search failed. Try again.')
    return t('Files that are the same byte for byte, on any drive. A first search of big drives can take hours.')
  })

  function toggle(p: string) {
    const n = new Set(chosen)
    if (!n.delete(p)) n.add(p)
    chosen = n
  }
  const bytes = $derived(chosenSize(groups ?? [], chosen))
  // Works that hold more than the copy that stays: asked about, with both sides shown.
  let ask = $state.raw<Smaller[]>([])
  async function remove() {
    const list = [...chosen], w = works
    const r = await files.run('delete', () => filesApi.dupesDelete(list, w), w ? [] : list.map((from) => ({ from })))
    chosen = new Set()
    ask = r?.ask ?? []
  }
  function accept(close: () => void) {
    const l = ask
    close()
    void files.run('delete', () => filesApi.dupesDelete(l.map((a) => a.path), true, l))
  }
  const holds = (n: number, b: number) => `${n.toLocaleString()} ${n === 1 ? t('track or video') : t('tracks and videos')} · ${humanSize(b)}`
  // SFW mode: one adult copy says what all of them are.
  const of = (g: DupeGroup, words: string) => shown(g.copies[0].path, words, ...g.copies.slice(1).map((c) => c.path))
  const headOf = (g: DupeGroup) => of(g, works ? tr(g.title || g.key) : nameOf(g.copies[0].path))
  const sizeOf = (g: DupeGroup) =>
    works ? `${of(g, g.key)} · ${t('{n} places', { n: g.copies.length })}` : t('{n} copies · {size} each', { n: g.copies.length, size: humanSize(g.copies[0].total) })
</script>

{#if ask.length}
  <Sheet title={ask.length === 1 ? t('The other copy holds less') : t('The other copies hold less')} hint={t('They may be different editions, or one may not be complete.')} onClose={() => (ask = [])}>
    <ul class="ask">
      {#each ask as a (a.path)}
        <li><b title={shown(a.path, a.path, a.keep)}>{shown(a.path, a.name, a.keep)}</b>
          <span><i>{t('Goes to Delete')}</i><span>{holds(a.files, a.bytes)}</span></span>
          <span><i>{t('Stays')}</i><span>{holds(a.keepFiles, a.keepBytes)}</span></span>
          <small title={shown(a.keep, a.keep, a.path)}>{shown(a.keep, a.keep, a.path)}</small></li>
      {/each}
    </ul>
    {#snippet foot(close)}
      <button class="btn" data-first onclick={close}>{ask.length === 1 ? t('Keep it') : t('Keep them')}</button>
      <button class="btn primary" onclick={() => accept(close)}>{t('Move to Delete anyway')}</button>
    {/snippet}
  </Sheet>
{/if}
<header>
  <h3>{t('Duplicates')}</h3>
  <div class="seg" role="group" aria-label={t('What to compare')}>
    <button aria-pressed={!works} onclick={() => show(false)}>{t('Same file')}</button>
    <button aria-pressed={works} onclick={() => show(true)}>{t('Same work')}</button>
  </div>
</header>

<div class="run">
  {#if works}
    <p>{t('Works found under more than one folder, by their code. The files may differ, an MP3 and a WAV edition for example.')}</p>
  {:else}
    <p aria-live="polite">{progress}</p>
    {#if running}
      <button class="btn" onclick={stop}>{t('Stop')}</button>
      <div class="bar" role="progressbar" aria-label={t('Search')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round(pct * 100)}><span style="transform:scaleX({pct})"></span></div>
    {:else if st}
      <select class="field" aria-label={t('Size of the files')} bind:value={minSize}>{#each SIZES as s (s.v)}<option value={s.v}>{t(s.label)}</option>{/each}</select>
      <select class="field" aria-label={t('When to search')} bind:value={now}><option value={false}>{t('While nobody uses the app')}</option><option value={true}>{t('Right away')}</option></select>
      <button class="btn" class:primary={!total} onclick={start}>{st.state ? t('Search again') : t('Search')}</button>
    {/if}
  {/if}
</div>

<div class="list" aria-busy={groups === null}>
  {#if error}<p class="empty bad" role="alert">{error} <button class="btn" onclick={() => load()}>{t('Try again')}</button></p>
  {:else if groups === null}{#each [1, 2, 3] as i (i)}<div class="ghost"></div>{/each}
  {:else if !groups.length}
    <div class="empty"><Icon name="copies" size={28} /><b>{works ? t('No work is there twice') : running ? t('None found so far') : st?.state === 'done' ? t('No duplicates') : t('Not searched yet')}</b>
      <span>{works ? t('Only works whose code is known are compared.') : running ? t('They appear here as they are found.') : st?.state === 'done' ? t('Every file of this size is there once.') : t('Start a search to see which files are there more than once.')}</span></div>
  {:else}
    <div class="tools">
      <span>{total.toLocaleString()} {works ? (total === 1 ? t('work') : t('works')) : total === 1 ? t('group') : t('groups')} · {humanSize(wasted)} {works ? t('in further copies') : t('used by further copies')}</span>
      {#if !works}
        <select class="field" aria-label={t('Choose for me')} value="" onchange={(e) => { const v = e.currentTarget.value as Keep | 'none'; chosen = v === 'none' ? new Set() : pick(groups!, v as Keep); e.currentTarget.value = '' }}>
          <option value="" disabled hidden>{t('Choose for me')}</option><option value="oldest">{t('All but the oldest')}</option><option value="newest">{t('All but the newest')}</option><option value="none">{t('None')}</option>
        </select>
      {/if}
    </div>
    {#each groups as g (g.key)}
      <section aria-label={headOf(g)}>
        <div class="gh">
          <RowThumb entry={g.copies[0]} />
          <span class="w"><span class="t" lang={jaLang(headOf(g))} title={headOf(g)}>{headOf(g)}</span><small>{sizeOf(g)}</small></span>
          <span class="s">{humanSize(g.wasted)}</span>
        </div>
        <ul>
          {#each g.copies as c (c.path)}
            {@const on = chosen.has(c.path)}
            {@const can = on || canChoose(g, chosen, c.path)}
            <li class:on class:off={c.offline}>
              <label title={c.offline ? t('Its drive is not connected') : can ? of(g, c.path) : t('One copy always stays')}>
                <input class="tick" type="checkbox" checked={on} disabled={!can} onchange={() => toggle(c.path)} aria-label={t('Delete {name}, on {drive}', { name: of(g, c.path), drive: c.drive })} />
                <span class="d"><Icon name="drive" size={14} />{c.drive}</span>
                <span class="p"><bdi>{of(g, works ? onDrive(c) : dirOf(onDrive(c)) ? dirOf(onDrive(c)) + '/' : t('Top of the drive'))}</bdi>{#if !works && of(g, nameOf(c.path)) !== headOf(g)}<b>{of(g, nameOf(c.path))}</b>{/if}</span>
                <span class="x">{c.offline ? t('Offline') : on ? t('To Delete') : works ? `${c.files} ${c.files === 1 ? t('file') : t('files')} · ${humanSize(c.total)}` : DAY.format(c.mtime)}</span>
              </label>
            </li>
          {/each}
        </ul>
      </section>
    {/each}
    {#if groups.length < total}<button class="btn moreg" disabled={loading} onclick={() => load(true)}>{t('Show more')}</button>{/if}
  {/if}
</div>

{#if chosen.size}
  <footer>
    <span class="sum">{t('{n} chosen · {size}. One copy of each stays.', { n: chosen.size.toLocaleString(), size: humanSize(bytes) })}</span>
    <button class="btn" onclick={() => (chosen = new Set())}>{t('Clear')}</button>
    <button class="btn primary" disabled={files.busy} onclick={remove}>{t('Move to Delete')}</button>
  </footer>
{/if}

<style>
  .ask { list-style: none; margin: 0; padding: 0; display: grid; gap: 18px; }
  .ask li { display: grid; gap: 4px; min-width: 0; min-height: 0; padding: 0; }
  .ask b, .ask small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; }
  .ask li > span { display: flex; justify-content: space-between; gap: 16px; font-size: 13px; font-variant-numeric: tabular-nums; }
  .ask i { font-style: normal; color: var(--muted); }
  .ask small { font-weight: 400; }
  header { display: flex; align-items: center; gap: 16px; padding: 16px 64px 12px 24px; min-height: 60px; }
  h3 { margin: 0; font: 600 20px/1.25 var(--font-display); }
  .seg { display: inline-flex; flex: none; padding: 3px; gap: 2px; border-radius: 999px; background: var(--surface-3); }
  .seg button { height: 28px; padding: 0 14px; border-radius: 999px; background: transparent; border: 0; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  .seg button:hover { background: var(--hover); }
  .seg button[aria-pressed='true'] { background: var(--bg); color: var(--text); box-shadow: var(--shadow-sm); }
  .run { position: relative; display: flex; align-items: center; gap: 8px; min-height: 58px; padding: 6px 24px 16px; border-bottom: 1px solid var(--border); }
  .run p { flex: 1; min-width: 0; margin: 0 8px 0 0; color: var(--muted); font-size: 13px; line-height: 1.45; font-variant-numeric: tabular-nums; text-wrap: pretty; }
  .run select, .tools select { flex: none; font-size: 13px; }
  .bar { position: absolute; left: 0; right: 0; bottom: -1px; height: 2px; overflow: hidden; }
  .bar span { display: block; height: 100%; background: var(--accent); transform-origin: 0 0; transition: transform 0.3s var(--ease); }
  .list { flex: 1; min-height: 0; overflow: auto; padding: 0 24px 20px; }
  .tools { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 58px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  section { padding: 14px 0 12px; border-top: 1px solid var(--border); }
  .gh { display: flex; align-items: center; gap: 12px; }
  .w { flex: 1; min-width: 0; display: grid; gap: 1px; }
  .t { font-weight: 600; }
  .t, small, .p { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .s { flex: none; font-weight: 600; font-variant-numeric: tabular-nums; }
  ul { list-style: none; margin: 8px 0 0; padding: 0; }
  label { display: grid; grid-template-columns: 18px 110px minmax(0, 1fr) auto; align-items: center; gap: 12px; min-height: 40px; padding: 0 10px 0 15px; border-radius: var(--radius-sm); font-size: 13px; cursor: pointer; }
  label:hover { background: var(--hover); }
  label:has(input:disabled) { cursor: default; }
  .d { display: flex; align-items: center; gap: 7px; min-width: 0; color: var(--muted); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .p b { margin-left: 2px; font-weight: 500; }
  .x { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .on .p { color: var(--muted); }
  .on .x { color: var(--accent-strong); font-weight: 500; }
  .off { opacity: 0.5; }
  .moreg { margin: 8px auto 0; display: flex; }
  .ghost { height: 104px; margin: 14px 0; border-radius: var(--radius-sm); background: var(--hover); }
  .empty { height: 100%; min-height: 220px; margin: 0; display: grid; place-content: center; justify-items: center; gap: 8px; text-align: center; color: var(--muted); font-size: 13px; }
  .empty b { color: var(--text); font-size: 15px; font-weight: 600; }
  .empty span { max-width: 42ch; }
  .bad { color: var(--danger); }
  footer { display: flex; align-items: center; gap: 10px; min-height: 69px; padding: 14px 24px; border-top: 1px solid var(--border); animation: me-fade 0.16s var(--ease); }
  .sum { flex: 1; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  @media (max-width: 639px) {
    header { padding: 14px 18px 10px; justify-content: space-between; }
    .seg button { height: 34px; }
    .run { flex-wrap: wrap; padding: 4px 18px 14px; }
    .run p { flex: 1 0 100%; margin: 0; }
    .run select { flex: 1 1 40%; min-width: 0; height: 40px; }
    .run .btn { flex: 1; justify-content: center; height: 40px; }
    .list { padding: 0 18px 20px; }
    .tools { padding: 10px 0; }
    .tools select { height: 40px; }
    label { grid-template-columns: 18px minmax(0, 1fr) auto; gap: 2px 12px; min-height: 56px; padding: 6px 0; }
    .d { grid-column: 2; }
    .p { grid-column: 2 / -1; grid-row: 2; }
    input { grid-row: 1 / 3; }
    footer { flex-wrap: wrap; padding: 12px 18px calc(12px + env(safe-area-inset-bottom)); }
    .sum { flex: 1 0 100%; }
    footer .btn { flex: 1; justify-content: center; height: 44px; }
  }
</style>
