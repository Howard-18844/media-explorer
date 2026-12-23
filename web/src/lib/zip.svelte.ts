// Downloading: one file as it is, folders and selections as a ZIP the server makes on the way.
import { t } from './i18n.svelte'
import { call, type Entry } from './api'

export type ZipPlan = { url: string; name: string; files: number; size: number; missing: string[] }

// download starts a browser download of a link of our own server.
export function download(url: string, name: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.append(a)
  a.click()
  a.remove()
}

class Zip {
  asked = $state.raw<string[] | null>(null) // the paths the dialog is open for
}
export const zip = new Zip()

export const planZip = (paths: string[]) => call<ZipPlan>('POST', '/api/zip', { paths })

// downloadOf is the menu entry for what is chosen: a lone file is just downloaded.
export function downloadOf(chosen: Entry[]) {
  const lone = chosen.length === 1 && chosen[0].kind !== 'dir' ? chosen[0] : null
  return {
    slot: 'get' as const,
    label: lone ? t('Download') : t('Download as ZIP'),
    hidden: chosen.some((e) => !e.path.includes('/')), // a whole library folder is too much
    disabled: !!lone?.offline,
    action: () => (lone ? download('/api/file/' + lone.id, lone.name) : (zip.asked = chosen.map((e) => e.path))),
  }
}
