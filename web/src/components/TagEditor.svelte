<script lang="ts" module>
  import { tagName, tagWords } from '../lib/tagWords.svelte'
  import { api, type TagCount } from '../lib/api'
  // Known tags for the suggestion list, shared by every editor; refreshed after each change.
  let known = $state<{ list: TagCount[] }>({ list: [] })
  let loaded = false
  export function refreshTags() {
    loaded = true
    api.tags().then((t) => (known.list = t), () => {})
  }
  export function knownTags(): TagCount[] {
    if (!loaded) refreshTags()
    return known.list
  }
</script>

<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  let { path, tags = [], disabled = false, onChanged = () => {} }: {
    path: string
    tags?: string[]
    disabled?: boolean
    onChanged?: (tags: string[]) => void
  } = $props()

  const listId = 'tags-' + Math.random().toString(36).slice(2)
  let local = $state<string[] | null>(null) // optimistic value until the next prop change
  $effect.pre(() => {
    void tags
    void path
    local = null
  })
  const shown = $derived(local ?? tags)
  let text = $state('')
  let err = $state('')
  const suggestions = $derived(knownTags().filter((t) => !shown.some((s) => s.toLowerCase() === t.name.toLowerCase())))

  // Saves go one at a time and each sends the newest list, so quick edits can't land out of order.
  let want: string[] | null = null
  let saving = false
  async function save(next: string[]) {
    local = next
    err = ''
    want = next
    if (saving) return
    saving = true
    const savePath = path
    let last: string[] | null = null
    try {
      while (want && path === savePath) {
        const send: string[] = want
        want = null
        await api.setTags(savePath, send)
        last = send
      }
      if (last) {
        refreshTags()
        onChanged(last)
      }
    } catch (e) {
      want = null
      if (path === savePath) {
        local = null
        err = (e as Error).message || tx('Could not save tags')
      }
    } finally {
      saving = false
    }
  }
  function add() {
    const t = tagWords.namesOf(text.replace(/\s+/g, ' '))[0] // typed as it shows, kept as works have it
    text = ''
    if (!t || t.length > 64 || shown.some((s) => s.toLowerCase() === t.toLowerCase())) return
    save([...shown, t])
  }
  function key(e: KeyboardEvent) {
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault()
      add()
    } else if (e.key === 'Backspace' && !text && shown.length) save(shown.slice(0, -1))
  }
</script>

<div class="tags">
  <ul aria-label={tx('Tags')}>
    {#each shown as t (t)}
      <li class="chip">
        <span>{tagName(t)}</span>
        {#if !disabled}<button class="x" aria-label={tx('Remove tag {name}', { name: tagName(t) })} onclick={() => save(shown.filter((x) => x !== t))}>×</button>{/if}
      </li>
    {/each}
  </ul>
  {#if !disabled}
    <input class="field" list={listId} bind:value={text} onkeydown={key} onchange={() => { if (suggestions.some((s) => tagName(s.name) === text)) add() }}
      placeholder={tx('Add a tag…')} aria-label={tx('Add a tag')} maxlength="64" />
    <datalist id={listId}>
      {#each new Set(suggestions.map((s) => tagName(s.name))) as s (s)}<option value={s}></option>{/each}
    </datalist>
  {/if}
  {#if err}<p class="err" role="alert">{err}</p>{/if}
</div>

<style>
  .tags { display: grid; gap: 8px; }
  ul { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 6px; }
  ul:empty { display: none; }
  .x { background: transparent; border: 0; padding: 0 0 0 2px; color: inherit; font-size: 14px; line-height: 1; opacity: 0.7; }
  .x:hover { opacity: 1; }
  input { width: 100%; }
</style>
