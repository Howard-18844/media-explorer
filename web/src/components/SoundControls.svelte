<script lang="ts" module>
  export type SoundView = 'main' | 'eq' | 'skip' | 'limits'
  export const SOUND_TITLES: Record<SoundView, string> = { main: msg('Sound'), eq: msg('Equaliser'), skip: msg('Skip lengths'), limits: msg('Boost and limit') }
</script>

<script lang="ts">
  import { msg, t } from '../lib/i18n.svelte'
  import { player } from '../lib/player.svelte'
  import { fill, PRESETS } from '../lib/soundWords'
  import { say } from '../lib/playerText.svelte'
  import { soundStore } from '../lib/soundStore.svelte'
  import { activeProfile, BALANCE_MAX } from '../lib/soundSettings'
  import { SILENCE_LENGTHS } from '../lib/silence'
  import { fmtTime } from '../lib/time'
  import EqEditor from './EqEditor.svelte'
  import HearingDialog from './HearingDialog.svelte'
  import Icon from './Icon.svelte'
  import SoundSlider from './SoundSlider.svelte'
  import Switch from './Switch.svelte'

  // Everything about the sound in one list; what takes more room opens one level down.
  // lasting: in the settings window, without the volume and the loop, which belong to what plays here.
  let { view = $bindable('main'), lasting = false }: { view?: SoundView; lasting?: boolean } = $props()
  const s = $derived(soundStore.s)
  const pct = (v: number) => Math.round(v * 100) + ' %'
  const balance = $derived(s.balanceDb === 0 ? say('Centre') : fill(say(s.balanceDb > 0 ? 'Right {n} dB louder' : 'Left {n} dB louder'), { n: Math.abs(s.balanceDb) }))
  const eqName = $derived(!s.eq.on || s.eq.preset === 'flat' ? say('Off') : say(s.eq.preset === 'custom' ? 'Your own' : PRESETS[s.eq.preset]))
  const profile = $derived(activeProfile(s))
  const limits = $derived(player.boost > 1 ? pct(player.boost) : s.volumeCap < 1 ? fill(say('Up to {n}'), { n: pct(s.volumeCap) }) : say('Off'))
  const loop = $derived(player.loop)
  const work = $derived(player.workLoudness)
  const matchHint = $derived(!s.match.on || !work ? say('Loud works are turned down to match the others.')
    : work.lufs === null ? (work.measured < work.total ? fill(say('This work is not measured yet ({a} of {b}). That happens while nobody uses the app.'), { a: work.measured, b: work.total }) : say('There is nothing to measure in this work.'))
    : player.matchDb < 0 ? fill(say('This work is turned down by {n} dB.'), { n: Math.abs(player.matchDb).toFixed(1) }) : say('This work is quiet enough and stays as it is.'))
  let hearing = $state(false)
  const STEPS = [5, 10, 15, 30, 60]
  function setSkip(side: 'back' | 'forward', n: number) {
    if (n >= 1) soundStore.set('skip', { ...s.skip, [side]: n })
  }
</script>

