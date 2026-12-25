<script lang="ts">
  import { untrack } from 'svelte'
  import { msg } from '../lib/i18n.svelte'
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { actions } from '../lib/actions.svelte'
  import { fmtTime } from '../lib/time'
  import { fill } from '../lib/soundWords'
  import type { Repeat } from '../lib/playlist'
  import { bookmarks } from '../lib/bookmarks.svelte'
  import BarPanel from './BarPanel.svelte'
  import BookmarkList from './BookmarkList.svelte'
  import Icon from './Icon.svelte'
  import Stars from './Stars.svelte'
  import Switch from './Switch.svelte'
  import SubsLook from './SubsLook.svelte'
  import { trackNames } from '../lib/audioTracks'
  import { sfw } from '../lib/sfw.svelte'

  // Everything the bar has no room for; the sound has a panel of its own (SoundPanel).
  let { rates }: { rates: number[] } = $props()
  let open = $state(false)
  let look = $state(false) // one level down: how subtitles look
  let marks = $state(false) // one level down: bookmarks, where the bar has no button for them
  const cur = $derived(player.current)
  const sounds = $derived(player.info?.audioTracks ?? [])
  const SLEEP = [15, 30, 45, 60, 90]
  const REPEAT: { v: Repeat; label: string }[] = [{ v: 'off', label: msg('Off') }, { v: 'all', label: msg('All') }, { v: 'one', label: msg('This one') }]
  const sleeping = $derived(player.sleepTrack || player.sleepLeft > 0)
  const sign = (n: number) => (n > 0 ? '+' : n < 0 ? '−' : '') + Math.abs(n).toFixed(1) + ' ' + say('s')
  $effect(() => { if (!open) { look = false; marks = false; untrack(() => bookmarks.commit()) } })
  $effect(() => { if (open && !cur) player.menuOpen = false }) // stopped: nothing left to set
</script>

<BarPanel bind:open title={say(look ? 'Subtitle look' : marks ? 'Bookmarks' : 'More')}
  onback={marks && bookmarks.editing !== null ? bookmarks.cancel : look || marks ? () => { look = false; marks = false } : undefined}>
  {#snippet button(toggle)}
    <button class="iconbtn" class:on={sleeping || player.shuffle || player.repeat !== 'off'} disabled={!cur}
      aria-haspopup="dialog" aria-expanded={open} aria-label={say('More player options')} title={say('More: repeat, sleep timer, timing')} onclick={toggle}>
      <svg viewBox="0 0 16 16"><path d="M8 3.2v.1M8 8v.1M8 12.8v.1" stroke-width="2.4" /></svg>
    </button>
  {/snippet}
  {#if look}
    <SubsLook />
  {:else if marks}
    <BookmarkList />
  {:else if cur}
    {#if player.info && player.info.mode !== 'unsupported'}
      {@const asIs = player.info.mode === 'direct'}
      <p class="how">{say(asIs ? 'Playing: original file' : 'Playing: converted')}</p>
    {/if}
    <div class="narrow">
      <button type="button" class="now" disabled={!bookmarks.can} onclick={() => bookmarks.add()}><Icon name="plus" size={14} />{fill(say('Add bookmark at {time}'), { time: fmtTime(player.time * 1000) })}</button>
      <button type="button" class="link" onclick={() => (marks = true)}><span>{say('Bookmarks')}{bookmarks.list.length ? ` · ${bookmarks.list.length}` : ''}</span><Icon name="chevron" size={14} /></button>
    </div>
    <section><h3>{say('Your rating')}</h3><Stars entry={cur} {say} /></section>
    <section>
      <h3>{say('Queue')}</h3>
      <div class="pills">
        <button aria-pressed={player.shuffle} onclick={() => player.setShuffle(!player.shuffle)}>{say('Shuffle')}</button>
        <button onclick={() => { actions.addTo = [cur]; player.menuOpen = false }}>{say('Add to playlist…')}</button>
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
    {#if sounds.length > 1}
      {@const names = trackNames(sounds, sfw.hides(cur.path))}
      <section>
        <h3>{say('Sound track')}</h3>
        <div class="pills">{#each sounds as s, i (s.n)}<button aria-pressed={(player.info?.audio ?? 0) === s.n} onclick={() => player.setAudio(s.n)}>{names[i]}</button>{/each}</div>
      </section>
    {/if}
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
    <div class="link phone"><span>{say('Play in background')}</span><Switch on={player.background} label={say('Play in background')} onchange={(on) => player.setBackground(on)} /></div>
    <button class="link" onclick={() => (look = true)}><span>{say('Subtitle look')}</span><Icon name="chevron" size={14} /></button>
  {/if}
</BarPanel>

<style>
  .on { color: var(--accent); }
  .how { margin: 0 0 8px; font-size: 13px; color: var(--muted); }
  h3 { margin: 14px 0 7px; font-size: 13px; font-weight: 500; color: var(--muted); }
  section:first-of-type h3 { margin-top: 2px; }
  .pills { display: flex; flex-wrap: wrap; gap: 6px; }
  .pills button { min-height: 34px; padding: 0 12px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: inherit; font-size: 13px; transition: background-color 0.15s, color 0.15s, scale 0.25s var(--ease-out); }
  .pills button:active { scale: 0.95; transition-duration: 0.06s; }
  .pills button:hover { background: var(--hover); }
  .pills button[aria-pressed='true'] { background: var(--accent); border-color: transparent; color: var(--accent-fg); font-weight: 600; }
  .link { display: flex; align-items: center; justify-content: space-between; width: 100%; min-height: 48px; margin: 14px 0 -8px; padding: 0; border: 0; border-top: 1px solid var(--border); background: none; color: inherit; font-size: 14px; font-weight: 500; }
  .link.phone { display: none; }
  .narrow { display: none; margin-bottom: 8px; border-bottom: 1px solid var(--border); }
  .narrow .link { margin: 0; border-top: 0; }
  .now { display: flex; align-items: center; justify-content: center; gap: 8px; width: 100%; min-height: 40px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: inherit; font-size: 13px; font-variant-numeric: tabular-nums; }
  .now:disabled { opacity: 0.5; }
  @media (max-width: 900px) { .narrow { display: block; } }
  .link.phone + .link { margin-top: 14px; }
  @media (max-width: 767px) {
    .link.phone { display: flex; margin-bottom: 0; }
    .link.phone + .link { margin-top: 0; }
  }
  .link :global(.ic) { color: var(--muted); }
  @media (pointer: coarse) { .pills button { min-height: 40px; } }
</style>
