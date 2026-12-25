<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { tick } from 'svelte'
  import { player } from '../lib/player.svelte'
  import { fraction, resumeAt } from '../lib/progress'
  import { fmtTime } from '../lib/time'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'

  let list: HTMLOListElement | undefined = $state()
  $effect(() => {
    void player.index
    tick().then(() => list?.querySelector<HTMLElement>('[aria-current]')?.scrollIntoView({ block: 'nearest' }))
  })
</script>

<div class="pl">
  <header>
    <span class="label">{tx('Playing from')}</span>
    <span class="src" title={sfw.beside(player.current?.path, player.source.folder)}>{sfw.beside(player.current?.path, player.source.title) || tx('Queue')}</span>
    <span class="n">{player.index + 1} / {player.queue.length}</span>
  </header>
  <ol bind:this={list} aria-label={tx('Playlist')}>
    {#each player.queue as t, i (t.path)}
      {@const p = player.progressFor(t)}
      <li>
        <button class="row" aria-current={i === player.index ? 'true' : undefined} onclick={() => player.jump(i)}>
          <span class="th">
            {#if t.thumb}<ThumbImg url={t.thumb + '&v=256'} kind={t.kind} iconSize={20} />{:else}<KindIcon kind={t.kind} size={20} />{/if}
            {#if resumeAt(p) > 0}<span class="bar"><span style="width:{fraction(p) * 100}%"></span></span>{/if}
          </span>
          <span class="txt">
            <span class="name" title={tipOf(t)}>{nameOf(t)}</span>
            <span class="dur">{i === player.index ? (player.paused ? tx('Paused') : tx('Now playing')) : t.durationMs ? fmtTime(t.durationMs) : ''}</span>
          </span>
        </button>
      </li>
    {/each}
  </ol>
</div>

<style>
  .pl { height: 100%; display: flex; flex-direction: column; min-height: 0; }
  header { flex: none; display: grid; grid-template-columns: 1fr auto; padding: 16px 16px 12px; border-bottom: 1px solid var(--border); }
  .label { grid-column: 1 / -1; font-size: 12px; color: var(--faint); }
  .src { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .n { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; align-self: center; }
  ol { flex: 1; min-height: 0; overflow: auto; list-style: none; margin: 0; padding: 8px; }
  .row {
    width: 100%; display: flex; gap: 10px; align-items: center; padding: 6px; text-align: left;
    background: transparent; border: 0; border-radius: var(--radius-sm); color: inherit;
  }
  .row:hover { background: var(--hover); }
  .row[aria-current] { background: var(--selected); }
  .row[aria-current] .name { color: var(--accent-strong); }
  .th { position: relative; flex: none; width: 72px; aspect-ratio: 16 / 9; border-radius: 5px; overflow: hidden; background: var(--surface-3); display: grid; place-items: center; }
  .th :global(img) { object-fit: cover; }
  .bar { position: absolute; left: 0; right: 0; bottom: 0; height: 3px; background: rgba(255, 255, 255, 0.25); }
  .bar span { display: block; height: 100%; background: var(--accent); }
  .txt { display: grid; min-width: 0; gap: 2px; }
  .name { font-size: 13px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; word-break: break-word; }
  .row[aria-current] .name { -webkit-line-clamp: none; line-clamp: none; } /* what plays: all of its name */
  .dur { font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; }
</style>
