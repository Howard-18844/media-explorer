<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  // One line of text that shows all of itself: when it is longer than its place it runs past,
  // rests, and starts again. Without motion (as set on the device) it takes two lines instead.
  let { text, title = text }: { text: string; title?: string } = $props()
  const GAP = 48 // px between its end and its beginning again
  const PX_S = 36
  let box = $state(0)
  let full = $state(0)
  const runs = $derived(full > box + 1 && box > 0)
</script>

<span class="mq" class:runs lang={jaLang(text)} {title} bind:clientWidth={box}>
  <!-- Measured apart: how it is laid out depends on what is measured. -->
  <span class="size" aria-hidden="true" bind:offsetWidth={full}>{text}</span>
  <span class="in" style:--go="{-(full + GAP)}px" style:--t="{(full + GAP) / PX_S / 0.8}s">
    <span class="one">{text}</span>{#if runs}<span class="one again" aria-hidden="true" style:margin-left="{GAP}px">{text}</span>{/if}
  </span>
</span>

<style>
  .mq { position: relative; display: block; min-width: 0; overflow: hidden; white-space: nowrap; }
  .size { position: absolute; visibility: hidden; white-space: nowrap; pointer-events: none; }
  .in, .one { display: inline-block; white-space: nowrap; vertical-align: top; }
  .runs { -webkit-mask-image: linear-gradient(90deg, #000 calc(100% - 14px), transparent); mask-image: linear-gradient(90deg, #000 calc(100% - 14px), transparent); }
  .runs .in { animation: run var(--t) linear infinite; }
  .runs:hover .in { animation-play-state: paused; }
  @keyframes run { 0%, 20% { transform: none; } 100% { transform: translateX(var(--go)); } }
  @media (prefers-reduced-motion: reduce) {
    .runs { -webkit-mask-image: none; mask-image: none; }
    .runs .in { animation: none; display: block; }
    .runs .one { white-space: normal; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; }
    .runs .again { display: none; }
  }
</style>
