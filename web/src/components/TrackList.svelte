<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { t } from '../lib/i18n.svelte'
  import { tick, untrack } from 'svelte'
  import type { Entry } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { fraction, resumeAt } from '../lib/progress'
  import { fmtTime } from '../lib/time'
  import { nameOf, tipOf } from '../lib/sfw.svelte'
  import { foldersAbove, keepOpen, openAtFirst, openIn, treeOf, type TreeNode } from '../lib/tree'
  import Icon from './Icon.svelte'
  import MarkButtons, { type OnMark } from './MarkButtons.svelte'
  import ContextMenu from './ContextMenu.svelte'
  import { files } from '../lib/files.svelte'
  import RowThumb from './RowThumb.svelte'

  // The tracks of a folder. With list in tree order (lib/tree.ts) its folders open in place; what
  // was open is there again next time.
  let { path, list, poster = '', highlight = null, hideWatched = false, onPlay, onMark }: {
    path: string // the folder the list is of
    list: Entry[]
    poster?: string
    highlight?: string | null // a track to point out
    hideWatched?: boolean
    onPlay: (e: Entry) => void
    onMark: OnMark
  } = $props()

  const nodes = $derived(treeOf(list))
  const here = $derived(path) // the value: a refresh of the same folder leaves what is open alone
  let open = $state.raw(new Set<string>())
  $effect.pre(() => {
    const p = here, h = highlight
    untrack(() => { open = new Set([...(openIn(p) ?? openAtFirst(nodes)), ...foldersAbove(list, h), ...foldersAbove(list, player.current?.path)]) })
  })
  function toggle(dir: string) {
    const next = new Set(open)
    if (!next.delete(dir)) next.add(dir)
    open = next
    keepOpen(path, [...next])
  }

  const playing = (e: Entry) => player.current?.path === e.path
  const hidden = (n: TreeNode): boolean => hideWatched && (n.entry.kind === 'dir' ? n.children.every(hidden) : !!n.entry.watched && !playing(n.entry))
  const count = (n: TreeNode) => t(n.files === 1 ? '{n} track' : '{n} tracks', { n: n.files })

  // What can be done to a file or folder here: the same as in a list of files.
  let menu = $state<{ x: number; y: number; entry: Entry; from: HTMLElement } | null>(null)
  function more(ev: MouseEvent, entry: Entry) {
    if (!files.allowed) return
    ev.preventDefault()
    const from = ev.currentTarget as HTMLElement
    const r = from.getBoundingClientRect()
    menu = ev.type === 'click' ? { x: r.right - 200, y: r.bottom + 4, entry, from } : { x: ev.clientX, y: ev.clientY, entry, from }
  }

  let root: HTMLElement | undefined = $state()
  $effect(() => {
    if (highlight) void tick().then(() => root?.querySelector('[data-hl]')?.scrollIntoView({ block: 'center' }))
  })
</script>

