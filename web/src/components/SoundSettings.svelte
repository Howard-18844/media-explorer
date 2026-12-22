<script lang="ts">
  import { say } from '../lib/playerText.svelte'
  import Icon from './Icon.svelte'
  import SoundControls, { SOUND_TITLES, type SoundView } from './SoundControls.svelte'
  import SubsLook from './SubsLook.svelte'

  // The player's sound panel and subtitle look, in the settings window.
  let view = $state<SoundView>('main')
</script>

<div class="sound">
  {#if view !== 'main'}<button class="back" onclick={() => (view = 'main')}><Icon name="left" />{say(SOUND_TITLES[view])}</button>{/if}
  <SoundControls bind:view lasting />
  {#if view === 'main'}<h4>{say('Subtitle look')}</h4><SubsLook />{/if}
</div>

<style>
  .sound { max-width: 460px; }
  .back { display: flex; align-items: center; gap: 8px; min-height: 40px; margin: -6px 0 8px -4px; padding: 0 8px 0 0; border: 0; background: none; font-size: 15px; font-weight: 600; }
  h4 { margin: 22px 0 10px; font-size: 14px; font-weight: 600; }
</style>
