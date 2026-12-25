<script lang="ts">
  import { bookmarks } from '../lib/bookmarks.svelte'
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { fill } from '../lib/soundWords'
  import { fmtTime } from '../lib/time'
  import Icon from './Icon.svelte'

  // Adding and the bookmarks of what plays, in the bar's panel and under More on a phone.
  const focus = (el: HTMLInputElement) => el.focus()
  const at = $derived(fmtTime(player.time * 1000))
</script>

<button type="button" class="add" disabled={!bookmarks.can} onclick={() => bookmarks.add()}>
  <Icon name="plus" size={16} />{fill(say('Add bookmark at {time}'), { time: at })}
</button>
{#if bookmarks.said && !bookmarks.said.time}<p class="bad" role="alert">{say(bookmarks.said.text)}</p>{/if}
{#if bookmarks.gone}
  <p class="gone" role="status"><span>{say('Bookmark deleted')}</span><button type="button" onclick={() => bookmarks.undo()}>{say('Undo')}</button></p>
{/if}
<ul>
  {#each bookmarks.list as b (b.id)}
    <li>
      <button type="button" class="time" title={say('Play from here')} onclick={() => player.seek(b.atMs / 1000, true)}>{fmtTime(b.atMs)}</button>
      {#if bookmarks.editing === b.id}
        <form onsubmit={(e) => { e.preventDefault(); bookmarks.commit() }}>
          <input class="field" maxlength="500" aria-label={say('Note')} placeholder={say('Note')} bind:value={bookmarks.draft}
            onblur={() => bookmarks.commit()} use:focus />
        </form>
      {:else}
        <button type="button" class="note" class:empty={!b.note} title={say('Edit the note')} onclick={() => bookmarks.edit(b)}>{b.note || say('Add a note')}</button>
        <button type="button" class="iconbtn" aria-label={say('Delete the bookmark')} title={say('Delete the bookmark')} onclick={() => bookmarks.remove(b)}><Icon name="close" size={14} /></button>
      {/if}
    </li>
  {/each}
</ul>
{#if !bookmarks.list.length}<p class="hint">{say('No bookmarks in this file yet.')}</p>{/if}

<style>
  .add { display: flex; align-items: center; justify-content: center; gap: 8px; width: 100%; min-height: 40px; margin: 2px 0 8px; border: 0; border-radius: 999px; background: var(--accent); color: var(--accent-fg); font-weight: 600; font-variant-numeric: tabular-nums; }
  .add:disabled { opacity: 0.5; }
  ul { list-style: none; margin: 0; padding: 0; }
  li { display: flex; align-items: center; gap: 4px; min-height: 44px; border-top: 1px solid var(--border); }
  li button { min-height: 40px; border: 0; border-radius: var(--radius-sm); background: transparent; color: inherit; }
  li button:hover { background: var(--hover); }
  .time { flex: none; min-width: 58px; padding: 0 6px; color: var(--accent); font-weight: 600; font-size: 13px; font-variant-numeric: tabular-nums; text-align: left; }
  li .time { color: var(--accent); }
  .note { flex: 1; min-width: 0; padding: 6px; text-align: left; overflow-wrap: anywhere; font-size: 14px; }
  li .note.empty { color: var(--muted); }
  form { flex: 1; min-width: 0; display: flex; }
  .field { flex: 1; min-width: 0; height: 40px; }
  .iconbtn { flex: none; width: 40px; }
  .gone { display: flex; align-items: center; justify-content: space-between; margin: 0 0 4px; font-size: 13px; color: var(--muted); }
  .gone button { min-height: 40px; padding: 0 12px; border: 0; background: none; color: var(--accent); font-weight: 600; }
  .hint { margin: 6px 0 0; font-size: 13px; color: var(--muted); }
  .bad { margin: 0 0 6px; font-size: 13px; color: var(--accent-strong); }
</style>
