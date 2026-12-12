<script lang="ts">
  import { untrack } from 'svelte'
  import { api, type TreeNode } from '../lib/api'
  import Tree from './Tree.svelte'
  // volume: the latest "volume" event (seq bumps per event); a list whose parent is that
  // volume's root refetches, so drives coming and going show at once.
  let { parent = '', current, onGo, onOffline, volume = null, hideOffline = false }: {
    parent?: string
    current: string
    onGo: (p: string) => void
    onOffline: (label: string) => void
    volume?: { root: string; seq: number } | null
    hideOffline?: boolean // leave out drives that are not connected
  } = $props()
  let nodes = $state<TreeNode[]>([])
  let open = $state<Record<string, boolean>>({})
  let failed = $state('')
  let loadSeq = 0
  async function load() {
    const seq = ++loadSeq
    try {
      const r = await api.tree(parent)
      if (seq !== loadSeq) return
      nodes = r
      failed = ''
    } catch (e) {
      if (seq !== loadSeq) return
      failed = (e as Error).message
    }
  }
  $effect(() => {
    load()
  })
  let seen = untrack(() => volume?.seq ?? 0)
  $effect(() => {
    const v = volume
    if (!v || v.seq === seen) return
    seen = v.seq
    if (v.root === untrack(() => parent)) untrack(load)
  })
  // Expand the ancestors of the current folder.
  $effect(() => {
    for (const n of nodes) if (current.startsWith(n.path + '/')) open[n.path] = true
  })
  const offline = (n: TreeNode) => !!n.drive && n.online === false
</script>

<ul role={parent ? 'group' : 'tree'}>
  {#each nodes.filter((n) => !(hideOffline && offline(n))) as n (n.path)}
    <li role="treeitem" aria-selected={current === n.path} aria-expanded={n.hasChildren ? !!open[n.path] : undefined}>
      <div class="row" class:sel={current === n.path}>
        {#if n.hasChildren}
          <!-- Expanding an offline drive only says so; one already expanded can still collapse. -->
          <button class="twist" aria-label={open[n.path] ? 'Collapse ' + n.name : 'Expand ' + n.name}
            onclick={() => (offline(n) && !open[n.path] ? onOffline(n.name) : (open[n.path] = !open[n.path]))}>{open[n.path] ? '▾' : '▸'}</button>
        {:else}<span class="twist"></span>{/if}
        <button class="name" class:offline={offline(n)} title={offline(n) ? 'Drive offline' : undefined}
          onclick={() => (offline(n) ? onOffline(n.name) : onGo(n.path))}>{n.drive ? '💾 ' : ''}{n.name}</button>
      </div>
      {#if open[n.path]}<Tree parent={n.path} {current} {onGo} {onOffline} {volume} {hideOffline} />{/if}
    </li>
  {/each}
  {#if failed}<li class="err">{failed}</li>{/if}
</ul>

<style>
  ul { list-style: none; margin: 0; padding: 0 0 0 12px; }
  ul[role="tree"] { padding-left: 4px; }
  .row { display: flex; align-items: center; border-radius: var(--radius-sm); }
  .row:hover { background: var(--hover); }
  .row.sel { background: var(--selected); }
  .twist { width: 18px; flex: none; background: transparent; border: 0; padding: 0; color: var(--muted); font-size: 11px; }
  .name { flex: 1; min-width: 0; text-align: left; background: transparent; border: 0; padding: 4px 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name.offline { opacity: 0.45; }
  .err { color: var(--danger); font-size: 12px; }
</style>
