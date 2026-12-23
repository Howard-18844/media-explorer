<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from './Icon.svelte'
  // A list with nothing in it: what it is, and what fills it.
  let { icon, children }: { icon: 'heart' | 'list' | 'clock'; children: Snippet } = $props()
</script>

<div class="nothing">
  <Icon name={icon} size={32} />
  {@render children()}
</div>

<style>
  .nothing { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 14px; min-height: 100%; padding: 32px 24px; text-align: center; color: var(--muted); font-size: 15px; line-height: 1.55; }
  .nothing > :global(*) { max-width: 36ch; margin: 0; }
  .nothing :global(.ic) { color: var(--faint); }
</style>
