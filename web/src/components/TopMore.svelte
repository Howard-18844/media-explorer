<script lang="ts">
  import { sfw } from '../lib/sfw.svelte'
  import { translations } from '../lib/translate.svelte'
  import Icon from './Icon.svelte'
  import Sheet from './Sheet.svelte'
  import Switch from './Switch.svelte'

  // What the top bar of a phone has no room for.
  let { view, listing, onView, onPreview }: {
    view: 'grid' | 'details'
    listing: boolean // a page whose files are shown in a grid or a list
    onView: (v: 'grid' | 'details') => void
    onPreview: () => void
  } = $props()
  let open = $state(false)
</script>

<button class="iconbtn" aria-label="More" title="More" aria-haspopup="dialog" onclick={() => (open = true)}><Icon name="dots" size={18} /></button>
{#if open}
  <Sheet title="View" onClose={() => (open = false)}>
    <label class="item"><span>Hide adult titles and covers<small>SFW mode</small></span><Switch on={sfw.on} label="SFW mode" onchange={(v) => sfw.set(v)} /></label>
    <label class="item"><span>Japanese names in Chinese<small>{translations.on && translations.problem ? translations.problem : 'Nothing is renamed'}</small></span><Switch on={translations.on} label="Show Japanese names in Chinese" onchange={() => translations.toggle()} /></label>
    {#if listing}
      <label class="item"><span>Show as a list</span><Switch on={view === 'details'} label="Show as a list" onchange={(v) => onView(v ? 'details' : 'grid')} /></label>
      <button class="item" onclick={() => { open = false; onPreview() }}><span>Details of the selected file</span><Icon name="chevron" /></button>
    {/if}
  </Sheet>
{/if}

<style>
  .iconbtn { display: none; }
  .item { display: flex; align-items: center; justify-content: space-between; gap: 16px; width: 100%; min-height: 56px; padding: 8px 0; border: 0; background: none; color: inherit; font-size: 15px; font-weight: 500; text-align: left; }
  .item + .item { border-top: 1px solid var(--border); }
  .item span { display: grid; gap: 2px; }
  small { color: var(--muted); font-size: 13px; font-weight: 400; }
  @media (max-width: 767px) { .iconbtn { display: inline-grid; width: 44px; height: 44px; } }
</style>
