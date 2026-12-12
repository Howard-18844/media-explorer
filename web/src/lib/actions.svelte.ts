// Actions any part of the page can start on an entry without passing callbacks down to it.
// Layout fills in `rate` and shows the dialog for `addTo`.
import type { Entry } from './api'

class Actions {
  addTo = $state.raw<Entry[] | null>(null) // the files the "Add to playlist" dialog is open for
  rate: (e: Entry, stars: number) => void = () => {}
}
export const actions = new Actions()
export const canQueue = (e: Entry) => e.kind === 'dir' || e.kind === 'video' || e.kind === 'audio'
