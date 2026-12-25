// Actions any part of the page can start on an entry without passing callbacks down to it.
// Layout fills in `rate` and shows the dialog for `addTo`.
import type { Entry } from './api'
import type { CoverView } from './covers'

export type SeriesAsk =
  | { kind: 'make' | 'add'; entries: Entry[]; name?: string } // name: a better one than the folders tell
  | { kind: 'edit'; id: number; name: string; entries: Entry[] }

class Actions {
  addTo = $state.raw<Entry[] | null>(null) // the files the "Add to playlist" dialog is open for
  cover = $state.raw<{ path: string; name: string; view?: CoverView } | null>(null) // the folder "Cover and PV" is open for
  // The series dialog: make one of these folders, add them to one, or change one.
  series = $state.raw<SeriesAsk | null>(null)
  seriesChanged = $state(0)
  rate: (e: Entry, stars: number) => void = () => {}
}
export const actions = new Actions()
export const canQueue = (e: Entry) => e.kind === 'dir' || e.kind === 'video' || e.kind === 'audio'
