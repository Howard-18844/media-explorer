<script lang="ts">
  import { msg, t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { hearApi, type HearModel, type HearSetup } from '../lib/hear.svelte'
  import { formatBytes } from '../lib/library'

  // Setting up "subtitles from the sound" (admins only): the model, how hard the server works,
  // and a second computer that may do the work instead.
  const NAMES: Record<string, { name: string; line: string }> = {
    kotoba: { name: msg('Kotoba'), line: msg('Japanese only. The best choice for Japanese.') },
    turbo: { name: msg('Large turbo'), line: msg('Many languages and the most accurate, but the slowest.') },
    small: { name: msg('Small|model'), line: msg('Many languages, a middle way.') },
    base: { name: msg('Base|model'), line: msg('Many languages. Faster, but it mishears more.') },
  }

  let s = $state<HearSetup | null>(null)
  let address = $state('')
  let asmr = $state('')
  let error = $state('')
  let note = $state('')
  let ok = $state(true)
  let busy = $state(false)
  let link = $state('') // Google's page for signing in
  let code = $state('')
  let timer: ReturnType<typeof setTimeout> | undefined
  let gone = false

  function fill(next: HearSetup, typed = false) {
    if (gone) return
    if (!typed || !s) { address = next.address; asmr = next.asmr }
    s = next
    clearTimeout(timer)
    if (next.download.active || next.google.step) timer = setTimeout(() => hearApi.setup().then((n) => fill(n, true), () => fill(next, true)), 1500)
  }
  async function run(f: () => Promise<void>) {
    busy = true
    error = ''
    note = ''
    try { await f() }
    catch (e) { error = (e as Error).message || t('The server cannot be reached. Try again.') }
    busy = false
  }
  onMount(() => {
    void run(async () => fill(await hearApi.setup()))
    return () => { gone = true; clearTimeout(timer) }
  })

  const save = (change: { model?: string; threads?: number; address?: string; asmr?: string; colab?: boolean }) => run(async () => {
    if (!s) return
    const typed = change.address === undefined && change.asmr === undefined
    const next = await hearApi.save({ model: s.model, threads: s.threads, address: s.address, asmr: s.asmr, colab: s.colab, ...change })
    // Only the address that was saved is filled in: the other may be half typed.
    if (change.address !== undefined) address = next.address
    if (change.asmr !== undefined) asmr = next.asmr
    fill(next, true)
    if (!typed) note = t('Saved')
    ok = true
  })
  const test = (at: string, forAsmr = false) => run(async () => {
    const r = await hearApi.test(at.trim(), forAsmr)
    ok = r.ok
    note = t(r.detail)
  })
  const pace = (speed: number) => t('Measured here: an hour of sound takes about {n} min.', { n: Math.max(1, Math.round(60 / speed)) })
  const percent = $derived(s?.download.total ? Math.min(100, Math.floor((s.download.done / s.download.total) * 100)) : 0)
  const chosen = $derived(s?.models.find((m: HearModel) => m.id === s!.model))
</script>

<div class="group" aria-busy={busy}>
  <h4>{t('Subtitles from the sound')}</h4>
  <p class="hint pad">{t('Writes down what is said in songs, voice works and videos. It is slow on a small server, and it may mishear, above all whispers.')}</p>
  {#if s}
    {#if !s.program}<p class="bad pad">{t('This server has no speech program. Only a second computer can do the work.')}</p>{/if}
    <div role="radiogroup" aria-label={t('Model')}>
      {#each s.models as m (m.id)}
        <label class="item pick">
          <input type="radio" name="hear-model" checked={s.model === m.id} disabled={busy} onchange={() => save({ model: m.id })} />
          <span class="txt">
            <span class="name">{t(NAMES[m.id]?.name ?? m.id)} <small>{formatBytes(m.size)}{m.installed ? ' · ' + t('Downloaded') : ''}</small></span>
            <span class="hint">{t(NAMES[m.id]?.line ?? '')}</span>
            {#if m.speed > 0}<span class="hint">{pace(m.speed)}</span>{/if}
          </span>
        </label>
      {/each}
    </div>
    <div class="item" aria-live="polite">
      {#if s.download.active}
        <span class="txt grow">
          <span class="hint">{t('Downloading {name}: {percent}%', { name: t(NAMES[s.download.model]?.name ?? s.download.model), percent })}</span>
          <progress max="100" value={percent}></progress>
        </span>
        <button class="btn" disabled={busy} onclick={() => run(async () => fill(await hearApi.stopDownload(), true))}>{t('Cancel')}</button>
      {:else}
        <span class="txt">
          {#if s.download.problem}<span class="bad">{t(s.download.problem)}</span>
          {:else}<span class="hint">{chosen?.installed ? t('The chosen model is ready.') : t('The chosen model has to be downloaded first, from huggingface.co.')}</span>{/if}
        </span>
        {#if chosen && !chosen.installed}
          <button class="btn primary" disabled={busy} onclick={() => run(async () => fill(await hearApi.download(chosen.id), true))}>{t('Download')}</button>
        {/if}
      {/if}
    </div>
    <div class="item">
      <label class="txt" for="hear-threads"><span class="name">{t('Processor cores to use')}</span><span class="hint">{t('More is faster and leaves less for everything else.')}</span></label>
      <select id="hear-threads" class="field" value={String(s.threads)} disabled={busy} onchange={(e) => save({ threads: Number(e.currentTarget.value) })}>
        {#each [1, 2, 3, 4] as n (n)}<option value={String(n)}>{n}</option>{/each}
      </select>
    </div>
    <form class="item col" onsubmit={(e) => { e.preventDefault(); void save({ address: address.trim() }) }}>
      <label class="txt" for="hear-address"><span class="name">{t('A second computer')}</span>
        <span class="hint">{t('The address of a whisper.cpp server at home. When it can be reached, it does the work. Leave empty to use this server.')}</span></label>
      <input id="hear-address" class="field" type="url" maxlength="200" placeholder="http://192.168.1.20:8080" bind:value={address} />
      <div class="acts">
        <button class="btn" disabled={busy || address.trim() === s.address}>{t('Save')}</button>
        <button class="btn" type="button" disabled={busy || !address.trim()} onclick={() => test(address)}>{t('Test')}</button>
      </div>
      {#if s.remoteSpeed > 0 && s.address}<span class="hint">{pace(s.remoteSpeed)}</span>{/if}
    </form>
    <form class="item col" onsubmit={(e) => { e.preventDefault(); void save({ asmr: asmr.trim() }) }}>
      <label class="txt" for="hear-asmr"><span class="name">{t('A computer for ASMR')}</span>
        <span class="hint">{t('It writes Chinese subtitles straight from Japanese voices, also whispers. Start tools/asmr/start.bat on a PC with an NVIDIA card, then enter its address. Files wait while it is off.')}</span></label>
      <input id="hear-asmr" class="field" type="url" maxlength="200" placeholder="http://192.168.1.20:8790" bind:value={asmr} />
      <div class="acts">
        <button class="btn" disabled={busy || asmr.trim() === s.asmr}>{t('Save')}</button>
        <button class="btn" type="button" disabled={busy || !asmr.trim()} onclick={() => test(asmr, true)}>{t('Test')}</button>
      </div>
      {#if s.asmrSpeed > 0 && s.asmr}<span class="hint">{pace(s.asmrSpeed)}</span>{/if}
    </form>
    {#if s.google.program}
      <div class="item col">
        <div class="txt"><span class="name">{t('Google Colab, while that computer is off')}</span>
          <span class="hint">{t('A free graphics card of Google\'s writes the Chinese subtitles. The sound of the files is sent to Google. Google gives free cards when it can, may end them at any time, and does not promise to allow this use. Nothing is ever paid.')}</span></div>
        {#if s.google.signedIn}
          <label class="on"><input type="checkbox" checked={s.colab} disabled={busy} onchange={(e) => save({ colab: e.currentTarget.checked })} /> {t('Use Google Colab')}</label>
          <span class="hint" aria-live="polite">
            {#if s.google.step}{t(s.google.step)}
            {:else if s.google.ready}<span class="good">{t('It works: a graphics card is ready. It is given back after 5 minutes without work.')}</span>
            {:else if s.google.problem}<span class="bad">{t(s.google.problem)}</span>{#if s.google.nextAt} {t('Next try: {time}', { time: new Date(s.google.nextAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) })}{/if}
            {:else}{t('Signed in. It starts by itself when files wait.')}{/if}
          </span>
          <div class="acts">
            <button class="btn" disabled={busy || !!s.google.step || s.google.ready} onclick={() => run(async () => fill(await hearApi.colabTest(), true))}>{t('Test')}</button>
            <button class="btn" disabled={busy} onclick={() => run(async () => fill(await hearApi.colabSignOut(), true))}>{t('Sign out of Google')}</button>
          </div>
          {#if s.colabSpeed > 0}<span class="hint">{pace(s.colabSpeed)}</span>{/if}
        {:else if link}
          <a class="btn primary" href={link} target="_blank" rel="noopener noreferrer">{t('1. Open Google\'s sign-in')}</a>
          <form class="col" onsubmit={(e) => { e.preventDefault(); void run(async () => { try { fill(await hearApi.colabCode(code), true) } finally { link = ''; code = '' } }) }}>
            <label class="hint" for="hear-code">{t('2. Paste the code Google shows. It is only used here, on your server.')}</label>
            <input id="hear-code" class="field" type="password" autocomplete="off" maxlength="2000" bind:value={code} />
            <div class="acts">
              <button class="btn" disabled={busy || !code.trim()}>{t('Finish')}</button>
              <button class="btn" type="button" disabled={busy} onclick={() => { link = ''; code = '' }}>{t('Cancel')}</button>
            </div>
          </form>
        {:else}
          {#if s.google.problem}<span class="bad">{t(s.google.problem)}</span>{/if}
          <div class="acts"><button class="btn" disabled={busy} onclick={() => run(async () => { link = (await hearApi.colabSignIn()).url })}>{t('Sign in to Google')}</button></div>
        {/if}
      </div>
    {/if}
  {/if}
  {#if note}<p class="pad" class:good={ok} class:bad={!ok} role="status">{note}</p>{/if}
  {#if error}<p class="bad pad" role="alert">{t(error)}</p>{/if}
</div>

<style>
  .group { border: 1px solid var(--border); border-radius: var(--radius); margin-bottom: 18px; }
  h4 { margin: 0; padding: 12px 16px 0; font-size: 13px; font-weight: 600; color: var(--muted); }
  .pad { margin: 0; padding: 6px 16px 10px; }
  .item { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; padding: 12px 16px; min-height: 40px; border-top: 1px solid var(--border); }
  .pick { justify-content: flex-start; flex-wrap: nowrap; cursor: pointer; }
  .pick input { flex: none; width: 18px; height: 18px; margin: 0; accent-color: var(--accent); }
  .col { flex-direction: column; align-items: stretch; }
  .col > .txt { flex: none; }
  form.col:not(.item) { display: flex; gap: 8px; }
  a.btn { display: grid; place-items: center; text-decoration: none; }
  .on { display: flex; align-items: center; gap: 10px; min-height: 40px; font-size: 14px; cursor: pointer; }
  .on input { width: 18px; height: 18px; margin: 0; accent-color: var(--accent); }
  .txt { display: grid; gap: 2px; min-width: 0; flex: 1; }
  .name { font-size: 14px; font-weight: 600; }
  small { color: var(--muted); font-weight: 400; font-size: 12px; }
  .hint { color: var(--muted); font-size: 13px; line-height: 1.4; }
  .field { min-height: 40px; }
  .btn { flex: none; min-height: 40px; }
  .acts { display: flex; gap: 8px; }
  progress { width: 100%; height: 4px; accent-color: var(--accent); }
  .bad { color: var(--danger); font-size: 13px; }
  .good { color: var(--ok); font-size: 13px; }
</style>
