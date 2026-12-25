<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Mark from './Mark.svelte'
  import { api, ApiError } from '../lib/api'
  import { otpFailure } from '../lib/users'
  import { tick } from 'svelte'
  let { onDone }: { onDone: () => void } = $props()
  let username = $state('')
  let password = $state('')
  let error = $state('')
  let busy = $state(false)
  let asking = $state(false) // two-step login: the second step
  let spare = $state(false) // typing a spare code, which has letters
  let code = $state('')
  let field = $state<HTMLInputElement>()
  async function submit(e: Event) {
    e.preventDefault()
    busy = true
    error = ''
    try {
      await api.login(username, password, asking ? code : undefined)
      onDone()
    } catch (err) {
      const needsCode = err instanceof ApiError && err.needsCode
      if (!needsCode) error = (err as Error).message
      else if (asking) error = otpFailure(err)
      if (needsCode) {
        asking = true
        code = ''
      }
    } finally {
      busy = false
    }
    if (asking) {
      await tick()
      field?.focus()
    }
  }
  function back() {
    asking = spare = false
    password = code = error = ''
  }
</script>

<div class="center">
  <form class="card" onsubmit={submit}>
    <Mark size={52} />
    <h1>{t('Sign in')}</h1>
    
    {#if asking}
      <label>{spare ? t('Spare code') : t('The 6-digit code the app shows')}
        <input bind:this={field} bind:value={code} inputmode={spare ? 'text' : 'numeric'} autocomplete="one-time-code" autocapitalize="off" spellcheck="false" required />
      </label>
    {:else}
      <label>{t('Username')} <input bind:value={username} autocomplete="username" required /></label>
      <label>{t('Password')} <input type="password" bind:value={password} autocomplete="current-password" required /></label>
    {/if}
    {#if error}<p class="err" role="alert">{error}</p>{/if}
    <button class="primary" disabled={busy}>{t('Sign in')}</button>
    {#if asking}
      <button type="button" class="btn other" onclick={() => { spare = !spare; code = error = ''; field?.focus() }}>{spare ? t('Use the app') : t('Use a spare code')}</button>
      <button type="button" class="btn other" onclick={back}>{t('Back')}</button>
      {#if spare}<p class="note">{t('No phone and no spare code? Ask an admin to turn two-step login off for you.')}</p>{/if}
    {/if}
  </form>
</div>

<style>
  .other { min-height: 40px; justify-content: center; }
  .note { color: var(--muted); font-size: 13px; line-height: 1.4; margin: 0; }
</style>
