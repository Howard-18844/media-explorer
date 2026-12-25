<script lang="ts">
  import { untrack } from 'svelte'
  import { addsBookmark } from '../lib/bookmarks'
  import { bookmarks } from '../lib/bookmarks.svelte'
  import { keysBlocked } from '../lib/overlay'
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { fill } from '../lib/soundWords'

  // On the seek line: a dot at each bookmark of what plays, and the word that one was added.
  // It is always there with the bar, so it also loads them and has the key B.
  $effect(() => {
    const path = player.current?.path ?? ''
    untrack(() => void bookmarks.load(path))
  })
  const spot = (ms: number) => `calc(7px + (100% - 14px) * ${Math.min(1, ms / 1000 / player.duration)})`
  function onKey(e: KeyboardEvent) {
    if (keysBlocked(e) || !addsBookmark(e) || !bookmarks.can) return
    e.preventDefault()
    void bookmarks.add()
  }
</script>

<svelte:window onkeydown={onKey} />
{#if player.duration > 0}
  {#each bookmarks.list as b (b.id)}<i class="dot" style="left:{spot(b.atMs)}" aria-hidden="true"></i>{/each}
{/if}
<span class="said" role="status">{#if bookmarks.said}<b>{fill(say(bookmarks.said.text), { time: bookmarks.said.time })}</b>{/if}</span>

<style>
  .dot { position: absolute; top: 50%; width: 4px; height: 10px; margin: -5px 0 0 -2px; border-radius: 2px; background: var(--accent); box-shadow: 0 0 0 1px var(--bg); pointer-events: none; }
  /* Over the bar, not over its buttons. */
  .said { position: fixed; left: 50%; bottom: calc(var(--bar-h) + 14px); translate: -50% 0; width: max-content; max-width: 90vw; pointer-events: none; z-index: 66; }
  @media (max-width: 767px) { .said { bottom: calc(168px + env(safe-area-inset-bottom)); } }
  b { display: block; padding: 6px 12px; border-radius: var(--radius-sm); background: var(--text); color: var(--bg); font-size: 13px; font-weight: 500; box-shadow: var(--shadow); }
</style>
