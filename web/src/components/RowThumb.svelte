<script lang="ts">
  import type { Entry } from '../lib/api'
  import { near } from '../lib/near'
  import { rowPicture } from '../lib/works'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'

  // The small picture at the front of a row: a frame, a picture, a song's art or the cover above
  // it; else the kind's icon in a box of the same size. It loads once its row is near.
  let { entry, poster = '' }: { entry: Entry; poster?: string } = $props()
  const url = $derived(rowPicture(entry, poster))
  let on = $state(false)
</script>

<span class="rt" aria-hidden="true" data-cover={entry.kind === 'dir' ? entry.path : undefined} use:near={() => (on = true)}>
  {#if !url}<KindIcon kind={entry.kind} size={20} />{:else if on}<ThumbImg {url} kind={entry.kind} iconSize={20} />{/if}
</span>

<style>
  .rt { position: relative; flex: none; display: grid; place-items: center; width: 56px; height: 42px; overflow: hidden; border-radius: var(--radius-sm); background: var(--surface-3); }
  .rt::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); }
  @media (max-width: 767px) { .rt { width: 48px; height: 36px; } }
</style>
