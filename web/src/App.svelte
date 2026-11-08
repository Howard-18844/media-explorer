<script lang="ts">
  import { onMount } from 'svelte'
  import { api, needsSetup, onUnauthorized } from './lib/api'
  import Setup from './components/Setup.svelte'
  import Login from './components/Login.svelte'
  import Layout from './components/Layout.svelte'

  let phase = $state<'loading' | 'setup' | 'login' | 'app'>('loading')
  let username = $state('')
  let isAdmin = $state(false)

  async function boot() {
    try {
      const m = await api.me()
      username = m.username
      isAdmin = m.isAdmin
      phase = 'app'
    } catch {
      await showAuth()
    }
  }
  async function showAuth() {
    try {
      phase = (await needsSetup()) ? 'setup' : 'login'
    } catch {
      phase = 'login'
    }
  }
  onMount(() => {
    const off = onUnauthorized(() => {
      if (phase === 'app') showAuth()
    })
    boot()
    return off
  })
  async function logout() {
    try {
      await api.logout()
    } catch {
      /* session may already be gone */
    }
    phase = 'login'
  }
</script>

{#if phase === 'setup'}
  <Setup onDone={boot} />
{:else if phase === 'login'}
  <Login onDone={boot} />
{:else if phase === 'app'}
  <Layout {username} {isAdmin} onLogout={logout} />
{/if}
