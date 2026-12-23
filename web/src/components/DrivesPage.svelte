<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount, untrack } from 'svelte'
  import { api, type Library, type Volume } from '../lib/api'
  import { keptLists } from '../lib/kept'
  import { formatBytes } from '../lib/library'
  import { sfw } from '../lib/sfw.svelte'
  import Icon from './Icon.svelte'

  // Where the tab Drives starts: the libraries, and every drive with the room left on it.
  let { libs, isAdmin, view, hideOffline, signal, onGo, onOffline, onEdit, onReorder, onCleanUp }: {
    libs: Library[]
    isAdmin: boolean
    view: 'grid' | 'details'
    hideOffline: boolean
    signal: number // goes up when a drive comes or goes
    onGo: (loc: string) => void
    onOffline: (label: string) => void
    onEdit: (lib: Library | null) => void
    onReorder: (ids: number[]) => void
    onCleanUp: () => void
  } = $props()

  let drives = $state.raw<Volume[] | null>((keptLists.get('drives') as Volume[] | undefined) ?? null)
  let failed = $state(false)
  let again = $state(0)
  let arranging = $state(false)
  let alive = true
  onMount(() => () => (alive = false))
  $effect(() => {
    void signal
    void again
    untrack(() => {
      failed = false
      api.volumes().then((v) => { if (!alive) return; drives = v; keptLists.put('drives', v) }, () => { if (alive && !drives) failed = true })
    })
  })
  const shown = $derived(drives?.filter((d) => d.online || !hideOffline))
  const at = (d: Volume) => (d.rel ? d.root + '/' + d.rel : d.root)
  const nameOf = (d: Volume) => sfw.name(at(d), d.rel || d.name || d.root)
  const used = (d: Volume) => (d.total ? 1 - (d.free ?? 0) / d.total : 0)
  function move(i: number, by: number) {
    const ids = libs.map((l) => l.id)
    const [id] = ids.splice(i, 1)
    ids.splice(i + by, 0, id)
    onReorder(ids)
  }
</script>

