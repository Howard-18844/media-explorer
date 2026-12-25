<script lang="ts">
  import { msg, t } from '../lib/i18n.svelte'
  import type { AccountFolder } from '../lib/users'
  import Icon from './Icon.svelte'
  import Segmented from './Segmented.svelte'

  // Which folders an account sees: all, or the ones chosen here.
  // The window to choose them in is opened by the page: this is inside a form.
  let { limited = $bindable(), folders = $bindable(), onChoose }: { limited: boolean; folders: AccountFolder[]; onChoose: () => void } = $props()

  const OPTIONS = [{ v: 'all', label: msg('All folders') }, { v: 'some', label: msg('Only some') }] as const
</script>

<div class="limit">
  <Segmented options={[...OPTIONS]} value={limited ? 'some' : 'all'} label={t('Folders this account sees')} onPick={(v) => (limited = v === 'some')} />
  {#if limited}
    {#if folders.length}
      <ul>
        {#each folders as f (f.path)}
          <li>
            <span class="path" title={f.path}>{f.path}</span>
            {#if f.missing}<span class="gone">{t('Missing')}</span>{/if}
            <button type="button" class="rm" aria-label={t('Remove {name}', { name: f.path })} onclick={() => (folders = folders.filter((x) => x !== f))}><Icon name="close" size={16} /></button>
          </li>
        {/each}
      </ul>
    {/if}
    <button type="button" class="btn" onclick={onChoose}>{t('Choose folders')}</button>
    <p class="hint">{t('Everything else stays hidden from this account, also in search, Home and tags.')}</p>
  {/if}
</div>

<style>
  .limit { flex: 1 1 100%; display: grid; gap: 10px; justify-items: start; min-width: 0; }
  ul { list-style: none; margin: 0; padding: 0; width: 100%; min-width: 0; }
  li { display: flex; align-items: center; gap: 8px; min-width: 0; font-size: 13px; }
  li + li { border-top: 1px solid var(--border); }
  .path { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .gone { flex: none; color: var(--danger); font-size: 12px; }
  .rm { flex: none; display: grid; place-items: center; width: 40px; height: 40px; background: none; border: 0; color: var(--muted); }
  .btn { min-height: 40px; }
  @media (max-width: 767px) { .limit { justify-items: stretch; } }
  .hint { margin: 0; color: var(--muted); font-size: 13px; line-height: 1.4; }
</style>
