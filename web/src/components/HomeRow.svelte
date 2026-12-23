<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { blockedTags } from '../lib/blocked.svelte'
  import { near } from '../lib/near'
  import { nameOf, sfw } from '../lib/sfw.svelte'
  import { rowTitle, sharedWhy, whyLine, type HomeRow } from '../lib/home'
  import WorkCard from './WorkCard.svelte'
  import Icon from './Icon.svelte'

  let { row, onOpen, onAll }: { row: HomeRow; onOpen: (e: Entry) => void; onAll?: () => void } = $props()

  let list: HTMLUListElement | undefined = $state()
  let width = $state(1024)
  let seen = $state(false) // near the view: the cards are built only then
  let count = $state(10) // how many cards have been built
  const entries = $derived(row.entries.filter((e) => blockedTags.show || !e.blocked))
  const title = $derived(rowTitle(row, entries.some((e) => sfw.hides(e.path)), row.about ? nameOf(row.about) : ''))

  const shared = $derived(sharedWhy(row))
  const reason = (e: Entry) => { const l = whyLine(row.why[e.path]); return shared.has(l) ? '' : l }

  // More cards as the row is pushed along, so pictures are loaded only near what is looked at.
  function more() {
    const first = list?.firstElementChild as HTMLElement | null
    if (list && first) count = Math.max(count, Math.ceil((list.scrollLeft + 2 * list.clientWidth) / first.offsetWidth))
  }
  const push = (dir: 1 | -1) => list?.scrollBy({ left: dir * list.clientWidth * 0.85, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  function keys(e: KeyboardEvent) {
    const dir = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
    if (!dir || !list) return
    const cards = [...list.querySelectorAll<HTMLButtonElement>('button')]
    const next = cards[cards.indexOf(document.activeElement as HTMLButtonElement) + dir]
    if (!next) return
    e.preventDefault()
    e.stopPropagation()
    next.focus()
    more()
  }
</script>

<svelte:window bind:innerWidth={width} />

{#if entries.length}
  <section aria-label={title} use:near={() => (seen = true)}>
    <header>
      <h2>{title}</h2>
      {#if onAll}<button class="btn" onclick={onAll}>{t('See all')}</button>{/if}
    </header>
    <div class="strip">
      {#if seen}
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
        <ul bind:this={list} data-row={row.id} onscroll={more} onkeydown={keys}>
          {#each entries as e, i (e.path)}
            <li>{#if i < count}<WorkCard entry={e} why={reason(e)} small={width < 768} {onOpen} />{/if}</li>
          {/each}
        </ul>
        <button class="arrow back" tabindex="-1" aria-label={t('Scroll back')} onclick={() => push(-1)}><Icon name="chevron" /></button>
        <button class="arrow on" tabindex="-1" aria-label={t('Scroll on')} onclick={() => push(1)}><Icon name="chevron" /></button>
      {/if}
    </div>
  </section>
{/if}

<style>
  section { margin-bottom: 40px; }
  header { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 40px; margin-bottom: 10px; }
  h2 { margin: 0; min-width: 0; font: 600 19px/1.3 var(--font-display); letter-spacing: -0.015em; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  header .btn { flex: none; height: 40px; }
  .strip { position: relative; min-height: 232px; }
  ul { display: grid; grid-auto-flow: column; grid-auto-columns: 164px; gap: 16px; list-style: none; margin: 0 calc(-1 * var(--gutter)); padding: 2px var(--gutter) 10px; overflow-x: auto; overscroll-behavior-x: contain; scroll-snap-type: x proximity; scroll-padding: 0 var(--gutter); }
  @media (pointer: coarse) { ul { scrollbar-width: none; } ul::-webkit-scrollbar { display: none; } }
  li { scroll-snap-align: start; min-width: 0; }
  .arrow { position: absolute; top: 62px; width: 40px; height: 40px; display: grid; place-items: center; border-radius: 50%; border: 1px solid var(--border); background: var(--surface); color: var(--text); box-shadow: var(--shadow); opacity: 0; transition: opacity 0.18s var(--ease); }
  .back { left: -12px; }
  .back :global(svg) { transform: rotate(180deg); }
  .on { right: -12px; }
  .strip:hover .arrow { opacity: 1; }
  @media (hover: none) { .arrow { display: none; } }
  @media (max-width: 767px) { ul { grid-auto-columns: 138px; gap: 12px; } .strip { min-height: 206px; } }
</style>
