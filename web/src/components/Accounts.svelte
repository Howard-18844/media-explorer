<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { failure, otpApi, otpFailure, usersApi, type Account, type AccountFolder } from '../lib/users'
  import AccountFolders from './AccountFolders.svelte'
  import FolderPicker from './FolderPicker.svelte'
  import { togglePick } from '../lib/library'
  import Switch from './Switch.svelte'

  // The "Accounts" tab of the settings, for admins.
  let list = $state<Account[] | null>(null)
  let error = $state('')
  let adding = $state(false)
  let open = $state<{ id: number; what: 'reset' | 'delete' | 'folders' | 'otp' } | null>(null) // the row being acted on
  let name = $state('')
  let password = $state('')
  let admin = $state(false)
  let limited = $state(false)
  let folders = $state<AccountFolder[]>([])
  let picking = $state(false)
  let done = $state('')
  let current = $state('') // the admin's own password and code, asked again
  let code = $state('')
  const mine = $derived(list?.find((a) => a.me))
  const again = () => ({ currentPassword: current, currentCode: code })

  const load = () => usersApi.list().then((v) => (list = v), (e) => (error = failure(e)))
  onMount(() => void load())

  function clear() {
    name = password = current = code = error = done = ''
    admin = adding = limited = false
    folders = []
    open = null
  }
  async function run(act: () => Promise<unknown>, said: string) {
    error = done = ''
    try {
      await act()
    } catch (e) {
      error = otpFailure(e)
      code = ''
      await load() // two-step login may have been turned on since the list came
      return
    }
    clear()
    done = said
    await load()
  }
  function add(e: Event) {
    e.preventDefault()
    const some = limited && !admin
    void run(() => usersApi.add(name, password, admin, some, some ? folders.map((f) => f.path) : [], admin ? again() : undefined), t('Account added.'))
  }
  function limit(e: Event, a: Account) {
    e.preventDefault()
    void run(() => usersApi.limit(a.id, limited, limited ? folders.map((f) => f.path) : []), t('Folders of {name} saved.', { name: a.username }))
  }
  function choose(paths: string[]) {
    let next = folders.map((f) => f.path)
    for (const p of paths) if (!next.includes(p)) next = togglePick(next, p)
    folders = next.map((path) => folders.find((f) => f.path === path) ?? { path })
  }
  function sees(a: Account): string {
    if (a.isAdmin) return t('Admin')
    if (!a.limited) return t('Sees all folders')
    return a.folders.length === 1 ? t('Sees only {folder}', { folder: a.folders[0].path }) : t('Sees only {n} folders', { n: a.folders.length })
  }
  function reset(e: Event, a: Account) {
    e.preventDefault()
    void run(() => usersApi.reset(a.id, password, a.isAdmin ? again() : undefined), t('New password set for {name}. They are signed out.', { name: a.username }))
  }
  function remove(e: Event, a: Account) {
    e.preventDefault()
    void run(() => usersApi.remove(a.id, a.isAdmin ? again() : undefined), t('Account deleted.'))
  }
  function removeOtp(e: Event, a: Account) {
    e.preventDefault()
    void run(() => otpApi.remove(a.id, again()), t('Two-step login of {name} is off. They are signed out.', { name: a.username }))
  }
</script>

{#snippet yours()}
  <input class="field" type="password" autocomplete="current-password" placeholder={t('Your own password')} aria-label={t('Your own password')} required bind:value={current} />
  {#if mine?.otp}<input class="field" autocomplete="one-time-code" autocapitalize="off" spellcheck="false" placeholder={t('Your code from the app, or a spare code')} aria-label={t('Your code from the app, or a spare code')} required bind:value={code} />{/if}
{/snippet}

{#if !list}
  <p class="hint">{error || t('Loading…')}</p>
{:else}
  <ul class="group">
    {#each list as a (a.id)}
      <li>
        <div class="item">
          <div class="txt"><span class="name">{a.username}</span><span class="hint">{sees(a)}{a.me ? t(', you') : ''}</span></div>
          {#if !a.me}
            <div class="acts">
              {#if !a.isAdmin}<button class="btn" onclick={() => { clear(); limited = a.limited; folders = a.folders; open = { id: a.id, what: 'folders' } }}>{t('Folders')}</button>{/if}
              <button class="btn" onclick={() => { clear(); open = { id: a.id, what: 'reset' } }}>{t('Reset password')}</button>
              {#if a.otp}<button class="btn" onclick={() => { clear(); open = { id: a.id, what: 'otp' } }}>{t('Turn off two-step login')}</button>{/if}
              <button class="btn danger" onclick={() => { clear(); open = { id: a.id, what: 'delete' } }}>{t('Delete')}</button>
            </div>
          {/if}
        </div>
        {#if open?.id === a.id && open.what === 'reset'}
          <form class="item" onsubmit={(e) => reset(e, a)}>
            <input class="field" type="password" autocomplete="new-password" placeholder={t('New password, 8 or more')} aria-label={t('New password for {name}', { name: a.username })} minlength="8" required bind:value={password} />
            {#if a.isAdmin}{@render yours()}{/if}
            <div class="acts"><button class="btn" type="button" onclick={clear}>{t('Cancel')}</button><button class="btn primary">{t('Set password')}</button></div>
          </form>
        {:else if open?.id === a.id && open.what === 'folders'}
          <form class="item" onsubmit={(e) => limit(e, a)}>
            <AccountFolders bind:limited bind:folders onChoose={() => (picking = true)} />
            <div class="acts end"><button class="btn" type="button" onclick={clear}>{t('Cancel')}</button><button class="btn primary" disabled={limited && !folders.length}>{t('Save')}</button></div>
          </form>
        {:else if open?.id === a.id && open.what === 'otp'}
          <form class="item" onsubmit={(e) => removeOtp(e, a)}>
            <span class="hint">{t('For a lost phone. The account is signed out and then signs in with its password alone.')}</span>
            {@render yours()}
            <div class="acts"><button class="btn" type="button" onclick={clear}>{t('Cancel')}</button><button class="btn danger">{t('Turn off')}</button></div>
          </form>
        {:else if open?.id === a.id}
          <form class="item" onsubmit={(e) => remove(e, a)}>
            <span class="hint">{t('Deletes the account with its history, ratings, lists and settings. No files are touched.')}</span>
            {#if a.isAdmin}{@render yours()}{/if}
            <div class="acts"><button class="btn" type="button" onclick={clear}>{t('Cancel')}</button><button class="btn danger">{t('Delete {name}', { name: a.username })}</button></div>
          </form>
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
      {#if admin}{@render yours()}{:else}<AccountFolders bind:limited bind:folders onChoose={() => (picking = true)} />{/if}
      <div class="acts"><button class="btn" type="button" onclick={clear}>{t('Cancel')}</button><button class="btn primary" disabled={!admin && limited && !folders.length}>{t('Add account')}</button></div>
    </form>
  {:else}
    <button class="btn" onclick={() => { clear(); adding = true }}>{t('Add account')}</button>
  {/if}
{/if}

{#if picking}
  <FolderPicker existing={folders.map((f) => f.path)} onAdd={choose} onClose={() => (picking = false)} />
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
  .end { flex: 1 1 100%; justify-content: flex-end; }
  .add { display: grid; gap: 10px; padding: 14px 16px; }
  .add .acts { justify-content: flex-end; }
  .admin { display: flex; align-items: center; gap: 10px; font-size: 13px; min-height: 40px; }
  .field { min-height: 40px; min-width: 0; flex: 1 1 200px; }
  .btn { min-height: 40px; }
  .btn.danger { color: var(--danger); }
</style>
