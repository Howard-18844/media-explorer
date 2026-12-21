<script lang="ts">
  import { AGE, type Age } from '../lib/works'
  // The code and age of a work in the corner of its cover; both in one, so the cover keeps leading.
  let { code, age }: { code: string; age?: Age } = $props()
</script>

<span class="cb"><span>{code}</span>{#if age}<span class="age" title={AGE[age].label}>{AGE[age].short}</span>{/if}</span>

<style>
  .cb { position: absolute; top: 6px; left: 6px; display: flex; max-width: calc(100% - 12px); height: 20px; padding: 0 7px; gap: 6px; align-items: center; border-radius: 6px; background: rgba(0, 0, 0, 0.66); color: #fff; font-size: 10.5px; font-weight: 500; line-height: 20px; font-variant-numeric: tabular-nums; white-space: nowrap; overflow: hidden; pointer-events: none; }
  .age { padding-left: 6px; border-left: 1px solid rgba(255, 255, 255, 0.35); line-height: 11px; }
</style>
