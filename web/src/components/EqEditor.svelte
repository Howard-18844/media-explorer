<script lang="ts">
  import { say } from '../lib/playerText.svelte'
  import { soundStore } from '../lib/soundStore.svelte'
  import { EQ_HZ, EQ_MAX, eqGains, type EqPreset } from '../lib/soundSettings'
  import { bandsDb, fitBands } from '../lib/soundMath'
  import Switch from './Switch.svelte'
  import { PRESETS, hzText } from '../lib/soundWords'

  // The curve is what the ten filters really do together. A finger anywhere on it takes the nearest
  // band; for the keyboard there is a slider behind every point.
  const eq = $derived(soundStore.s.eq)
  const gains = $derived(eqGains({ ...eq, on: true }))
  const filters = $derived(fitBands(EQ_HZ, gains, 48000))
  let width = $state(320)
  const H = 168, PAD = 14
  const x = (f: number) => PAD + 6 + (Math.log2(f / EQ_HZ[0]) / Math.log2(EQ_HZ[9] / EQ_HZ[0])) * (width - 2 * PAD - 12)
  const y = (db: number) => H / 2 - (db / EQ_MAX) * (H / 2 - PAD)
  const path = $derived.by(() => {
    const pts: string[] = []
    for (let i = 0; i <= 90; i++) {
      const f = 24 * 850 ** (i / 90)
      pts.push(`${x(f).toFixed(1)} ${y(Math.max(-EQ_MAX - 2, Math.min(EQ_MAX + 2, bandsDb(f, EQ_HZ, filters, 48000)))).toFixed(1)}`)
    }
    return 'M' + pts.join('L')
  })
  const area = $derived(`${path}L${x(24 * 850)} ${y(0)}L${x(24)} ${y(0)}Z`)

  let band = $state(-1) // held or focused
  let plot: HTMLDivElement
  const sign = (n: number) => (n > 0 ? '+' : n < 0 ? '−' : '') + Math.abs(n).toFixed(1) + ' dB'

  function setBand(i: number, db: number) {
    const custom = [...gains]
    custom[i] = Math.abs(db) < 0.4 ? 0 : Math.round(db * 2) / 2
    soundStore.set('eq', { on: true, preset: 'custom', custom })
  }
  const dbAt = (e: PointerEvent) => ((H / 2 - (e.clientY - plot.getBoundingClientRect().top)) / (H / 2 - PAD)) * EQ_MAX
  function down(e: PointerEvent) {
    if (e.button) return
    const px = e.clientX - plot.getBoundingClientRect().left
    band = EQ_HZ.reduce((best, f, i) => (Math.abs(x(f) - px) < Math.abs(x(EQ_HZ[best]) - px) ? i : best), 0)
    plot.setPointerCapture(e.pointerId)
    // Only near a point it is taken at once; elsewhere it follows when the finger moves.
    if (Math.abs(y(gains[band]) - (H / 2 - (dbAt(e) / EQ_MAX) * (H / 2 - PAD))) > 26) setBand(band, dbAt(e))
  }
  function move(e: PointerEvent) {
    if (band >= 0 && plot.hasPointerCapture(e.pointerId)) setBand(band, Math.max(-EQ_MAX, Math.min(EQ_MAX, dbAt(e))))
  }
  const pick = (p: EqPreset) => soundStore.set('eq', { ...eq, on: true, preset: p })
  const hasCustom = $derived(eq.custom.some((v) => v !== 0))
</script>

