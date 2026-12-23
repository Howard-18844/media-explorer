<script lang="ts">
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { subsNow } from '../lib/subsNow.svelte'
  import { subsVars } from '../lib/subsLook'
  import Icon from './Icon.svelte'

  // The current line and the next, with play and pause: in the floating window or panel.
  let { inWindow = false }: { inWindow?: boolean } = $props()
</script>

<div class="float-line" class:inwindow={inWindow} style={subsVars(subsNow.look)}>
  <div class="words" aria-live="off">
    <p class="now">{subsNow.line || '♪'}</p>
    <p class="next">{subsNow.next}</p>
  </div>
  <div class="ctl">
    <button class="iconbtn" aria-label={say(player.paused ? 'Play' : 'Pause')} onclick={() => player.toggle()}>
      <svg viewBox="0 0 16 16"><path d={player.paused ? 'M5 3.5v9l7-4.5z' : 'M4.5 3h2.5v10H4.5zM9 3h2.5v10H9z'} /></svg>
    </button>
    <button class="iconbtn" aria-label={say('Close floating lyrics')} onclick={() => subsNow.close()}><Icon name="close" /></button>
  </div>
</div>

<style>
  /* Dark in both themes, like the player's panels: it lies over other things. */
  .float-line { --text: #fff; --muted: rgba(255, 255, 255, 0.68); --hover: rgba(255, 255, 255, 0.08); display: flex; align-items: center; gap: 8px; padding: 8px 8px 8px 16px; background: #262624; color: #fff; }
  .float-line.inwindow { min-height: 100vh; box-sizing: border-box; }
  .words { flex: 1; min-width: 0; text-align: center; white-space: pre-line; overflow-wrap: anywhere; }
  p { margin: 4px 0; }
  .now { font-size: calc(17px * var(--cc-size, 1)); font-weight: 600; color: var(--cc-color, #fff); }
  .next { min-height: 1.4em; font-size: 13px; color: var(--muted); }
  .ctl { display: flex; flex-direction: column; flex: none; }
  .ctl .iconbtn { width: 40px; height: 40px; color: #fff; }
</style>
