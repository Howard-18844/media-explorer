<script lang="ts">
  import { onMount } from 'svelte'
  import { t } from '../lib/i18n.svelte'
  import { copyText } from '../lib/copy'
  import { qrPath } from '../lib/qr'
  import { otpApi, otpFailure } from '../lib/users'

  // "Two-step login" in the Account tab of the settings, for everybody.
  let now = $state<{ otp: boolean; otpCodes: number } | null>(null)
  let step = $state<'idle' | 'start' | 'scan' | 'off' | 'renew' | 'codes'>('idle')
  let password = $state('')
  let code = $state('')
  let made = $state<{ secret: string; uri: string } | null>(null)
  let codes = $state<string[]>([])
  let error = $state('')
  let said = $state('')
  let busy = $state(false)
  const qr = $derived(made && qrPath(made.uri))

  const load = () => otpApi.state().then((v) => (now = v), (e) => (error = otpFailure(e)))
  onMount(() => void load())

  function go(to: typeof step) {
    step = to
    password = code = error = said = ''
    if (to !== 'scan') made = null
    if (to !== 'codes') codes = []
  }
  async function run(e: Event, act: () => Promise<void>) {
    e.preventDefault()
    error = said = ''
    busy = true
    try {
      await act()
    } catch (err) {
      error = otpFailure(err)
      code = ''
    } finally {
      busy = false
    }
  }
  const start = (e: Event) =>
    run(e, async () => {
      made = await otpApi.start(password)
      go('scan')
    })
  const confirm = (e: Event) =>
    run(e, async () => {
      const got = await otpApi.confirm(code)
      go('codes')
      codes = got.codes
      await load()
    })
  const off = (e: Event) =>
    run(e, async () => {
      await otpApi.off(password, code)
      go('idle')
      said = t('Two-step login is off.')
      await load()
    })
  const renew = (e: Event) =>
    run(e, async () => {
      const got = await otpApi.codes(password, code)
      go('codes')
      codes = got.codes
      await load()
    })
  async function copy(text: string) {
    said = (await copyText(text)) ? t('Copied') : t('Could not copy. Select the text instead.')
  }
</script>

<div class="two">
  {#if !now}
    <p class="hint">{error || t('Loading…')}</p>
  {:else if step === 'codes'}
    <p class="hint"><strong>{t('Spare codes. Save them now: they are not shown again.')}</strong> {t('Each one signs you in once, in place of a code from the app.')}</p>
    <ul class="codes">{#each codes as c (c)}<li>{c}</li>{/each}</ul>
    <div class="acts">
      <button type="button" class="btn" onclick={() => copy(codes.join('\n'))}>{t('Copy')}</button>
      <button type="button" class="btn primary" onclick={() => go('idle')}>{t('I have saved them')}</button>
    </div>
  {:else if step === 'scan' && made && qr}
    <form onsubmit={confirm}>
      <p class="hint">{t('Scan this with an authenticator app, or add the key by hand.')}</p>
      <svg class="qr" viewBox="0 0 {qr.size} {qr.size}" role="img" aria-label={t('QR code for the authenticator app')} shape-rendering="crispEdges">
        <rect width={qr.size} height={qr.size} fill="#fff" />
        <path d={qr.d} fill="#000" />
      </svg>
      <p class="key">{made.secret.replace(/(.{4})/g, '$1 ').trim()}</p>
      <div class="acts">
        <button type="button" class="btn" onclick={() => copy(made!.secret)}>{t('Copy the key')}</button>
        <a class="btn" href={made.uri}>{t('Open the authenticator app')}</a>
      </div>
      <label>{t('The 6-digit code the app shows')}<input class="field" inputmode="numeric" autocomplete="one-time-code" maxlength="7" required bind:value={code} /></label>
      {#if error}<p class="bad" role="alert">{error}</p>{/if}
      <div class="acts">
        <button type="button" class="btn" onclick={() => go('idle')}>{t('Cancel')}</button>
        <button class="btn primary" disabled={busy}>{t('Turn on')}</button>
      </div>
    </form>
  {:else if step === 'start'}
    <form onsubmit={start}>
      <label>{t('Current password')}<input class="field" type="password" autocomplete="current-password" required bind:value={password} /></label>
      {#if error}<p class="bad" role="alert">{error}</p>{/if}
      <div class="acts">
        <button type="button" class="btn" onclick={() => go('idle')}>{t('Cancel')}</button>
        <button class="btn primary" disabled={busy}>{t('Continue')}</button>
      </div>
    </form>
  {:else if step === 'off' || step === 'renew'}
    <form onsubmit={step === 'off' ? off : renew}>
      <p class="hint">{step === 'off' ? t('Signing in will ask for the password only.') : t('The old spare codes stop working.')}</p>
      <label>{t('Current password')}<input class="field" type="password" autocomplete="current-password" required bind:value={password} /></label>
      <label>{t('Code from the app, or a spare code')}<input class="field" autocomplete="one-time-code" autocapitalize="off" spellcheck="false" required bind:value={code} /></label>
      {#if error}<p class="bad" role="alert">{error}</p>{/if}
      <div class="acts">
        <button type="button" class="btn" onclick={() => go('idle')}>{t('Cancel')}</button>
        <button class="btn primary" disabled={busy}>{step === 'off' ? t('Turn off') : t('Make new codes')}</button>
      </div>
    </form>
  {:else if now.otp}
    <p class="hint">{t('On. Signing in also asks for a code from your authenticator app.')} {t('Spare codes left: {n}', { n: now.otpCodes })}</p>
    <p class="hint">{t('Lost your phone? Sign in with a spare code, then turn this off and set it up again. Without spare codes, another admin can turn it off for you. A sole admin with neither cannot get back in from the app.')}</p>
    <div class="acts">
      <button type="button" class="btn" onclick={() => go('renew')}>{t('New spare codes')}</button>
      <button type="button" class="btn danger" onclick={() => go('off')}>{t('Turn off')}</button>
    </div>
  {:else}
    <p class="hint">{t('Signing in also asks for a code from an authenticator app on your phone, so a password alone is not enough. Turning it on signs out your other devices.')}</p>
    <div class="acts"><button type="button" class="btn" onclick={() => go('start')}>{t('Set up')}</button></div>
  {/if}
  {#if said}<p class="hint" role="status">{said}</p>{/if}
</div>

<style>
  .two, form { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; max-width: 360px; }
  label { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
  .field { min-height: 40px; min-width: 0; }
  .hint { color: var(--muted); font-size: 13px; line-height: 1.4; margin: 0; }
  .bad { color: var(--danger); font-weight: 600; font-size: 13px; margin: 0; }
  .acts { display: flex; flex-wrap: wrap; gap: 8px; }
  .btn { min-height: 40px; }
  a.btn { text-decoration: none; white-space: normal; }
  .btn.danger { color: var(--danger); }
  .qr { width: 100%; max-width: 240px; aspect-ratio: 1; border-radius: var(--radius-sm); }
  .key, .codes { font-family: ui-monospace, monospace; font-size: 14px; user-select: all; overflow-wrap: anywhere; margin: 0; }
  .codes { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px; padding: 12px; list-style: none; border: 1px solid var(--border); border-radius: var(--radius); }
</style>
