<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Mark from './Mark.svelte'
  import { api } from '../lib/api'
  let { onDone }: { onDone: () => void } = $props()
  let username = $state('')
  let password = $state('')
  let error = $state('')
  let busy = $state(false)
  async function submit(e: Event) {
    e.preventDefault()
    busy = true
    error = ''
    try {
      await api.setup(username, password)
      onDone()
    } catch (err) {
      error = (err as Error).message
    } finally {
      busy = false
    }
  }
</script>

<div class="center">
  <form class="card" onsubmit={submit}>
    <Mark size={52} />
    <h1>{t('Welcome to Media Explorer')}</h1>
    <p style="margin:0;color:var(--muted)">{t('Create the administrator account to get started.')}</p>
    <label>{t('Username')} <input bind:value={username} autocomplete="username" required /></label>
    <label>{t('Password')} <input type="password" bind:value={password} autocomplete="new-password" required /></label>
    {#if error}<p class="err" role="alert">{error}</p>{/if}
    <button class="primary" disabled={busy}>{t('Create account')}</button>
  </form>
</div>
