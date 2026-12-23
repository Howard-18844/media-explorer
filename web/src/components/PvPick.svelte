<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { coverApi, sized, type CoverState } from '../lib/covers'
  import { fmtTime } from '../lib/time'
  import { sfw } from '../lib/sfw.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import Icon from './Icon.svelte'

  // Which video is the PV of a folder. A choice counts at once.
  let { path, now, onChanged, onDlsite }: {
    path: string
    now: CoverState
    onChanged: (s: CoverState) => void
    onDlsite: () => Promise<void> // ask DLsite what it has of the work
  } = $props()

  const videos = $derived(now.files.filter((f) => f.entry.kind === 'video'))
  const inside = (p: string) => p.slice(path.length + 1)
  // What was just picked shows before the server has answered.
  let picked = $state<{ choice: CoverState['pvChoice']; file: string } | null>(null)
  const choice = $derived(picked?.choice ?? now.pvChoice)
  const file = $derived(picked ? picked.file : now.pvFile ?? '')
  const auto = $derived(now.pvChoice === 'auto' ? (now.pv?.entry ? sfw.name(now.pv.entry.path, inside(now.pv.entry.path)) : now.pv?.sample ? t('Now: the sample on DLsite') : t('No video here says PV, trailer, sample or 予告')) : t('A video whose name says PV, trailer, sample or 予告'))
  let err = $state('')
  let asking = $state(false)
  let seq = 0
  async function pick(c: CoverState['pvChoice'], f = '') {
    const mine = ++seq
    picked = { choice: c, file: f }
    err = ''
    try {
      const s = await coverApi.pv(path, c, f)
      if (mine === seq) onChanged(s)
    } catch (e) {
      if (mine === seq) err = (e as Error).message
    }
    if (mine === seq) picked = null
  }
  async function ask() {
    asking = true
    err = ''
    try { await onDlsite() } catch (e) { err = (e as Error).message }
    asking = false
  }
</script>

{#snippet row(c: CoverState['pvChoice'], title: string, hint: string, f = '', thumb = '', length = 0)}
  <li>
    <label class:on={choice === c && file === f}>
      <input type="radio" name="pv" checked={choice === c && file === f} onchange={() => pick(c, f)} />
      {#if thumb}<span class="pic"><ThumbImg url={sized(thumb, 256)} kind="video" iconSize={20} /></span>{/if}
      <span class="txt"><span class="t" title={title}>{title}</span>{#if hint}<span class="h">{hint}</span>{/if}</span>
      {#if length}<span class="len">{fmtTime(length)}</span>{/if}
      <span class="tick">{#if choice === c && file === f}<Icon name="check" />{/if}</span>
    </label>
  </li>
{/snippet}

<div class="scroll">
  <p class="hint">{t('The PV plays silently in the cover on this folder\'s page, and opens large with sound.')}</p>
  {#if err}<p class="err" role="alert">{err}</p>{/if}
  <ul role="radiogroup" aria-label="PV">
    {@render row('auto', t('Find it by name'), auto)}
    {@render row('none', t('No PV'), '')}
    {#if now.sample}{@render row('sample', t('Sample video on DLsite'), t('Played through this server'))}{/if}
    {#each videos as v (v.entry.path)}
      {@render row('file', sfw.name(v.entry.path, v.entry.name), inside(v.entry.path) === v.entry.name ? '' : sfw.beside(v.entry.path, inside(v.entry.path).slice(0, -v.entry.name.length - 1)), v.entry.path, v.entry.thumb, v.entry.durationMs)}
    {/each}
  </ul>
  {#if !videos.length}<p class="hint">{t('There are no videos in this folder.')}</p>{/if}
  {#if now.dlsite && now.pictures === null}
    <button class="btn" disabled={asking} onclick={ask}>{asking ? t('Asking DLsite…') : t('Look for a sample on DLsite')}</button>
  {/if}
</div>

<style>
  .scroll { flex: 1; min-height: 0; overflow: auto; padding: 0 22px calc(18px + env(safe-area-inset-bottom)); }
  .hint { margin: 0 0 14px; color: var(--muted); font-size: 13px; line-height: 1.5; }
  .err { margin: 0 0 12px; color: var(--danger); font-size: 13px; }
  ul { list-style: none; margin: 0 0 16px; padding: 0; display: grid; gap: 2px; }
  label { position: relative; display: flex; align-items: center; gap: 12px; min-height: 52px; padding: 6px 12px; border-radius: var(--radius); cursor: pointer; }
  label:hover { background: var(--hover); }
  label.on { background: var(--accent-soft); }
  input { position: absolute; opacity: 0; pointer-events: none; }
  label:has(input:focus-visible) { outline: 2px solid var(--accent); outline-offset: -2px; }
  .pic { flex: none; width: 72px; height: 42px; display: grid; place-items: center; overflow: hidden; border-radius: var(--radius-sm); background: var(--surface-3); color: var(--muted); }
  .txt { flex: 1; min-width: 0; display: grid; gap: 2px; }
  .t { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .h { color: var(--muted); font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .len { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
  .tick { flex: none; width: 16px; color: var(--accent-strong); }
  @media (max-width: 767px) { .scroll { padding-left: 16px; padding-right: 16px; } label { padding: 6px 8px; } .t { white-space: normal; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; word-break: break-word; } }
</style>
