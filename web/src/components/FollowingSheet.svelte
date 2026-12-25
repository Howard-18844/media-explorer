<script lang="ts">
  import { onMount } from 'svelte'
  import { t } from '../lib/i18n.svelte'
  import { follows, type Follow } from '../lib/follows.svelte'
  import Sheet from './Sheet.svelte'

  // Everyone followed, each with a way out.
  let { note = '', onClose }: { note?: string; onClose: () => void } = $props()
  let error = $state('')
  onMount(() => void follows.load())
  async function drop(f: Follow) {
    error = ''
    try { await follows.set(f.kind, f.name, false) } catch (e) { error = (e as Error).message }
  }
</script>

<Sheet title={t('Following')} tall {onClose}>
  {#if note}<p>{t(note)}</p>{/if}
  {#if error}<p class="err" role="alert">{t(error)}</p>{/if}
  <ul>
    {#each follows.list as f (f.kind + ' ' + f.name)}
      <li>
        <span><b>{f.name}</b><small>{f.kind === 'actor' ? t('Voice') : t('Circle')}</small></span>
        <button type="button" class="btn" aria-label={t('Unfollow {name}', { name: f.name })} onclick={() => drop(f)}>{t('Unfollow')}</button>
      </li>
    {/each}
  </ul>
  {#if !follows.list.length}<p>{t('You follow nobody. Use Follow on the page of a work.')}</p>{/if}
</Sheet>

<style>
  ul { list-style: none; margin: 0; padding: 0; }
  li { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 6px 0; border-bottom: 1px solid var(--border); }
  li span { display: grid; min-width: 0; overflow-wrap: anywhere; }
  b { font-weight: 500; }
  small, p { color: var(--muted); font-size: 13px; }
  .btn { flex: none; height: 40px; }
  .err { color: var(--danger); }
</style>
