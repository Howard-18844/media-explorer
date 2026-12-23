<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import { untrack } from 'svelte'
  import { sfw } from '../lib/sfw.svelte'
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
          <button class="twist" aria-label={(open[n.path] ? t('Collapse ') : t('Expand ')) + sfw.name(n.path, n.name)}
            onclick={() => (offline(n) && !open[n.path] ? onOffline(n.name) : (open[n.path] = !open[n.path]))}><span class="chev" class:down={open[n.path]}><Icon name="chevron" size={12} /></span></button>
        {:else}<span class="twist"></span>{/if}
        <button class="name" class:offline={offline(n)} data-go={offline(n) ? undefined : n.path} title={offline(n) ? t('Drive offline') : undefined}
          onclick={() => (offline(n) ? onOffline(n.name) : onGo(n.path))}>{#if n.drive}<Icon name="drive" size={15} />{/if}<span>{sfw.name(n.path, n.name)}</span></button>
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
  .twist { width: 18px; flex: none; background: transparent; border: 0; padding: 0; color: var(--faint); display: grid; place-items: center; height: 30px; }
  .chev { display: block; transition: transform 0.15s var(--ease); }
  .chev.down { transform: rotate(90deg); }
  .name { flex: 1; min-width: 0; text-align: left; background: transparent; border: 0; padding: 5px 4px; display: flex; align-items: center; gap: 8px; color: var(--muted); }
  .name span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row:hover .name, .sel .name { color: var(--text); }
  .name.offline { opacity: 0.45; }
  .err { color: var(--danger); font-size: 12px; }
</style>
