<script lang="ts">
  let { on, label, onchange, disabled = false, id }: { on: boolean; label: string; onchange: (on: boolean) => void; disabled?: boolean; id?: string } = $props()
</script>

<input {id} type="checkbox" role="switch" aria-label={label} checked={on} {disabled} onchange={(e) => onchange(e.currentTarget.checked)} />

<style>
  /* The switch of the settings window. */
  input { appearance: none; flex: none; width: 38px; height: 22px; margin: 0; border-radius: 999px; background: var(--border-strong); position: relative; cursor: pointer; transition: background 0.15s var(--ease); }
  input::before { content: ''; position: absolute; inset: -10px -4px; } /* easier to hit than it looks */
  input::after { content: ''; position: absolute; top: 3px; left: 3px; width: 16px; height: 16px; border-radius: 50%; background: #fff; transition: transform 0.15s var(--ease); }
  input:checked { background: var(--accent); }
  input:checked::after { transform: translateX(16px); }
  input:disabled { opacity: 0.5; cursor: default; }
  input:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: 999px; }
  @media (prefers-reduced-motion: reduce) { input, input::after { transition: none; } }
</style>
