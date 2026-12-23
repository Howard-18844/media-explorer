<script lang="ts">
  import { dirOf, filesApi, nameOf, type Recent } from '../lib/files'
  import { files } from '../lib/files.svelte'
  import { shown } from '../lib/shown'
  import Icon, { type IconName } from './Icon.svelte'

  let list = $state.raw<Recent[] | null>(null)
  let error = $state('')
  async function load() {
    try { list = (await filesApi.changes()).changes; error = '' } catch (e) { error = (e as Error).message || 'The server could not be reached.' }
  }
  $effect(() => { void files.changes; void load() })
  const ICONS: Record<Recent['kind'], IconName> = { rename: 'edit', move: 'moveUp', delete: 'trash', restore: 'undo' }
  const AT = new Intl.DateTimeFormat(undefined, { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
  const more = (c: Recent) => (c.count > 1 ? ` and ${c.count - 1} more` : '')
  const title = (c: Recent) => ({ rename: 'Renamed', move: 'Moved', delete: 'Deleted', restore: 'Put back' })[c.kind] + ` “${shown(c.from, nameOf(c.from), c.to)}”` + more(c)
  const detail = (c: Recent) => (c.kind === 'rename' ? `Now “${shown(c.to, nameOf(c.to), c.from)}”` : c.kind === 'delete' ? `From ${shown(c.from, dirOf(c.from), c.to)}` : `To ${shown(c.to, dirOf(c.to), c.from)}`)
</script>

<header>
  <h3>Recent changes</h3>
  <p>Take back what was renamed, moved or deleted here, up to half a year later.</p>
</header>
<div class="list" aria-busy={list === null}>
  {#if error}<p class="empty bad" role="alert">{error} <button class="btn" onclick={load}>Try again</button></p>
  {:else if list === null}{#each [1, 2, 3, 4] as i (i)}<div class="ghost"></div>{/each}
  {:else if !list.length}<div class="empty"><Icon name="undo" size={28} /><b>Nothing to take back</b><span>What you rename, move or delete is listed here.</span></div>
  {:else}
    <ul>
      {#each list as c (c.batch)}
        <li>
          <span class="ic"><Icon name={ICONS[c.kind]} size={16} /></span>
          <span class="w"><span class="t" title={shown(c.from, c.from, c.to)}>{title(c)}</span><small title={shown(c.to, c.to, c.from)}>{detail(c)} · {AT.format(c.at)}</small></span>
          <button class="btn" disabled={files.busy} aria-label="Undo: {title(c)}" onclick={() => files.undo(c.batch)}>Undo</button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  header { padding: 22px 64px 14px 24px; }
  h3 { margin: 0; font: 600 20px/1.25 var(--font-display); }
  header p { margin: 4px 0 0; color: var(--muted); font-size: 13px; }
  .list { flex: 1; min-height: 0; overflow: auto; padding: 0 24px 16px; }
  ul { list-style: none; margin: 0; padding: 0; }
  li { display: flex; align-items: center; gap: 12px; min-height: 60px; }
  li + li { border-top: 1px solid var(--border); }
  .ic { flex: none; display: grid; place-items: center; width: 36px; height: 36px; border-radius: var(--radius-sm); background: var(--hover); color: var(--muted); }
  .w { flex: 1; min-width: 0; display: grid; gap: 2px; }
  .t, small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .ghost { height: 44px; margin: 8px 0; border-radius: var(--radius-sm); background: var(--hover); }
  .empty { height: 100%; min-height: 220px; margin: 0; display: grid; place-content: center; justify-items: center; gap: 8px; text-align: center; color: var(--muted); font-size: 13px; }
  .empty b { color: var(--text); font-size: 15px; font-weight: 600; }
  .bad { color: var(--danger); }
  @media (max-width: 639px) { header { padding: 18px 18px 12px; } .list { padding: 0 18px 16px; } li .btn { height: 40px; } }
</style>
