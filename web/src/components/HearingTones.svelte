<script lang="ts" module>
  import type { HearingTest } from '../lib/hearing'
  export type TonesResult = Pick<HearingTest, 'left' | 'right' | 'unheard' | 'sure'>
</script>

<script lang="ts">
  import { onMount } from 'svelte'
  import { ANSWER_MS, HearingTest as Test, toneMs } from '../lib/hearing'
  import { say } from '../lib/playerText.svelte'
  import type { TestSound } from '../lib/testSound'

  // One big button. It must not show when a tone plays, or eyes would answer instead of ears.
  let { sound, ondone }: { sound: TestSound; ondone: (r: TonesResult) => void } = $props()
  const test = new Test()
  let done = $state(0)
  let paused = $state(false)
  let pressed = $state(false)
  let phase: 'gap' | 'tone' = 'gap'
  let timer: ReturnType<typeof setTimeout> | undefined

  function next() {
    clearTimeout(timer)
    const r = test.round()
    if (!r) return ondone({ left: test.left, right: test.right, unheard: test.unheard, sure: test.sure })
    phase = 'gap'
    timer = setTimeout(() => {
      phase = 'tone'
      sound.play(r)
      timer = setTimeout(() => answer(false), toneMs + ANSWER_MS)
    }, r.gapMs)
  }
  function answer(heard: boolean) {
    sound.hush()
    test.answer(heard)
    done = test.step
    next()
  }
  function press() {
    if (paused) return
    pressed = true
    setTimeout(() => (pressed = false), 180)
    if (phase === 'tone') answer(true)
    else {
      test.early()
      next() // the wait starts anew, so guessing gains nothing
    }
  }
  function pause(on: boolean) {
    paused = on
    clearTimeout(timer)
    sound.hush()
    if (!on) next()
  }
  onMount(() => {
    next()
    const away = () => { if (document.hidden && !paused) pause(true) }
    document.addEventListener('visibilitychange', away)
    return () => {
      document.removeEventListener('visibilitychange', away)
      clearTimeout(timer)
      sound.hush()
    }
  })
  function key(e: KeyboardEvent) {
    const button = (e.target as Element).closest?.('button')
    if ((e.key !== ' ' && e.key !== 'Enter') || e.repeat || (button && !button.classList.contains('hear'))) return
    e.preventDefault()
    press()
  }
</script>

<svelte:window onkeydown={key} />

<p>{say('Press whenever you hear a tone, even a very faint one. Long silences belong to it.')}</p>
<div class="pad">
  <button class="hear" class:pressed disabled={paused} onpointerdown={(e) => { if (!e.button) press() }}>{say(paused ? 'Paused' : 'I hear it')}</button>
</div>
<div class="foot">
  <progress max={test.steps} value={done} aria-label={say('Progress')}></progress>
  <span>{done} / {test.steps}</span>
  <button class="btn" onclick={() => pause(!paused)}>{say(paused ? 'Go on' : 'Pause')}</button>
</div>

<style>
  p { margin: 0; font-size: 14px; line-height: 1.5; color: var(--muted); text-wrap: pretty; }
  .pad { display: grid; place-items: center; padding: 34px 0; }
  .hear {
    width: 208px; height: 208px; border-radius: 50%; border: 1px solid var(--border-strong); font-size: 18px; font-weight: 600; touch-action: manipulation; user-select: none; -webkit-user-select: none;
    background: radial-gradient(circle at 50% 32%, var(--surface-3), var(--surface)); box-shadow: var(--shadow), inset 0 1px 0 rgba(255, 255, 255, 0.08), inset 0 0 0 9px var(--surface), inset 0 0 0 10px var(--border-strong);
    transition: transform 0.18s var(--ease-out), border-color 0.18s var(--ease);
  }
  .hear.pressed { transform: scale(0.965); border-color: var(--accent); transition-duration: 0.04s; }
  .foot { display: flex; align-items: center; gap: 12px; }
  .foot span { font-size: 13px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .btn { min-height: 40px; }
  progress { appearance: none; flex: 1; height: 4px; border: 0; border-radius: 4px; overflow: hidden; background: var(--border-strong); }
  progress::-webkit-progress-bar { background: var(--border-strong); }
  progress::-webkit-progress-value { background: var(--accent); }
  progress::-moz-progress-bar { background: var(--accent); }
</style>
