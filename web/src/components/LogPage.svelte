<script lang="ts">
  import { locale, t } from '../lib/i18n.svelte'
  import { actionOf, aside, baseOf, byDay, folderOfPath, getLog, GROUPS, headline, isPath, problem, type Group, type LogEntry } from '../lib/logbook'
  import { sfw } from '../lib/sfw.svelte'
  import Empty from './Empty.svelte'
  import Icon from './Icon.svelte'

  // What was done in the app, by whom and when, the latest first. For admins.
  let { onGo }: { onGo: (folder: string) => void } = $props()

  let group = $state<Group | ''>('')
  let user = $state('')
  let typed = $state('')
  let q = $state('')
  let failed = $state(false)

  let entries = $state.raw<LogEntry[]>([])
  let users = $state.raw<string[]>([])
  let more = $state(false)
  let on = $state(true)
  let phase = $state<'loading' | 'ready' | 'error'>('loading')
  let adding = $state(false)
  let again = $state(0)
  let asked = 0

  $effect(() => {
    const text = typed
    const timer = setTimeout(() => (q = text), 300)
    return () => clearTimeout(timer)
  })
  $effect(() => {
    void again
    const mine = ++asked
    phase = 'loading'
    adding = false
    getLog({ group, user, q, failed }).then((p) => {
      if (mine !== asked) return
      entries = p.entries ?? []
      users = p.users ?? []
      more = p.more
      on = p.on
      phase = 'ready'
    }, () => { if (mine === asked) phase = 'error' })
  })

  let addFailed = $state(false)
  async function older() {
    const mine = asked
    adding = true
    addFailed = false
    try {
      const p = await getLog({ group, user, q, failed }, entries.at(-1)?.id)
      if (mine !== asked) return
      entries = [...entries, ...(p.entries ?? [])]
      more = p.more
    } catch {
      if (mine === asked) addFailed = true
    } finally {
      if (mine === asked) adding = false
    }
  }

  const days = $derived(byDay(entries))
  const filtered = $derived(!!(group || user || q.trim() || failed))
  const clear = () => { group = ''; user = ''; typed = q = ''; failed = false }
  function dayName(day: number): string {
    const back = Math.round((new Date().setHours(0, 0, 0, 0) - day) / 86_400_000)
    return back === 0 ? t('Today') : back === 1 ? t('Yesterday') : new Date(day).toLocaleDateString(locale(), { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
  }
  const masked = (s: string) => (s.includes('/') ? sfw.name(s, s) : s) // a path may tell a title
  const clock = (at: number) => new Date(at).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
</script>

<div class="log" data-scroll>
  <header>
    <h1>{t('What happened')}</h1>
    <span class="acts">
      <button type="button" class="btn" onclick={() => again++}>{t('Refresh')}</button>
      <a class="btn" href="/api/log/file" download><Icon name="download" />{t('Download the log')}</a>
    </span>
  </header>

  <div class="kinds" role="group" aria-label={t('Kind of action')}>
    <button type="button" aria-pressed={group === ''} onclick={() => (group = '')}>{t('All')}</button>
    {#each GROUPS as g (g.v)}
      <button type="button" aria-pressed={group === g.v} onclick={() => (group = g.v)}><Icon name={g.icon} size={15} />{t(g.label)}</button>
    {/each}
  </div>
  <div class="narrow">
    <input type="search" placeholder={t('Find a file, name or action')} aria-label={t('Find a file, name or action')} bind:value={typed} />
    {#if users.length > 1 || user}
      <select aria-label={t('Person')} bind:value={user}>
        <option value="">{t('Everybody')}</option>
        {#each users as u (u)}<option value={u}>{u}</option>{/each}
      </select>
    {/if}
    <button type="button" class="btn only" aria-pressed={failed} onclick={() => (failed = !failed)}><Icon name="warn" />{t('Only problems')}</button>
  </div>

  {#if phase === 'error'}
    <p class="note" role="alert">{t('The log did not load.')} <button type="button" class="btn" onclick={() => again++}>{t('Try again')}</button></p>
  {:else if phase === 'loading' && !entries.length}
    <p class="note">{t('Loading…')}</p>
  {:else if !entries.length}
    <div class="none">
      <Empty icon="list">
        {#if filtered}
          <p>{t('Nothing in the log matches.')}</p>
          <button type="button" class="btn" onclick={clear}>{t('Show everything')}</button>
        {:else if !on}
          <p>{t('The log is turned off (LOG_DAYS=0 in .env).')}</p>
        {:else}
          <p>{t('Nothing has happened yet')}</p>
          <p>{t('What is played, changed or deleted from now on is listed here.')}</p>
        {/if}
      </Empty>
    </div>
  {:else}
    <div class="days" class:stale={phase === 'loading'}>
      {#each days as d (d.day)}
        <section>
          <h2>{dayName(d.day)}</h2>
          <ol>
            {#each d.entries as e (e.id)}
              {@const [kind, icon] = actionOf(e)}
              {@const first = e.on?.[0]}
              {@const path = isPath(e) ? first : undefined}
              {@const others = (e.count || e.on?.length || 0) - 1}
              {@const extra = aside(e)}
              <li class={kind} class:bad={!!e.failed}>
                <time datetime={new Date(e.at).toISOString()}>{clock(e.at)}</time>
                <span class="mark"><Icon name={e.failed ? 'warn' : icon} size={15} /></span>
                <div class="what">
                  <p class="line">
                    <span>{headline(e)}</span>
                    {#if first}<strong>{path ? sfw.name(path, baseOf(path)) : masked(first)}</strong>{/if}
                    {#if extra}<span class="extra">{path ? sfw.beside(path, extra) : extra}</span>{/if}
                  </p>
                  {#if e.failed}<p class="why">{problem(e)}</p>{/if}
                  {#if others > 0}
                    <details>
                      <summary>{t('and {n} more', { n: others })}</summary>
                      <ul>
                        {#each (e.on ?? []).slice(1) as p, i (i)}<li>{masked(p)}</li>{/each}
                        {#if e.count}<li>{t('and {n} more', { n: e.count - (e.on?.length ?? 0) })}</li>{/if}
                      </ul>
                    </details>
                  {/if}
                  <p class="by">
                    {#if e.user || e.ip}<span>{e.user ?? t('Unknown account')}{e.ip && (kind === 'account' || !e.user) ? ` (${e.ip})` : ''}</span>{/if}
                    {#if path && folderOfPath(path) && !sfw.hides(path)}<button type="button" class="place" title={t('Open this folder')} onclick={() => onGo(folderOfPath(path))}><Icon name="folder" size={13} /><span>{folderOfPath(path)}</span></button>{/if}
                  </p>
                </div>
              </li>
            {/each}
          </ol>
        </section>
      {/each}
    </div>
    {#if addFailed}<p class="note" role="alert">{t('The log did not load.')}</p>{/if}
    {#if more}<button type="button" class="btn older" disabled={adding} onclick={older}>{adding ? t('Loading…') : t('Show older')}</button>{/if}
  {/if}
</div>

<style>
  .log { display: flex; flex-direction: column; gap: 14px; height: 100%; overflow: hidden auto; padding: 24px clamp(18px, 4vw, 48px) 48px; }
  .log > :global(*) { flex: none; width: 100%; max-width: 900px; }
  header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; }
  h1 { margin: 0; font: 600 26px/1.2 var(--font-display); letter-spacing: -0.02em; }
  .acts { display: flex; gap: 8px; }
  .btn { display: inline-flex; align-items: center; gap: 6px; text-decoration: none; }
  .kinds { display: flex; flex-wrap: wrap; gap: 6px; }
  .kinds button { display: inline-flex; flex: none; align-items: center; gap: 6px; height: 34px; padding: 0 13px; border: 1px solid var(--border); border-radius: 999px; background: none; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  .kinds button:hover { background: var(--hover); color: var(--text); }
  .kinds button[aria-pressed='true'] { border-color: transparent; background: var(--accent); color: var(--accent-fg); }
  .narrow { display: flex; flex-wrap: wrap; gap: 8px; }
  .narrow input { flex: 1 1 220px; min-width: 0; }
  .narrow input, .narrow select { height: 38px; padding: 0 12px; border: 1px solid var(--border); border-radius: 10px; background: var(--surface); }
  .narrow select { max-width: 180px; }
  .only { height: 38px; }
  .only[aria-pressed='true'] { border-color: var(--danger); color: var(--danger); }
  .note { margin: 0; color: var(--muted); font-size: 13px; }
  .none { display: grid; min-height: 240px; }
  .days { display: flex; flex-direction: column; gap: 26px; margin-top: 8px; transition: opacity 0.15s; }
  .days.stale { opacity: 0.55; }
  h2 { margin: 0 0 6px; font-size: 15px; font-weight: 600; }
  ol { margin: 0; padding: 0; list-style: none; }
  ol > li { display: grid; grid-template-columns: 44px 30px minmax(0, 1fr); gap: 0 12px; padding: 9px 0; }
  ol > li + li { border-top: 1px solid var(--border); }
  time { padding-top: 5px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .mark { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 50%; background: var(--surface-3); color: var(--muted); }
  .play .mark { color: var(--accent); }
  .bad .mark { background: color-mix(in srgb, var(--danger) 16%, transparent); color: var(--danger); }
  .what { min-width: 0; padding-top: 4px; }
  .line { display: flex; flex-wrap: wrap; gap: 1px 8px; margin: 0; font-size: 14px; line-height: 1.5; }
  .line > * { min-width: 0; overflow-wrap: anywhere; }
  .line strong { font-weight: 600; }
  .extra { color: var(--muted); }
  .why { margin: 2px 0 0; color: var(--danger); font-size: 13px; line-height: 1.5; overflow-wrap: anywhere; }
  .by { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 12px; margin: 2px 0 0; color: var(--muted); font-size: 12px; }
  .place { display: inline-flex; align-items: center; gap: 4px; min-width: 0; max-width: 100%; padding: 0; border: 0; background: none; color: inherit; text-align: start; }
  .place span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .place:hover span { color: var(--text); text-decoration: underline; }
  details { margin-top: 2px; color: var(--muted); font-size: 12px; }
  summary { cursor: pointer; }
  details ul { margin: 4px 0; padding-inline-start: 16px; line-height: 1.6; overflow-wrap: anywhere; }
  .older { align-self: flex-start; width: auto; justify-content: center; min-height: 40px; }
  @media (max-width: 767px) {
    .log { padding: 12px 14px 48px; }
    h1 { display: none; } /* the top bar names the page */
    .acts, .acts .btn { flex: 1; justify-content: center; }
    .kinds { flex-wrap: nowrap; margin-inline: -14px; width: auto; padding-inline: 14px; overflow: auto hidden; scrollbar-width: none; }
    .kinds button { height: 38px; }
    .place { min-height: 28px; }
    .older { width: 100%; }
  }
</style>
