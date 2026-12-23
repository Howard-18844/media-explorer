<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { failure, usersApi } from '../lib/users'

  // The "Change password" tab of the settings, for everybody.
  let old = $state('')
  let next = $state('')
  let again = $state('')
  let error = $state('')
  let done = $state(false)
  let busy = $state(false)

  async function save(e: Event) {
    e.preventDefault()
    done = false
    error = next === again ? '' : t('The two new passwords differ.')
    if (error) return
    busy = true
    try {
      await usersApi.change(old, next)
      old = next = again = ''
      done = true
    } catch (e) {
      error = failure(e)
    } finally {
      busy = false
    }
  }
</script>

<form onsubmit={save}>
  <label>{t('Current password')}<input class="field" type="password" autocomplete="current-password" required bind:value={old} /></label>
  <label>{t('New password')}<input class="field" type="password" autocomplete="new-password" minlength="8" required bind:value={next} /></label>
  <label>{t('New password again')}<input class="field" type="password" autocomplete="new-password" minlength="8" required bind:value={again} /></label>
  {#if error}<p class="bad" role="alert">{error}</p>{/if}
  {#if done}<p class="hint" role="status">{t('Password changed. Your other devices are signed out.')}</p>{/if}
  <button class="btn primary" disabled={busy}>{t('Change password')}</button>
</form>

<style>
  form { display: grid; gap: 12px; max-width: 360px; }
  label { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
  .field { min-height: 40px; }
  .hint { color: var(--muted); font-size: 13px; margin: 0; }
  .bad { color: var(--danger); font-weight: 600; font-size: 13px; margin: 0; }
  .btn { min-height: 40px; justify-self: start; }
</style>
