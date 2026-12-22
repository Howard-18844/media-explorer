<script lang="ts" module>
  // Pictures shown before are at hand: they need no waiting.
  const seen = new Set<string>()
</script>

<script lang="ts">
  import { onMount } from 'svelte'
  import type { Entry } from '../lib/api'
  import { rowPicture } from '../lib/rowPicture'
  import KindIcon from './KindIcon.svelte'
  import ThumbImg from './ThumbImg.svelte'

  // The small still picture at the start of a list row, or the icon of its kind in the same box.
  // Decoration: the row says in words what it is.
  let { entry }: { entry: Entry } = $props()
  const url = $derived(rowPicture(entry))
  const kind = $derived(entry.kind === 'dir' && entry.item ? (entry.item.mainKind ?? 'audio') : entry.kind)

  // Rows rushing past while the list is scrolled ask for nothing.
  let settled = $state(false)
  onMount(() => {
    const t = setTimeout(() => (settled = true), 140)
    return () => clearTimeout(t)
  })
</script>

<span class="rt" class:bare={!url} aria-hidden="true">
  {#if url && (settled || seen.has(url))}
    <ThumbImg {url} {kind} iconSize={18} onload={() => seen.add(url)} />
  {:else if !url}
    <KindIcon {kind} size={18} />
  {/if}
</span>

<style>
  .rt { position: relative; flex: none; display: grid; place-items: center; width: 48px; height: 36px; overflow: hidden; border-radius: var(--radius-sm); background: var(--surface-3); }
  .rt::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); pointer-events: none; }
  .rt.bare { background: var(--hover); }
  .rt.bare::after { display: none; }
</style>
