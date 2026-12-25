// The smart playlist being made (id null) or changed on the search page.
import type { Rule } from './search'

export type SmartEdit = { id: number | null; name: string; rule: Rule | null }

// saved: set by the layout, which shows the list that was saved.
export const smart = $state<{ edit: SmartEdit | null; saved: (id: number) => void }>({ edit: null, saved: () => {} })
