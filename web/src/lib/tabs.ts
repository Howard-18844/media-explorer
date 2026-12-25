import { msg } from './i18n.svelte'
import { ASK, DRIVES, FAVORITES, HOME, LOG, STATS, TRENDING, isFavorites, isHome, isItemPage, isListPage, seriesId, surpriseIn } from './nav'

// The four tabs, in the order they stand in: along the bottom on a phone, down the left elsewhere.
export type Tab = 'home' | 'drives' | 'search' | 'list'
export const TABS: { id: Tab; label: string }[] = [
  { id: 'home', label: msg('Home') }, { id: 'drives', label: msg('Drives') }, { id: 'search', label: msg('Search') }, { id: 'list', label: msg('My list') },
]
// Where a tab starts. Search has no location of its own: it lies over the page it was opened on.
export const TAB_ROOT: Record<Tab, string> = { home: HOME, drives: DRIVES, search: '', list: FAVORITES }

// tabOf: the tab a location belongs to. The page of a work belongs to the tab it was opened from.
export function tabOf(loc: string, from: Tab): Tab {
  if (isHome(loc) || loc === TRENDING || loc === ASK || loc === LOG) return 'home'
  const surprise = surpriseIn(loc)
  if (surprise !== null) return surprise ? from : 'home'
  if (isFavorites(loc) || isListPage(loc) || loc === STATS || seriesId(loc) !== null) return 'list'
  return isItemPage(loc) ? from : 'drives'
}

// beside: the tab next to one (dir 1: the one to the right), null past the ends.
export function beside(tab: Tab, dir: 1 | -1): Tab | null {
  return TABS[TABS.findIndex((t) => t.id === tab) + dir]?.id ?? null
}
export const tabOrder = (tab: Tab) => TABS.findIndex((t) => t.id === tab)
export const isTab = (v: unknown): v is Tab => TABS.some((t) => t.id === v)
