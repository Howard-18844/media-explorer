<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { files, type Said } from '../lib/files.svelte'
  import Icon from './Icon.svelte'

  // What was just done, with Undo beside it. It stays while the pointer or the keyboard is on it.
  let { said }: { said: Said } = $props()
  let held = $state(false)
  $effect(() => {
    if (held) return
    const t = setTimeout(() => { if (files.said === said) files.said = null }, said.bad ? 14000 : said.batch ? 9000 : 3500)
    return () => clearTimeout(t)
  })
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="ut" role="status" onpointerenter={() => (held = true)} onpointerleave={() => (held = false)} onfocusin={() => (held = true)} onfocusout={() => (held = false)}>
  <span class="w"><span class="m">{tx(said.text)}</span>{#if said.bad}<span class="b">{tx(said.bad)}</span>{/if}</span>
  {#if said.batch}<button class="u" onclick={() => { const b = said.batch!; files.said = null; void files.undo(b) }}>{tx('Undo')}</button>{/if}
  <button class="x" aria-label={tx('Close')} onclick={() => (files.said = null)}><Icon name="close" size={13} /></button>
</div>

<style>
  .ut {
    position: fixed; z-index: 66; left: 50%; bottom: calc(var(--bar-h) + 14px); translate: -50% 0; display: flex; align-items: center; gap: 6px; width: max-content; max-width: min(560px, calc(100vw - 24px)); min-height: 48px;
    padding: 4px 4px 4px 16px; border-radius: var(--radius); background: var(--text); color: var(--bg); font-size: 13px; box-shadow: var(--shadow); animation: me-open 0.24s var(--ease-out);
  }
  .w { display: grid; gap: 2px; min-width: 0; padding: 6px 8px 6px 0; }
  .m { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .b { opacity: 0.8; line-height: 1.4; }
  button { flex: none; height: 40px; border: 0; border-radius: var(--radius-sm); background: transparent; color: inherit; font-weight: 600; }
  .u { padding: 0 14px; }
  .x { width: 40px; display: grid; place-items: center; opacity: 0.7; }
  button:hover { background: color-mix(in srgb, var(--bg) 14%, transparent); opacity: 1; }
  /* No player bar, no room kept for it. */
  @media (min-width: 768px) { :global(.app:not(:has(> footer.bar:not(.idle)))) .ut { bottom: 14px; } :global(.app:not(:has(> footer.bar:not(.idle))):has(.sb)) .ut { bottom: 78px; } }
  /* Above the selection bar when that is there. */
  :global(.app:has(.sb)) .ut { bottom: calc(var(--bar-h) + 78px); }
  @media (max-width: 767px) { .ut { bottom: calc(76px + env(safe-area-inset-bottom)); } :global(.app:has(> footer.bar:not(.idle))) .ut { bottom: calc(168px + env(safe-area-inset-bottom)); } }
  @media (max-width: 767px) { :global(.app:has(.sb)) .ut { bottom: calc(76px + env(safe-area-inset-bottom)); } }
</style>
