<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onDestroy } from 'svelte'
  import Icon from './Icon.svelte'
  import { copyText } from '../lib/copy'
  import { realPath } from '../lib/realPath.svelte'

  // The full path of a file or folder on the server, with a button that copies it.
  let { path }: { path: string } = $props()
  const full = $derived(realPath.of(path))
  let state = $state<'' | 'done' | 'failed'>('')
  let timer: ReturnType<typeof setTimeout> | undefined
  async function copy() {
    state = (await copyText(full)) ? 'done' : 'failed'
    clearTimeout(timer)
    timer = setTimeout(() => (state = ''), 1600)
  }
  onDestroy(() => clearTimeout(timer))
</script>

<span class="line"><span class="full">{full}</span><button class="copy" class:done={state === 'done'} title={state === 'failed' ? t('Could not copy') : t('Copy the path')} aria-label={t('Copy the path')} onclick={copy}><Icon name={state === 'done' ? 'check' : state === 'failed' ? 'warn' : 'copy'} size={14} /></button><span class="say" role="status">{state === 'done' ? t('Copied') : state === 'failed' ? t('Could not copy') : ''}</span></span>

<style>
  .line { position: relative; color: var(--muted); font-size: 12px; line-height: 1.5; overflow-wrap: anywhere; }
  .full { user-select: text; -webkit-user-select: text; }
  .copy { position: relative; display: inline-grid; place-items: center; width: 24px; height: 24px; margin-left: 4px; padding: 0; border: 0; border-radius: 6px; background: transparent; color: inherit; vertical-align: middle; }
  .copy:hover { background: var(--hover); color: var(--text); }
  .copy.done { color: var(--ok); }
  .copy::after { content: ''; position: absolute; inset: -8px; }
  .say { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
