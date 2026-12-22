<script lang="ts" module>
  // One hand, one weight: every small sign in the interface comes from here.
  const PATHS = {
    chevron: 'M6 4l4 4-4 4',
    left: 'M10 3.5L5.5 8l4.5 4.5',
    drive: 'M2.5 9.5L4.2 4a1 1 0 011-.7h5.6a1 1 0 011 .7l1.7 5.5M2.5 9.5h11v2.7a1 1 0 01-1 1h-9a1 1 0 01-1-1zM11 11.4v.01',
    heart: 'M8 13.5S2.5 10.2 2.5 6.3A2.8 2.8 0 018 5a2.8 2.8 0 015.5 1.3C13.5 10.2 8 13.5 8 13.5z',
    check: 'M3 8.5l3.2 3.2L13 4.8',
    close: 'M4 4l8 8M12 4l-8 8',
    plus: 'M8 3.5v9M3.5 8h9',
    edit: 'M3 13l.6-2.8 6.9-6.9a1.4 1.4 0 012 0l.2.2a1.4 1.4 0 010 2l-6.9 6.9zM9.4 4.4l2.2 2.2',
    warn: 'M8 2.8l5.8 10.4H2.2zM8 6.8v2.8M8 11.4v.01',
    dots: 'M8 3.4v.01M8 8v.01M8 12.6v.01',
    grip: 'M6 4v.01M6 8v.01M6 12v.01M10 4v.01M10 8v.01M10 12v.01',
    mic: 'M8 2.5a2 2 0 012 2V8a2 2 0 01-4 0V4.5a2 2 0 012-2zM3.8 7.8a4.2 4.2 0 008.4 0M8 12v2',
    copy: 'M6 5.5h6.5a.5.5 0 01.5.5v7a.5.5 0 01-.5.5H6a.5.5 0 01-.5-.5V6a.5.5 0 01.5-.5zM10.5 5.5V3a.5.5 0 00-.5-.5H3a.5.5 0 00-.5.5v7a.5.5 0 00.5.5h2.5',
    out: 'M6.5 3.5H4a1 1 0 00-1 1V12a1 1 0 001 1h7.5a1 1 0 001-1V9.5M9 3h4v4M13 3L7.5 8.5',
    expand: 'M9.5 3H13v3.5M13 3L9 7M6.5 13H3V9.5M3 13l4-4',
    upload: 'M8 10.2V3M5 5.8L8 2.8l3 3M3 10.5V12a1 1 0 001 1h8a1 1 0 001-1v-1.5',
    play: 'M5 3.5v9l7-4.5z',
    pause: 'M5.5 3.5v9M10.5 3.5v9',
    star: 'M8 2l1.8 3.8 4.2.5-3.1 2.9.8 4.1L8 11.3l-3.7 2 .8-4.1L2 6.3l4.2-.5z',
    movies: 'M2.5 3.5h11v9h-11zM5 3.5v9M11 3.5v9M2.5 6.5H5M2.5 9.5H5M11 6.5h2.5M11 9.5h2.5',
    tv: 'M2 4h12v7.5H2zM5.5 14h5',
    music: 'M2.5 11V8.5a5.5 5.5 0 0111 0V11M2.5 9.5h2.2v4H3.5a1 1 0 01-1-1zM13.5 9.5h-2.2v4h1.2a1 1 0 001-1z',
    photos: 'M2 3h12v10H2zM2.5 12L6 8.3l2.6 2.6 1.9-1.9 3 2.9M10.5 6v.01',
    mixed: 'M3 2.8v10.4M6 2.8v10.4M9 3.2l3.4 9.8',
  }
  export type IconName = keyof typeof PATHS
</script>

<script lang="ts">
  let { name, size = 16, fill = false }: { name: IconName; size?: number; fill?: boolean } = $props()
</script>

<svg class="ic" class:fill class:dot={name === 'dots' || name === 'grip'} viewBox="0 0 16 16" width={size} height={size} aria-hidden="true"><path d={PATHS[name]} /></svg>

<style>
  .ic { flex: none; display: block; fill: none; stroke: currentColor; stroke-width: 1.5; stroke-linecap: round; stroke-linejoin: round; }
  .fill { fill: currentColor; }
  .dot { stroke-width: 2.2; }
</style>
