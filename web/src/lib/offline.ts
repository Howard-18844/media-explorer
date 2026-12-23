// Keeping things on the phone, which only the Android app can do.
import { t } from './i18n.svelte'
import { native } from './native'

export const canKeep = !!native?.keepOffline
export const openKept = () => native?.openOffline?.()

// keptState: what the app says about a work: not kept, on its way or waiting, or there.
export function keptState(path: string): '' | 'queued' | 'paused' | 'failed' | 'done' {
  try {
    const list = JSON.parse(native?.offlineState?.() ?? '[]') as { path: string; state: 'queued' | 'paused' | 'failed' | 'done' }[]
    return list.find((x) => x.path === path)?.state ?? ''
  } catch {
    return ''
  }
}

// keepItem: the menu entry for a work or a file; what is there already opens the list instead.
export function keepItem(path: string, hidden = false) {
  const state = canKeep ? keptState(path) : ''
  return {
    label: state === 'done' ? t('On this phone\u2026') : state === 'queued' ? t('Downloading\u2026') : t('Keep on this phone'),
    hidden: hidden || !canKeep,
    // Asking again for a kept work fetches what has changed since.
    action: () => (state === 'queued' ? openKept() : native?.keepOffline?.(path)),
  }
}
