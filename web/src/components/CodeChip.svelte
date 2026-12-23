<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onDestroy } from 'svelte'
  import Icon from './Icon.svelte'
  import { copyText } from '../lib/copy'

  // A work's code; a press copies it.
  let { code }: { code: string } = $props()
  let state = $state<'' | 'done' | 'failed'>('')
  let timer: ReturnType<typeof setTimeout> | undefined
  async function copy() {
    state = (await copyText(code)) ? 'done' : 'failed'
    clearTimeout(timer)
    timer = setTimeout(() => (state = ''), 1600)
  }
  onDestroy(() => clearTimeout(timer))
</script>

<button class="code" class:done={state === 'done'} title={state === 'failed' ? t('Could not copy') : t('Copy the code')} aria-label={t('{code}, copy the code', { code })} onclick={copy}>
  {code}<Icon name={state === 'done' ? 'check' : state === 'failed' ? 'warn' : 'copy'} size={13} />
</button><span class="say" role="status">{state === 'done' ? t('Copied') : state === 'failed' ? t('Could not copy') : ''}</span>

<style>
  .code { position: relative; display: inline-flex; align-items: center; gap: 6px; height: 28px; padding: 0 10px; border: 0; border-radius: 999px; background: var(--selected); color: var(--muted); font: 500 13px/1 var(--font); letter-spacing: 0; font-variant-numeric: tabular-nums; white-space: nowrap; user-select: text; -webkit-user-select: text; }
  .code:hover { color: var(--text); }
  .code.done { color: var(--ok); }
  .code::after { content: ''; position: absolute; inset: -6px 0; }
  .say { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
