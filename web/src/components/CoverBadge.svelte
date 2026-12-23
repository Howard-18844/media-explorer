<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { AGE, type Age } from '../lib/works'
  // The code and age of a work in the corner of its cover; both in one, so the cover keeps leading.
  let { code, age, small = false }: { code: string; age?: Age; small?: boolean } = $props() // small: on a cover under 150 px
</script>

<span class="cb" class:small><span>{code}</span>{#if age}<span class="age" title={t(AGE[age].label)}>{t(age === 'all' && !small ? AGE.all.label : AGE[age].short)}</span>{/if}</span>

<style>
  .cb { position: absolute; top: 6px; left: 6px; display: flex; max-width: calc(100% - 12px); height: 20px; padding: 0 7px; gap: 6px; align-items: center; border-radius: 6px; background: rgba(0, 0, 0, 0.66); color: #fff; font-size: 10.5px; font-weight: 500; line-height: 20px; font-variant-numeric: tabular-nums; white-space: nowrap; overflow: hidden; pointer-events: none; }
  .age { padding-left: 6px; border-left: 1px solid rgba(255, 255, 255, 0.35); line-height: 11px; }
  .small { padding: 0 5px; gap: 4px; font-size: 10px; letter-spacing: -0.01em; }
  .small .age { padding-left: 4px; }
</style>
