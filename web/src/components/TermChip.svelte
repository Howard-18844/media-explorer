<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import type { TermKind } from '../lib/api'
  import { tagName, tagWords } from '../lib/tagWords.svelte'
  import { hue } from '../lib/works'

  // A tag, person, circle or series of a work: opens everything with it. Tags and people have a
  // colour of their own, the same everywhere; circles, series and dates stay plain.
  let { kind, name, alt = '', onTerm }: {
    kind: TermKind
    name: string
    alt?: string // the name in the other language
    onTerm: (kind: TermKind, name: string) => void
  } = $props()
  const tip = $derived(kind === 'tag' ? tagWords.others(name) : alt)
  const plain = $derived(kind === 'maker' || kind === 'series' || kind === 'month')
</script>

<button class="term" class:tinted={!plain} style={plain ? undefined : `--h:${hue(name)}`} title={(tip ? tip + '. ' : '') + t('Show everything with this')} onclick={() => onTerm(kind, name)}>{kind === 'tag' ? tagName(name) : name}</button>

<style>
  .term { position: relative; max-width: 100%; min-height: 28px; padding: 3px 11px; border: 0; border-radius: 999px; font-size: 13px; font-weight: 500; line-height: 1.4; text-align: left; overflow-wrap: anywhere; }
  .term:not(.tinted) { background: var(--selected); color: var(--text); }
  .term::before { content: ''; position: absolute; inset: 0; border-radius: inherit; background: currentColor; opacity: 0; transition: opacity 0.12s var(--ease); }
  .term:hover::before { opacity: 0.08; }
  .term:active::before { opacity: 0.16; }
  /* A finger gets some of the space around it too. */
  @media (pointer: coarse) { .term { min-height: 32px; } .term::after { content: ''; position: absolute; inset: -4px 0; } }
</style>
