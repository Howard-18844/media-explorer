<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { formatBytes } from '../lib/library'
  import { clearHelperCopies, helperCopies, saveHelperCopies, type Helpers } from '../lib/helpers'

  // Only an admin changes them: they take space on the server, for everybody.
  let { admin }: { admin: boolean } = $props()
  let s = $state<Helpers | null>(null)
  let error = $state('')
  let busy = $state(false)

  async function run(f: () => Promise<Helpers>) {
    busy = true
    error = ''
    try { s = await f() }
    catch (e) { error = (e as Error).message || t('The server cannot be reached. Try again.') }
    busy = false
  }
  onMount(() => void run(helperCopies))

  function limit(el: HTMLInputElement) {
    const n = Math.round(Number(el.value))
    if (s && n >= 1) void run(() => saveHelperCopies({ on: s!.on, limitGB: n }))
    else el.value = String(s?.limitGB ?? '')
  }
  const count = (n: number) => t(n === 1 ? '{n} copy' : '{n} copies', { n })
</script>

<div class="group" aria-busy={busy}>
  <h4>{t('Helper copies')}</h4>
  <div class="item">
    <label class="txt" for="s-helpers">
      <span class="name">{t('Make copies that play at once')}</span>
      <span class="hint">{t('For videos opened lately whose sound browsers can\'t play, or that are slow to jump in. Made while nobody uses the app; your files stay as they are.')}</span>
    </label>
    <input id="s-helpers" class="switch" type="checkbox" role="switch" checked={!!s?.on} disabled={!admin || !s || busy}
      onchange={(e) => { const on = e.currentTarget.checked; void run(() => saveHelperCopies({ on, limitGB: s!.limitGB })) }} />
  </div>
  <div class="item">
    <label class="txt" for="s-helper-limit"><span class="name">{t('Most space to use')}</span><span class="hint">{t('The longest unused go first.')}</span></label>
    <span class="unit"><input id="s-helper-limit" class="field num" type="number" min="1" step="1" value={s?.limitGB ?? ''} disabled={!admin || !s || busy} onchange={(e) => limit(e.currentTarget)} /> GB</span>
  </div>
  <div class="item">
    <div class="txt"><span class="name">{t('Space used')}</span><span class="hint">{s ? (s.count ? t('{size} in {copies}', { size: formatBytes(s.usedBytes), copies: count(s.count) }) : t('None yet')) : '…'}</span></div>
    <button class="btn" disabled={!admin || !s?.count || busy} onclick={() => run(clearHelperCopies)}>{t('Clear')}</button>
  </div>
</div>
{#if error}<p class="bad" role="alert">{error}</p>{/if}
{#if !admin}<p class="hint">{t('Only an admin can change these.')}</p>{/if}

<style>
  h4 { margin: 0; padding: 12px 16px 0; font-size: 13px; font-weight: 600; color: var(--muted); }
  .group { border: 1px solid var(--border); border-radius: var(--radius); margin-bottom: 18px; }
  .item { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 12px 16px; min-height: 40px; }
  .item + .item { border-top: 1px solid var(--border); }
  .txt { display: grid; gap: 2px; min-width: 0; }
  .name { font-size: 14px; font-weight: 600; }
  .hint { color: var(--muted); font-size: 13px; line-height: 1.4; margin: 0; }
  .unit { display: inline-flex; align-items: center; gap: 6px; flex: none; color: var(--muted); font-size: 13px; }
  .num { width: 88px; text-align: right; }
  .btn { flex: none; min-height: 40px; }
  .bad { color: var(--danger); font-size: 13px; }
  /* The switch of the settings window: its styles stay inside that component. */
  .switch { appearance: none; flex: none; width: 38px; height: 22px; margin: 0; border-radius: 999px; background: var(--border-strong); position: relative; cursor: pointer; transition: background 0.15s var(--ease); }
  .switch::after { content: ''; position: absolute; top: 3px; left: 3px; width: 16px; height: 16px; border-radius: 50%; background: #fff; transition: transform 0.15s var(--ease); }
  .switch:checked { background: var(--accent); }
  .switch:checked::after { transform: translateX(16px); }
  .switch:disabled { opacity: 0.5; cursor: default; }
  .switch:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  @media (prefers-reduced-motion: reduce) { .switch, .switch::after { transition: none; } }
</style>
