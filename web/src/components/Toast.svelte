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
  .toast {
    position: fixed; left: 50%; bottom: 32px; transform: translateX(-50%); z-index: 60;
    max-width: calc(100vw - 32px); padding: 10px 16px; border-radius: var(--radius);
    background: var(--text); color: var(--bg); font-size: 13px; box-shadow: 0 4px 16px rgba(0, 0, 0, 0.3);
    pointer-events: none; animation: me-open 0.28s var(--ease-out);
  }
</style>
