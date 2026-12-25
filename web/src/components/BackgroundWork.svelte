<script lang="ts">
  import { aheadApi, aheadLine, type Ahead } from '../lib/ahead'
  import { t as tx } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { clock, minutes, scheduleApi, statusLine, WEEKDAYS, type Schedule, type ScheduleState } from '../lib/schedule'

  import Switch from './Switch.svelte'

  // The "Background work" block of the settings. Only an admin changes it.
  let { admin }: { admin: boolean } = $props()

  let s = $state<ScheduleState | null>(null)
  let error = $state('')

  onMount(() => {
    const load = () => scheduleApi.get().then((v) => (s = v), () => { if (!s) error = tx('Could not load. Close and open the settings to try again.') })
    load()
    const t = setInterval(load, 10000)
    return () => clearInterval(t)
  })

  // Pictures made ahead; an older server has none.
  let ahead = $state<Ahead | null>(null)
  onMount(() => {
    const look = () => aheadApi.get().then((a) => (ahead = a), () => {})
    void look()
    const t = setInterval(look, 15_000)
    return () => clearInterval(t)
  })
  async function setAhead(on: boolean) {
    error = ''
    try {
      ahead = await aheadApi.put(on)
    } catch {
      error = tx('Could not save. Try again.')
    }
  }

  async function save(patch: Partial<Schedule>) {
    if (!s) return
    const { chosen, days, from, to, letSleep } = { ...s, ...patch }
    s = { ...s, ...patch } // the next click starts from this one
    error = ''
    try {
      s = await scheduleApi.put({ chosen, days, from, to, letSleep })
    } catch {
      error = tx('Could not save. Try again.')
    }
  }

  function setDay(i: number) {
    if (!s) return
    const days = s.days.map((on, j) => (j === i ? !on : on))
    if (days.some(Boolean)) void save({ days })
    else error = tx('Keep at least one day.')
  }
  function setTime(key: 'from' | 'to', text: string) {
    const v = minutes(text)
    if (v !== null) void save({ [key]: v })
  }
</script>

<div class="group">
  <h4>{tx('Background work')}</h4>
  {#if !s}
    <div class="item"><span class="hint">{error || tx('Loading…')}</span></div>
  {:else}
    <div class="item">
      <div class="txt">
        <span class="name">{tx('When it may run')}</span>
        <span class="hint">{tx('Scans, pictures and lookups. What you ask for always runs.')}</span>
      </div>
      <div class="pick" role="group" aria-label={tx('When background work may run')}>
        <button class="btn" aria-pressed={!s.chosen} disabled={!admin} onclick={() => save({ chosen: false })}>{tx('Any time')}</button>
        <button class="btn" aria-pressed={s.chosen} disabled={!admin} onclick={() => save({ chosen: true })}>{tx('Chosen times')}</button>
      </div>
    </div>
    {#if s.chosen}
      <div class="item">
        <div class="days" role="group" aria-label={tx('Days')}>
          {#each WEEKDAYS as d (d.i)}
            <button class="btn" aria-label={d.name} aria-pressed={s.days[d.i]} disabled={!admin} onclick={() => setDay(d.i)}>{d.short}</button>
          {/each}
        </div>
        <div class="times">
          <label>{tx('From')} <input class="field" type="time" value={clock(s.from)} disabled={!admin} onchange={(e) => setTime('from', e.currentTarget.value)} /></label>
          <label>{tx('to')} <input class="field" type="time" value={clock(s.to)} disabled={!admin} onchange={(e) => setTime('to', e.currentTarget.value)} /></label>
        </div>
        <span class="hint">{s.to <= s.from ? tx('Ends the next day. ') : ''}{tx('Server time, {zone}.', { zone: s.zone })}</span>
      </div>
    {/if}
    <div class="item">
      <div class="txt">
        <span class="name">{tx('Let drives sleep')}</span>
        <span class="hint">{s.chosen ? tx('Drives rest outside the chosen times. Within them, background work may wake them.') : tx('Background work leaves a resting drive alone until you use it, and scans it once a week.')} {tx('Needs Linux and a local disk.')}</span>
      </div>
      <Switch label={tx('Let drives sleep')} on={s.letSleep} disabled={!admin} onchange={(letSleep) => save({ letSleep })} />
    </div>
    {#if ahead}
      <div class="item">
        <div class="txt">
          <span class="name">{tx('Make pictures ahead of time')}</span>
          <span class="hint">{tx('Sharp previews, hover pictures, and seek bar pictures for videos opened lately and the ones after them. Takes some space on the server; your files stay as they are.')}</span>
          {#if aheadLine(ahead)}<span class="hint">{aheadLine(ahead)}</span>{/if}
        </div>
        <Switch label={tx('Make pictures ahead of time')} on={ahead.on} disabled={!admin} onchange={(on) => setAhead(on)} />
      </div>
    {/if}
    <div class="item">
      <span class="name" role="status">{statusLine(s)}</span>
      {#if error}<span class="bad" role="alert">{error}</span>{/if}
    </div>
  {/if}
</div>

<style>
  .group { border: 1px solid var(--border); border-radius: var(--radius); margin-bottom: 18px; }
  h4 { margin: 0; padding: 12px 16px 0; font-size: 13px; font-weight: 600; color: var(--muted); }
  .item { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px 16px; padding: 12px 16px; }
  .item + .item { border-top: 1px solid var(--border); }
  .txt { display: grid; gap: 2px; min-width: 0; flex: 1 1 200px; }
  .name { font-size: 14px; font-weight: 600; }
  .hint { color: var(--muted); font-size: 13px; line-height: 1.4; }
  .bad { color: var(--danger); font-weight: 600; font-size: 13px; }
  .pick, .days { display: flex; gap: 4px; }
  .pick .btn, .days .btn { min-height: 40px; }
  .days { width: 100%; }
  .days .btn { flex: 1; max-width: 48px; min-width: 0; padding: 0; justify-content: center; }
  .btn[aria-pressed='true'] { background: var(--accent-soft); color: var(--accent-strong); border-color: transparent; }
  .times { display: flex; flex-wrap: wrap; gap: 12px; }
  .times label { display: flex; align-items: center; gap: 8px; font-size: 13px; color: var(--muted); }
  .times .field { min-height: 40px; }
</style>
