// The line being sung or said now, and the small window that shows it over other things. The
// Android app can read the same three values later.
import { mount, unmount } from 'svelte'
import FloatingLine from '../components/FloatingLine.svelte'
import { player } from './player.svelte'
import { soundStore } from './soundStore.svelte'
import { activeCues, lyricIndex } from './subtitles'

type PipWindow = Window & { documentPictureInPicture?: { requestWindow(o: { width: number; height: number }): Promise<Window> } }

class SubsNow {
  floating = $state(false) // the panel inside the page
  private pip = $state.raw<Window | null>(null)

  private get at() {
    return player.time - player.subDelay
  }
  get line(): string {
    if (!player.subId || player.subTrack?.untimed) return ''
    if (player.lyricsMode) return player.cues[lyricIndex(player.cues, this.at)]?.text ?? ''
    return activeCues(player.cues, this.at).map((c) => c.text).join('\n')
  }
  get next(): string {
    if (!player.subId || player.subTrack?.untimed) return ''
    return player.cues[lyricIndex(player.cues, this.at) + 1]?.text ?? ''
  }
  get look() {
    return soundStore.s.subs
  }
  get open() {
    return this.floating || !!this.pip
  }

  close() {
    this.floating = false
    this.pip?.close()
  }
  // toggle has to run from a press: a browser opens its own window only then.
  async toggle() {
    if (this.open) return this.close()
    const api = (window as PipWindow).documentPictureInPicture
    if (!api) {
      this.floating = true
      return
    }
    let w: Window
    try {
      w = await api.requestWindow({ width: 420, height: 180 })
    } catch {
      this.floating = true // refused: show it in the page instead
      return
    }
    // The window starts bare: it gets this page's styles and theme.
    for (const n of document.querySelectorAll('style, link[rel="stylesheet"]')) w.document.head.append(n.cloneNode(true))
    for (const a of document.documentElement.attributes) w.document.documentElement.setAttribute(a.name, a.value)
    w.document.body.style.margin = '0'
    const view = mount(FloatingLine, { target: w.document.body, props: { inWindow: true } })
    w.addEventListener('pagehide', () => {
      void unmount(view)
      this.pip = null
    }, { once: true })
    this.pip = w
  }
}

export const subsNow = new SubsNow()
