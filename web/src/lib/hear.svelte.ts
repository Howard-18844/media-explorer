// Subtitles made from the sound: the server calls, and following what is being made, also
// while the subtitle panel is closed, so the new track shows as soon as it is there.
import { call } from './api'
import { msg } from './i18n.svelte'
import { player } from './player.svelte'

export type HearLang = 'ja' | 'auto' | 'en' | 'zh' | 'ko' | 'zh-hant'
export const ASMR: HearLang = 'zh-hant' // Chinese straight from Japanese voices, made by its own computer
export const HEAR_LANGS: { v: HearLang; label: string }[] = [
  { v: 'ja', label: msg('Japanese') }, { v: ASMR, label: msg('Japanese to Chinese, for ASMR') }, { v: 'auto', label: msg('Automatic') }, { v: 'en', label: 'English' },
  { v: 'zh', label: msg('Chinese') }, { v: 'ko', label: msg('Korean') },
]
export type HearState = {
  state: 'none' | 'waiting' | 'done' | 'failed'
  doneMs: number
  totalMs: number
  problem?: string
  speed: number
  etaMs: number
  ready: boolean
  asmr: boolean // the ASMR computer is set up
  why?: 'program' | 'model'
  track?: string
  cancel: boolean
  locked: boolean // somebody else had it made
  files?: number
  filesDone?: number
}
export type HearModel = { id: string; size: number; japaneseOnly: boolean; installed: boolean; speed: number }
export type HearSetup = {
  model: string
  threads: number
  address: string
  asmr: string
  program: boolean
  models: HearModel[]
  download: { model: string; active: boolean; done: number; total: number; problem?: string }
  remoteSpeed: number
  asmrSpeed: number
  colab: boolean // Google Colab may do the ASMR while its computer is off
  colabSpeed: number
  google: { program: boolean; signedIn: boolean; ready: boolean; step?: string; problem?: string; nextAt?: number }
}

const q = encodeURIComponent

export const hearApi = {
  state: (path: string) => call<HearState>('GET', `/api/subs/hear?path=${q(path)}`),
  make: (path: string, lang: HearLang) => call<{ files: number }>('POST', '/api/subs/hear', { path, lang }),
  cancel: (path: string) => call<null>('DELETE', `/api/subs/hear?path=${q(path)}`),
  setup: () => call<HearSetup>('GET', '/api/hear'),
  save: (s: { model: string; threads: number; address: string; asmr: string; colab?: boolean }) => call<HearSetup>('PUT', '/api/hear', s),
  download: (model: string) => call<HearSetup>('POST', '/api/hear/model', { model }),
  colabSignIn: () => call<{ url: string }>('POST', '/api/hear/colab'),
  colabCode: (code: string) => call<HearSetup>('PUT', '/api/hear/colab', { code }),
  colabSignOut: () => call<HearSetup>('DELETE', '/api/hear/colab'),
  colabTest: () => call<HearSetup>('POST', '/api/hear/colab/test'),
  stopDownload: () => call<HearSetup>('DELETE', '/api/hear/model'),
  test: (address: string, asmr: boolean) => call<{ ok: boolean; detail: string }>('POST', '/api/hear/test', { address, asmr }),
}

const EVERY = 4000

class Hear {
  states = $state<Record<string, HearState>>({})
  private timers = new Map<string, ReturnType<typeof setTimeout>>()

  // look asks how far path is, and again for as long as something is being made.
  async look(path: string) {
    clearTimeout(this.timers.get(path))
    const was = this.states[path]?.state
    let now: HearState
    try {
      now = await hearApi.state(path)
    } catch {
      if (was === 'waiting') this.later(path)
      return
    }
    this.states[path] = now
    if (now.state === 'waiting') {
      this.later(path)
      // A folder: what plays may be one of its files, also the next one.
      const playing = player.current?.path
      if (playing?.startsWith(path + '/')) void this.look(playing)
    }
    else if (was === 'waiting' && now.state === 'done' && now.track && player.current?.path === path) await player.reloadSubs(now.track)
  }
  private later(path: string) {
    clearTimeout(this.timers.get(path))
    this.timers.set(path, setTimeout(() => void this.look(path), EVERY))
  }
  // make asks for path, a file or the folder that the playing one lies in.
  async make(path: string, lang: HearLang, playing = path) {
    await hearApi.make(path, lang)
    // So that the end is seen even when it comes before the next look.
    const s = this.states[path]
    if (s) this.states[path] = { ...s, state: 'waiting', problem: '', doneMs: 0, etaMs: 0 }
    await this.look(path)
    if (playing !== path) await this.look(playing)
  }
  async cancel(path: string, playing = path) {
    await hearApi.cancel(path)
    await this.look(path)
    if (playing !== path) await this.look(playing)
  }
}

export const hear = new Hear()
