<script lang="ts">
  import { onMount } from 'svelte'
  import { jaLang, t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { keptLists } from '../lib/kept'
  import { follows, releasePage, releases, type Release } from '../lib/follows.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import { HIDDEN, sfw } from '../lib/sfw.svelte'
  import WorkCard from './WorkCard.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import Icon from './Icon.svelte'
  import { near } from '../lib/near'

  // New works of followed voices and circles: owned ones open here, others on DLsite.
  // Not there at all when nothing is followed or nothing was found.
  let { onOpen, onManage, note = $bindable(''), visible = $bindable(false) }: {
    onOpen: (e: Entry) => void
    onManage: () => void
    note?: string // why nothing new comes, for the list of followed names
    visible?: boolean
  } = $props()

  let list = $state.raw<Release[]>([])
  let strip: HTMLUListElement | undefined = $state()
  let seen = $state(false) // near the view: covers are loaded only then
  let count = $state(10)
  function more() {
    const first = strip?.firstElementChild as HTMLElement | null
    if (strip && first) count = Math.max(count, Math.ceil((strip.scrollLeft + 2 * strip.clientWidth) / first.offsetWidth))
  }
  let width = $state(1024)
  let alive = true
  function load() {
    releases().then((r) => {
      if (!alive) return
      keptLists.put('releases', r.releases)
      list = r.releases
      note = r.note ?? ''
    }, () => {})
  }
  onMount(() => {
    list = (keptLists.get('releases') as Release[] | undefined) ?? []
    void follows.load()
    return () => { alive = false }
  })
  // Again when somebody was unfollowed.
  $effect(() => { void follows.list; load() })
  const shown = $derived(follows.list.length ? list.filter((r) => blockedTags.show || !r.entry?.blocked) : [])
  $effect(() => { visible = shown.length > 0 })
</script>

<svelte:window bind:innerWidth={width} />

{#if shown.length}
  <section aria-labelledby="follow-title" use:near={() => (seen = true)}>
    <header>
      <h2 id="follow-title">{t('New from people you follow')}</h2>
      <button type="button" class="btn" onclick={onManage}>{t('Following')}</button>
    </header>
    <ul bind:this={strip} onscroll={more}>
      {#each shown as r, i (r.code)}
        <li>
          {#if !seen || i >= count}
            <div class="rel"><span class="pic"></span></div>
          {:else if r.entry}
            <WorkCard entry={r.entry} why={t('Owned')} small={width < 768} {onOpen} />
          {:else if sfw.on && !r.allAges}
            <!-- It may be anything: no picture, name or link. -->
            <div class="rel"><span class="pic"></span><span class="t">{t(HIDDEN)}</span>{#if r.owned}<span class="c">{t('Owned')}</span>{/if}</div>
          {:else}
            <a class="rel" href={releasePage(r.code)} target="_blank" rel="noopener noreferrer">
              <span class="pic">
                {#if r.cover}<ThumbImg url={r.cover} kind="audio" />{/if}
                {#if r.new}<span class="new">{t('New|release')}</span>{/if}
              </span>
              <span class="t" lang={jaLang(r.title)}>{r.title}</span>
              {#if r.circle}<span class="c">{r.circle}</span>{/if}
              <span class="c">{r.released}</span>
              <span class="c out">{r.owned ? t('Owned') : t('Open on DLsite')}<Icon name="out" size={12} /></span>
            </a>
          {/if}
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  section { margin-bottom: 40px; }
  header { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 40px; margin-bottom: 10px; }
  h2 { margin: 0; min-width: 0; font: 600 19px/1.3 var(--font-display); letter-spacing: -0.015em; }
  header .btn { flex: none; height: 40px; }
  ul { display: grid; grid-auto-flow: column; grid-auto-columns: 164px; justify-content: start; gap: 16px; list-style: none; margin: 0 calc(-1 * var(--gutter)); padding: 2px var(--gutter) 10px; overflow-x: auto; overscroll-behavior-x: contain; scroll-snap-type: x proximity; scroll-padding: 0 var(--gutter); }
  @media (pointer: coarse) { ul { scrollbar-width: none; } ul::-webkit-scrollbar { display: none; } }
  li { scroll-snap-align: start; min-width: 0; }
  .rel { display: flex; flex-direction: column; color: inherit; text-decoration: none; border-radius: var(--radius); }
  .pic { position: relative; display: block; width: 100%; aspect-ratio: 1; overflow: hidden; border-radius: var(--radius); background: var(--surface-3); }
  .pic::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); }
  .new { position: absolute; left: 6px; top: 6px; padding: 0 7px; border-radius: 6px; background: rgba(0, 0, 0, 0.66); color: #fff; font-size: 11px; font-weight: 600; line-height: 20px; }
  .t { margin-top: 8px; padding: 0 4px; font-size: 13px; font-weight: 500; line-height: 17px; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  .c { padding: 0 4px; color: var(--muted); font-size: 12px; line-height: 17px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .out { display: flex; align-items: center; gap: 4px; }
  @media (max-width: 767px) { ul { grid-auto-columns: 138px; gap: 12px; } }
</style>
