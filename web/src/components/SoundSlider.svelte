<script lang="ts">
  // A labelled slider with its value beside it. zero: where the line is filled from (balance: the
  // middle); the knob holds there a little, and a double click goes back to it.
  let { label, value, text, min, max, step = 1, zero, hold = 0, start = '', end = '', disabled = false, oninput }: {
    label: string
    value: number
    text: string // the value as people say it
    min: number
    max: number
    step?: number
    zero?: number
    hold?: number
    start?: string // words under the two ends
    end?: string
    disabled?: boolean
    oninput: (v: number) => void
  } = $props()
  const id = $props.id()
  const at = (v: number) => ((v - min) / (max - min)) * 100
  const lo = $derived(Math.min(at(value), at(zero ?? min))), hi = $derived(Math.max(at(value), at(zero ?? min)))
</script>

<div class="row" class:disabled>
  <label for={id}>{label}</label>
  <output for={id}>{text}</output>
  <input {id} type="range" {min} {max} {step} {value} {disabled} aria-valuetext={text} style="--lo:{lo}%;--hi:{hi}%"
    oninput={(e) => {
      const v = Number(e.currentTarget.value)
      const held = zero !== undefined && Math.abs(v - zero) < hold ? zero : v
      if (held !== v) e.currentTarget.value = String(held)
      oninput(held)
    }}
    ondblclick={() => zero !== undefined && oninput(zero)} />
  {#if start || end}<span class="ends" aria-hidden="true"><span>{start}</span><span>{end}</span></span>{/if}
</div>

<style>
  .row { display: grid; grid-template-columns: 1fr auto; align-items: baseline; padding: 8px 0; }
  label { font-size: 14px; font-weight: 500; }
  output { font-size: 13px; color: var(--muted); font-variant-numeric: tabular-nums; }
  input { grid-column: 1 / -1; width: 100%; height: 30px; }
  .ends { grid-column: 1 / -1; display: flex; justify-content: space-between; margin-top: -4px; font-size: 12px; color: var(--muted); }
  input::-webkit-slider-runnable-track { background: linear-gradient(90deg, var(--border-strong) var(--lo), var(--accent) var(--lo) var(--hi), var(--border-strong) var(--hi)); }
  input::-moz-range-track { background: linear-gradient(90deg, var(--border-strong) var(--lo), var(--accent) var(--lo) var(--hi), var(--border-strong) var(--hi)); }
  input::-moz-range-progress { background: none; }
  .disabled { opacity: 0.45; }
  @media (pointer: coarse) {
    input { height: 40px; }
    input::-webkit-slider-thumb { width: 20px; height: 20px; margin-top: -8px; }
  }
</style>
