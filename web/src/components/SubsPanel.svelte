<script lang="ts">
  import { msg, t as tx } from '../lib/i18n.svelte'
  import { untrack } from 'svelte'
  import { player } from '../lib/player.svelte'
  import { say, sayTrack } from '../lib/playerText.svelte'
  import { sfw } from '../lib/sfw.svelte'
  import { subsApi, workOf, type Lang, type Match, type Online, type Show, type Translation } from '../lib/subsApi'
  import { javSubsApi } from '../lib/javSubs'
  import { subsNow } from '../lib/subsNow.svelte'
  import type { SubTrack } from '../lib/subtitles'
  import { fmtTime } from '../lib/time'
  import BarPanel from './BarPanel.svelte'
  import SubsLook from './SubsLook.svelte'
  import Icon from './Icon.svelte'
  import HearSettings from './HearSettings.svelte'
  import { ASMR, hear, HEAR_LANGS, type HearLang } from '../lib/hear.svelte'

  // Everything about the words of what plays: which track, its timing, translating, adding and
  // finding files, how they look.
  const TITLES = { find: msg('Find in my folders'), online: msg('Find lyrics online'), look: msg('Subtitle look'), hear: msg('Subtitles from the sound') }

  let open = $state(false)
  let view = $state<'main' | 'find' | 'online' | 'look' | 'hear'>('main')
  $effect(() => { if (!open) view = 'main' })

  const path = $derived(player.current?.path ?? '')
  const word = $derived(player.isLyrics && player.subs.every((t) => t.format === 'lrc' || t.untimed) ? tx('Lyrics') : tx('Subtitles'))
  const track = $derived(player.subTrack)
  const work = $derived(path ? workOf(path) : '')

  const where = (t: SubTrack) =>
    t.from === 'inside' ? say('In the video') : t.from === 'added' ? say('Added|sub') : t.from === 'found' ? say('Found in your folders') : say('Beside the file')
  // Names of files are hidden in SFW mode like any others.
  const label = (t: SubTrack) => (t.from === 'found' || t.from === 'added' ? sfw.name(t.path ?? path, t.label) : sayTrack(t.label))
  const signed = (s: number) => (s > 0 ? '+' : '') + s.toFixed(1) + ' s'
  const shift = (d: number) => player.setSubDelay(player.subDelay + d)

  let problem = $state('')
  let busy = $state(false)
  async function run(fn: () => Promise<unknown>) {
    problem = ''
    busy = true
    try {
      await fn()
    } catch (err) {
      problem = (err as Error).message
    }
    busy = false
  }

  // ---- tap to set the timing ----
  // The line stays put while the song goes on, so it can be waited for.
  let held = $state(0)
  function holdNow() {
    const t = untrack(() => player.time - player.subDelay)
    const i = player.cues.findIndex((c) => c.start >= t)
    held = i < 0 ? Math.max(0, player.cues.length - 1) : i
  }
  $effect(() => { if (open && player.cues) untrack(holdNow) })
  function tap() {
    const c = player.cues[held]
    if (c) player.setSubDelay(player.time - c.start)
  }

  // ---- translating ----
  let tr = $state<Translation | null>(null)
  let whole = $state<Translation | null>(null)
  let asked = $state(0)
  $effect(() => {
    void asked
    const p = path, id = player.subId, lang = player.subLang, folder = work
    const wanted = open || player.subShow !== 'original'
    tr = null
    whole = null
    if (!p || !id || !wanted) return
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined
    let done = -1
    const look = async () => {
      try {
        const one = await subsApi.translation(p, id, lang)
        const all = folder ? await subsApi.translation(folder, '', lang) : null
        if (stopped) return
        if (done >= 0 && one.done > done && untrack(() => player.subShow) !== 'original') untrack(() => player.refreshCues())
        done = one.done
        tr = one
        whole = all
        if (one.state !== 'waiting' && all?.state !== 'waiting') return
      } catch {
        if (stopped) return
      }
      timer = setTimeout(look, 3000)
    }
    void look()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  })
  const translate = () => run(async () => {
    await subsApi.translate(path, player.subId ?? '', player.subLang)
    if (player.subShow === 'original') player.setSubShow('both')
    asked++
  })
  const translateWork = () => run(async () => {
    await subsApi.translate(work, '', player.subLang)
    asked++
  })
  const SHOWS: { v: Show; label: string }[] = [{ v: 'original', label: msg('Original') }, { v: 'translation', label: msg('Translation') }, { v: 'both', label: 'Both|sub' }]

  // ---- making them from the sound ----
  let hearLang = $state<HearLang>(HEAR_LANGS.find((l) => l.v === stored())?.v ?? 'ja')
  function stored() {
    try { return localStorage.getItem('me.hearLang') } catch { return null }
  }
  const made = $derived(path ? hear.states[path] : undefined)
  const madeWork = $derived(work ? hear.states[work] : undefined)
  const hearable = $derived(!!made && (hearLang === ASMR ? made.asmr : made.ready))
  $effect(() => {
    // Looked at again on the way back from setting it up.
    if (!open || view !== 'main' || !path) return
    const p = path, folder = work
    untrack(() => {
      void hear.look(p)
      if (folder) void hear.look(folder)
    })
  })
  const make = (target: string) => run(async () => {
    try { localStorage.setItem('me.hearLang', hearLang) } catch { /* only not remembered */ }
    await hear.make(target, hearLang, path)
  })
  const percent = $derived(made?.totalMs ? Math.min(100, Math.floor((made.doneMs / made.totalMs) * 100)) : 0)
  function left(ms: number) {
    const min = Math.max(1, Math.round(ms / 60_000))
    return min < 90 ? tx('About {n} min left', { n: min }) : tx('About {n} hours left', { n: Math.round(min / 60) })
  }

  // ---- adding and finding ----
  let isAdmin = $state(false)
  let beside = $state(false)
  $effect(() => { if (open) void subsApi.isAdmin().then((a) => (isAdmin = a)) })
  let picker: HTMLInputElement | undefined = $state()
  const add = (file: File | undefined) => file && run(async () => {
    try {
      const r = await subsApi.add(path, file, beside)
      await player.reloadSubs(r.id, true)
    } finally {
      if (picker) picker.value = '' // the same file can be chosen again
    }
  })
  const drop = (t: SubTrack) => run(async () => {
    if (t.from === 'added') await subsApi.remove(t.id)
    else await subsApi.link(path, t.path ?? '', false) // a found file is only forgotten
    await player.reloadSubs()
  })

  let matches = $state<Match[] | null>(null)
  function find() {
    view = 'find'
    matches = null
    const p = path
    void run(async () => {
      const found = await subsApi.matches(p)
      if (p === path) matches = found
    })
  }
  const link = (m: Match, use: boolean) => run(async () => {
    await subsApi.link(path, m.path, use)
    matches = (matches ?? []).filter((x) => x !== m)
    if (!use) return
    await player.reloadSubs(undefined, true)
    view = 'main'
  })

  // ---- a JAV video, by its code ----
  let looking = $state(false)
  const lookJav = () => run(async () => {
    const p = path
    looking = true
    try {
      const r = await javSubsApi.look(p)
      if (p === path) await player.reloadSubs(r.id, true)
    } catch (err) {
      if (p === path) throw err
    } finally {
      looking = false
    }
  })

  // ---- lyrics from lrclib.net ----
  let words = $state('')
  let results = $state<Online[] | null>(null)
  let searching = $state(false)
  let asking: AbortController | undefined
  // What was typed and found belongs to one song.
  $effect(() => { void path; untrack(() => { asking?.abort(); if (view === 'online') { view = 'main'; problem = '' } }) })
  async function online() {
    view = 'online'
    words = ''
    results = null
    searching = false
    problem = ''
    const p = path
    // A name that SFW mode hides is not put in the field either.
    await sfw.know([], [p])
    if (p !== path || sfw.hides(p)) return
    try {
      const r = await subsApi.suggestOnline(p)
      if (p === path && !words) words = r.query
    } catch {
      // The field stays empty, to be typed in.
    }
  }
  const search = () => run(async () => {
    const p = path
    results = null
    searching = true
    asking = new AbortController()
    try {
      const found = await subsApi.searchOnline(p, words.trim(), asking.signal)
      if (p === path) results = found
    } catch (err) {
      if (p === path) throw err
    } finally {
      searching = false
    }
  })
  const keep = (o: Online) => run(async () => {
    const p = path
    try {
      const r = await subsApi.keepOnline(p, o.id)
      if (p !== path) return
      await player.reloadSubs(r.id, true)
      view = 'main'
    } catch (err) {
      if (p === path) throw err
    }
  })

  const ENCODINGS = ['utf-8', 'big5', 'gbk', 'shift_jis', 'euc-kr', 'cp1252']
