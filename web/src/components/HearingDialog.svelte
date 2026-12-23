<script lang="ts">
  import { msg } from '../lib/i18n.svelte'
  import { onDestroy, onMount } from 'svelte'
  import { player } from '../lib/player.svelte'
  import { fill } from '../lib/soundWords'
  import { say } from '../lib/playerText.svelte'
  import { locale } from '../lib/i18n.svelte'
  import { setOverlay } from '../lib/overlay'
  import { soundStore } from '../lib/soundStore.svelte'
  import { activeProfile, LIMIT_DEFAULT, LIMIT_MAX, PROFILES_MAX, type Profile, type SoundSettings } from '../lib/soundSettings'
  import { TestSound } from '../lib/testSound'
  import HearingChart from './HearingChart.svelte'
  import HearingMatch from './HearingMatch.svelte'
  import HearingTones, { type TonesResult } from './HearingTones.svelte'
  import Icon from './Icon.svelte'
  import SoundSlider from './SoundSlider.svelte'
  import Switch from './Switch.svelte'

  // Hearing correction: a profile per pair of earphones, and the steps that make one.
  let { onclose }: { onclose: () => void } = $props()

  type Step = 'home' | 'new' | 'check' | 'tones' | 'doubt' | 'centre' | 'quiet' | 'loud'
  const s = $derived(soundStore.s)
  const saved = $derived(activeProfile(s))
  let step = $state<Step>('home')
  let full = $state(true) // the whole test, or only centring
  let draft = $state.raw<Profile | null>(null)
  let unheard = $state.raw<TonesResult['unheard']>([])
  let blocked = $state(false) // the browser did not let a sound start
  let deleting = $state(false)

  let dlg: HTMLDialogElement
  let sound = $state.raw<TestSound | null>(null)
  const opener = document.activeElement as HTMLElement | null
  onMount(() => {
    // Out of the panel that opened it: that one is dark in both themes and closes on a press outside.
    document.querySelector('.app')?.append(dlg)
    setOverlay(true)
    dlg.showModal()
  })
  onDestroy(() => {
    setOverlay(false)
    player.setCompare(null)
    sound?.close()
    resume()
    dlg?.remove()
  })
  function closed() {
    onclose()
    opener?.focus?.({ preventScroll: true })
  }
  // Escape goes back to the overview first, so that a stray press doesn't end everything.
  function cancel(e: Event) {
    if (step === 'home') return
    e.preventDefault()
    home()
  }

  const setHearing = (p: Partial<SoundSettings['hearing']>) => soundStore.set('hearing', { ...s.hearing, ...p })
  const change = (p: Partial<Profile>) => saved && setHearing({ profiles: s.hearing.profiles.map((x) => (x.id === saved.id ? { ...x, ...p } : x)) })
  function keep(p: Profile) {
    const known = s.hearing.profiles.some((x) => x.id === p.id)
    setHearing({ on: true, active: p.id, profiles: known ? s.hearing.profiles.map((x) => (x.id === p.id ? p : x)) : [...s.hearing.profiles, p] })
  }
  function remove() {
    if (!saved) return
    const rest = s.hearing.profiles.filter((x) => x.id !== saved.id)
    setHearing({ profiles: rest, active: rest[0]?.id ?? null })
    deleting = false
  }

  function home() {
    sound?.hush()
    sound?.stopNoise()
    step = 'home'
    draft = null
    resume()
  }
  let held = false // paused for a test; it goes on afterwards, so the result can be compared at once
  function resume() {
    if (held && player.paused) player.toggle()
    held = false
  }
  // begin: the first press that needs a sound. What plays is paused, or nothing could be heard.
  async function begin(next: Step) {
    if (!player.paused) {
      player.toggle()
      held = true
    }
    player.setCompare(null)
    sound ??= new TestSound()
    blocked = !(await sound.ready())
    if (!blocked) step = next
  }
  let name = $state('')
  function create(whole: boolean) {
    full = whole
    draft = { id: Date.now().toString(36) + Math.random().toString(36).slice(2, 6), name: name.trim() || say('My earphones'), at: Date.now(), left: {}, right: {}, centreDb: 0, strength: 100, limitDb: LIMIT_DEFAULT, quietDb: null, loudDb: null }
    void begin('check')
  }
  function again(whole: boolean, to: Step) {
    if (!saved) return
    full = whole
    draft = saved
    void begin(to)
  }
  let last: TonesResult | null = null
  function tonesDone(r: TonesResult) {
    last = r
    unheard = r.unheard
    if (r.sure) useTones()
    else step = 'doubt'
  }
  function useTones() {
    if (draft && last) draft = { ...draft, left: last.left, right: last.right, at: Date.now() }
    step = 'centre'
  }
  function centred(centreDb: number) {
    if (draft) keep({ ...draft, centreDb, at: Date.now() })
    home()
  }
  let quietDb = $state(0)
  function comfort(which: 'quiet' | 'loud', lufs: number) {
    if (which === 'quiet') {
      quietDb = lufs
      step = 'loud'
      return
    }
    if (draft) keep({ ...draft, quietDb, loudDb: lufs })
    home()
  }

  const canCompare = $derived(!!player.info && player.info.mode !== 'unsupported' && !!saved && !player.paused)
  const compare = $derived(player.compare ?? (s.hearing.on ? 'with' : 'without'))
  const kind = (p: Profile) => {
    const day = new Date(p.at).toLocaleDateString(locale(), { day: 'numeric', month: 'short', year: 'numeric' })
    return `${say(Object.keys(p.left).length ? 'Full test' : 'Centred')}, ${day}`
  }
  const TITLES: Record<Step, string> = { home: msg('Hearing'), new: msg('New earphones'), check: msg('Before you start'), tones: msg('Listen for the tones'), doubt: msg('Not quite sure'), centre: msg('Centre the sound'), quiet: msg('Quietest you hear clearly'), loud: msg('Loudest that is comfortable') }
