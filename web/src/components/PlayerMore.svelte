<script lang="ts">
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { actions } from '../lib/actions.svelte'
  import { fmtTime } from '../lib/time'
  import type { Repeat } from '../lib/playlist'
  import Stars from './Stars.svelte'

  // Everything the bar has no room for.
  let { rates }: { rates: number[] } = $props()
  let open = $state(false)
  let root: HTMLDivElement | undefined = $state()
  let btn: HTMLButtonElement | undefined = $state()
  const cur = $derived(player.current)
  const SLEEP = [15, 30, 45, 60, 90]
  const REPEAT: { v: Repeat; label: string }[] = [{ v: 'off', label: 'Off' }, { v: 'all', label: 'All' }, { v: 'one', label: 'This one' }]
  const sleeping = $derived(player.sleepTrack || player.sleepLeft > 0)
  const sign = (n: number) => (n > 0 ? '+' : n < 0 ? '−' : '') + Math.abs(n).toFixed(1) + ' ' + say('s')

  function setOpen(v: boolean) {
    open = v
    player.menuOpen = v
    if (!v) player.poke()
  }
  $effect(() => {
    if (!open) return
    const outside = (e: PointerEvent) => { if (root && !root.contains(e.target as Node)) setOpen(false) }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        btn?.focus({ preventScroll: true })
        e.preventDefault()
      }
      e.stopPropagation() // the player's shortcuts stay quiet while this is open
    }
    document.addEventListener('pointerdown', outside, true)
    window.addEventListener('keydown', key, true)
    return () => {
      document.removeEventListener('pointerdown', outside, true)
      window.removeEventListener('keydown', key, true)
      player.menuOpen = false
    }
  })
  // Closed from elsewhere (the phone's Back).
  $effect(() => { if (open && (!cur || !player.menuOpen)) setOpen(false) })
</script>

<div class="more" bind:this={root}>
  <button class="iconbtn" class:on={sleeping || player.shuffle || player.repeat !== 'off' || player.boost > 1} bind:this={btn} disabled={!cur}
    aria-haspopup="dialog" aria-expanded={open} aria-label={say('More player options')} title={say('More: repeat, sleep timer, timing')} onclick={() => setOpen(!open)}>
    <svg viewBox="0 0 16 16"><path d="M8 3.2v.1M8 8v.1M8 12.8v.1" stroke-width="2.4" /></svg>
  </button>
  {#if open && cur}
    <div class="panel" role="dialog" aria-label={say('More player options')}>
      <section><h3>{say('Your rating')}</h3><Stars entry={cur} {say} /></section>
      <section>
        <h3>{say('Queue')}</h3>
        <div class="pills">
          <button aria-pressed={player.shuffle} onclick={() => player.setShuffle(!player.shuffle)}>{say('Shuffle')}</button>
          <button onclick={() => { actions.addTo = [cur]; setOpen(false) }}>{say('Add to playlist…')}</button>
        </div>
      </section>
      <section>
        <h3>{say('Repeat')}</h3>
        <div class="pills">{#each REPEAT as r (r.v)}<button aria-pressed={player.repeat === r.v} onclick={() => player.setRepeat(r.v)}>{say(r.label)}</button>{/each}</div>
      </section>
      <section>
        <h3>{say('Sleep timer')}{player.sleepLeft ? ` · ${fmtTime(player.sleepLeft)} ${say('left')}` : player.sleepTrack ? ` · ${say('after this file')}` : ''}</h3>
        <div class="pills">
          {#if sleeping}<button onclick={() => player.setSleep(0)}>{say('Turn off')}</button>{/if}
          {#each SLEEP as m (m)}<button onclick={() => player.setSleep(m)}>{m} {say('min')}</button>{/each}
          <button aria-pressed={player.sleepTrack} onclick={() => player.setSleep(player.sleepTrack ? 0 : 'track')}>{say('After this file')}</button>
        </div>
      </section>
      <section>
        <h3>{say('Speed')}</h3>
        <div class="pills">{#each rates as r (r)}<button aria-pressed={player.rate === r} onclick={() => player.setRate(r)}>{r}×</button>{/each}</div>
      </section>
      {#if player.subId}
        <section>
          <h3>{say(player.lyricsMode ? 'Lyrics timing' : 'Subtitle timing')}</h3>
          <div class="pills">
            <button aria-label={say('Half a second sooner')} onclick={() => player.setSubDelay(player.subDelay - 0.5)}>− 0.5</button>
            <button aria-label="{sign(player.subDelay)}. {say('Reset')}" title={say('Reset')} onclick={() => player.setSubDelay(0)}>{sign(player.subDelay)}</button>
            <button aria-label={say('Half a second later')} onclick={() => player.setSubDelay(player.subDelay + 0.5)}>+ 0.5</button>
          </div>
        </section>
      {/if}
      <section>
        <h3>{say('Louder than 100%')}</h3>
        <div class="pills">{#each [1, 1.5, 2, 3] as b (b)}<button aria-pressed={player.boost === b} onclick={() => player.setBoost(b)}>{b === 1 ? say('Off') : b * 100 + '%'}</button>{/each}</div>
      </section>
    </div>
  {/if}
</div>

<style>
  .more { position: relative; flex: none; }
  .on { color: var(--accent); }
  .panel {
    position: absolute; right: 0; bottom: calc(100% + 8px); z-index: 70; width: min(340px, calc(100vw - 24px)); max-height: min(480px, calc(100vh - 150px));
    overflow-y: auto; padding: 6px 14px 14px; transform-origin: 85% 100%; animation: me-open 0.2s var(--ease-out); --accent: #d8b57a; --accent-strong: #ebcf9f; --accent-fg: #1d1609; background: #262624; color: #fff; border: 1px solid rgba(255, 255, 255, 0.12);
    border-radius: var(--radius); box-shadow: var(--shadow-lg);
  }
  h3 { margin: 12px 0 6px; font-size: 13px; font-weight: 500; color: rgba(255, 255, 255, 0.65); }
  .pills { display: flex; flex-wrap: wrap; gap: 6px; }
  .pills button { min-height: 34px; padding: 0 12px; border: 1px solid rgba(255, 255, 255, 0.2); border-radius: 999px; background: transparent; color: inherit; font-size: 13px; transition: background-color 0.15s, color 0.15s, scale 0.25s var(--ease-out); }
  .pills button:active { scale: 0.95; transition-duration: 0.06s; }
  .pills button:hover { background: rgba(255, 255, 255, 0.1); }
  .pills button[aria-pressed='true'] { background: var(--accent); border-color: transparent; color: var(--accent-fg); font-weight: 600; }
  @media (max-width: 767px) { .panel { position: fixed; right: 12px; bottom: 132px; } }
  @media (max-height: 500px) { .panel { position: fixed; right: 12px; bottom: 80px; max-height: calc(100vh - 92px); } }
</style>
