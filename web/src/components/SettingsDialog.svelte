<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type Health, type MetadataStatus, type UserSettings } from '../lib/api'
  import { setOverlay } from '../lib/overlay'
  import { native } from '../lib/native'
  import { player } from '../lib/player.svelte'
  import ServicesSettings from './ServicesSettings.svelte'

  let { settings, hideOffline, onChange, onHideOffline, onClose, onLogout }: {
    settings: UserSettings
    hideOffline: boolean
    onChange: (p: Partial<UserSettings>) => void
    onHideOffline: (v: boolean) => void
    onClose: () => void
    onLogout: () => void
  } = $props()

  let dlg: HTMLDialogElement
  let meta = $state<MetadataStatus | null>(null)
  let health = $state<Health | null>(null)
  let healthErr = $state(false)
  const opener = document.activeElement as HTMLElement | null

  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('input')?.focus()
    api.metadata().then((m) => (meta = m), () => {})
    api.health().then((h) => (health = h)).catch(() => (healthErr = true))
    return () => { setOverlay(false); if (dlg.open) dlg.close() }
  })

  function closed() {
    opener?.focus?.()
    onClose()
  }
  const clamp = (n: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, n))
  function setDelay(raw: string) {
    const n = Number(raw)
    if (raw === '' || Number.isNaN(n)) return
    onChange({ hoverDelayMs: Math.round(clamp(n, 0, 2000)) })
  }
  function setVolume(raw: string) {
    const n = Number(raw)
    if (raw === '' || Number.isNaN(n)) return
    onChange({ hoverVolume: clamp(n, 0, 1) })
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-labelledby="settings-title" onclose={closed}
  onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <div class="body">
    <h2 id="settings-title">Settings</h2>

    <section>
      <h3>Hover preview</h3>
      <label class="row">
        <input type="checkbox" checked={settings.hoverSound} onchange={(e) => onChange({ hoverSound: e.currentTarget.checked })} />
        <span>Play sound on hover</span>
      </label>
      <div class="row">
        <label for="s-delay">Hover delay (ms)</label>
        <input type="range" min="0" max="2000" step="50" aria-label="Hover delay slider"
          value={settings.hoverDelayMs} oninput={(e) => setDelay(e.currentTarget.value)} />
        <input id="s-delay" class="num" type="number" min="0" max="2000" step="50"
          value={settings.hoverDelayMs} onchange={(e) => setDelay(e.currentTarget.value)} />
      </div>
      <div class="row">
        <label for="s-vol">Hover volume</label>
        <input id="s-vol" type="range" min="0" max="1" step="0.05"
          value={settings.hoverVolume} oninput={(e) => setVolume(e.currentTarget.value)} />
        <span class="num">{Math.round(settings.hoverVolume * 100)}%</span>
      </div>
    </section>

    {#if native}
      <section>
        <h3>MX Player</h3>
        <label class="row">
          <input type="checkbox" checked={player.useMx} disabled={!player.canMx} onchange={(e) => player.setUseMx(e.currentTarget.checked)} />
          <span>Open videos in MX Player Pro</span>
        </label>
        <p class="muted">{player.canMx ? 'Starts where you stopped, and your place comes back here when you leave it.' : 'MX Player Pro is not installed on this phone.'}</p>
      </section>
      <section>
        <h3>Server</h3>
        <p class="row"><span>{location.host}</span><button class="signout" onclick={() => { dlg.close(); native?.changeServer() }}>Change address</button></p>
      </section>
    {/if}

    <section>
      <h3>Privacy</h3>
      <label class="row">
        <input type="checkbox" checked={player.privacy} onchange={(e) => player.setPrivacy(e.currentTarget.checked)} />
        <span>Blur covers, and hide what plays in the notification</span>
      </label>
    </section>

    <section>
      <h3>Libraries</h3>
      <label class="row">
        <input type="checkbox" checked={hideOffline} onchange={(e) => onHideOffline(e.currentTarget.checked)} />
        <span>Hide offline items</span>
      </label>
    </section>

    <section>
      <h3>Titles, tags and credits</h3>
      {#if !meta}<p class="muted">Loading…</p>
      {:else if !meta.on}<p class="muted">Looking them up is turned off on this server.</p>
      {:else}
        <p class="row"><span>Found</span><b>{meta.found}</b></p>
        <p class="row"><span>No sure match</span><b>{meta.none}</b></p>
        <p class="row"><span>Waiting</span><b>{meta.waiting}</b></p>
        {#if meta.waiting && meta.whenIdle}<p class="row"><span>These are looked up while nobody is using the app.</span></p>{/if}
        {#if meta.error}<p class="bad">Paused, trying again later: {meta.error}</p>{/if}
        <p class="muted">ASMR by title, RJ code or the folder's picture on DLsite ({meta.proxy ? 'always through your proxy' : 'directly, no proxy is set'}), JAV by code on r18.dev.</p>
      {/if}
    </section>

    <ServicesSettings />

    <section>
      <h3>Health</h3>
      {#if health}
        <p class="row"><span>Hardware video (VAAPI)</span>
          {#if health.vaapi}<b class="ok">✓ available</b>{:else}<b class="bad">✗ not available — using software</b>{/if}</p>
        <p class="row"><span>File watching</span>
          {#if health.watch === 'limited'}<b class="bad">✗ limited — relying on periodic rescan</b>{:else}<b class="ok">✓ OK</b>{/if}</p>
      {:else if healthErr}
        <p class="muted">Health information unavailable.</p>
      {:else}
        <p class="muted">Loading…</p>
      {/if}
    </section>

    <p class="muted about">media-explorer{health ? ' ' + health.version : ''}{native ? ' · Android app ' + native.version() : ''}</p>

    <div class="actions"><button class="signout" onclick={() => { dlg.close(); onLogout() }}>Sign out</button><button class="primary" onclick={() => dlg.close()}>Close</button></div>
  </div>
</dialog>

<style>
  dialog {
    width: min(480px, calc(100vw - 32px)); padding: 0; border: 1px solid var(--border);
    border-radius: 8px; background: var(--surface-2); color: var(--text);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.45); }
  .body { padding: 20px 24px; user-select: text; }
  h2 { margin: 0 0 12px; font-size: 18px; font-weight: 600; }
  h3 { margin: 16px 0 6px; font-size: 12px; font-weight: 600; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
  .row { display: flex; align-items: center; gap: 10px; margin: 8px 0; }
  .row > :first-child { flex: none; min-width: 130px; }
  input[type='range'] { flex: 1; min-width: 0; }
  .num { width: 70px; text-align: right; }
  input.num { padding: 4px 6px; background: var(--surface); border: 1px solid var(--border); border-radius: var(--radius-sm); }
  label.row > span { min-width: 0; }
  .ok { color: #2e8b57; font-weight: 600; }
  .bad { color: var(--danger); font-weight: 600; }
  .muted { color: var(--muted); margin: 6px 0; font-size: 13px; }
  .about { margin-top: 16px; }
  .signout { padding: 6px 14px; background: transparent; color: var(--muted); border: 1px solid var(--border-strong); border-radius: var(--radius-sm); }
  .actions { display: flex; justify-content: space-between; margin-top: 8px; }
  .primary { padding: 6px 16px; background: var(--accent); color: var(--accent-fg); border: 0; border-radius: var(--radius-sm); font-weight: 600; }
</style>