</script>

{#snippet starting()}
  <label class="named"><span>{say('Earphones')}</span><input class="field" maxlength="60" placeholder={say('My earphones')} bind:value={name} /></label>
  <div class="ways">
    <button class="btn primary" onclick={() => create(true)}>{say('Start the full test')}</button>
    <button class="btn" onclick={() => create(false)}>{say('Only centre the sound')}</button>
  </div>
  <p class="hint">{say('The full test takes about 5 minutes and evens out each pitch. Centring takes a minute and evens out the two sides.')}</p>
{/snippet}

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-labelledby="hearing-title" onclose={closed} oncancel={cancel} onclick={(e) => { if (e.target === dlg && step === 'home') dlg.close() }}>
  <div class="win">
    <header>
      {#if step !== 'home'}<button class="iconbtn" aria-label={say('Back')} onclick={home}><Icon name="left" /></button>{/if}
      <h2 id="hearing-title">{say(TITLES[step])}</h2>
      {#if step === 'home' && saved}<Switch on={s.hearing.on} label={say('Hearing correction')} onchange={(on) => { player.setCompare(null); setHearing({ on }) }} />{/if}
      <button class="iconbtn" aria-label={say('Close')} onclick={() => dlg.close()}><Icon name="close" /></button>
    </header>

    <div class="body" class:step={step !== 'home' && step !== 'new'}>
      {#if blocked}<p class="bad" role="alert">{say('The browser did not let the sound start. Press the button once more.')}</p>{/if}
      {#if step === 'new' || (step === 'home' && !saved && !s.hearing.profiles.length)}
        <p class="lead">{say('When one ear hears less than the other, voices drift to one side. A short test evens that out for each pair of earphones.')}</p>
        {@render starting()}
      {:else if step === 'home'}
        <div class="profiles" role="radiogroup" aria-label={say('Earphones')}>
          {#each s.hearing.profiles as p (p.id)}
            <button role="radio" aria-checked={p.id === saved?.id} onclick={() => { player.setCompare(null); deleting = false; unheard = []; setHearing({ active: p.id }) }}>
              <span class="dot"></span><span class="nm">{p.name || say('My earphones')}</span><span class="when">{kind(p)}</span>
            </button>
          {/each}
          {#if s.hearing.profiles.length < PROFILES_MAX}
            <button class="add" onclick={() => { name = ''; step = 'new' }}><Icon name="plus" size={14} />{say('Add earphones')}</button>
          {/if}
        </div>

        {#if saved}
          <div class="fade" class:off={!s.hearing.on && !player.compare}>
            <HearingChart profile={saved} />
          </div>
          {#if unheard.length}<p class="hint">{say('One ear did not hear every tone. Those tones are left out of the correction; a hearing check is a good idea.')}</p>{/if}
          <div class="compare">
            <div class="seg" role="group" aria-label={say('Compare')}>
              <button aria-pressed={compare === 'with'} disabled={!canCompare} onclick={() => player.setCompare('with')}>{say('With|hearing')}</button>
              <button aria-pressed={compare === 'without'} disabled={!canCompare} onclick={() => player.setCompare('without')}>{say('Without|hearing')}</button>
            </div>
            <span class="hint">{say(canCompare ? 'Both are equally loud, so you hear only the difference.' : 'Play something to compare with and without.')}</span>
          </div>
          <SoundSlider label={say('Strength')} value={saved.strength} text="{saved.strength} %" min={0} max={100} step={5} oninput={(strength) => change({ strength })} />
          <div class="line">
            <div><b>{say('Comfort range')}</b><span class="hint">{saved.quietDb === null || saved.loudDb === null ? say('Set it, and works are matched to what is comfortable for you.') : fill(say('Set, {n} dB from quiet to loud. Works are matched to it.'), { n: Math.round(saved.loudDb - saved.quietDb) })}</span></div>
            <button class="btn" onclick={() => again(true, 'quiet')}>{say(saved.quietDb === null ? 'Set' : 'Change')}</button>
          </div>
          {#if saved.quietDb !== null}
            <div class="line">
              <div><b>{say('Same loudness for every work')}</b></div>
              <Switch on={s.match.on} label={say('Same loudness for every work')} onchange={(on) => soundStore.set('match', { ...s.match, on })} />
            </div>
          {/if}
          <details>
            <summary>{say('More')}<Icon name="chevron" size={14} /></summary>
            <label class="named"><span>{say('Name')}</span><input class="field" maxlength="60" value={saved.name} onchange={(e) => change({ name: e.currentTarget.value.trim() })} /></label>
            <SoundSlider label={say('Turn an ear down by at most')} value={saved.limitDb} text="{saved.limitDb} dB" min={0} max={LIMIT_MAX} step={0.5} oninput={(limitDb) => change({ limitDb })} />
            <div class="ways">
              <button class="btn" onclick={() => again(true, 'check')}>{say('Test again')}</button>
              <button class="btn" onclick={() => again(false, 'centre')}>{say('Centre again')}</button>
              {#if deleting}<button class="btn danger" onclick={remove}>{say('Delete for good')}</button><button class="btn" onclick={() => (deleting = false)}>{say('Keep')}</button>
              {:else}<button class="btn danger" onclick={() => (deleting = true)}>{say('Delete')}</button>{/if}
            </div>
          </details>
        {/if}
      {:else if step === 'check' && sound}
        <p class="lead">{say('Put your earphones on in a quiet room and leave the volume of your device where you usually have it.')}</p>
        <div class="sides">
          <button onclick={() => sound?.play({ ear: 'left', hz: 1000, db: -38, silent: false })}><b>{say('Left')}</b><span>{say('Play a tone')}</span></button>
          <button onclick={() => sound?.play({ ear: 'right', hz: 1000, db: -38, silent: false })}><b>{say('Right')}</b><span>{say('Play a tone')}</span></button>
        </div>
        <p class="hint">{say('If a tone comes from the other side, swap your earphones.')}</p>
        <button class="btn primary main" onclick={() => (step = full ? 'tones' : 'centre')}>{say('Continue')}</button>
      {:else if step === 'tones' && sound}
        <HearingTones {sound} ondone={tonesDone} />
      {:else if step === 'doubt'}
        <p class="lead">{say('Several presses came while no tone was playing, so the result may be off.')}</p>
        <div class="ways">
          <button class="btn primary" onclick={() => (step = 'tones')}>{say('Test again')}</button>
          <button class="btn" onclick={useTones}>{say('Use it anyway')}</button>
        </div>
      {:else if draft && sound && (step === 'centre' || step === 'quiet' || step === 'loud')}
        {#key step}<HearingMatch {sound} {step} profile={draft} above={quietDb} ondone={(v) => (step === 'centre' ? centred(v) : comfort(step === 'quiet' ? 'quiet' : 'loud', v))} />{/key}
      {/if}
      {#if step === 'home' || step === 'new'}<p class="note">{say('This is not a medical test. If your ears differ, or something changed suddenly, have your hearing checked.')}</p>{/if}
    </div>
  </div>
</dialog>

<style>
  dialog {
    width: min(480px, calc(100vw - 32px)); height: fit-content; max-height: min(760px, calc(100dvh - 32px)); padding: 0; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius-lg);
    background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); backdrop-filter: blur(2px); }
  .win { display: flex; flex-direction: column; max-height: inherit; }
  header { flex: none; display: flex; align-items: center; gap: 8px; min-height: 60px; padding: 10px 12px 6px 24px; }
  header:has(.iconbtn:first-child) { padding-left: 14px; }
  h2 { flex: 1; margin: 0; font: 600 18px/1.25 var(--font-display); letter-spacing: -0.01em; }
  header .iconbtn { width: 40px; height: 40px; }
  .body { overflow-y: auto; padding: 4px 24px 24px; min-height: 0; }
  .lead { margin: 0 0 20px; font-size: 14px; line-height: 1.5; color: var(--text); text-wrap: pretty; }
  .hint { margin: 0; font-size: 13px; line-height: 1.45; color: var(--muted); text-wrap: pretty; }
  .bad { margin: 0 0 14px; font-size: 13px; color: var(--danger); }
  .note { margin: 22px 0 0; padding-top: 14px; border-top: 1px solid var(--border); font-size: 12px; line-height: 1.5; color: var(--muted); }
  .named { display: grid; gap: 6px; margin-bottom: 14px; font-size: 13px; font-weight: 500; color: var(--muted); }
  .named .field { height: 40px; font-size: 14px; color: var(--text); }
  .ways { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 14px; }
  .btn { min-height: 40px; }
  .btn.danger { color: var(--danger); }
  .main { display: flex; justify-content: center; width: 100%; height: 46px; margin-top: 24px; }

  .profiles { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; margin: 0 -10px 18px; }
  .profiles button { display: flex; align-items: center; gap: 12px; min-height: 46px; padding: 0 12px 0 10px; border: 0; border-radius: var(--radius); background: none; text-align: left; font-size: 14px; }
  .profiles button:hover { background: var(--hover); }
  .dot { flex: none; width: 18px; height: 18px; border-radius: 50%; border: 1.5px solid var(--border-strong); transition: border 0.15s var(--ease); }
  [aria-checked='true'] .dot { border: 6px solid var(--accent); }
  .nm { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
  .when { flex: none; font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .add { color: var(--muted); }
  .add :global(.ic) { margin: 0 2px; }
  .fade { transition: opacity 0.2s var(--ease); }
  .fade.off { opacity: 0.4; }
  .compare { display: flex; align-items: center; gap: 14px; margin: 16px 0 6px; }
  .seg { flex: none; display: flex; padding: 3px; border-radius: 999px; background: var(--hover); box-shadow: inset 0 0 0 1px var(--border); }
  .seg button { min-height: 36px; padding: 0 16px; border: 0; border-radius: 999px; background: none; font-size: 13px; font-weight: 500; color: var(--muted); }
  .seg button[aria-pressed='true'] { background: var(--selected); color: var(--text); }
  .line { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-height: 48px; padding: 10px 0; border-top: 1px solid var(--border); }
  .line div { display: grid; gap: 2px; }
  .line b { font-size: 14px; font-weight: 500; }
  details { border-top: 1px solid var(--border); }
  summary { display: flex; align-items: center; justify-content: space-between; min-height: 48px; font-size: 14px; font-weight: 500; cursor: pointer; list-style: none; }
  summary::-webkit-details-marker { display: none; }
  summary :global(.ic) { color: var(--muted); transition: transform 0.2s var(--ease-out); }
  details[open] summary :global(.ic) { transform: rotate(90deg); }
  details .ways { margin: 8px 0 0; }
  .sides { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin-bottom: 14px; }
  .sides button { display: grid; gap: 4px; justify-items: center; padding: 22px 0; border: 1px solid var(--border-strong); border-radius: var(--radius); background: none; }
  .sides button:hover { background: var(--hover); }
  .sides button:active { background: var(--selected); }
  .sides b { font-size: 16px; font-weight: 600; }
  .sides span { font-size: 13px; color: var(--muted); }
  @media (max-width: 639px) {
    dialog { width: 100vw; max-width: none; margin: auto 0 0; max-height: calc(100dvh - 24px); border-width: 1px 0 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0; animation: sheet-up 0.3s var(--ease-out); }
    .body { padding: 4px 20px calc(24px + var(--safe-bottom)); }
    header { padding-left: 20px; }
    .ways .btn { flex: 1 1 auto; justify-content: center; }
    .line .btn { flex: none; }
  }
  @keyframes sheet-up { from { translate: 0 100%; } }
</style>
