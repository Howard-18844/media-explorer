<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { failure, usersApi, type Account } from '../lib/users'
  import Switch from './Switch.svelte'

  // The "Accounts" tab of the settings, for admins.
  let list = $state<Account[] | null>(null)
  let error = $state('')
  let adding = $state(false)
  let open = $state<{ id: number; what: 'reset' | 'delete' } | null>(null) // the row being acted on
  let name = $state('')
  let password = $state('')
  let admin = $state(false)
  let done = $state('')

  const load = () => usersApi.list().then((v) => (list = v), (e) => (error = failure(e)))
  onMount(() => void load())

  function clear() {
    name = password = error = done = ''
    admin = adding = false
    open = null
  }
  async function run(act: () => Promise<unknown>, said: string) {
    error = done = ''
    try {
      await act()
    } catch (e) {
      error = failure(e)
      return
    }
    clear()
    done = said
    await load()
  }
  function add(e: Event) {
    e.preventDefault()
    void run(() => usersApi.add(name, password, admin), t('Account added.'))
  }
  function reset(e: Event, a: Account) {
    e.preventDefault()
    void run(() => usersApi.reset(a.id, password), t('New password set for {name}. They are signed out.', { name: a.username }))
  }
</script>

{#if !list}
  <p class="hint">{error || t('Loading…')}</p>
{:else}
  <ul class="group">
    {#each list as a (a.id)}
      <li>
        <div class="item">
          <div class="txt"><span class="name">{a.username}</span><span class="hint">{a.isAdmin ? t('Admin') : t('Can browse and play')}{a.me ? t(', you') : ''}</span></div>
          {#if !a.me}
            <div class="acts">
              <button class="btn" onclick={() => { clear(); open = { id: a.id, what: 'reset' } }}>{t('Reset password')}</button>
              <button class="btn danger" onclick={() => { clear(); open = { id: a.id, what: 'delete' } }}>{t('Delete')}</button>
            </div>
          {/if}
        </div>
        {#if open?.id === a.id && open.what === 'reset'}
          <form class="item" onsubmit={(e) => reset(e, a)}>
            <input class="field" type="password" autocomplete="new-password" placeholder={t('New password, 8 or more')} aria-label={t('New password for {name}', { name: a.username })} minlength="8" required bind:value={password} />
            <div class="acts"><button class="btn" type="button" onclick={clear}>{t('Cancel')}</button><button class="btn primary">{t('Set password')}</button></div>
          </form>
        {:else if open?.id === a.id}
          <div class="item">
            <span class="hint">{t('Deletes the account with its history, ratings, lists and settings. No files are touched.')}</span>
            <div class="acts"><button class="btn" onclick={clear}>{t('Cancel')}</button><button class="btn danger" onclick={() => run(() => usersApi.remove(a.id), t('Account deleted.'))}>{t('Delete {name}', { name: a.username })}</button></div>
          </div>
        {/if}
      </li>
    {/each}
  </ul>
  {#if error}<p class="bad" role="alert">{error}</p>{/if}
  {#if done}<p class="hint said" role="status">{done}</p>{/if}
  {#if adding}
    <form class="group add" onsubmit={add}>
      <input class="field" autocomplete="off" placeholder={t('Name')} aria-label={t('Name')} maxlength="64" required bind:value={name} />
      <input class="field" type="password" autocomplete="new-password" placeholder={t('Password, 8 or more')} aria-label={t('Password')} minlength="8" required bind:value={password} />
      <label class="admin"><Switch label={t('Admin')} on={admin} onchange={(v) => (admin = v)} /> {t('Admin: may change libraries, keys and accounts')}</label>
      <div class="acts"><button class="btn" type="button" onclick={clear}>{t('Cancel')}</button><button class="btn primary">{t('Add account')}</button></div>
    </form>
  {:else}
    <button class="btn" onclick={() => { clear(); adding = true }}>{t('Add account')}</button>
  {/if}
{/if}

<style>
  .group { border: 1px solid var(--border); border-radius: var(--radius); margin: 0 0 18px; padding: 0; list-style: none; }
  li + li { border-top: 1px solid var(--border); }
  .item { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px 16px; padding: 12px 16px; }
  .txt { display: grid; gap: 2px; min-width: 0; overflow-wrap: anywhere; }
  .name { font-size: 14px; font-weight: 600; }
  .hint { color: var(--muted); font-size: 13px; line-height: 1.4; margin: 0; }
  .bad { color: var(--danger); font-weight: 600; font-size: 13px; }
  .said { margin-bottom: 10px; }
  .acts { display: flex; flex-wrap: wrap; gap: 8px; }
  .add { display: grid; gap: 10px; padding: 14px 16px; }
  .add .acts { justify-content: flex-end; }
  .admin { display: flex; align-items: center; gap: 10px; font-size: 13px; min-height: 40px; }
  .field { min-height: 40px; min-width: 0; flex: 1 1 200px; }
  .btn { min-height: 40px; }
  .btn.danger { color: var(--danger); }
</style>
