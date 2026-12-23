<script lang="ts" module>
  // Pictures shown before are at hand: they need no waiting.
  const seen = new Set<string>()
</script>

<script lang="ts">
  import type { Entry } from '../lib/api'
  import { near } from '../lib/near'
  import { rowPicture } from '../lib/works'
  import KindIcon from './KindIcon.svelte'
  import ThumbImg from './ThumbImg.svelte'

  // The small still picture at the start of a row, in track lists and file lists alike: a frame, a
  // picture, a song's art or the cover above it (poster), else the icon of its kind in the same box.
  // Decoration: the row says in words what it is.
  // track: a row of a work's page. That list draws all its rows, so a picture waits until its row is
  // near. File lists draw only what is in view; there, rows rushing past ask for nothing.
  let { entry, poster = '', track = false }: { entry: Entry; poster?: string; track?: boolean } = $props()
  const url = $derived(rowPicture(entry, poster))
  const kind = $derived(entry.kind === 'dir' && entry.item ? (entry.item.mainKind ?? 'audio') : entry.kind)

  let on = $state(false)
  function wait(el: Element) {
    if (track) return near(el, () => (on = true))
    const t = setTimeout(() => (on = true), 140)
    return { destroy: () => clearTimeout(t) }
  }
</script>

<span class="rt" class:track class:bare={!url} aria-hidden="true" data-cover={track && entry.kind === 'dir' ? entry.path : undefined} use:wait>
  {#if !url}<KindIcon {kind} size={track ? 20 : 18} />
  {:else if on || seen.has(url)}<ThumbImg {url} {kind} iconSize={track ? 20 : 18} onload={() => seen.add(url)} />{/if}
</span>

<style>
  .rt { position: relative; flex: none; display: grid; place-items: center; width: 48px; height: 36px; overflow: hidden; border-radius: var(--radius-sm); background: var(--surface-3); }
  .rt::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); pointer-events: none; }
  .rt.bare { background: var(--hover); }
  .rt.bare::after { display: none; }
  @media (min-width: 768px) { .track { width: 56px; height: 42px; } }
</style>