{#snippet link(label: string, value: string, go: () => void, on = false)}
  <button class="link" onclick={go}><span>{label}</span><span class="val" class:on>{value}</span><Icon name="chevron" size={14} /></button>
{/snippet}

{#if view === 'main'}
  <div class="group">
    {#if !lasting}<SoundSlider label={say('Volume')} value={player.muted ? 0 : player.volume} text={player.muted ? say('Muted') : pct(player.volume)} min={0} max={player.maxVolume} step={0.01} oninput={(v) => player.setVolume(v)} />{/if}
    <SoundSlider label={say('Balance')} value={s.balanceDb} text={balance} min={-BALANCE_MAX} max={BALANCE_MAX} step={0.5} zero={0} hold={1} start={say('Left')} end={say('Right')} oninput={(v) => soundStore.set('balanceDb', v)} />
  </div>
  <div class="group">
    {@render link(say('Equaliser'), eqName, () => (view = 'eq'), s.eq.on && s.eq.preset !== 'flat')}
    {@render link(say('Hearing'), profile ? (s.hearing.on ? profile.name || say('My earphones') : say('Off')) : say('Set up'), () => (hearing = true), !!profile && s.hearing.on)}
    {@render link(say('Boost and limit'), limits, () => (view = 'limits'), player.boost > 1)}
  </div>
  <div class="group">
    <div class="line"><span>{say('Same loudness for every work')}</span><Switch on={s.match.on} label={say('Same loudness for every work')} onchange={(on) => soundStore.set('match', { ...s.match, on })} /></div>
    <p class="hint">{matchHint}</p>
    {#if s.match.on}
      <SoundSlider label={say('Aim')} value={s.match.adjustDb} text={s.match.adjustDb === 0 ? say('Normal') : fill(say(s.match.adjustDb > 0 ? '{n} dB louder' : '{n} dB quieter'), { n: Math.abs(s.match.adjustDb) })} min={-12} max={12} zero={0} hold={0.5} start={say('Quieter')} end={say('Louder')} oninput={(v) => soundStore.set('match', { ...s.match, adjustDb: v })} />
    {/if}
  </div>
  <div class="group">
    <div class="line"><span>{say('Skip long silences')}</span><Switch on={s.silence.on} label={say('Skip long silences')} onchange={(on) => soundStore.set('silence', { ...s.silence, on })} /></div>
    <p class="hint">{say('In songs and voice works. Not in videos, or in files played without the server.')}</p>
    {#if s.silence.on}
      <div class="pills silences">
        {#each SILENCE_LENGTHS as n (n)}<button type="button" aria-pressed={s.silence.s === n} onclick={() => soundStore.set('silence', { ...s.silence, s: n })}>{fill(say('Over {n} s'), { n })}</button>{/each}
      </div>
    {/if}
  </div>
  <div class="group last">
    {#if player.current && !lasting}
      <div class="line">
        <span>{say('A-B loop')}</span>
        {#if loop}<button class="clear" aria-label={say('Remove the loop')} onclick={() => player.clearLoop()}><Icon name="close" size={14} /></button><Switch on={loop.on} label={say('A-B loop')} onchange={() => player.toggleLoop()} />{/if}
      </div>
      <div class="ab">
        <button class:set={!!loop || player.loopFrom !== null} onclick={() => player.setA()}><b>{t('A')}</b> <span>{loop ? fmtTime(loop.a * 1000) : player.loopFrom !== null ? fmtTime(player.loopFrom * 1000) : say('Start here')}</span></button>
        <button class:set={!!loop} disabled={!player.canB} onclick={() => player.setB()}><b>{t('B')}</b> <span>{loop ? fmtTime(loop.b * 1000) : say('End here')}</span></button>
      </div>
    {/if}
    {@render link(say('Skip lengths'), fill(say('{a} s back, {b} s forward'), { a: s.skip.back, b: s.skip.forward }), () => (view = 'skip'))}
  </div>
{:else if view === 'eq'}
  <EqEditor />
{:else if view === 'skip'}
  {#each [['back', t('Skip back')], ['forward', t('Skip forward')]] as const as [side, name] (side)}
    <fieldset>
      <legend>{say(name)}</legend>
      <div class="pills">
        {#each STEPS as n (n)}<button aria-pressed={s.skip[side] === n} onclick={() => setSkip(side, n)}>{n} {say('s')}</button>{/each}
      </div>
      <label class="own"><span>{say('Another length')}</span><input class="field" type="number" inputmode="numeric" min="1" max="600" value={s.skip[side]} aria-label="{say(name)}: {say('your own length in seconds')}"
          onchange={(e) => { setSkip(side, Math.round(Number(e.currentTarget.value))); e.currentTarget.value = String(soundStore.s.skip[side]) }} />{say('s')}</label>
    </fieldset>
  {/each}
  <p class="hint">{say('Used by the buttons, the arrow keys, double taps and headset buttons.')}</p>
{:else}
  <fieldset disabled={s.volumeCap < 1}>
    <legend>{say('Louder than 100 %')}</legend>
    <div class="pills">{#each [1, 1.5, 2, 3] as b (b)}<button aria-pressed={player.boost === b} onclick={() => player.setBoost(b)}>{b === 1 ? say('Off') : pct(b)}</button>{/each}</div>
  </fieldset>
  <p class="hint">{say(s.volumeCap < 1 ? 'Not possible while the volume is limited.' : 'For very quiet recordings. It is off again the next time, so nothing starts too loud.')}</p>
  <div class="sep"></div>
  <SoundSlider label={say('Volume limit')} value={s.volumeCap} text={s.volumeCap === 1 ? say('None') : pct(s.volumeCap)} min={0.1} max={1} step={0.05} oninput={(v) => soundStore.set('volumeCap', Math.round(v * 100) / 100)} />
  <p class="hint">{say('The volume here never goes above this, on all your devices.')}</p>
{/if}

{#if hearing}<HearingDialog onclose={() => (hearing = false)} />{/if}

<style>
  .group { padding: 6px 0; border-bottom: 1px solid var(--border); }
  .group:first-child { padding-top: 0; }
  .group.last { border-bottom: 0; padding-bottom: 0; }
  .line, .link { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 44px; font-size: 14px; font-weight: 500; }
  .line > span { flex: 1; }
  .link { padding: 0; border: 0; background: none; color: inherit; text-align: left; border-radius: var(--radius-sm); }
  .link :global(.ic) { color: var(--muted); transition: transform 0.2s var(--ease-out); }
  .link:hover :global(.ic) { transform: translateX(2px); color: var(--text); }
  .link > span:first-child { flex: none; }
  .val { flex: 1; min-width: 0; text-align: right; font-weight: 400; font-size: 13px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-variant-numeric: tabular-nums; }
  .val.on { color: var(--accent); }
  .hint { margin: 0 0 8px; font-size: 12px; line-height: 1.45; color: var(--muted); text-wrap: pretty; }
  .line + .hint { margin-top: -4px; padding-right: 56px; }
  .ab { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; margin: 2px 0 8px; }
  .ab button { display: flex; align-items: center; gap: 10px; height: 42px; padding: 0 14px; border: 1px solid var(--border-strong); border-radius: var(--radius); background: none; color: inherit; font-size: 13px; }
  .ab button:hover:not(:disabled) { background: var(--hover); }
  .ab b { font-weight: 600; color: var(--muted); }
  .ab .set b { color: var(--accent); }
  .ab .set:disabled { opacity: 1; }
  .ab span { font-variant-numeric: tabular-nums; }
  .clear { display: grid; place-items: center; width: 40px; height: 40px; margin: -4px; border: 0; border-radius: 50%; background: none; color: var(--muted); }
  .clear:hover { background: var(--hover); color: var(--text); }
  fieldset { margin: 0; padding: 0; border: 0; min-width: 0; transition: opacity 0.15s var(--ease); }
  fieldset + fieldset { margin-top: 18px; }
  fieldset:disabled button { opacity: 0.4; }
  legend { padding: 0; margin: 4px 0 8px; font-size: 14px; font-weight: 500; }
  .pills { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .pills button { min-height: 36px; min-width: 52px; padding: 0 12px; border: 1px solid var(--border-strong); border-radius: 999px; background: none; color: inherit; font-size: 13px; font-variant-numeric: tabular-nums; }
  .pills button:hover:not(:disabled) { background: var(--hover); }
  .pills button[aria-pressed='true'] { background: var(--accent); border-color: transparent; color: var(--accent-fg); font-weight: 600; }
  .own { display: flex; align-items: center; gap: 8px; min-height: 44px; margin-top: 6px; color: var(--muted); font-size: 13px; }
  .own span { flex: 1; }
  .field { width: 64px; height: 36px; text-align: right; font-variant-numeric: tabular-nums; }
  fieldset + .hint { margin-top: 12px; }
  .silences { padding-bottom: 4px; }
  .sep { height: 1px; margin: 12px 0 6px; background: var(--border); }
  @media (pointer: coarse) { .pills button, .field { min-height: 40px; } }
</style>
