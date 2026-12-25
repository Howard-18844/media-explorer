<script lang="ts">
  import { untrack } from 'svelte'
  import { bookmarks } from '../lib/bookmarks.svelte'
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import BarPanel from './BarPanel.svelte'
  import BookmarkList from './BookmarkList.svelte'

  // The bar's button for bookmarks; a narrow screen has them under More instead.
  let open = $state(false)
  // untrack: it runs on opening and closing only, not when a note is opened for writing.
  $effect(() => {
    const now = open
    untrack(() => {
      if (now) void bookmarks.load(bookmarks.path) // another device may have added some
      else bookmarks.commit() // a note being written is kept
    })
  })
  $effect(() => { if (open && !player.current) player.menuOpen = false })
</script>

<div class="bm">
  <BarPanel bind:open title={say('Bookmarks')} onback={bookmarks.editing !== null ? bookmarks.cancel : undefined}>
    {#snippet button(toggle)}
      <button class="iconbtn" disabled={!player.current} aria-haspopup="dialog" aria-expanded={open} aria-label={say('Bookmarks')} title="{say('Bookmarks')} (B)" onclick={toggle}>
        <svg viewBox="0 0 16 16"><path d="M4 2.5h8v11L8 10.8l-4 2.7z" /></svg>
      </button>
    {/snippet}
    <BookmarkList />
  </BarPanel>
</div>

<style>
  .bm { flex: none; }
  @media (max-width: 900px) { .bm { display: none; } }
</style>
