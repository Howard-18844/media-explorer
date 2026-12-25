<script lang="ts">
  import { onMount } from 'svelte'
  import { t } from '../lib/i18n.svelte'
  import { javSubsApi, javSubsLine, type JavSubs } from '../lib/javSubs'
  import Switch from './Switch.svelte'

  // Whether the server looks for subtitles of JAV videos by itself. For admins.
  let s = $state<JavSubs | null>(null) // an older server has none
  let error = $state('')
  onMount(() => {
    const look = () => javSubsApi.get().then((v) => (s = v), () => {})
    void look()
    const timer = setInterval(look, 15_000)
    return () => clearInterval(timer)
  })
  async function set(on: boolean) {
    error = ''
    try { s = await javSubsApi.put(on) } catch { error = t('Could not save. Try again.') }
  }
</script>

{#if s}
  <div class="group">
    <div class="item">
      <div class="txt">
        <span class="name">{t('Find JAV subtitles')}</span>
        <span class="hint">{t('Looks by code while nobody uses the app, for videos without subtitles: first on Xunlei, where people wrote most of the Chinese ones, then on subtitlecat.com. Only the code is sent. Chinese comes before Japanese and English. Those translated by machine are kept until better ones turn up. All are kept in the app, not in your folders.')}</span>
        {#if javSubsLine(s)}<span class="hint" role="status">{javSubsLine(s)}</span>{/if}
        {#if error}<span class="bad" role="alert">{error}</span>{/if}
      </div>
      <Switch label={t('Find JAV subtitles')} on={s.on} onchange={(on) => void set(on)} />
    </div>
  </div>
{/if}

<style>
  .group { border: 1px solid var(--border); border-radius: var(--radius); margin-bottom: 18px; }
  .item { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 12px 16px; }
  .txt { display: grid; gap: 2px; min-width: 0; }
  .name { font-size: 14px; font-weight: 600; }
  .hint { color: var(--muted); font-size: 13px; line-height: 1.4; }
  .bad { color: var(--danger); font-size: 13px; }
</style>
