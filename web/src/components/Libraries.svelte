<script lang="ts">
  import type { Library } from '../lib/api'
  import { libraryId } from '../lib/nav'
  import { TYPE_ICONS } from '../lib/library'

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

<nav aria-label="Libraries" class="libs">
  <div class="head">
    <span class="title">Libraries</span>
    {#if isAdmin}
      <button class="iconbtn add" aria-label="Add library" title="Add library" onclick={() => onEdit(null)}>＋</button>
    {/if}
  </div>
  <ul>
    {#each libs as l, i (l.id)}
      <li class:drop={dropAt === i && dragFrom !== i}
        ondragover={(e) => { if (dragFrom !== null) { e.preventDefault(); dropAt = i } }}
        ondrop={(e) => { e.preventDefault(); drop(i) }}>
        <div class="row" class:sel={activeId === l.id}>
          {#if isAdmin}
            <button class="grip" draggable="true" aria-label="Move {l.name}" title="Drag to re-order"
              ondragstart={(e) => { dragFrom = i; e.dataTransfer?.setData('text/plain', String(l.id)) }}
              ondragend={() => { dragFrom = null; dropAt = null }}
              onkeydown={(e) => handleKey(e, i)}>⠿</button>
          {/if}
          <button class="name" aria-current={activeId === l.id ? 'page' : undefined} onclick={() => onGo('lib:' + l.id)}>
            <span class="icon">{l.icon || TYPE_ICONS[l.type]}</span> {l.name}
          </button>
          {#if isAdmin}
            <button class="edit" aria-label="Edit {l.name}" title="Edit library" onclick={() => onEdit(l)}>✎</button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
</nav>

<style>
  .libs { padding: 0 2px 6px; margin-bottom: 6px; border-bottom: 1px solid var(--border); }
  .head { display: flex; align-items: center; justify-content: space-between; padding: 2px 4px 2px 8px; }
  .title { font-size: 12px; font-weight: 600; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
  .add { width: 24px; height: 24px; font-size: 14px; color: var(--muted); }
  ul { list-style: none; margin: 0; padding: 0 0 0 4px; }
  li { border-top: 2px solid transparent; }
  li.drop { border-top-color: var(--accent); }
  .row { display: flex; align-items: center; border-radius: var(--radius-sm); }
  .row:hover { background: var(--hover); }
  .row.sel { background: var(--selected); }
  .name { flex: 1; min-width: 0; text-align: left; background: transparent; border: 0; padding: 4px 4px 4px 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .grip, .edit { flex: none; width: 18px; background: transparent; border: 0; padding: 0; color: var(--muted); font-size: 12px; }
  .grip { cursor: grab; }
  .edit { width: 24px; visibility: hidden; }
  .row:hover .edit, .edit:focus-visible { visibility: visible; }
  @media (hover: none) { .edit { visibility: visible; } }
</style>
