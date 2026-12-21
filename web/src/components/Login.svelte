<script lang="ts">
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
      await api.login(username, password)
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
    <h1>Sign in</h1>
    
    <label>Username <input bind:value={username} autocomplete="username" required /></label>
    <label>Password <input type="password" bind:value={password} autocomplete="current-password" required /></label>
    {#if error}<p class="err" role="alert">{error}</p>{/if}
    <button class="primary" disabled={busy}>Sign in</button>
  </form>
</div>
