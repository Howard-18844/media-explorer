<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import type { Library } from '../lib/api'
  import { libraryId } from '../lib/nav'

  let { libs, current, isAdmin, onGo, onEdit, onReorder }: {
    libs: Library[]
    current: string
    isAdmin: boolean
    onGo: (loc: string) => void
    onEdit: (lib: Library | null) => void
    onReorder: (ids: number[]) => void
  } = $props()

  const activeId = $derived(libraryId(current))
  let dragFrom = $state<number | null>(null)
  let dropAt = $state<number | null>(null)

  function moved(from: number, to: number): number[] {
    const ids = libs.map((l) => l.id)
    const [id] = ids.splice(from, 1)
    ids.splice(to, 0, id)
    return ids
  }
  function drop(to: number) {
    if (dragFrom !== null && dragFrom !== to) onReorder(moved(dragFrom, to))
    dragFrom = null
    dropAt = null
  }
  // Keyboard re-order on the drag handle.
  function handleKey(e: KeyboardEvent, i: number) {
    const to = e.key === 'ArrowUp' ? i - 1 : e.key === 'ArrowDown' ? i + 1 : -1
    if (to < 0 || to >= libs.length) return
    e.preventDefault()
    onReorder(moved(i, to))
  }
</script>

<nav aria-label={t('Libraries')} class="libs">
  <div class="head">
    <span class="title">{t('Libraries')}</span>
    {#if isAdmin}
      <button class="iconbtn add" aria-label={t('Add library')} title={t('Add library')} onclick={() => onEdit(null)}><Icon name="plus" /></button>
    {/if}
  </div>
  <ul>
    {#each libs as l, i (l.id)}
      <li class:drop={dropAt === i && dragFrom !== i}
        ondragover={(e) => { if (dragFrom !== null) { e.preventDefault(); dropAt = i } }}
        ondrop={(e) => { e.preventDefault(); drop(i) }}>
        <div class="row" class:sel={activeId === l.id}>
          {#if isAdmin}
            <button class="grip" draggable="true" aria-label={t('Move {name}', { name: l.name })} title={t('Drag to re-order')}
              ondragstart={(e) => { dragFrom = i; e.dataTransfer?.setData('text/plain', String(l.id)) }}
              ondragend={() => { dragFrom = null; dropAt = null }}
              onkeydown={(e) => handleKey(e, i)}><Icon name="grip" size={14} /></button>
          {/if}
          <button class="name" data-go={'lib:' + l.id} aria-current={activeId === l.id ? 'page' : undefined} onclick={() => onGo('lib:' + l.id)}>
            <span class="icon">{#if l.icon}{l.icon}{:else}<Icon name={l.type} size={17} />{/if}</span><span class="lname">{l.name}</span>
          </button>
          {#if isAdmin}
            <button class="edit" aria-label={t('Edit {name}', { name: l.name })} title={t('Edit library')} onclick={() => onEdit(l)}><Icon name="edit" size={14} /></button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
</nav>

<style>
  .libs { padding: 0; }
  .head { display: flex; align-items: center; justify-content: space-between; padding: 0 4px 2px 10px; }
  .title { font-size: 12px; font-weight: 500; color: var(--faint); }
  .add { width: 24px; height: 24px; font-size: 14px; color: var(--muted); }
  ul { list-style: none; margin: 0; padding: 0; }
  li { border-top: 2px solid transparent; }
  li.drop { border-top-color: var(--accent); }
  .row { display: flex; align-items: center; border-radius: var(--radius-sm); }
  .row:hover { background: var(--hover); }
  .row.sel { background: var(--selected); }
  .name { flex: 1; min-width: 0; text-align: left; background: transparent; border: 0; padding: 7px 4px 7px 10px; display: flex; align-items: center; gap: 10px; font-weight: 500; color: var(--muted); }
  .lname { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .icon { display: grid; place-items: center; width: 17px; flex: none; }
  .row:hover .name, .sel .name { color: var(--text); }
  .sel .icon { color: var(--accent); }
  .grip, .edit { flex: none; width: 18px; background: transparent; border: 0; padding: 0; color: var(--muted); font-size: 12px; }
  .grip, .edit { display: grid; place-items: center; height: 28px; }
  .grip { cursor: grab; order: 3; opacity: 0; }
  .row:hover .grip, .grip:focus-visible { opacity: 1; }
  .edit { width: 24px; visibility: hidden; }
  .row:hover .edit, .edit:focus-visible { visibility: visible; }
  @media (hover: none) { .edit { visibility: visible; } .grip { opacity: 1; } }
</style>
