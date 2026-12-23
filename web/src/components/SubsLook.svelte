<script lang="ts">
  import { msg } from '../lib/i18n.svelte'
  import { player } from '../lib/player.svelte'
  import { sfw } from '../lib/sfw.svelte'
  import { say } from '../lib/playerText.svelte'
  import { soundStore } from '../lib/soundStore.svelte'
  import { defaults, type SoundSettings } from '../lib/soundSettings'
  import { subsVars } from '../lib/subsLook'
  import SoundSlider from './SoundSlider.svelte'

  const look = $derived(soundStore.s.subs)
  const set = (p: Partial<SoundSettings['subs']>) => soundStore.set('subs', { ...look, ...p })
  const COLORS = [['#ffffff', msg('White')], ['#ffe27a', msg('Yellow')], ['#9fe3b4', msg('Green')], ['#a9d4ff', msg('Blue')], ['#c9c9c9', msg('Grey')]] as const
  const changed = $derived(JSON.stringify(look) !== JSON.stringify(defaults().subs))
  const picture = $derived(player.isVideo && player.current?.thumb && !player.privacy ? sfw.pic(player.current.thumb + '&v=512') : '')
</script>

<div class="view" style={subsVars(look)} aria-hidden="true">
  {#if picture}<img src={picture} alt="" onerror={(e) => ((e.currentTarget as HTMLElement).hidden = true)} />{/if}
  <div class="cc"><span>{say('Subtitles will look like this')}</span></div>
</div>
<SoundSlider label={say('Size')} value={look.size} text="{Math.round(look.size * 100)} %" min={0.6} max={2} step={0.05} oninput={(size) => set({ size })} />
<SoundSlider label={say('Height')} value={look.pos} text="{Math.round(look.pos)} %" min={0} max={88} oninput={(pos) => set({ pos })} start={say('Bottom')} end={say('Top')} />
<SoundSlider label={say('Dark box')} value={look.back} text={look.back === 0 ? say('None') : Math.round(look.back * 100) + ' %'} min={0} max={1} step={0.05} oninput={(back) => set({ back })} />
<div class="colors" role="group" aria-label={say('Colour')}>
  <span class="name">{say('Colour')}</span>
  {#each COLORS as [c, name] (c)}<button aria-pressed={look.color.toLowerCase() === c} aria-label={say(name)} title={say(name)} onclick={() => set({ color: c })}><i style="background:{c}"></i></button>{/each}
</div>
<div class="foot"><span>{say('Lyrics take the size, and the colour in full screen.')}</span><button class="btn" disabled={!changed} onclick={() => set(defaults().subs)}>{say('Reset')}</button></div>

<style>
  .view { position: relative; height: 150px; margin-bottom: 8px; border-radius: var(--radius); overflow: hidden; container-type: size; color: #fff;
    background: linear-gradient(180deg, #55606a, #7c7466 55%, #3a362f 56%, #24221f); }
  img { width: 100%; height: 100%; object-fit: cover; display: block; }
  /* The same as on the picture (PlayerStage), at the scale of this little one. */
  .cc { position: absolute; left: 4%; right: 4%; bottom: var(--cc-pos); transform: translateY(var(--cc-shift)); text-align: center; }
  .cc span { display: inline-block; padding: 1px 7px; border-radius: 3px; background: rgba(0, 0, 0, var(--cc-back)); color: var(--cc-color); font-size: calc(14px * var(--cc-size)); font-weight: 600; line-height: 1.3; text-shadow: 0 1px 2px #000, 0 0 3px rgba(0, 0, 0, 0.7); }
  .colors { display: flex; align-items: center; min-height: 48px; margin-right: -6px; }
  .name { flex: 1; font-size: 14px; font-weight: 500; }
  .colors button { display: grid; place-items: center; width: 40px; height: 40px; padding: 0; border: 0; border-radius: 50%; background: none; }
  i { width: 22px; height: 22px; border-radius: 50%; box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.25); }
  button[aria-pressed='true'] i { outline: 2px solid var(--accent); outline-offset: 3px; }
  .foot { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-top: 8px; font-size: 12px; color: var(--muted); }
</style>
