<script lang="ts">
  import type { Entry } from '../lib/api'
  let { kind, size = 48 }: { kind: Entry['kind']; size?: number } = $props()
</script>

<svg viewBox="0 0 16 16" width={size} height={size} aria-hidden="true" class="ki {kind}">
  {#if kind === 'dir'}
    <path d="M1.5 4a1 1 0 011-1h3.2l1.3 1.5h6.5a1 1 0 011 1V12a1 1 0 01-1 1h-11a1 1 0 01-1-1z" />
  {:else if kind === 'image'}
    <rect x="2" y="3" width="12" height="10" rx="1" /><circle cx="6" cy="6.5" r="1" /><path d="M2.5 12l3.5-3.5 2.5 2.5 2-2 3 3" />
  {:else if kind === 'video'}
    <rect x="2" y="3" width="12" height="10" rx="1" /><path d="M7 6l3 2-3 2z" />
  {:else if kind === 'audio'}
    <path d="M6 11.5V4l6-1.5V10" /><circle cx="4.5" cy="11.5" r="1.5" /><circle cx="10.5" cy="10" r="1.5" />
  {:else}
    <path d="M4 2h5l3 3v9H4z" /><path d="M9 2v3h3" />
  {/if}
</svg>

<style>
  .ki { fill: none; stroke: currentColor; stroke-width: 1; stroke-linejoin: round; stroke-linecap: round; flex: none; color: var(--muted); }
  .ki.dir { color: #d9a400; fill: rgba(217, 164, 0, 0.25); }
  .ki.image { color: #2e8b57; }
  .ki.video { color: #8a5cd0; }
  .ki.audio { color: #d0507a; }
</style>
