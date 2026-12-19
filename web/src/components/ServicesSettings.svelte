<script lang="ts">
  import { untrack } from 'svelte'
  import { api, type ServiceChange, type ServiceSettings, type ServiceUsage } from '../lib/api'

  // The proxy and the keys of outside services (admins only). Keys and the password are never
  // shown again once saved: an empty field keeps them.
  let { initial, onSaved }: { initial: ServiceSettings; onSaved: (s: ServiceSettings) => void } = $props()

  let st = $state<ServiceSettings>(untrack(() => $state.snapshot(initial)) as ServiceSettings)
  let saving = $state(false)
  let msg = $state('')
  let bad = $state(false)

  let host = $state('')
  let port = $state('')
  let user = $state('')
  let password = $state('')
  let nvKey = $state('')
  let nvVision = $state('')
  let nvText = $state('')
  let nvDaily = $state('')
  let gmKey = $state('')
  let gmModel = $state('')
  let gmDaily = $state('')
  let vsKey = $state('')
  let vsMonthly = $state('')

  function fill(s: ServiceSettings) {
    st = s
    host = s.proxy.host; port = s.proxy.port ? String(s.proxy.port) : ''; user = s.proxy.user; password = ''
    nvKey = ''; nvVision = s.nvidia.visionModel; nvText = s.nvidia.textModel; nvDaily = String(s.nvidia.daily)
    gmKey = ''; gmModel = s.gemini.model; gmDaily = String(s.gemini.daily)
    vsKey = ''; vsMonthly = String(s.vision.monthly)
  }
  untrack(() => fill(st)) // the starting values; later ones come from saving

  const changes = $derived.by(() => {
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
    return c
  })
  const dirty = $derived(Object.keys(changes).length > 0)

  async function save(extra: ServiceChange = {}) {
    if (saving) return
    const c = { ...changes, ...extra }
    if (!Object.keys(c).length) return
    saving = true
    msg = ''
    try {
      const s = await api.saveServices(c)
      fill(s)
      onSaved(s)
      msg = 'Saved'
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

  // Checks of what is saved: a tick when it works, the reason when not.
  type Svc = 'proxy' | ServiceUsage['service']
  let checks = $state<Partial<Record<Svc, { ok: boolean; detail: string } | 'busy'>>>({})
  async function check(svc: Svc) {
    if (checks[svc] === 'busy') return
    if (dirty) {
      await save()
      if (bad) return
    }
    checks[svc] = 'busy'
    try {
      const r = await api.checkService(svc)
      checks[svc] = { ok: r.ok, detail: r.detail }
    } catch (e) {
      checks[svc] = { ok: false, detail: (e as Error).message }
      return
    }
    // The check may have used a request: show the new count.
    if (svc !== 'proxy') api.services().then((s) => (st = s), () => {})
  }
  async function checkAll() {
    if (dirty) {
      await save()
      if (bad) return
    }
    const all: Svc[] = ['proxy', 'nvidia', 'gemini', 'vision']
    await Promise.all(all.filter((s) => s === 'proxy' ? st.proxy.host || st.proxy.fromEnv : usage(s).ready || (s === 'nvidia' ? st.nvidia.hasKey : s === 'gemini' ? st.gemini.hasKey : st.vision.hasKey)).map(check))
  }

  const when = (ms: number) => new Date(ms).toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
  const usage = (svc: ServiceUsage['service']) => st.usage.find((u) => u.service === svc)!
  function status(u: ServiceUsage): { text: string; tone: 'off' | 'ok' | 'rest' } {
    if (!u.ready) return { text: u.service === 'nvidia' ? 'No key' : st.proxy.host || st.proxy.fromEnv ? 'No key' : 'Needs a key and the proxy', tone: 'off' }
    if (u.restUntil) return { text: 'Resting until ' + when(u.restUntil), tone: 'rest' }
    if (u.used >= u.limit) return { text: 'Used up until ' + when(u.resetsAt), tone: 'rest' }
    return { text: 'Ready', tone: 'ok' }
  }
</script>

{#snippet meter(u: ServiceUsage)}
  {@const s = status(u)}
  <div class="meter">
    <span class="pill {s.tone}">{s.text}</span>
    <span class="count">{u.used} of {u.limit} {u.per === 'day' ? 'today' : 'this month'}</span>
    <span class="bar" aria-hidden="true"><span style:width="{Math.min(100, (u.used / Math.max(1, u.limit)) * 100)}%"></span></span>
  </div>
  {#if u.error}<p class="bad">{u.error}</p>{/if}
{/snippet}

{#snippet checker(svc: Svc, what: string)}
  {@const c = checks[svc]}
  <div class="check">
    <button class="btn" disabled={c === 'busy' || saving} onclick={() => check(svc)}>{c === 'busy' ? 'Testing…' : 'Test ' + what}</button>
    {#if c && c !== 'busy'}
      <span class="result" class:ok={c.ok} role="status">
        {#if c.ok}<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 8.5l3 3 6-7" /></svg><b>Working</b>{:else}<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg><b>Not working</b>{/if}
        <span>{c.detail}</span>
      </span>
    {/if}
  </div>
{/snippet}

{#snippet keyField(id: string, has: boolean, ph: string, onRemove: () => void)}
  <label for={id}>API key</label>
  <div class="keyrow">
    <input {id} class="f" type="password" placeholder={has ? 'Saved. Type a new one to replace it' : ph} autocomplete="off"
      value={id === 'nv-key' ? nvKey : id === 'gm-key' ? gmKey : vsKey}
      oninput={(e) => { const v = e.currentTarget.value; if (id === 'nv-key') nvKey = v; else if (id === 'gm-key') gmKey = v; else vsKey = v }} />
    {#if has}<button class="link" disabled={saving} onclick={onRemove}>Remove</button>{/if}
  </div>
{/snippet}

<div class="block">
  <div class="head"><h4>Proxy</h4>
    {#if st.proxy.host}<button class="link" disabled={saving} onclick={clearProxy}>Remove the proxy</button>{/if}</div>
  <p class="hint">DLsite, Gemini and Google Vision are asked through it; Google's services never without it.
    {#if st.proxy.fromEnv}The server's own proxy (from .env) is used until you set one here.{/if}</p>
  <div class="grid two">
    <div class="fld"><label for="px-host">IP or host</label><input id="px-host" class="f" placeholder="203.0.113.5" bind:value={host} autocomplete="off" spellcheck="false" /></div>
    <div class="fld"><label for="px-port">Port</label><input id="px-port" class="f" inputmode="numeric" placeholder="8080" bind:value={port} autocomplete="off" /></div>
    <div class="fld"><label for="px-user">User name</label><input id="px-user" class="f" bind:value={user} autocomplete="off" spellcheck="false" /></div>
    <div class="fld"><label for="px-pass">Password</label><input id="px-pass" class="f" type="password" placeholder={st.proxy.hasPassword ? 'Saved' : ''} bind:value={password} autocomplete="new-password" /></div>
  </div>
  {@render checker('proxy', 'the proxy')}
</div>

<p class="lead">When a folder's name finds nothing, its picture is read by NVIDIA, then Gemini, then searched with Google Vision. Each stops at the number you set, so nothing past the free allowance is sent.</p>

<div class="block">
  <div class="head"><h4>NVIDIA</h4><span class="tag">Reads covers and translates names</span></div>
  {@render meter(usage('nvidia'))}
  <div class="grid">
    {@render keyField('nv-key', st.nvidia.hasKey, 'nvapi-…', () => save({ nvidiaKey: '' }))}
    <label for="nv-daily">Most a day</label><input id="nv-daily" class="f short" inputmode="numeric" bind:value={nvDaily} />
  </div>
  <details>
    <summary>Models</summary>
    <div class="grid">
      <label for="nv-vision">Reads pictures</label><input id="nv-vision" class="f" bind:value={nvVision} spellcheck="false" />
      <label for="nv-text">Translates</label><input id="nv-text" class="f" bind:value={nvText} spellcheck="false" />
    </div>
  </details>
  <p class="hint">Free from build.nvidia.com, no card needed. The test uses 1 request.</p>
  {@render checker('nvidia', 'NVIDIA')}
</div>

<div class="block">
  <div class="head"><h4>Gemini</h4><span class="tag">Reads covers</span></div>
  {@render meter(usage('gemini'))}
  <div class="grid">
    {@render keyField('gm-key', st.gemini.hasKey, 'AIza…', () => save({ geminiKey: '' }))}
    <label for="gm-daily">Most a day</label><input id="gm-daily" class="f short" inputmode="numeric" bind:value={gmDaily} />
  </div>
  <details>
    <summary>Model</summary>
    <div class="grid"><label for="gm-model">Model</label><input id="gm-model" class="f" bind:value={gmModel} spellcheck="false" /></div>
  </details>
  <p class="hint">Make the key in Google AI Studio in a project with no billing account: it then stays free and can't charge you. Google may use free requests to improve its products. The test is free.</p>
  {@render checker('gemini', 'Gemini')}
</div>

<div class="block">
  <div class="head"><h4>Google Vision</h4><span class="tag">Finds pages showing the picture</span></div>
  {@render meter(usage('vision'))}
  <div class="grid">
    {@render keyField('vs-key', st.vision.hasKey, 'AIza…', () => save({ visionKey: '' }))}
    <label for="vs-month">Most a month</label><input id="vs-month" class="f short" inputmode="numeric" bind:value={vsMonthly} />
  </div>
  <p class="hint">Needs billing turned on in Google Cloud. The first 1,000 a month are free; the app never sends more than {st.vision.max}, counted in Pacific time as Google does. Use this key for this app only. The test sends no picture, so it is free.</p>
  {@render checker('vision', 'Google Vision')}
</div>

<div class="savebar">
  <button class="btn all" disabled={saving} onclick={checkAll}>Test everything</button>
  {#if msg}<span class:bad class="msg" role="status">{msg}</span>{:else if dirty}<span class="msg">Unsaved changes</span>{/if}
  <button class="primary" disabled={saving || !dirty} onclick={() => save()}>{saving ? 'Saving…' : 'Save'}</button>
</div>

<style>
  .block { border: 1px solid var(--border); border-radius: var(--radius); padding: 14px 16px; margin-bottom: 14px; display: grid; gap: 10px; }
  .head { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
  h4 { margin: 0; font-size: 15px; font-weight: 700; }
  .tag { color: var(--muted); font-size: 12px; }
  .lead { margin: 4px 0 12px; color: var(--muted); font-size: 13px; max-width: 64ch; }
  .hint { margin: 0; color: var(--muted); font-size: 12.5px; line-height: 1.45; }
  .bad { margin: 0; color: var(--danger); font-size: 13px; font-weight: 600; }

  .meter { display: grid; grid-template-columns: auto 1fr; align-items: center; gap: 6px 10px; }
  .pill { justify-self: start; padding: 2px 9px; border-radius: 999px; font-size: 12px; font-weight: 700; }
  .pill.ok { background: color-mix(in srgb, var(--ok) 18%, transparent); color: var(--ok); }
  .pill.rest { background: color-mix(in srgb, var(--danger) 16%, transparent); color: var(--danger); }
  .pill.off { background: var(--hover); color: var(--muted); }
  .count { justify-self: end; color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .bar { grid-column: 1 / -1; height: 4px; border-radius: 999px; background: var(--hover); overflow: hidden; }
  .bar span { display: block; height: 100%; background: var(--accent); border-radius: inherit; }

  .grid { display: grid; grid-template-columns: 110px 1fr; gap: 8px 12px; align-items: center; }
  .grid.two { grid-template-columns: 1fr 120px; }
  .fld { display: grid; gap: 4px; min-width: 0; }
  label { font-size: 13px; color: var(--muted); }
  .f { width: 100%; min-width: 0; height: 34px; padding: 0 10px; background: var(--surface-2); border: 1px solid var(--border); border-radius: var(--radius-sm); color: var(--text); }
  .f:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .short { width: 110px; }
  .keyrow { display: flex; align-items: center; gap: 10px; min-width: 0; }
  details summary { cursor: pointer; color: var(--muted); font-size: 13px; }
  details[open] summary { margin-bottom: 8px; }
  .link { flex: none; padding: 0; background: none; border: 0; color: var(--muted); font-size: 12.5px; text-decoration: underline; }
  .link:hover { color: var(--text); }

  .check { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
  .btn { flex: none; padding: 5px 12px; background: transparent; color: var(--text); border: 1px solid var(--border-strong); border-radius: var(--radius-sm); font-size: 13px; font-weight: 600; }
  .btn:hover:not(:disabled) { background: var(--hover); }
  .result { display: inline-flex; align-items: center; gap: 6px; min-width: 0; color: var(--danger); font-size: 13px; }
  .result.ok { color: var(--ok); }
  .result svg { flex: none; width: 18px; height: 18px; padding: 2px; border-radius: 50%; fill: none; stroke: currentColor; stroke-width: 2.2; stroke-linecap: round; stroke-linejoin: round; background: color-mix(in srgb, currentColor 16%, transparent); }
  .result span { color: var(--muted); }
  .all { margin-right: auto; }
  .savebar { position: sticky; bottom: -28px; display: flex; align-items: center; justify-content: flex-end; gap: 12px; margin: 4px -28px -28px; padding: 12px 28px; background: var(--surface); border-top: 1px solid var(--border); }
  .msg { color: var(--muted); font-size: 13px; }
  .msg.bad { color: var(--danger); }
  .primary { padding: 7px 20px; background: var(--accent); color: var(--accent-fg); border: 0; border-radius: var(--radius-sm); font-weight: 700; }
  .primary:disabled { opacity: 0.45; }
  @media (max-width: 639px) {
    .grid, .grid.two { grid-template-columns: 1fr; }
    .short { width: 100%; }
    .savebar { bottom: -28px; margin: 4px -16px -28px; padding: 12px 16px; }
  }
</style>
