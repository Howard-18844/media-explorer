<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import type { TermKind, Work } from '../lib/api'
  import Icon from './Icon.svelte'
  import Rating from './Rating.svelte'
  import { AGE, workLink } from '../lib/works'
  import { fmtTime } from '../lib/time'

  // The one line of facts about a work: stars, length, age, date, and its page at the shop.
  let { work, playMs = work.playMs ?? 0, secret = false, onTerm }: { work: Work; secret?: boolean /* no link that names it (SFW mode) */; playMs?: number; onTerm: (kind: TermKind, name: string) => void } = $props()
</script>

<div class="facts">
  {#if work.rating}<Rating rating={work.rating} votes={work.votes} />{/if}
  {#if playMs}<span title={t('Playing time')}>{fmtTime(playMs)}</span>{/if}
  {#if work.age}<span class="age" title={t(AGE[work.age].label)}>{t(work.age === 'all' ? AGE.all.label : AGE[work.age].short)}</span>{/if}
  {#if work.released}<button title={t('Released on this day. Show everything from this month')} onclick={() => onTerm('month', work.released!.slice(0, 7))}>{work.released}</button>{/if}
  {#if !secret}<a href={workLink(work)} target="_blank" rel="noopener noreferrer">{work.source === 'dlsite' ? 'DLsite' : t('r18.dev')}<Icon name="out" size={12} /><span class="say"> {t('opens in a new tab')}</span></a>{/if}
</div>

<style>
  .facts { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 16px; min-height: 24px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .age { padding: 0 6px; border: 1px solid var(--border-strong); border-radius: 5px; font-size: 12px; font-weight: 600; line-height: 18px; }
  button, a { position: relative; display: inline-flex; align-items: center; gap: 4px; padding: 0; border: 0; background: none; color: inherit; text-decoration: none; }
  button::after, a::after { content: ''; position: absolute; inset: -10px -6px; }
  button:hover, a:hover { color: var(--text); text-decoration: underline; text-underline-offset: 3px; }
  .say { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
