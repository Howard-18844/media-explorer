<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { api, type FoundWork, type GuessWork, type Work } from '../lib/api'
  import { setOverlay } from '../lib/overlay'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'

  // Find the work a folder or file is, by title or code, and pick it from the results.
  let { path, work, onChanged, onClose }: {
    path: string
    work: Work | undefined
    onChanged: () => void
    onClose: () => void
  } = $props()

  let dlg: HTMLDialogElement
  let input: HTMLInputElement
  const name = $derived(path.slice(path.lastIndexOf('/') + 1))
  let text = $state('')
  let results = $state<FoundWork[] | null>(null) // null: nothing searched for yet
  let searching = $state(false)
  let saving = $state<string | null>(null) // the code being saved, '' while removing
  let err = $state('')
  let seq = 0
  // From the folder's picture: what an earlier search kept, or one run now.
  let guesses = $state<GuessWork[]>([])
  let hasPicture = $state(false)
  let coverSearching = $state(false)
  let coverNote = $state('')
  let coverTried = false
  let guessesLoaded: Promise<void> = Promise.resolve()
  const SAME = 10 // a cover this close is the picture
  const opener = document.activeElement as HTMLElement | null

  onMount(() => {
    text = name.replace(/\.[a-z0-9]{2,4}$/i, '').slice(0, 200)
    setOverlay(true)
    dlg.showModal()
    input.focus()
    input.select()
    guessesLoaded = api.workGuesses(path).then((g) => { guesses = g.guesses; hasPicture = g.hasPicture }, () => {})
    search()
    return () => { seq++; setOverlay(false); if (dlg.open) dlg.close() }
  })

  async function search() {
    const q = text.trim()
    if (!q) return
    const mine = ++seq
    searching = true
    err = ''
    results = null
    try {
      const r = await api.findWork(q)
      if (mine === seq) results = r.results
      // Nothing by the name: the folder's picture is the next thing to go by.
      if (mine === seq && !r.results.length) {
        await guessesLoaded
        if (hasPicture && !coverTried && !guesses.length) void byCover()
      }
    } catch (e) {
      if (mine === seq) err = (e as Error).message
    } finally {
      if (mine === seq) searching = false
    }
  }
  const NAMES: Record<string, string> = { nvidia: 'NVIDIA', gemini: 'Gemini', vision: 'Google Vision' }
  async function byCover() {
    if (coverSearching) return
    coverTried = true
    coverSearching = true
    coverNote = ''
    try {
      const r = await api.workByCover(path)
      guesses = r.match ? [r.match, ...r.guesses.filter((g) => g.code !== r.match!.code)] : r.guesses
      const asked = r.asked.map((a) => NAMES[a] ?? a)
      coverNote = (r.match ? t('Its cover matches the picture. ') : guesses.length ? t('No cover is surely the picture; these came closest. ') : t('Nothing found from the picture. '))
        + t('Searched: DLsite by name') + (asked.length ? ', ' + asked.join(', ') : '') + '.'
        + (asked.length ? '' : t(' Set up NVIDIA, Gemini or Google Vision in Settings to read the picture too.'))
    } catch (e) {
      coverNote = (e as Error).message
    } finally {
      coverSearching = false
    }
  }
  async function use(code: string) {
    if (saving !== null) return
    saving = code
    err = ''
    try {
      await api.setWork(path, code)
    } catch (e) {
      err = (e as Error).message
      saving = null
      return
    }
    saving = null
    onChanged()
    dlg?.close()
  }
  function closed() {
    // Kept open until a save has answered: its error would go unseen.
    if (saving !== null && dlg?.isConnected) { dlg.showModal(); return }
    opener?.focus?.()
    onClose()
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-labelledby="finder-title" onclose={closed} onclick={(e) => { if (e.target === dlg && saving === null) dlg.close() }}>
  <div class="body">
    <div class="head">
      <h2 id="finder-title">{t('Find details')}</h2>
      <button class="iconbtn" aria-label={t('Close')} disabled={saving !== null} onclick={() => dlg.close()}><svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg></button>
    </div>
    <p class="name" title={path}>{t('For: {name}', { name })}</p>
    <form onsubmit={(e) => { e.preventDefault(); search() }}>
      <input class="field" type="search" aria-label={t('Title or code')} placeholder={t('Title, RJ01394299 or SSIS-001')} maxlength="200" bind:this={input} bind:value={text} spellcheck="false" autocomplete="off" />
      <button class="btn primary" disabled={searching || saving !== null || !text.trim()}>{searching ? t('Searching…') : t('Search')}</button>
    </form>
    {#if err}<p class="err" role="alert">{err}</p>{/if}

    {#snippet card(r: FoundWork & { apart?: number })}
      <li>
        <button class="card" class:now={r.code === work?.code} disabled={saving !== null} onclick={() => use(r.code)}>
          <span class="pic">{#if r.cover}<ThumbImg url={r.cover} kind="audio" />{:else}<KindIcon kind={r.source === 'r18' ? 'video' : 'audio'} size={40} />{/if}</span>
          <span class="txt">
            {#if r.apart !== undefined && r.apart >= 0 && r.apart <= SAME}<span class="same">{t('Same cover')}</span>{/if}
            <span class="t" lang="ja" title={r.title}>{r.title}</span>
            {#if r.maker}<span class="m">{r.maker}</span>{/if}
            <span class="m">{r.code}{r.type ? ' · ' + r.type : ''}</span>
            {#if saving === r.code}<span class="s">{t('Saving…')}</span>{:else if r.code === work?.code}<span class="s">{t('In use now')}</span>{/if}
          </span>
        </button>
      </li>
    {/snippet}

    <div class="results" aria-busy={searching || coverSearching}>
      {#if hasPicture}
        <div class="bycover">
          <p class="note" role="status">
            {#if coverSearching}{t('Searching with the folder\'s picture. This can take a minute.')}
            {:else if coverNote}{coverNote}
            {:else if guesses.length}{t('From the folder\'s picture, searched earlier:')}
            {:else}{t('Not found by name? The folder\'s picture can be searched with.')}{/if}
          </p>
          <button class="btn" disabled={coverSearching || saving !== null} onclick={byCover}>{coverSearching ? t('Searching…') : t('Search with the picture')}</button>
        </div>
        {#if guesses.length}<ul class="guesses">{#each guesses as r (r.code)}{@render card(r)}{/each}</ul>{/if}
      {/if}
      <p class="note" role="status">
        {#if searching}{t('Searching DLsite. This can take a few seconds.')}
        {:else if results?.length}{t(results.length === 1 ? '{n} result. Pick the one this is.' : '{n} results. Pick the one this is.', { n: results.length })}
        {:else if results}{t('Nothing found. Try fewer words of the title, or the code.')}{/if}
      </p>
      {#if results?.length}
        <ul>{#each results as r (r.code)}{@render card(r)}{/each}</ul>
      {/if}
    </div>
    {#if work}
      <div class="foot"><button class="btn" disabled={saving !== null} onclick={() => use('')}>{saving === '' ? t('Removing…') : t('Remove details')}</button></div>
    {/if}
  </div>
</dialog>

<style>
  dialog {
    width: min(820px, calc(100vw - 24px)); height: min(720px, calc(100dvh - 24px)); max-height: none; padding: 0; overflow: hidden;
    border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); backdrop-filter: blur(2px); }
  .body { height: 100%; padding: 18px; display: flex; flex-direction: column; gap: 10px; }
  .head { display: flex; align-items: center; justify-content: space-between; }
  h2 { margin: 0; font: 600 18px/1.2 var(--font-display); }
  p { margin: 0; }
  .name { color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  form { display: flex; gap: 8px; }
  form .field { flex: 1; min-width: 0; height: 38px; }
  form .btn { flex: none; height: 38px; }
  .note { color: var(--muted); font-size: 13px; padding-bottom: 8px; min-height: 26px; }
  .err { color: var(--danger); font-size: 13px; }
  .results { flex: 1; min-height: 0; overflow: auto; }
  ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 10px; grid-template-columns: repeat(auto-fill, minmax(168px, 1fr)); }
  .card { width: 100%; height: 100%; display: flex; flex-direction: column; gap: 0; padding: 0; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius); background: var(--surface-2); color: var(--text); text-align: left; }
  .card:hover:not(:disabled), .card:focus-visible { border-color: var(--accent); }
  .card.now { border-color: var(--accent); }
  .pic { width: 100%; aspect-ratio: 4 / 3; display: grid; place-items: center; background: var(--hover); overflow: hidden; }
  .txt { display: grid; align-content: start; gap: 3px; padding: 8px 10px 10px; min-width: 0; }
  .t { font-size: 13px; font-weight: 600; line-height: 1.35; word-break: break-word; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; line-clamp: 3; overflow: hidden; }
  .m { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .s { color: var(--accent-strong); font-size: 12px; font-weight: 600; }
  .foot { display: flex; justify-content: flex-end; }
  .bycover { display: flex; align-items: center; gap: 10px; justify-content: space-between; padding-bottom: 8px; }
  .bycover .note { padding: 0; }
  .bycover .btn { flex: none; }
  .guesses { padding-bottom: 14px; margin-bottom: 12px; border-bottom: 1px solid var(--border); }
  .same { justify-self: start; padding: 1px 8px; border-radius: 999px; background: var(--accent-soft); color: var(--accent-strong); font-size: 11px; font-weight: 600; }
  @media (max-width: 519px) {
    .body { padding: 14px; }
    ul { grid-template-columns: 1fr; }
    .card { flex-direction: row; }
    .pic { flex: none; width: 112px; aspect-ratio: auto; min-height: 84px; }
    .txt { align-content: center; flex: 1; }
  }
</style>
