<script lang="ts">
  import { say } from '../lib/playerText.svelte'
  import { HEARING_HZ, LIMIT_MAX, type Profile } from '../lib/soundSettings'
  import { earCuts } from '../lib/soundMath'
  import { hzText } from '../lib/soundWords'

  // How far each ear is turned down, pitch by pitch. 0 is the original.
  let { profile }: { profile: Profile } = $props()
  let width = $state(400)
  const H = 132, TOP = 14, LEFT = 54, RIGHT = 14, BOTTOM = 24
  const cuts = $derived(earCuts(profile))
  const x = (i: number) => LEFT + 10 + (i / (HEARING_HZ.length - 1)) * (width - LEFT - RIGHT - 20)
  const y = (cut: number) => TOP + (cut / LIMIT_MAX) * (H - TOP - BOTTOM)
  const line = (c: number[]) => 'M' + c.map((v, i) => `${x(i).toFixed(1)} ${y(v).toFixed(1)}`).join('L')
  const words = $derived(HEARING_HZ.map((hz, i) => `${hzText(hz)}: ${say('Left')} −${cuts.left[i].toFixed(1)} dB, ${say('Right')} −${cuts.right[i].toFixed(1)} dB`).join('; '))
</script>

<figure>
  <figcaption><span>{say('How far each ear is turned down')}</span><span class="key l">{say('Left')}</span><span class="key r">{say('Right')}</span></figcaption>
  <div bind:clientWidth={width}>
    <svg {width} height={H} role="img" aria-label={words}>
      {#each [0, 5, 10] as db (db)}<line x1={LEFT} x2={width - RIGHT} y1={y(db)} y2={y(db)} /><text x={LEFT - 8} y={y(db) + 4} text-anchor="end">{db ? '−' + db : 0} dB</text>{/each}
      {#each HEARING_HZ as hz, i (hz)}<text x={x(i)} y={H - 4} text-anchor="middle">{hzText(hz)}</text>{/each}
      <path class="l" d={line(cuts.left)} />
      <path class="r" d={line(cuts.right)} />
      {#each HEARING_HZ as hz, i (hz)}<circle class="l" cx={x(i)} cy={y(cuts.left[i])} r="4" /><rect class="r" x={x(i) - 3.5} y={y(cuts.right[i]) - 3.5} width="7" height="7" rx="1.5" />{/each}
    </svg>
  </div>
</figure>

<style>
  figure { margin: 0; padding: 12px 0 10px; border-radius: var(--radius); background: var(--hover); box-shadow: inset 0 0 0 1px var(--border); }
  figcaption { display: flex; gap: 14px; padding: 0 14px 4px; font-size: 13px; font-weight: 500; }
  figcaption span:first-child { flex: 1; }
  .key { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--muted); }
  .key::before { content: ''; width: 8px; height: 8px; border-radius: 50%; background: var(--accent); }
  .key.r::before { border-radius: 2px; background: var(--text); }
  svg { display: block; }
  line { stroke: var(--border); }
  text { fill: var(--muted); font: 11px var(--font); font-variant-numeric: tabular-nums; }
  path { fill: none; stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; transition: d 0.2s var(--ease); }
  path.l { stroke: var(--accent); }
  path.r { stroke: var(--text); }
  circle { fill: var(--accent); }
  rect { fill: var(--text); }
</style>
