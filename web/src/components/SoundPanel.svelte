<script lang="ts">
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { soundStore } from '../lib/soundStore.svelte'
  import { chainFor, neutral } from '../lib/soundMath'
  import BarPanel from './BarPanel.svelte'
  import SoundControls, { SOUND_TITLES, type SoundView } from './SoundControls.svelte'

  let open = $state(false)
  let view = $state<SoundView>('main')
  $effect(() => { if (!open) view = 'main' })
  // Lit while something changes the sound.
  const on = $derived(player.boost > 1 || !!player.loop?.on || !neutral(chainFor(soundStore.s)))
</script>

<BarPanel bind:open title={say(SOUND_TITLES[view])} onback={view === 'main' ? undefined : () => (view = 'main')}>
  {#snippet button(toggle)}
    <button class="iconbtn" class:on aria-haspopup="dialog" aria-expanded={open} aria-label={say('Sound')} title={say('Sound: balance, equaliser, hearing, loop')} onclick={toggle}>
      <svg viewBox="0 0 16 16"><path d="M4 2.5v6M4 11.5v2M2.4 10h3.2M8 2.5v1.8M8 7.3v6.2M6.4 5.8h3.2M12 2.5v5.3M12 10.8v2.7M10.4 9.3h3.2" /></svg>
    </button>
  {/snippet}
  <SoundControls bind:view />
</BarPanel>

<style>
  .on { color: var(--accent); }
</style>
