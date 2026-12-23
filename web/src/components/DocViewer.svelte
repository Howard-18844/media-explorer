<script lang="ts">
  import { docs, isPdf } from '../lib/docs.svelte'
  import PdfViewer from './PdfViewer.svelte'
  import TextViewer from './TextViewer.svelte'

  const open = $derived(docs.open!)
  const entry = $derived(open.list[open.index])
  const step = (by: number) => (docs.open = { list: open.list, index: open.index + by })
  const close = () => (docs.open = null)
</script>

{#if isPdf(entry)}
  <PdfViewer {entry} place={{ index: open.index, count: open.list.length }} onStep={step} onClose={close} />
{:else}
  <TextViewer {entry} place={{ index: open.index, count: open.list.length }} onStep={step} onClose={close} />
{/if}
