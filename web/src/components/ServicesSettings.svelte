<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type ServiceChange, type ServiceSettings, type ServiceUsage } from '../lib/api'

  // The proxy and the keys of outside services (admins only). Keys and the password are never
  // shown again once saved: an empty field keeps them.
  let st = $state<ServiceSettings | null>(null)
  let hidden = $state(false) // not an admin, or the server has none of this
  let saving = $state(false)
  let msg = $state('')
  let bad = $state(false)

  let host = $state(''), port = $state(''), user = $state(''), password = $state('')
  let nvKey = $state(''), nvVision = $state(''), nvText = $state(''), nvDaily = $state('')
  let gmKey = $state(''), gmModel = $state(''), gmDaily = $state('')
  let vsKey = $state(''), vsMonthly = $state('')

  function fill(s: ServiceSettings) {
    st = s
    host = s.proxy.host; port = s.proxy.port ? String(s.proxy.port) : ''; user = s.proxy.user; password = ''
    nvKey = ''; nvVision = s.nvidia.visionModel; nvText = s.nvidia.textModel; nvDaily = String(s.nvidia.daily)
    gmKey = ''; gmModel = s.gemini.model; gmDaily = String(s.gemini.daily)
    vsKey = ''; vsMonthly = String(s.vision.monthly)
  }
  onMount(() => { api.services().then(fill, () => (hidden = true)) })

  async function save(extra: ServiceChange = {}) {
    if (!st || saving) return
    const c: ServiceChange = {}
    if (host.trim() !== st.proxy.host) c.proxyHost = host.trim()
    const p = port.trim() === '' ? 0 : Number(port)
    if (p !== st.proxy.port) c.proxyPort = p
    if (user.trim() !== st.proxy.user) c.proxyUser = user.trim()
    if (password) c.proxyPassword = password
    if (nvKey.trim()) c.nvidiaKey = nvKey.trim()
    if (nvVision.trim() !== st.nvidia.visionModel) c.nvidiaVisionModel = nvVision.trim()
    if (nvText.trim() !== st.nvidia.textModel) c.nvidiaTextModel = nvText.trim()
    if (Number(nvDaily) !== st.nvidia.daily) c.nvidiaDaily = Number(nvDaily)
    if (gmKey.trim()) c.geminiKey = gmKey.trim()
    if (gmModel.trim() !== st.gemini.model) c.geminiModel = gmModel.trim()
    if (Number(gmDaily) !== st.gemini.daily) c.geminiDaily = Number(gmDaily)
    if (vsKey.trim()) c.visionKey = vsKey.trim()
    if (Number(vsMonthly) !== st.vision.monthly) c.visionMonthly = Number(vsMonthly)
    Object.assign(c, extra)
    if (!Object.keys(c).length) { msg = 'Nothing changed.'; bad = false; return }
    saving = true
    msg = ''
    try {
      fill(await api.saveServices(c))
      msg = 'Saved.'
      bad = false
    } catch (e) {
      msg = (e as Error).message
      bad = true
    } finally {
      saving = false
    }
  }
  function clearProxy() {
    host = ''; port = ''; user = ''; password = ''
    void save({ proxyHost: '', proxyPort: 0, proxyUser: '', proxyPassword: '' })
  }

  const NAMES = { nvidia: 'NVIDIA', gemini: 'Gemini', vision: 'Google Vision' }
  const when = (ms: number) => new Date(ms).toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
  function line(u: ServiceUsage): string {
    if (!u.ready) return u.service === 'nvidia' ? 'no key' : 'needs a key and the proxy'
    let s = `${u.used} of ${u.limit} ${u.per === 'day' ? 'today' : 'this month'}`
    if (u.restUntil) s += ` · resting until ${when(u.restUntil)}`
    return s
  }
</script>

