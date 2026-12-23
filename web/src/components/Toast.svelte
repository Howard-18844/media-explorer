<script lang="ts">
  import { onMount } from 'svelte'
  let { message, onDone, ms = 4000 }: { message: string; onDone: () => void; ms?: number } = $props()
  onMount(() => {
    const t = setTimeout(onDone, ms)
    return () => clearTimeout(t)
  })
</script>

<div class="toast" role="status">{message}</div>

<style>
  /* It sits at the foot of the page area, so the player bar and the tab bar stay free. */
  .toast {
    position: absolute; left: 50%; bottom: 16px; transform: translateX(-50%); z-index: 60;
    width: max-content; max-width: calc(100% - 32px); padding: 10px 16px; border-radius: var(--radius);
    background: var(--text); color: var(--bg); font-size: 13px; box-shadow: 0 4px 16px rgba(0, 0, 0, 0.3);
    pointer-events: none; animation: me-open 0.28s var(--ease-out);
  }
  @media (max-width: 767px) { .toast { left: 16px; right: 16px; width: auto; max-width: none; transform: none; } }
</style>
