<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { itemLoc } from '../lib/nav'
  import { fmtTime } from '../lib/time'
  import { cardFor, sfw } from '../lib/sfw.svelte'
  import { rowPicture } from '../lib/works'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'
  import CoverBadge from './CoverBadge.svelte'
  import WorkWords from './WorkWords.svelte'

  // A work as a card on its own, for rows of works. It fills the width it is given.
  let { entry, why = '', small = false, onOpen }: {
    entry: Entry
    why?: string // why it is offered, in place of its tags
    small?: boolean // under 150 px wide
    onOpen: (e: Entry) => void
  } = $props()
  const card = $derived(cardFor(entry))
  const art = $derived(rowPicture(entry))
</script>

<button class="wc" class:off={entry.offline} data-go={entry.offline || entry.kind !== 'dir' ? undefined : itemLoc(entry.path)} title={card.title} onclick={() => onOpen(entry)}>
  <span class="pic" data-cover={entry.kind === 'dir' ? entry.path : undefined}>
    {#if art}<ThumbImg url={art} kind={entry.kind} iconSize={40} />{:else}<KindIcon kind={entry.kind} size={40} />{/if}
    {#if card.code}<CoverBadge code={card.code} age={card.age} {small} />{/if}
    {#if entry.offline}<span class="b">{t('Offline')}</span>{:else if card.playMs}<span class="b">{fmtTime(card.playMs)}</span>{/if}
  </span>
  <span class="t" lang={jaLang(card.title)}>{card.title}</span>
  <WorkWords {card} why={sfw.beside(entry.path, why)} />
</button>

<style>
  .wc { display: flex; flex-direction: column; width: 100%; padding: 0; border: 0; background: none; color: inherit; text-align: left; border-radius: var(--radius); }
  .pic { position: relative; display: grid; place-items: center; width: 100%; aspect-ratio: 1; overflow: hidden; border-radius: var(--radius); background: var(--surface-3); transition: box-shadow 0.2s var(--ease); }
  .pic::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); }
  .pic :global(> img) { transition: transform 0.45s var(--ease), opacity 0.25s; }
  @media (hover: hover) { .wc:hover .pic { box-shadow: var(--shadow); } .wc:hover .pic :global(> img) { transform: scale(1.035); } }
  .wc:active .t { color: var(--muted); }
  .off .pic { opacity: 0.45; }
  .b { position: absolute; left: 6px; bottom: 6px; padding: 0 7px; border-radius: 6px; background: rgba(0, 0, 0, 0.66); color: #fff; font-size: 10.5px; font-weight: 500; line-height: 20px; font-variant-numeric: tabular-nums; }
  .t { margin-top: 8px; padding: 0 4px; font-size: 13px; font-weight: 500; line-height: 17px; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