{#if !hidden}
  <section>
    <h3>Proxy</h3>
    {#if !st}<p class="muted">Loading…</p>{:else}
      <p class="muted">DLsite, Gemini and Google Vision are always asked through it. Google's services are never asked without it.
        {#if st.proxy.fromEnv}The server's own proxy (from .env) is used until you set one here.{/if}</p>
      <div class="grid">
        <label for="px-host">IP or host</label><input id="px-host" class="f" placeholder="203.0.113.5" bind:value={host} autocomplete="off" spellcheck="false" />
        <label for="px-port">Port</label><input id="px-port" class="f short" inputmode="numeric" placeholder="8080" bind:value={port} autocomplete="off" />
        <label for="px-user">User name</label><input id="px-user" class="f" bind:value={user} autocomplete="off" spellcheck="false" />
        <label for="px-pass">Password</label><input id="px-pass" class="f" type="password" placeholder={st.proxy.hasPassword ? 'Saved. Type to change it' : ''} bind:value={password} autocomplete="new-password" />
      </div>
      {#if st.proxy.host}<button class="link" disabled={saving} onclick={clearProxy}>Remove the proxy</button>{/if}

      <h3>Reading covers and translating</h3>
      <p class="muted">When a folder's name finds nothing, its folder.jpg or cover.jpg is read by NVIDIA, then Gemini, then searched with Google Vision.
        Each stops at the limit you set here, so nothing past the free allowance is sent.</p>

      <h4>NVIDIA <span class="use">{line(st.usage[0])}</span></h4>
      <div class="grid">
        <label for="nv-key">API key</label><input id="nv-key" class="f" type="password" placeholder={st.nvidia.hasKey ? 'Saved. Type to change it' : 'nvapi-…'} bind:value={nvKey} autocomplete="off" />
        <label for="nv-daily">Requests a day</label><input id="nv-daily" class="f short" inputmode="numeric" bind:value={nvDaily} />
        <label for="nv-vision">Picture model</label><input id="nv-vision" class="f" bind:value={nvVision} spellcheck="false" />
        <label for="nv-text">Translation model</label><input id="nv-text" class="f" bind:value={nvText} spellcheck="false" />
      </div>
      {#if st.nvidia.hasKey}<button class="link" disabled={saving} onclick={() => save({ nvidiaKey: '' })}>Remove the key</button>{/if}
      <p class="muted">Free from build.nvidia.com, no card needed. Also translates names (the 訳 button).</p>

      <h4>Gemini <span class="use">{line(st.usage[1])}</span></h4>
      <div class="grid">
        <label for="gm-key">API key</label><input id="gm-key" class="f" type="password" placeholder={st.gemini.hasKey ? 'Saved. Type to change it' : 'AIza…'} bind:value={gmKey} autocomplete="off" />
        <label for="gm-daily">Requests a day</label><input id="gm-daily" class="f short" inputmode="numeric" bind:value={gmDaily} />
        <label for="gm-model">Model</label><input id="gm-model" class="f" bind:value={gmModel} spellcheck="false" />
      </div>
      {#if st.gemini.hasKey}<button class="link" disabled={saving} onclick={() => save({ geminiKey: '' })}>Remove the key</button>{/if}
      <p class="muted">Make the key in Google AI Studio, in a project with <b>no billing account</b>: then it stays on the free tier and can't charge you. Google may use free-tier requests to improve its products.</p>

      <h4>Google Vision <span class="use">{line(st.usage[2])}</span></h4>
      <div class="grid">
        <label for="vs-key">API key</label><input id="vs-key" class="f" type="password" placeholder={st.vision.hasKey ? 'Saved. Type to change it' : 'AIza…'} bind:value={vsKey} autocomplete="off" />
        <label for="vs-month">Requests a month</label><input id="vs-month" class="f short" inputmode="numeric" bind:value={vsMonthly} />
      </div>
      {#if st.vision.hasKey}<button class="link" disabled={saving} onclick={() => save({ visionKey: '' })}>Remove the key</button>{/if}
      <p class="muted">Google Cloud needs billing turned on for this one. The first 1,000 a month are free, and the app never sends more than {st.vision.max}, counted the way Google does (Pacific time). Keep the key for this app only.</p>

      {#each st.usage as u (u.service)}{#if u.error}<p class="bad">{NAMES[u.service]}: {u.error}</p>{/if}{/each}
      <div class="row"><button class="primary" disabled={saving} onclick={() => save()}>{saving ? 'Saving…' : 'Save'}</button>
        {#if msg}<span class:bad role="status">{msg}</span>{/if}</div>
    {/if}
  </section>
{/if}

<style>
  h3 { margin: 16px 0 6px; font-size: 12px; font-weight: 600; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
  h4 { margin: 14px 0 6px; font-size: 14px; font-weight: 600; display: flex; gap: 8px; align-items: baseline; flex-wrap: wrap; }
  .use { color: var(--muted); font-size: 12px; font-weight: 400; }
  .grid { display: grid; grid-template-columns: 130px 1fr; gap: 6px 10px; align-items: center; }
  label { font-size: 13px; }
  .f { min-width: 0; padding: 5px 8px; background: var(--surface); border: 1px solid var(--border); border-radius: var(--radius-sm); color: var(--text); }
  .short { width: 100px; }
  .muted { color: var(--muted); margin: 6px 0; font-size: 13px; }
  .bad { color: var(--danger); font-weight: 600; font-size: 13px; }
  .row { display: flex; align-items: center; gap: 10px; margin: 10px 0; }
  .link { padding: 0; margin-top: 4px; background: none; border: 0; color: var(--muted); font-size: 12px; text-decoration: underline; }
  .primary { padding: 6px 16px; background: var(--accent); color: var(--accent-fg); border: 0; border-radius: var(--radius-sm); font-weight: 600; }
  @media (max-width: 479px) { .grid { grid-template-columns: 1fr; } }
</style>
