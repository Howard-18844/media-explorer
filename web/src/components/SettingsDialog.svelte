<script lang="ts">
  import { t as tx, i18n } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { api, type Health, type MetadataStatus, type ServiceSettings, type UserSettings } from '../lib/api'
  import { setOverlay } from '../lib/overlay'
  import { native } from '../lib/native'
  import { player } from '../lib/player.svelte'
  import { clicks } from '../lib/clicks.svelte'
  import { files } from '../lib/files.svelte'
  import { cards } from '../lib/cards.svelte'
  import ServicesSettings from './ServicesSettings.svelte'
  import Segmented from './Segmented.svelte'
  import { theme } from '../lib/theme.svelte'
  import BlockedList from './BlockedList.svelte'
  import { sfw } from '../lib/sfw.svelte'
  import SoundSettings from './SoundSettings.svelte'
  import HearSettings from './HearSettings.svelte'
  import JavSubs from './JavSubs.svelte'
  import HelperCopies from './HelperCopies.svelte'
  import BackgroundWork from './BackgroundWork.svelte'
  import Accounts from './Accounts.svelte'
  import ChangePassword from './ChangePassword.svelte'
  import TwoStep from './TwoStep.svelte'
  import { TAG_LANGS, tagWords } from '../lib/tagWords.svelte'
  import { fadeEdges } from '../lib/fadeEdges'

  let { settings, hideOffline, onChange, onHideOffline, onClose, onLogout, onStats, onLog }: {
    settings: UserSettings
    hideOffline: boolean
    onChange: (p: Partial<UserSettings>) => void
    onHideOffline: (v: boolean) => void
    onClose: () => void
    onLogout: () => void
    onStats: () => void
    onLog?: () => void // for admins: what was done in the app
  } = $props()

  type Tab = 'browse' | 'sound' | 'phone' | 'details' | 'services' | 'account' | 'about'
  let dlg: HTMLDialogElement
  let tab = $state<Tab>('browse')
  let meta = $state<MetadataStatus | null>(null)
  let services = $state<ServiceSettings | null>(null) // null: not an admin, or not loaded yet
  let health = $state<Health | null>(null)
  let healthErr = $state(false)
  const canHover = matchMedia('(hover: hover)').matches // no pointer, no hover previews
  const opener = document.activeElement as HTMLElement | null

  const tabs = $derived(
    ([
      { v: 'browse', label: tx('Browsing'), hint: matchMedia('(hover: hover)').matches ? tx('Hover previews, privacy and what lists show.') : tx('Privacy and what lists show.') },
      { v: 'sound', label: tx('Sound and subtitles'), hint: tx('These follow you to every device you sign in on.') },
      native && { v: 'phone', label: tx('This phone'), hint: tx('Playing in MX Player and the server this app uses.') },
      { v: 'details', label: tx('Titles and tags'), hint: tx('What has been looked up on DLsite and r18.dev.') },
      services && { v: 'services', label: tx('Proxy and keys'), hint: tx('Used to find works by their picture and to translate names. Admins only.') },
      { v: 'account', label: tx('Account'), hint: tx('For the account you are signed in with.') },
      { v: 'about', label: tx('About'), hint: tx('How this server is doing.') },
    ] as const).filter(Boolean) as { v: Tab; label: string; hint: string }[],
  )
  const current = $derived(tabs.find((t) => t.v === tab) ?? tabs[0])

  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('[role=tab][aria-selected=true]')?.focus()
    api.metadata().then((m) => (meta = m), () => {})
    api.services().then((s) => (services = s), () => {})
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
  // Arrow keys move between tabs, as in any tab list.
  function tabKey(e: KeyboardEvent) {
    const i = tabs.findIndex((t) => t.v === current.v)
    const step = e.key === 'ArrowDown' || e.key === 'ArrowRight' ? 1 : e.key === 'ArrowUp' || e.key === 'ArrowLeft' ? -1 : 0
    if (!step) return
    e.preventDefault()
    tab = tabs[(i + step + tabs.length) % tabs.length].v
    queueMicrotask(() => dlg.querySelector<HTMLElement>('[role=tab][aria-selected=true]')?.focus())
  }
