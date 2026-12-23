// Keeping things on the phone, which only the Android app can do.
import { t } from './i18n.svelte'
import { native } from './native'
import { player } from './player.svelte'
import { sfw } from './sfw.svelte'

export const canKeep = !!native?.keepOffline
export const openKept = () => native?.openOffline?.()

function kept(): { path: string; state: 'queued' | 'paused' | 'failed' | 'done' }[] {
  try {
    return JSON.parse(native?.offlineState?.() ?? '[]')
  } catch {
    return []
  }
}

// tellHidden: SFW mode and privacy reach the app's own screens and notifications. also: a path just
// asked for, which the app may not list yet. Call it from an effect: what is adult arrives later.
export function tellHidden(privacy: boolean, also?: string) {
  if (!native?.hideKept) return
  const paths = kept().map((x) => x.path)
  if (also) paths.push(also)
  native.hideKept(JSON.stringify(paths.filter((p) => privacy || sfw.hides(p))))
}

// keptState: what the app says about a work: not kept, on its way or waiting, or there.
export function keptState(path: string): '' | 'queued' | 'paused' | 'failed' | 'done' {
  return kept().find((x) => x.path === path)?.state ?? ''
}

// keepItem: the menu entry for a work or a file; what is there already opens the list instead.
export function keepItem(path: string, hidden = false) {
  const state = canKeep ? keptState(path) : ''
  return {
    label: state === 'done' ? t('On this phone\u2026') : state === 'queued' ? t('Downloading\u2026') : t('Keep on this phone'),
    hidden: hidden || !canKeep,
    // Asking again for a kept work fetches what has changed since.
    action: () => {
      if (state === 'queued') return openKept()
      native?.keepOffline?.(path)
      tellHidden(player.privacy, path) // hidden until it is known not to be
      void sfw.know([], [path]).then(() => tellHidden(player.privacy, path))
    },
  }
}
