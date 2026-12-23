<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import type { Entry, WorkEdition } from '../lib/api'
  import { sfw } from '../lib/sfw.svelte'
  import Icon from './Icon.svelte'
  import { langName, workLink } from '../lib/works'

  // The language editions of a work: the ones here, to switch between, and the ones that are not.
  let { editions, path, site, onOpen }: {
    editions: WorkEdition[]
    path: string // the open work
    site?: string
    onOpen: (e: Entry) => void
  } = $props()
  const secret = $derived(sfw.hides(path))
  const here = $derived(editions.filter((e) => e.current || e.copies?.length))
  const missing = $derived(editions.filter((e) => !e.current && !e.copies?.length))
  const inside = (e: Entry) => path === e.path || path.startsWith(e.path + '/') || e.path.startsWith(path + '/')
</script>

<div class="eds">
  {#each here as e (e.code)}
    {#if e.current}<span class="ed now" aria-current="true" title={secret ? undefined : e.code}>{langName(e)}</span>{/if}
    {#each (e.copies ?? []).filter((c) => !(e.current && inside(c))) as c (c.path)}
      <button class="ed" class:off={c.offline} title={sfw.hides(c.path) ? undefined : `${e.code}: ${c.path}`} onclick={() => onOpen(c)}>
        <span>{e.current ? t('Another copy') : langName(e)}</span><span class="at">{c.offline ? t('Offline, ') : ''}{sfw.beside(c.path, c.location)}</span>
      </button>
    {/each}
  {/each}
  {#if missing.length}
    <span class="not">{t('Not here:')}
      {#each missing as e, i (e.code)}{#if secret}{langName(e)}{:else}<a href={workLink({ source: 'dlsite', code: e.code, site })} title={t('{code} on DLsite', { code: e.code })} target="_blank" rel="noopener noreferrer">{langName(e)}<Icon name="out" size={11} /><span class="say"> {t('on DLsite, opens in a new tab')}</span></a>{/if}{i < missing.length - 1 ? ', ' : ''}{/each}
    </span>
  {/if}
</div>

<style>
  .eds { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-width: 0; }
  .ed { position: relative; display: inline-flex; align-items: center; gap: 8px; min-height: 28px; max-width: 100%; padding: 4px 12px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--text); font-size: 13px; font-weight: 500; line-height: 18px; white-space: nowrap; }
  .now { background: var(--accent-soft); border-color: transparent; color: var(--accent-strong); }
  button.ed:hover { background: var(--hover); border-color: var(--faint); }
  button.ed:active { background: var(--selected); }
  .at { min-width: 0; max-width: 24ch; overflow: hidden; text-overflow: ellipsis; color: var(--muted); font-size: 12px; font-weight: 400; }
  .off { opacity: 0.6; }
  .not { padding-left: 4px; color: var(--muted); font-size: 13px; line-height: 26px; }
  a { position: relative; display: inline-flex; align-items: center; gap: 3px; color: inherit; text-decoration: none; }
  a:hover { color: var(--text); text-decoration: underline; text-underline-offset: 3px; }
  @media (pointer: coarse) { .ed { min-height: 34px; } button.ed::after, a::after { content: ''; position: absolute; inset: -4px 0; } }
  .say { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
