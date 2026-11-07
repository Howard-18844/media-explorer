<script lang="ts">
  import { api, type TreeNode } from '../lib/api'
  import Tree from './Tree.svelte'
  let { parent = '', current, onGo }: { parent?: string; current: string; onGo: (p: string) => void } = $props()
  let nodes = $state<TreeNode[]>([])
  let open = $state<Record<string, boolean>>({})
  let failed = $state('')
  async function load() {
    try {
      nodes = await api.tree(parent)
      failed = ''
    } catch (e) {
      failed = (e as Error).message
    }
  }
  $effect(() => {
    load()
  })
  // Expand the ancestors of the current folder.
  $effect(() => {
    for (const n of nodes) if (current.startsWith(n.path + '/')) open[n.path] = true
  })
</script>

<ul role={parent ? 'group' : 'tree'}>
  {#each nodes as n (n.path)}
    <li role="treeitem" aria-selected={current === n.path} aria-expanded={n.hasChildren ? !!open[n.path] : undefined}>
      <div class="row" class:sel={current === n.path}>
        {#if n.hasChildren}
          <button class="twist" aria-label={open[n.path] ? 'Collapse ' + n.name : 'Expand ' + n.name}
            onclick={() => (open[n.path] = !open[n.path])}>{open[n.path] ? '▾' : '▸'}</button>
        {:else}<span class="twist"></span>{/if}
        <button class="name" onclick={() => onGo(n.path)}>{n.name}</button>
      </div>
      {#if open[n.path]}<Tree parent={n.path} {current} {onGo} />{/if}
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
  .err { color: var(--danger); font-size: 12px; }
</style>