{#snippet ends(e: Entry)}
  <span class="ends"><MarkButtons entry={e} {onMark} compact />{#if files.allowed}<button class="more" aria-label={t('More for {name}', { name: nameOf(e) })} title={t('More')} aria-haspopup="menu" onclick={(ev) => more(ev, e)}><Icon name="dots" size={16} /></button>{/if}</span>
{/snippet}

{#snippet level(all: TreeNode[], label: string)}
  <ol aria-label={label}>
    {#each all as n, i (n.entry.path)}
      {@const e = n.entry}
      {#if hidden(n)}<!-- left out -->
      {:else if e.kind === 'dir'}
        {@const on = open.has(e.path)}
        <li>
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class="line" oncontextmenu={(ev) => more(ev, e)}>
            <button class="row" aria-expanded={on} onclick={() => toggle(e.path)}>
              <span class="lead" class:on><Icon name="chevron" size={14} /></span>
              <RowThumb entry={e} track />
              <span class="words">
                <span class="name" lang={jaLang(nameOf(e))} title={tipOf(e)}>{nameOf(e)}</span>
                <span class="side"><span>{count(n)}</span>{#if n.ms}<span class="time">{fmtTime(n.ms)}</span>{/if}</span>
              </span>
            </button>
            {@render ends(e)}
          </div>
          {#if on}<div class="in">{@render level(n.children, nameOf(e))}</div>{/if}
        </li>
      {:else}
        {@const p = player.progressFor(e)}
        {@const now = playing(e)}
        <li class="file">
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class="line" oncontextmenu={(ev) => more(ev, e)} class:hl={highlight === e.path} class:now data-hl={highlight === e.path ? '' : undefined}>
            <button class="row" disabled={!!e.offline} aria-current={now ? 'true' : undefined} onclick={() => onPlay(e)}>
              <span class="lead">
                {#if now && !player.paused}<span class="eq" role="img" aria-label={t('Playing')}><i></i><i></i><i></i></span>
                {:else if now}<Icon name="play" size={14} fill />
                {:else}{i + 1}{/if}
              </span>
              <RowThumb entry={e} {poster} track />
              <span class="words">
                <span class="name" lang={jaLang(nameOf(e))} title={tipOf(e)}>{nameOf(e)}</span>
                <span class="side">
                  {#if resumeAt(p) > 0}<span class="prog" title={t('Stopped at {time}', { time: fmtTime(p!.positionMs) })}><span style="width:{fraction(p) * 100}%"></span></span>{/if}
                  <span class="time">{e.durationMs ? fmtTime(e.durationMs) : ''}</span>
                </span>
              </span>
            </button>
            {@render ends(e)}
          </div>
        </li>
      {/if}
    {/each}
  </ol>
{/snippet}

<div class="tracks" bind:this={root}>{@render level(nodes, t('Tracks'))}</div>
{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={files.items([menu.entry], false)} onClose={() => { const f = menu?.from; menu = null; (f?.matches('button') ? f : f?.querySelector<HTMLElement>('.row'))?.focus({ preventScroll: true }) }} />
{/if}

<style>
  ol { list-style: none; margin: 0; padding: 0; }
  .tracks { border-top: 1px solid var(--border); }
  .line { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; border-bottom: 1px solid var(--border); }
  /* Rows out of sight cost nothing to draw. */
  .file { content-visibility: auto; contain-intrinsic-size: auto 59px; }
  .row { display: flex; align-items: center; gap: 14px; min-width: 0; min-height: 58px; padding: 8px 10px 8px 4px; border: 0; background: transparent; color: inherit; text-align: left; }
  .row:focus-visible, .line :global(.m:focus-visible) { outline-offset: -2px; }
  .line :global(.m[aria-pressed='false']) { color: var(--muted); }
  .line :global(.m[aria-pressed='false']:hover) { color: var(--text); }
  .ends { display: flex; align-items: center; }
  .more { display: grid; place-items: center; width: 32px; height: 32px; margin-right: 4px; padding: 0; border: 0; border-radius: var(--radius-sm); background: transparent; color: var(--muted); }
  .more:hover { background: var(--hover); color: var(--text); }
  .more:focus-visible { outline-offset: -2px; }
  .line:hover { background: var(--hover); }
  .line.hl { background: var(--accent-soft); }
  .lead { flex: none; display: grid; place-items: center; width: 28px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .lead :global(.ic) { transition: transform 0.2s var(--ease-out); }
  .lead.on :global(.ic) { transform: rotate(90deg); }
  .name { flex: 1; min-width: 0; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .now .name, .now .lead { color: var(--accent-strong); }
  .words { flex: 1; min-width: 0; display: flex; align-items: center; gap: 16px; }
  .side { flex: none; display: flex; align-items: center; gap: 14px; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .time { min-width: 52px; text-align: right; }
  .prog { width: 72px; height: 3px; border-radius: 3px; background: var(--border-strong); overflow: hidden; }
  .prog span { display: block; height: 100%; background: var(--accent); }
  .in { padding-left: 28px; animation: me-fade 0.2s var(--ease); }
  .eq { display: inline-flex; gap: 2px; align-items: flex-end; height: 14px; }
  .eq i { width: 3px; height: 14px; background: var(--accent); border-radius: 1px; transform-origin: bottom; animation: eq 0.9s ease-in-out infinite; }
  .eq i:nth-child(2) { animation-delay: -0.3s; }
  .eq i:nth-child(3) { animation-delay: -0.6s; }
  @keyframes eq { 0%, 100% { transform: scaleY(0.3); } 50% { transform: none; } }
  @media (max-width: 767px) {
    .row { gap: 10px; min-height: 56px; padding: 8px 4px 8px 0; }
    .lead { width: 20px; }
    .name { white-space: normal; overflow-wrap: anywhere; font-size: 14px; line-height: 1.3; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; }
    .words { flex-direction: column; align-items: stretch; gap: 2px; }
    .side { gap: 10px; font-size: 12px; }
    .time { min-width: 0; order: -1; }
    .prog { width: 56px; }
    .in { padding-left: 12px; }
    .line :global(.marks) { gap: 0; }
  }
  @media (pointer: coarse) { .line :global(.m) { height: 44px; width: 40px; } .more { height: 44px; width: 32px; margin-right: 0; } }
</style>