</script>

<BarPanel bind:open title={say(view === 'main' ? word : TITLES[view])} onback={view === 'main' ? undefined : () => (view = 'main')}>
  {#snippet button(toggle)}
    <button class="iconbtn" class:on={!!player.subId} aria-haspopup="dialog" aria-expanded={open} aria-label={say(word)}
      title={say(player.subError || word)} disabled={!path} onclick={toggle}>
      <svg viewBox="0 0 16 16"><path d="M2 3.5h12v9H2zM4.5 10h3M9.5 10h2M4.5 7.5h1.5M8 7.5h3.5" /></svg>
    </button>
  {/snippet}

  {#if view === 'look'}
    <SubsLook />
  {:else if view === 'hear'}
    <HearSettings />
  {:else if view === 'online'}
    <form class="seek" onsubmit={(e) => { e.preventDefault(); if (!busy && words.trim()) void search() }}>
      <input class="field" type="search" maxlength="200" aria-label={say('Words to search for')} bind:value={words} />
      <button class="btn primary" disabled={busy || !words.trim()}>{say('Search')}</button>
    </form>
    <p class="muted">{say('Searches lrclib.net. Only the text above is sent.')}</p>
    {#if problem}<p class="problem" role="alert">{say(problem)}</p>{/if}
    <div class="found" aria-live="polite">
      {#if searching}
        <p class="muted">{say('Looking…')}</p>
      {:else if results && !results.length}
        <p class="muted">{say('Nothing was found. lrclib.net knows songs, but hardly any voice works.')}</p>
      {/if}
      {#each results ?? [] as o (o.id)}
        <div class="match">
          <span class="name">{o.title}</span>
          <span class="muted">{[o.artist, o.album, o.duration > 0 ? fmtTime(o.duration * 1000) : ''].filter(Boolean).join(' · ')}</span>
          {#if o.fits || o.synced}
            <span class="acts">
              {#if o.fits}<span class="chip">{say('Same length')}</span>{/if}
              {#if o.synced}<span class="chip">{say('With times')}</span>{/if}
            </span>
          {/if}
          <span class="acts"><button class="btn" disabled={busy} onclick={() => keep(o)}>{say('Use')}</button></span>
        </div>
      {/each}
    </div>
  {:else if view === 'find'}
    {#if problem}<p class="problem">{say(problem)}</p>{/if}
    <div class="found">
      {#if matches === null && !problem}
        <p class="muted">{say('Looking…')}</p>
      {:else if matches && !matches.length}
        <p class="muted">{say('Nothing that fits was found. Add the file yourself.')}</p>
      {/if}
      {#each matches ?? [] as m (m.path)}
        <div class="match">
          <span class="name">{sfw.name(m.path, m.name)}</span>
          <span class="muted">{sfw.beside(m.path, m.path.split('/').slice(0, -1).join('/'))}</span>
          <span class="muted">{(m.why ?? []).map((w) => say(w)).join(' · ')}</span>
          <span class="acts">
            <button class="btn" disabled={busy} onclick={() => link(m, true)}>{say('Use')}</button>
            <button class="btn" disabled={busy} onclick={() => link(m, false)}>{say('Not this one')}</button>
          </span>
        </div>
      {/each}
    </div>
  {:else}
    {#if problem || player.subError}<p class="problem">{say(problem || player.subError)}</p>{/if}
    <div class="tracks" role="radiogroup" aria-label={say('Track|sub')}>
      <button class="track" role="radio" aria-checked={!player.subId} onclick={() => player.setSub(null)}><span>{say('Off')}</span></button>
      {#each player.subs as t (t.id)}
        <div class="row">
          <button class="track" role="radio" aria-checked={player.subId === t.id} onclick={() => player.setSub(t.id)}>
            <span>{label(t)}</span><small>{where(t)}</small>
          </button>
          {#if t.removable || (isAdmin && t.from === 'found')}
            <button class="iconbtn" disabled={busy} aria-label="{say('Remove')} {label(t)}" title={say('Remove')} onclick={() => drop(t)}><Icon name="close" /></button>
          {/if}
        </div>
      {/each}
      {#if !player.subs.length}<p class="muted">{say('No tracks yet. Add a file or find one.')}</p>{/if}
    </div>

    {#if track && track.untimed}
      <div class="plain">{#each player.cues as c, i (i)}<p>{c.text}</p>{/each}</div>
    {:else if track}
      <h3>{say('Timing')}</h3>
      <div class="pills">
        <button aria-label={say('Half a second sooner')} onclick={() => shift(-0.5)}>− 0.5</button>
        <button aria-label={say('A tenth of a second sooner')} onclick={() => shift(-0.1)}>− 0.1</button>
        <button title={say('Reset')} aria-label="{signed(player.subDelay)}. {say('Reset')}" onclick={() => player.setSubDelay(0)}>{signed(player.subDelay)}</button>
        <button aria-label={say('A tenth of a second later')} onclick={() => shift(0.1)}>+ 0.1</button>
        <button aria-label={say('Half a second later')} onclick={() => shift(0.5)}>+ 0.5</button>
      </div>
      {#if player.cues[held]}
        <div class="row tapline">
          <button class="iconbtn" aria-label={say('Line before')} disabled={held === 0} onclick={() => held--}><Icon name="left" /></button>
          <button class="btn tap" onclick={tap}><small>{say('Tap when you hear this line')}</small><span>{player.cues[held].text}</span></button>
          <button class="iconbtn" aria-label={say('Line after')} disabled={held >= player.cues.length - 1} onclick={() => held++}><Icon name="chevron" /></button>
        </div>
      {/if}
    {/if}

    {#if track}
      <h3>{say('Translate')}</h3>
      <select class="field" aria-label={say('Language')} value={player.subLang} onchange={(e) => player.setSubShow(player.subShow, e.currentTarget.value as Lang)}>
        <option value="zh-hant">繁體中文</option>
        <option value="zh-hans">简体中文</option>
        <option value="en">English</option>
      </select>
      <div class="pills">
        {#each SHOWS as s (s.v)}<button aria-pressed={player.subShow === s.v} onclick={() => player.setSubShow(s.v)}>{say(s.label)}</button>{/each}
      </div>
      <div class="progress" aria-live="polite">
        {#if tr && tr.state !== 'none'}
          <progress max={tr.total || 1} value={tr.done}></progress>
          <span class="muted">{tr.state === 'done' ? say('Translated') : tr.state === 'failed' ? say('Could not translate') : `${tr.done} / ${tr.total || '?'}`}{tr.problem ? ' · ' + say(tr.problem) : ''}</span>
        {/if}
      </div>
      <div class="acts">
        <button class="btn primary" disabled={busy} onclick={translate}>{say('Translate')}</button>
        {#if work}<button class="btn" disabled={busy} onclick={translateWork}>{say('Translate the whole work')}</button>{/if}
      </div>
      {#if whole && whole.state !== 'none'}<p class="muted">{say('Files done')}: {whole.done} / {whole.total}{whole.problem ? ' · ' + say(whole.problem) : ''}</p>{/if}
    {/if}

    <h3>{say('Make from the sound')}</h3>
    {#if made && !made.ready && !made.asmr && made.state !== 'waiting'}
      <p class="muted">{made.why === 'program' ? say('This server has no speech program.') : say('An admin has to set this up in Settings.')}</p>
    {:else}
      <select class="field" aria-label={say('Language that is spoken')} bind:value={hearLang}>
        {#each HEAR_LANGS as l (l.v)}<option value={l.v}>{l.v === 'en' ? l.label : say(l.label)}</option>{/each}
      </select>
      <p class="muted">{!made || hearable ? (hearLang === ASMR ? say('Made by the ASMR computer, or by Google Colab if an admin allows it. The file waits until one of them can.') : say('It takes a long time, and it may mishear, above all whispers.'))
        : say('An admin has to set this up in Settings.')}</p>
      <div class="progress" aria-live="polite">
        {#if made?.state === 'waiting'}
          <progress max="100" value={percent}></progress>
          <span class="muted">{percent}% · {made.etaMs > 0 ? left(made.etaMs) : say('Listening…')}{made.problem ? ' · ' + say(made.problem) : ''}</span>
        {:else if made?.state === 'failed'}
          <span class="problem">{say(made.problem ?? '')}</span>
        {:else if made?.state === 'done'}
          <span class="muted">{say('Made from the sound.')}</span>
        {/if}
      </div>
      <div class="acts">
        {#if made?.state === 'waiting'}
          {#if made.cancel}<button class="btn" disabled={busy} onclick={() => run(() => hear.cancel(path))}>{say('Cancel')}</button>{/if}
        {:else if !made?.locked}
          <button class="btn primary" disabled={busy || !hearable} onclick={() => make(path)}>{say('Make subtitles')}</button>
        {/if}
        {#if work}<button class="btn" disabled={busy || !hearable} onclick={() => make(work)}>{say('For the whole work')}</button>{/if}
      </div>
      {#if madeWork && madeWork.state !== 'none'}
        <div class="row">
          <p class="muted grow">{say('Files done')}: {madeWork.filesDone ?? 0} / {madeWork.files ?? 0}{madeWork.problem ? ' · ' + say(madeWork.problem) : ''}</p>
          {#if madeWork.state === 'waiting' && madeWork.cancel}<button class="btn" disabled={busy} onclick={() => run(() => hear.cancel(work, path))}>{say('Cancel all')}</button>{/if}
        </div>
      {/if}
    {/if}
    {#if isAdmin}<button class="link" onclick={() => (view = 'hear')}><span>{say('Set up speech to text')}</span><Icon name="chevron" size={14} /></button>{/if}

    <h3>{say('Files')}</h3>
    <input bind:this={picker} type="file" accept=".srt,.vtt,.ass,.lrc,.txt" hidden onchange={(e) => add(e.currentTarget.files?.[0])} />
    <div class="acts">
      <button class="btn" disabled={busy} onclick={() => picker?.click()}>{say('Add a file')}</button>
      <button class="btn" disabled={busy} onclick={online}>{say('Find lyrics online')}</button>
      {#if isAdmin}<button class="btn" disabled={busy} onclick={find}>{say('Find in my folders')}</button>{/if}
      {#if isAdmin && player.isVideo}<button class="btn" disabled={busy} onclick={lookJav}>{say('Find JAV subtitles')}</button>{/if}
    </div>
    {#if looking}<p class="muted" role="status">{say('Asking the subtitle sites. This can take a minute or two.')}</p>{/if}
    {#if isAdmin}<label class="check"><input type="checkbox" bind:checked={beside} />{say('Save added files next to the song or video')}</label>{/if}
    {#if track && track.from !== 'inside'}
      <label class="check">{say('Letters look wrong?')}
        <select class="field" value={player.subCharset} onchange={(e) => player.setSubCharset(e.currentTarget.value)}>
          <option value="">{say('Automatic')}</option>
          {#each ENCODINGS as c (c)}<option value={c}>{c}</option>{/each}
        </select>
      </label>
    {/if}
    {#if track && !track.untimed}
      <button class="link" aria-pressed={subsNow.open} onclick={() => subsNow.toggle()}><span>{say(subsNow.open ? 'Close floating lyrics' : 'Floating lyrics')}</span></button>
    {/if}
    <button class="link" onclick={() => (view = 'look')}><span>{say('Subtitle look')}</span><Icon name="chevron" size={14} /></button>
  {/if}
</BarPanel>

<style>
  .on { color: var(--accent); }
  h3 { margin: 16px 0 7px; font-size: 13px; font-weight: 500; color: var(--muted); }
  p { margin: 6px 0; }
  .muted, small { color: var(--muted); font-size: 12px; }
  .problem { color: var(--accent); font-size: 13px; }
  .row { display: flex; align-items: center; gap: 4px; }
  .track { flex: 1; width: 100%; min-width: 0; min-height: 40px; display: flex; flex-direction: column; justify-content: center; align-items: flex-start; padding: 4px 10px; border: 0; border-radius: var(--radius); background: none; color: inherit; text-align: left; overflow-wrap: anywhere; }
  .track:hover { background: var(--hover); }
  .track[aria-checked='true'] { background: var(--selected); color: var(--accent); }
  .pills { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
  .pills button { min-height: 40px; padding: 0 12px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: inherit; font-size: 13px; }
  .pills button:hover { background: var(--hover); }
  .pills button[aria-pressed='true'] { background: var(--accent); border-color: transparent; color: var(--accent-fg); font-weight: 600; }
  .tapline { margin-top: 8px; }
  .tap { flex: 1; min-width: 0; height: auto; min-height: 56px; flex-direction: column; padding: 6px 10px; white-space: pre-line; }
  .tap span { display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  select.field { width: 100%; min-height: 40px; }
  .progress { min-height: 34px; margin-top: 6px; display: flex; flex-direction: column; gap: 4px; }
  progress { width: 100%; height: 4px; accent-color: var(--accent); }
  .acts { display: flex; flex-wrap: wrap; gap: 8px; }
  .acts .btn, .row .btn { min-height: 40px; }
  .grow { flex: 1; min-width: 0; }
  .check { display: flex; align-items: center; gap: 8px; min-height: 40px; margin-top: 8px; font-size: 13px; }
  .check select.field { width: auto; margin-left: auto; }
  .found { min-height: 160px; }
  .seek { display: flex; gap: 8px; }
  .seek .field { flex: 1; min-width: 0; height: auto; min-height: 40px; }
  .seek .btn { min-height: 40px; }
  .match { display: flex; flex-direction: column; gap: 2px; padding: 10px 0; border-bottom: 1px solid var(--border); overflow-wrap: anywhere; }
  .match .acts { margin-top: 6px; }
  .plain { max-height: 220px; margin-top: 10px; overflow-y: auto; white-space: pre-line; }
  .link { display: flex; align-items: center; justify-content: space-between; width: 100%; min-height: 48px; margin: 14px 0 -8px; padding: 0; border: 0; border-top: 1px solid var(--border); background: none; color: inherit; font-size: 14px; font-weight: 500; }
  .link :global(.ic) { color: var(--muted); }
</style>