</script>

{#snippet toggle(id: string, on: boolean, title: string, hint: string, set: (v: boolean) => void, disabled = false)}
  <div class="item">
    <label class="txt" for={id}><span class="name">{title}</span>{#if hint}<span class="hint">{hint}</span>{/if}</label>
    <input {id} class="switch" type="checkbox" role="switch" checked={on} {disabled} onchange={(e) => set(e.currentTarget.checked)} />
  </div>
{/snippet}

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-labelledby="settings-title" onclose={closed}
  onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <div class="win">
    <nav class="side">
      <h2 id="settings-title">{tx('Settings')}</h2>
      <div class="tabs" use:fadeEdges role="tablist" aria-orientation="vertical" tabindex="-1" onkeydown={tabKey}>
        {#each tabs as t (t.v)}
          <button role="tab" id="tab-{t.v}" aria-controls="pane" aria-selected={t.v === current.v} tabindex={t.v === current.v ? 0 : -1}
            onclick={() => (tab = t.v)}>{t.label}</button>
        {/each}
      </div>
      <button class="close" aria-label={tx('Close settings')} onclick={() => dlg.close()}><svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg></button>
    </nav>

    <div class="pane" id="pane" role="tabpanel" aria-labelledby="tab-{current.v}">
      <header>
        <h3>{current.label}</h3>
        <p>{current.hint}</p>
      </header>

      {#if current.v === 'browse'}
        <div class="group">
          <h4>{tx('Appearance')}</h4>
          <div class="item">
            <div class="txt"><span class="name">{tx('Theme')}</span><span class="hint">{tx('Black is for OLED screens. For this device.')}</span></div>
            <div class="ctl choice"><Segmented label={tx('Theme')} value={theme.choice} onPick={(v) => theme.set(v)}
              options={[{ v: 'system', label: tx('System') }, { v: 'dark', label: tx('Dark') }, { v: 'light', label: tx('Light') }, { v: 'black', label: tx('Black') }]} /></div>
          </div>
          <div class="item">
            <div class="txt"><span class="name">{tx('Language')}</span><span class="hint">{tx('Names of works stay as they are.')}</span></div>
            <div class="ctl choice"><Segmented label={tx('Language')} value={i18n.choice} onPick={(v) => void i18n.set(v)}
              options={[{ v: 'system', label: tx('System') }, { v: 'en', label: 'English' }, { v: 'zh', label: '繁體中文' }]} /></div>
          </div>
          <div class="item">
            <div class="txt"><span class="name">{tx('Language of tags')}</span><span class="hint">{tx('For your account, on all devices. You can search a tag in any of the three.')}</span></div>
            <div class="ctl choice"><Segmented label={tx('Language of tags')} value={tagWords.lang} onPick={(v) => onChange({ tagLang: v })} options={TAG_LANGS} /></div>
          </div>
        </div>
        {#if canHover}
        <div class="group">
          <h4>{tx('Hover previews')}</h4>
          {@render toggle('s-sound', settings.hoverSound, tx('Sound'), tx('Play a preview with sound when the pointer rests on a video or song.'), (v) => onChange({ hoverSound: v }))}
          <div class="item">
            <label class="txt" for="s-delay"><span class="name">{tx('Wait before playing')}</span><span class="hint">{tx('How long the pointer rests first.')}</span></label>
            <div class="ctl">
              <input type="range" min="0" max="2000" step="50" aria-label={tx('Wait before playing')} style="--pct:{settings.hoverDelayMs / 20}%" value={settings.hoverDelayMs} oninput={(e) => setDelay(e.currentTarget.value)} />
              <span class="unit"><input id="s-delay" class="num" type="number" min="0" max="2000" step="50" value={settings.hoverDelayMs} onchange={(e) => setDelay(e.currentTarget.value)} /> ms</span>
            </div>
          </div>
          <div class="item">
            <label class="txt" for="s-vol"><span class="name">{tx('Preview volume')}</span></label>
            <div class="ctl">
              <input id="s-vol" type="range" style="--pct:{settings.hoverVolume * 100}%" min="0" max="1" step="0.05" value={settings.hoverVolume} oninput={(e) => setVolume(e.currentTarget.value)} />
              <span class="unit">{Math.round(settings.hoverVolume * 100)}%</span>
            </div>
          </div>
        </div>
        {/if}
        <div class="group">
          <h4>{tx('Privacy and lists')}</h4>
          {@render toggle('s-priv', player.privacy, tx('Blur covers'), tx('Also hides what plays from the notification.'), (v) => player.setPrivacy(v))}
          {#if canHover}{@render toggle('s-click', clicks.single, tx('Open with one click'), tx('A circle on each file, or Ctrl and Shift, selects instead. For the mouse, in this browser.'), (v) => clicks.set(v))}{/if}
          {@render toggle('s-sfw', sfw.on, tx('SFW mode'), tx('Hides covers and titles of works not rated for all ages, and of ASMR and JAV without a known rating. Also a button in the top bar.'), (v) => sfw.set(v))}
          {@render toggle('s-cards', !cards.compact, tx('Full work cards'), tx('Voices, circle and tags of each work, in the grid and in lists. Off: only the title.'), (v) => cards.setCompact(!v))}
          {@render toggle('s-off', hideOffline, tx('Hide offline items'), tx('Leave out what is on drives that are not plugged in.'), onHideOffline)}
          <BlockedList />
        </div>
        {#if files.allowed}
          <div class="group">
            <div class="item">
              <div class="txt"><span class="name">{tx('Deleted files and duplicates')}</span><span class="hint">{tx('Put files back, empty Delete, find copies on all drives.')}</span></div>
              <button class="btn" onclick={() => { dlg.close(); files.page = 'deleted' }}>{tx('Open')}</button>
            </div>
          </div>
        {/if}

      {:else if current.v === 'sound'}
        <SoundSettings />
        <HelperCopies admin={!!services} />
        {#if services}<JavSubs /><HearSettings />{/if}

      {:else if current.v === 'phone'}
        <div class="group">
          {@render toggle('s-mx', player.useMx, tx('Open videos in MX Player Pro'), player.canMx ? tx('Starts where you stopped, and your place comes back here when you leave it.') : tx('MX Player Pro is not installed on this phone.'), (v) => player.setUseMx(v), !player.canMx)}
          <div class="item">
            <div class="txt"><span class="name">{tx('Server')}</span><span class="hint">{location.host}</span></div>
            <button class="btn" onclick={() => { dlg.close(); native?.changeServer() }}>{tx('Change address')}</button>
          </div>
        </div>

      {:else if current.v === 'details'}
        {#if !meta}<p class="hint">{tx('Loading…')}</p>
        {:else if !meta.on}<p class="hint">{tx('Looking them up is turned off on this server.')}</p>
        {:else}
          <div class="stats">
            <div><b>{meta.found}</b><span>{tx('found')}</span></div>
            <div><b>{meta.none}</b><span>{tx('no sure match')}</span></div>
            <div><b>{meta.waiting}</b><span>{tx('waiting')}</span></div>
          </div>
          {#if meta.error}<p class="bad">{tx('Paused, trying again later: {error}', { error: tx(meta.error) })}</p>{/if}
          <p class="hint">{tx('ASMR by title, RJ code or the folder\'s picture on DLsite ({how}), JAV by code on {sites}.', { sites: meta.metaTube ? tx('r18.dev and MetaTube') : 'r18.dev', how: meta.proxy ? tx('always through your proxy') : tx('directly, no proxy is set') })}
            {#if meta.whenIdle}{tx('Waiting ones are looked up while nobody is using the app.')}{/if}</p>
        {/if}

      {:else if current.v === 'services' && services}
        <ServicesSettings initial={services} onSaved={(s) => (services = s)} />

      {:else if current.v === 'account'}
        <ChangePassword />
        <h4 class="sec">{tx('Two-step login')}</h4>
        <TwoStep />
        <button type="button" class="btn out" onclick={() => { dlg.close(); onStats() }}>{tx('Statistics')}</button>
        <button class="btn danger out" onclick={() => { dlg.close(); onLogout() }}>{tx('Sign out')}</button>
        {#if services}
          <h4 class="sec">{tx('Accounts')}</h4>
          <p class="hint">{tx('Who can sign in. Choose for each account which folders it sees.')}</p>
          <Accounts />
        {/if}

      {:else if current.v === 'about'}
        {#if onLog}<button type="button" class="btn out" onclick={() => { dlg.close(); onLog() }}>{tx('See what happened (log)')}</button>{/if}
        <BackgroundWork admin={!!services} />
        <div class="group">
          <div class="item">
            <div class="txt"><span class="name">{tx('Hardware video')}</span><span class="hint">{tx('VAAPI, for converting videos quickly.')}</span></div>
            {#if health}<span class={health.vaapi ? 'ok' : 'bad'}>{health.vaapi ? tx('Available') : tx('Not available, using software')}</span>{:else if healthErr}<span class="hint">{tx('Unknown')}</span>{:else}<span class="hint">…</span>{/if}
          </div>
          <div class="item">
            <div class="txt"><span class="name">{tx('File watching')}</span><span class="hint">{tx('Seeing new and changed files at once.')}</span></div>
            {#if health}<span class={health.watch === 'limited' ? 'bad' : 'ok'}>{health.watch === 'limited' ? tx('Limited, rescanning now and then') : tx('Working')}</span>{:else}<span class="hint">…</span>{/if}
          </div>
          <div class="item">
            <div class="txt"><span class="name">{tx('Version')}</span><span class="hint">media-explorer{health ? ' ' + health.version : ''}{native ? tx(', Android app ') + native.version() : ''}</span></div>
          </div>
        </div>
        {#if services}
          <div class="group">
            <div class="item">
              <div class="txt"><span class="name">{tx('Verdicts on picks')}</span><span class="hint">{tx('What everyone said about "What should I play?", users as numbers.')}</span></div>
              <a class="btn" href="/api/pick/export" download>{tx('Download feedback')}</a>
            </div>
          </div>
        {/if}
      {/if}
    </div>
  </div>
</dialog>

<style>
  dialog {
    width: min(820px, calc(100vw - 32px)); height: min(640px, calc(100dvh - 32px)); max-height: none; padding: 0; overflow: hidden;
    border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); backdrop-filter: blur(2px); }
  .win { display: grid; grid-template-columns: 200px 1fr; height: 100%; }

  .side { position: relative; display: flex; flex-direction: column; gap: 14px; padding: 20px 12px; background: var(--surface-2); border-right: 1px solid var(--border); }
  h2 { margin: 0 10px; font: 600 18px/1.2 var(--font-display); }
  .tabs { display: flex; flex-direction: column; gap: 2px; }
  [role='tab'] { text-align: left; padding: 8px 10px; border: 0; border-radius: var(--radius-sm); background: none; color: var(--muted); font-size: 14px; font-weight: 600; }
  [role='tab']:hover { background: var(--hover); color: var(--text); }
  [role='tab'][aria-selected='true'] { background: var(--selected); color: var(--text); }
  .close { display: none; }

  .pane { overflow: auto; padding: 22px 28px 28px; user-select: text; }
  header { margin-bottom: 18px; }
  h3 { margin: 0; font: 600 20px/1.25 var(--font-display); }
  header p { margin: 4px 0 0; color: var(--muted); font-size: 13px; max-width: 60ch; }
  .group { border: 1px solid var(--border); border-radius: var(--radius); margin-bottom: 18px; }
  h4 { margin: 0; padding: 12px 16px 0; font-size: 13px; font-weight: 600; color: var(--muted); }
  .item { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 12px 16px; }
  .item + .item { border-top: 1px solid var(--border); }
  .txt { display: grid; gap: 2px; min-width: 0; }
  .name { font-size: 14px; font-weight: 600; }
  .hint { color: var(--muted); font-size: 13px; line-height: 1.4; margin: 0; }
  .ctl { display: flex; align-items: center; gap: 10px; flex: none; }
  .ctl input[type='range'] { width: 150px; }
  .unit { display: inline-flex; align-items: center; gap: 4px; min-width: 44px; justify-content: flex-end; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .num { width: 64px; padding: 4px 6px; text-align: right; background: var(--surface-2); border: 1px solid var(--border); border-radius: var(--radius-sm); color: var(--text); }

  .switch { appearance: none; flex: none; width: 38px; height: 22px; margin: 0; border-radius: 999px; background: var(--border-strong); position: relative; cursor: pointer; transition: background 0.15s var(--ease); }
  .switch::after { content: ''; position: absolute; top: 3px; left: 3px; width: 16px; height: 16px; border-radius: 50%; background: #fff; transition: transform 0.15s var(--ease); }
  .switch:checked { background: var(--accent); }
  .switch:checked::after { transform: translateX(16px); }
  .switch:disabled { opacity: 0.5; cursor: default; }
  .switch:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

  .stats { display: grid; grid-template-columns: repeat(3, 1fr); gap: 10px; margin-bottom: 14px; }
  .stats div { display: grid; padding: 14px 16px; border: 1px solid var(--border); border-radius: var(--radius); }
  .stats b { font: 600 24px/1.1 var(--font-display); font-variant-numeric: tabular-nums; }
  .stats span { color: var(--muted); font-size: 13px; }
  .ok { color: var(--ok); font-weight: 600; font-size: 13px; }
  .bad { color: var(--danger); font-weight: 600; font-size: 13px; }
  .btn { flex: none; padding: 6px 14px; background: transparent; color: var(--text); border: 1px solid var(--border-strong); border-radius: 999px; font-weight: 500; }
  .btn:hover { background: var(--hover); }
  .btn.danger { color: var(--danger); }
  .btn.out { margin-top: 18px; min-height: 40px; }
  h4.sec { padding: 0; margin: 26px 0 2px; }
  h4.sec + .hint { margin-bottom: 10px; }

  @media (prefers-reduced-motion: reduce) { .switch, .switch::after { transition: none; } }
  @media (max-width: 639px) {
    dialog { width: 100vw; height: 100dvh; max-width: none; border-radius: 0; border: 0; }
    .win { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto 1fr; }
    .side { gap: 10px; padding: 14px 12px 0; border-right: 0; border-bottom: 1px solid var(--border); }
    .tabs { flex-direction: row; overflow-x: auto; scrollbar-width: none; padding-bottom: 8px; }
    [role='tab'] { flex: none; }
    .close { display: inline-grid; place-items: center; position: absolute; top: 10px; right: 10px; width: 36px; height: 36px; border: 0; border-radius: 50%; background: none; color: var(--muted); }
    .close svg { width: 16px; height: 16px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; }
    .pane { padding: 18px 16px 28px; }
    /* Only sliders go under their text; switches and buttons stay at its right. */
    .item:has(.ctl) { flex-wrap: wrap; }
    .txt { flex: 1; }
    .ctl { width: 100%; }
    .tabs:global(.more-right) { mask-image: linear-gradient(90deg, #000 calc(100% - 32px), transparent); }
    .tabs:global(.more-left) { mask-image: linear-gradient(270deg, #000 calc(100% - 32px), transparent); }
    .tabs:global(.more-left.more-right) { mask-image: linear-gradient(90deg, transparent, #000 32px, #000 calc(100% - 32px), transparent); }
    .ctl input[type='range'] { flex: 1; width: auto; }
    .ctl.choice :global(.seg) { flex: 1; }
  }
</style>
