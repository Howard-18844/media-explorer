<script lang="ts">
  // The sign of the app: a volume dial turned to a play mark. The Android icon is the same drawing.
  let { size = 40 }: { size?: number } = $props()
</script>

<svg viewBox="0 0 48 48" width={size} height={size} aria-hidden="true">
  <path d="M13.4 37.9a17.5 17.5 0 1121.2 0" />
  <path class="p" d="M19.5 15.5v17l14-8.5z" />
</svg>

<style>
  svg { display: block; flex: none; fill: none; stroke: var(--accent); stroke-width: 2.6; stroke-linecap: round; }
  .p { fill: var(--accent); stroke-width: 2; stroke-linejoin: round; }
</style>
