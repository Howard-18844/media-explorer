<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import { sfw } from '../lib/sfw.svelte'
</script>

<button class="iconbtn" aria-label={t('SFW mode')} aria-pressed={sfw.on}
  title={sfw.on ? t('SFW mode is on: covers and titles of adult works are hidden') : t('SFW mode: hide the covers and titles of adult works')}
  onclick={() => sfw.set(!sfw.on)}><Icon name={sfw.on ? 'unseen' : 'eye'} size={17} /></button>

<style>
  @media (max-width: 767px) { .iconbtn { display: none; } } /* under More there */
</style>
