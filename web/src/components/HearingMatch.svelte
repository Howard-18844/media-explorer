<script lang="ts">
  import { msg } from '../lib/i18n.svelte'
  import { onMount, untrack } from 'svelte'
  import { player } from '../lib/player.svelte'
  import { fill } from '../lib/soundWords'
  import { say } from '../lib/playerText.svelte'
  import { soundStore } from '../lib/soundStore.svelte'
  import { chainFor } from '../lib/soundMath'
  import { defaults, LIMIT_MAX, type Profile, type SoundSettings } from '../lib/soundSettings'
  import { NOISE_LUFS, type TestSound } from '../lib/testSound'
  import SoundSlider from './SoundSlider.svelte'

  // Steps answered with a slider while a soft noise plays: where the middle is, and how quiet and
  // how loud is still good.
  let { sound, step, profile, above, ondone }: {
    sound: TestSound
    step: 'centre' | 'quiet' | 'loud'
    profile: Profile
    above: number // LUFS already chosen as the quietest
    ondone: (v: number) => void
  } = $props()

  const TEXT = {
    centre: msg('You hear a soft pulsing noise. Close your eyes and move it until it sits exactly in the middle of your head.'),
    quiet: msg('Move the slider down until the sound is only just clear, not merely noticeable.'),
    loud: msg('Move the slider up slowly and stop at the loudest you would still enjoy for an hour.'),
  }
  const LISTEN_DB = -26 // LUFS while centring: an ordinary listening level
  // Each step mounts this anew, so where it begins is worked out once.
  const range = untrack(() => {
    const low = Math.ceil(above) + 4
    if (step === 'quiet') return { min: -65, max: -25, start: profile.quietDb ?? -45 }
    if (step === 'loud') return { min: low, max: -12, start: Math.min(-14, low + 6) }
    return { min: -profile.limitDb, max: profile.limitDb, start: profile.centreDb }
  })
  let v = $state(Math.max(range.min, Math.min(range.max, range.start)))

  // Centring hears the correction alone; the levels are judged through all of the sound settings,
  // the way works will be heard.
  function settings(): SoundSettings {
    const p = step === 'centre' ? { ...profile, centreDb: v, strength: 100 } : profile
    const hearing = { on: true, active: p.id, profiles: [p] }
    return step === 'centre' ? { ...defaults(), hearing } : { ...soundStore.s, match: { on: false, adjustDb: 0 }, hearing }
  }
  const volumeDb = 20 * Math.log10(Math.max(0.05, Math.min(player.volume, player.maxVolume)))
  const db = () => (step === 'centre' ? LISTEN_DB : v) - NOISE_LUFS + volumeDb
  function set(n: number) {
    v = n
    sound.setNoise(chainFor(settings()), db())
  }
  onMount(() => {
    sound.startNoise(chainFor(settings()), db(), step === 'centre')
    return () => sound.stopNoise()
  })
  const side = $derived(v === 0 ? say('Middle') : fill(say(v > 0 ? '{n} dB to the right' : '{n} dB to the left'), { n: Math.abs(v) }))
</script>

<p>{say(TEXT[step])}</p>
{#if step === 'centre'}
  <SoundSlider label={say('Position|hearing')} value={v} text={side} min={range.min} max={range.max} step={0.5} zero={0} start={say('Left')} end={say('Right')} oninput={set} />
  {#if profile.limitDb < LIMIT_MAX && Math.abs(v) >= profile.limitDb}<p class="hint">{say('This is as far as it goes. You can allow up to 10 dB under More, but have your hearing checked first.')}</p>{/if}
{:else}
  <SoundSlider label={say('Level|hearing')} value={v} text="{Math.round(v)} LUFS" min={range.min} max={range.max} step={1} start={say('Quieter')} end={say('Louder')} oninput={set} />
{/if}
<button class="btn primary" onclick={() => ondone(v)}>{say(step === 'centre' ? 'It is in the middle' : step === 'quiet' ? 'This is the quietest' : 'This is the loudest')}</button>

<style>
  p { margin: 0 0 18px; font-size: 14px; line-height: 1.5; color: var(--text); text-wrap: pretty; }
  .hint { margin: 4px 0 0; font-size: 13px; color: var(--muted); }
  .btn { display: flex; justify-content: center; width: 100%; height: 46px; margin-top: 24px; }
</style>