<div class="drives" data-scroll>
  {#if libs.length || isAdmin}
    <section aria-labelledby="dl-title">
      <div class="head">
        <h1 id="dl-title">{t('Libraries')}</h1>
        {#if isAdmin && libs.length > 1}<button class="btn" aria-pressed={arranging} onclick={() => (arranging = !arranging)}>{arranging ? t('Done') : t('Arrange')}</button>{/if}
        {#if isAdmin && !arranging}<button class="btn" onclick={() => onEdit(null)}><Icon name="plus" />{t('Add')}</button>{/if}
      </div>
      {#if libs.length}
        <ul class="list">
          {#each libs as l, i (l.id)}
            <li>
              <button class="go" data-go={'lib:' + l.id} onclick={() => onGo('lib:' + l.id)}>
                <span class="sign">{#if l.icon}{l.icon}{:else}<Icon name={l.type} size={20} />{/if}</span>
                <span class="txt"><span class="name">{l.name}</span><small>{l.folders.length} {l.folders.length === 1 ? t('folder') : t('folders')}</small></span>
                {#if !arranging}<Icon name="chevron" />{/if}
              </button>
              {#if arranging}
                <button class="iconbtn" aria-label={t('Move {name} up', { name: l.name })} disabled={i === 0} onclick={() => move(i, -1)}><Icon name="up" /></button>
                <button class="iconbtn" aria-label={t('Move {name} down', { name: l.name })} disabled={i === libs.length - 1} onclick={() => move(i, 1)}><Icon name="down" /></button>
              {:else if isAdmin}<button class="iconbtn" aria-label={t('Edit the library {name}', { name: l.name })} onclick={() => onEdit(l)}><Icon name="edit" /></button>{/if}
            </li>
          {/each}
        </ul>
      {:else}<p class="none">{t('A library joins folders of several drives into one list. Add one to start.')}</p>{/if}
    </section>
  {/if}

  <section aria-labelledby="dd-title">
    <div class="head"><h1 id="dd-title">{t('Drives')}</h1>{#if isAdmin}<button class="btn" onclick={onCleanUp}><Icon name="trash" />{t('Clean up')}</button>{/if}</div>
    {#if shown?.length}
      <ul class={view === 'grid' ? 'cards' : 'list'}>
        {#each shown as d (at(d))}
          <li class:off={!d.online}>
            <button class="go" data-go={d.online ? at(d) : undefined} onclick={() => (d.online ? onGo(at(d)) : onOffline(d.name || d.root))}>
              <span class="sign"><Icon name="drive" size={view === 'grid' ? 26 : 20} /></span>
              <span class="txt">
                <span class="name">{nameOf(d)}</span>
                {#if !d.online}<small>{t('Offline')}</small>{:else if d.total}<small>{t('{free} free of {total}', { free: formatBytes(d.free ?? 0) || '0 B', total: formatBytes(d.total) })}</small>{/if}
              </span>
              {#if view === 'grid'}{#if d.total}<span class="room" aria-hidden="true"><span style="transform:scaleX({d.online ? used(d) : 0})"></span></span>{/if}{:else}<Icon name="chevron" />{/if}
            </button>
          </li>
        {/each}
      </ul>
    {:else if failed}
      <p class="none">{t('The drives did not load.')} <button class="link" onclick={() => again++}>{t('Try again')}</button></p>
    {:else if drives}
      <p class="none">{drives.length ? t('No drive is connected right now.') : t('No drives are set up on this server.')}</p>
    {:else}<ul class={view === 'grid' ? 'cards' : 'list'} aria-hidden="true"><li class="wait"></li><li class="wait"></li></ul>{/if}
  </section>
</div>

<style>
  .drives { height: 100%; overflow: hidden auto; padding: 28px clamp(16px, 4vw, 40px) 40px; }
  section { margin-bottom: 40px; }
  .head { display: flex; align-items: center; gap: 8px; min-height: 36px; margin-bottom: 12px; }
  h1 { flex: 1; margin: 0; font: 600 19px/1.3 var(--font-display); letter-spacing: -0.015em; }
  ul { list-style: none; margin: 0; padding: 0; }
  .list { border-top: 1px solid var(--border); }
  .list li { display: flex; align-items: center; border-bottom: 1px solid var(--border); }
  .list .iconbtn { width: 40px; height: 40px; }
  .go { flex: 1; min-width: 0; display: flex; align-items: center; gap: 14px; min-height: 60px; padding: 8px; border: 0; background: none; color: inherit; text-align: left; border-radius: var(--radius-sm); }
  .go:hover { background: var(--hover); }
  .go > :global(.ic) { color: var(--muted); }
  .sign { flex: none; display: grid; place-items: center; width: 28px; font-size: 20px; color: var(--accent); }
  .txt { flex: 1; min-width: 0; display: grid; gap: 1px; }
  .name { font-size: 15px; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(230px, 1fr)); gap: 14px; }
  .cards .go { width: 100%; height: 100%; display: grid; gap: 14px; justify-items: start; padding: 18px; background: var(--surface-3); border-radius: var(--radius); }
  .cards .go:hover { box-shadow: var(--shadow); }
  .cards .sign { width: auto; }
  .cards .txt, .cards .room { width: 100%; }
  .room { height: 4px; border-radius: 4px; background: var(--border-strong); overflow: hidden; }
  .room span { display: block; height: 100%; background: var(--muted); transform-origin: 0 0; }
  .off { opacity: 0.55; }
  .wait { height: 60px; border-radius: var(--radius); background: var(--hover); }
  .cards .wait { height: 130px; }
  .none { margin: 0; color: var(--muted); }
  .link { min-height: 40px; padding: 0 4px; border: 0; background: none; color: var(--accent-strong); font-weight: 500; }
  @media (max-width: 767px) {
    .drives { padding-top: 12px; }
    .head .btn { height: 40px; }
    .cards { grid-template-columns: 1fr 1fr; gap: 12px; }
    .cards .go { padding: 14px; }
    .cards small { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  }
</style>
