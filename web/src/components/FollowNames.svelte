<script lang="ts">
  import { onMount } from 'svelte'
  import { t } from '../lib/i18n.svelte'
  import { follows, type FollowKind } from '../lib/follows.svelte'
  import Sheet from './Sheet.svelte'
  import Switch from './Switch.svelte'

  // "Follow" beside a circle or voices: one name is followed at a press, of several one chooses.
  let { kind, names }: { kind: FollowKind; names: string[] } = $props()
  const one = $derived(names.length === 1 ? names[0] : '')
  const on = $derived(names.some((n) => follows.has(kind, n)))
  let open = $state(false)
  let error = $state('')
  onMount(() => void follows.load())

  async function set(name: string, value: boolean) {
    error = ''
    try { await follows.set(kind, name, value) } catch (e) { error = (e as Error).message }
  }
</script>

<button type="button" class="follow" class:on aria-pressed={one ? on : undefined} aria-haspopup={one ? undefined : 'dialog'}
  title={t('New works from DLsite are shown on Home')} onclick={() => (one ? void set(one, !on) : (open = true))}>{on ? t('Following') : t('Follow')}</button>
{#if error && !open}<span class="err" role="alert">{t(error)}</span>{/if}

{#if open}
  <Sheet title={t('Follow')} hint={t('New works from DLsite are shown on Home')} onClose={() => (open = false)}>
    <ul>
      {#each names as n (n)}
        <li><span>{n}</span><Switch on={follows.has(kind, n)} label={t('Follow {name}', { name: n })} onchange={(v) => void set(n, v)} /></li>
      {/each}
    </ul>
    {#if error}<p class="err" role="alert">{t(error)}</p>{/if}
  </Sheet>
{/if}

<style>
  .follow { position: relative; flex: none; min-height: 28px; padding: 2px 11px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--muted); font-size: 12px; font-weight: 500; white-space: nowrap; }
  .follow::after { content: ''; position: absolute; inset: -6px 0; }
  .follow:hover { background: var(--hover); color: var(--text); }
  .follow.on { border-color: transparent; background: var(--accent-soft); color: var(--accent-strong); }
  ul { list-style: none; margin: 0; padding: 0; }
  li { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 48px; border-bottom: 1px solid var(--border); }
  li span { min-width: 0; overflow-wrap: anywhere; }
  .err { color: var(--danger); font-size: 13px; }
</style>