<div class="eq" class:off={!eq.on}>
  <div class="head">
    <span class="read">{#if band >= 0}{hzText(EQ_HZ[band])} <b>{sign(gains[band])}</b>{:else}{say(eq.preset === 'custom' ? 'Your own' : PRESETS[eq.preset])}{/if}</span>
    <Switch on={eq.on} label={say('Equaliser')} onchange={(on) => soundStore.set('eq', { ...eq, on })} />
  </div>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="plot" bind:this={plot} bind:clientWidth={width} style="height:{H}px"
    onpointerdown={down} onpointermove={move} onpointerup={() => (band = -1)} onpointercancel={() => (band = -1)}>
    <svg {width} height={H} aria-hidden="true">
      {#each [-12, -6, 6, 12] as db (db)}<line class="grid" x1="0" x2={width} y1={y(db)} y2={y(db)} />{/each}
      <line class="zero" x1="0" x2={width} y1={y(0)} y2={y(0)} />
      {#if band >= 0}<line class="held" x1={x(EQ_HZ[band])} x2={x(EQ_HZ[band])} y1="0" y2={H} />{/if}
      <path class="area" d={area} />
      <path class="curve" d={path} />
      {#each EQ_HZ as f, i (f)}<circle cx={x(f)} cy={y(gains[i])} r={band === i ? 7 : 4.5} />{/each}
    </svg>
    {#each EQ_HZ as f, i (f)}
      <input type="range" min={-EQ_MAX} max={EQ_MAX} step="0.5" value={gains[i]} aria-label={hzText(f)} aria-valuetext={sign(gains[i])} style="left:{x(f)}px"
        onfocus={() => (band = i)} onblur={() => (band = -1)} oninput={(e) => setBand(i, Number(e.currentTarget.value))} />
    {/each}
  </div>
  <div class="hz" aria-hidden="true">{#each EQ_HZ as f, i (f)}<span class:now={band === i} style="left:{x(f)}px">{f < 1000 ? f : f / 1000 + 'k'}</span>{/each}</div>
  <div class="chips">
    {#each Object.entries(PRESETS) as [k, name] (k)}<button aria-pressed={eq.preset === k} onclick={() => pick(k as EqPreset)}>{say(name)}</button>{/each}
    {#if hasCustom || eq.preset === 'custom'}<button aria-pressed={eq.preset === 'custom'} onclick={() => pick('custom')}>{say('Your own')}</button>{/if}
  </div>
  <p>{say('Nothing gets louder than the original: raising one band lowers the others a little.')}</p>
</div>

<style>
  .head { display: flex; align-items: center; justify-content: space-between; min-height: 36px; margin-bottom: 8px; }
  .read { font-size: 14px; color: var(--text); font-variant-numeric: tabular-nums; }
  .read b { margin-left: 6px; font-weight: 600; color: var(--accent); }
  .plot { position: relative; border-radius: var(--radius); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--border); touch-action: none; cursor: pointer; overflow: hidden; transition: opacity 0.2s var(--ease); }
  .off .plot { opacity: 0.45; }
  svg { display: block; }
  line { stroke: var(--border); stroke-width: 1; }
  .zero { stroke: var(--border-strong); }
  .held { stroke: var(--border-strong); }
  .curve { fill: none; stroke: var(--accent); stroke-width: 2; stroke-linejoin: round; }
  .area { fill: var(--accent-soft); }
  circle { fill: var(--accent); stroke: var(--surface); stroke-width: 2; transition: r 0.15s var(--ease); }
  .off .curve, .off circle { stroke: var(--muted); }
  .off circle { fill: var(--muted); stroke: var(--surface); }
  .off .area { fill: none; }
  .plot input { position: absolute; top: 0; width: 28px; height: 100%; transform: translateX(-50%); opacity: 0; pointer-events: none; }
  .hz { position: relative; height: 18px; margin-top: 6px; font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .hz span { position: absolute; transform: translateX(-50%); }
  .hz .now { color: var(--text); }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 14px; }
  .chips button { min-height: 34px; padding: 0 13px; border: 1px solid var(--border-strong); border-radius: 999px; background: none; font-size: 13px; }
  .chips button:hover { background: var(--hover); }
  .chips button[aria-pressed='true'] { background: var(--accent); border-color: transparent; color: var(--accent-fg); font-weight: 600; }
  .off .chips button[aria-pressed='true'] { background: var(--selected); color: var(--text); }
  p { margin: 14px 0 0; font-size: 12px; line-height: 1.45; color: var(--muted); }
  @media (pointer: coarse) { .chips button { min-height: 40px; } }
</style>
