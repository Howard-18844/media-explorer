<script lang="ts">
  import { tagName } from '../lib/tagWords.svelte'
  import { jaLang, msg, t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import type { Entry } from '../lib/api'
  import { homeApi, whyLine, type Answer, type Picked, type Question } from '../lib/home'
  import { cardFor, sfw } from '../lib/sfw.svelte'
  import { rowPicture } from '../lib/works'
  import KindIcon from './KindIcon.svelte'
  import Sheet from './Sheet.svelte'
  import ThumbImg from './ThumbImg.svelte'
  import WorkCard from './WorkCard.svelte'

  // "What should I play?": a few one-tap questions, then three works.
  let { onOpen, onPlay, onClose }: {
    onOpen: (e: Entry) => void
    onPlay: (e: Entry) => void
    onClose: () => void
  } = $props()

  const ASK: Record<Question['q'], string> = { length: msg('How long have you got?'), voice: msg('Whose voice?'), tags: msg('Which sounds better?'), familiar: msg('Familiar, or something new?'), mood: msg('Calm or lively?') }
  const WORDS: Record<string, string> = { short: msg('Under 30 minutes'), medium: msg('30 to 90 minutes'), long: msg('Over 90 minutes'), familiar: msg('Someone I know'), new: msg('Something new'), calm: msg('Calm'), lively: msg('Lively') }

  let answers: Answer[] = [] // all of them, those given for the user too
  let steps = $state<number[]>([]) // how many answers there were before each tap, for Back
  let question = $state.raw<Question | null>(null)
  let examples = $state.raw<Entry[][]>([]) // works for each choice
  let picks = $state.raw<Picked[] | null>(null)
  let verdicts = $state<Record<string, boolean>>({})
  let failed = $state(false)
  let busy = $state(false)

  const choiceName = (c: string) => (question?.q === 'tags' ? tagName(c) : t(WORDS[c] ?? c))
  const reply = (q: Question, a: string): Answer => ({ q: q.q, a, ...(q.q === 'tags' ? { tags: q.choices } : {}) })

  async function ask() {
    busy = true
    failed = false
    try {
      for (;;) {
        const r = await homeApi.pick(answers)
        const q = r.question
        // In SFW mode names of voices and tags stay away, so those are passed over.
        if (q && sfw.on && (q.q === 'voice' || q.q === 'tags')) { answers.push(reply(q, '')); continue }
        question = q ?? null
        examples = r.examples ?? []
        picks = q ? null : (r.picks ?? [])
        return
      }
    } catch {
      failed = true
    } finally {
      busy = false
    }
  }
  onMount(() => { void ask() })

  function answer(a: string) {
    if (!question || busy) return
    steps.push(answers.length)
    answers.push(reply(question, a))
    void ask()
  }
  function back() {
    const n = steps.pop()
    if (n === undefined || busy) return
    answers.length = n
    verdicts = {}
    void ask()
  }
  function again() {
    answers = []
    steps = []
    verdicts = {}
    void ask()
  }
  function judge(p: Picked, good: boolean) {
    const path = p.entry.path
    if (verdicts[path] !== undefined) return
    verdicts[path] = good
    homeApi.verdict(path, good, answers).catch(() => { delete verdicts[path] })
  }
</script>

<Sheet title={t('What should I play?')} tall {onClose}>
  {#if failed}
    <p role="alert">{t('That did not work.')}</p>
    <button class="btn" onclick={ask}>{t('Try again')}</button>
  {:else if question}
    <h3 aria-live="polite">{t(ASK[question.q])}</h3>
    <div class="choices">
      {#each question.choices as c, i (c)}
        {@const shown = question.q === 'length' ? [] : (examples[i] ?? [])}
        <button class="btn big" class:rich={shown.length} disabled={busy} aria-labelledby="pick-{i}" aria-describedby={shown.length ? `pick-ex-${i}` : undefined} onclick={() => answer(c)}>
          <span id="pick-{i}" lang={jaLang(choiceName(c))}>{choiceName(c)}</span>
          {#if shown.length}
            <span class="ex" id="pick-ex-{i}">
              {#each shown as e (e.path)}
                {@const title = cardFor(e).title}
                {@const art = rowPicture(e)}
                <span class="w">
                  <span class="pic">{#if art}<ThumbImg url={art} kind={e.kind} iconSize={28} />{:else}<KindIcon kind={e.kind} size={28} />{/if}</span>
                  <span class="n" lang={jaLang(title)}>{title}</span>
                </span>
              {/each}
            </span>
          {/if}
        </button>
      {/each}
      {#if question.q === 'voice'}<button class="btn big" disabled={busy} onclick={() => answer('')}>{t('Anyone')}</button>{/if}
    </div>
  {:else if picks?.length}
    <ul>
      {#each picks as p (p.entry.path)}
        <li>
          <div class="one"><WorkCard entry={p.entry} why={whyLine(p.why)} onOpen={(e) => { onClose(); onOpen(e) }} /></div>
          <div class="acts">
            <button class="btn primary" disabled={p.entry.offline} onclick={() => onPlay(p.entry)}>{t('Play')}</button>
            <button class="btn" class:on={verdicts[p.entry.path] === true} aria-pressed={verdicts[p.entry.path] === true} onclick={() => judge(p, true)}>{t('Good pick')}</button>
            <button class="btn" class:on={verdicts[p.entry.path] === false} aria-pressed={verdicts[p.entry.path] === false} onclick={() => judge(p, false)}>{t('Not for me')}</button>
          </div>
        </li>
      {/each}
    </ul>
  {:else if picks}
    <p>{t('Nothing to choose from yet. Works appear here once they are found, in the folders chosen under Folders.')}</p>
  {:else}
    <p>{t('Looking…')}</p>
  {/if}
  {#snippet foot()}
    <button class="btn" disabled={!steps.length || busy} onclick={back}>{t('Back')}</button>
    {#if question}<button class="btn" disabled={busy} onclick={() => answer('')}>{t('Skip')}</button>{:else}<button class="btn" disabled={busy} onclick={again}>{t('Start over')}</button>{/if}
  {/snippet}
</Sheet>

<style>
  h3 { margin: 6px 0 16px; font: 600 20px/1.3 var(--font-display); }
  p { color: var(--muted); line-height: 1.55; }
  .choices { display: grid; gap: 10px; }
  .big { flex: none; justify-content: center; min-height: 56px; height: auto; font-size: 16px; white-space: normal; }
  .rich { border-radius: calc(var(--radius) + 12px); flex-direction: column; align-items: stretch; gap: 10px; padding: 12px; text-align: left; }
  .ex { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
  .w { min-width: 0; }
  .pic { position: relative; display: grid; place-items: center; aspect-ratio: 1; overflow: hidden; border-radius: var(--radius); background: var(--surface-3); }
  .pic::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); }
  .n { margin-top: 6px; color: var(--muted); font-size: 12px; font-weight: 400; line-height: 16px; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 20px; }
  li { display: grid; grid-template-columns: 138px minmax(0, 1fr); gap: 14px; align-items: start; }
  .one { min-width: 0; }
  .acts { display: grid; gap: 8px; }
  .acts .btn { height: 40px; justify-content: center; }
  .on { background: var(--selected); color: var(--accent-strong); }
  @media (max-width: 420px) { li { grid-template-columns: 120px minmax(0, 1fr); } }
</style>
