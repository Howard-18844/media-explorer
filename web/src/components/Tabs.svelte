<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import Icon, { type IconName } from './Icon.svelte'
  import { TABS, type Tab } from '../lib/tabs'

  // The four places of the app: down the left, or along the bottom of a phone.
  let { tab, bottom = false, onPick }: { tab: Tab; bottom?: boolean; onPick: (t: Tab) => void } = $props()
  const ICON: Record<Tab, IconName> = { home: 'home', drives: 'drive', search: 'search', list: 'list' }
</script>

<nav class:bottom aria-label={tx('Main')}>
  {#each TABS as t (t.id)}
    <button aria-current={tab === t.id ? 'page' : undefined} onclick={() => onPick(t.id)}><Icon name={ICON[t.id]} size={bottom ? 22 : 17} /><span>{tx(t.label)}</span></button>
  {/each}
</nav>

<style>
  nav { display: grid; gap: 1px; padding: 0 0 18px; }
  button {
    width: 100%; display: flex; align-items: center; gap: 10px; padding: 8px 10px; text-align: left;
    background: transparent; border: 0; border-radius: var(--radius-sm); font-weight: 500; color: var(--muted);
  }
  button:hover { background: var(--hover); color: var(--text); }
  button[aria-current] { background: var(--selected); color: var(--text); }
  button[aria-current] :global(.ic) { color: var(--accent); }
  .bottom {
    flex: none; position: relative; z-index: 31; grid-template-columns: repeat(4, 1fr); gap: 0; padding: 0 var(--safe-right) var(--safe-bottom) var(--safe-left);
    background: var(--bg); border-top: 1px solid var(--border);
  }
  .bottom button { flex-direction: column; justify-content: center; gap: 3px; height: 56px; padding: 0; border-radius: 0; font-size: 11px; line-height: 14px; }
  .bottom button, .bottom button:hover, .bottom button[aria-current] { background: none; }
  .bottom button[aria-current] { color: var(--accent-strong); }
  .bottom button:active :global(.ic) { transform: scale(0.88); }
  .bottom button :global(.ic) { transition: transform 0.25s var(--ease-out); }
  .bottom button:focus-visible { outline-offset: -4px; }
</style>
