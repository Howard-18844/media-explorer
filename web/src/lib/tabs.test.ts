import { describe, expect, it } from 'vitest'
import { ASK, DRIVES, FAVORITES, HISTORY, HOME, TRENDING, affectsListing, folderOf, fromHash, loadsItself, parentOf, playlistLoc, toHash } from './nav'
import { beside, tabOf } from './tabs'
import { lands, still, swipe } from './swipe'

describe('pages of the app', () => {
  it('have an address and no listing', () => {
    for (const loc of [DRIVES, TRENDING, ASK]) {
      expect(fromHash(toHash(loc))).toBe(loc)
      expect(loadsItself(loc)).toBe(true)
      expect(folderOf(loc)).toBe('')
      expect(affectsListing('media', loc)).toBe(false)
    }
    expect(loadsItself(FAVORITES)).toBe(false)
    expect(parentOf(DRIVES)).toBeNull()
    expect(parentOf(TRENDING)).toBe(HOME)
  })
})

describe('tabOf', () => {
  it('knows where a location belongs', () => {
    expect(tabOf(TRENDING, 'drives')).toBe('home')
    expect(tabOf(HISTORY, 'home')).toBe('list')
    expect(tabOf(playlistLoc(3), 'home')).toBe('list')
    expect(tabOf(FAVORITES, 'home')).toBe('list')
    expect(tabOf('media/ASMR', 'home')).toBe('drives')
    expect(tabOf('lib:2', 'home')).toBe('drives')
  })
  it('keeps the page of a work in the tab it was opened from', () => {
    expect(tabOf('item:media/A', 'home')).toBe('home')
    expect(tabOf('item:media/A', 'search')).toBe('search')
  })
  it('ends at the last tab', () => {
    expect(beside('home', 1)).toBe('drives')
    expect(beside('home', -1)).toBeNull()
    expect(beside('list', 1)).toBeNull()
  })
})

describe('swiping', () => {
  it('goes on past the middle or with a flick, and back with a flick the other way', () => {
    expect(lands(-200, 390, 0)).toBe(true)
    expect(lands(-60, 390, 0)).toBe(false)
    expect(lands(-60, 390, -0.8)).toBe(true)
    expect(lands(-300, 390, 0.8)).toBe(false)
  })
  const setup = (inner = '') => {
    document.body.innerHTML = `<main><div class="page">${inner}<p>x</p></div></main>`
    window.matchMedia = (() => ({ matches: true })) as never
    const main = document.querySelector('main')!, page = main.querySelector<HTMLElement>('.page')!
    Object.defineProperty(main, 'clientWidth', { value: 390 })
    const ended: [number, boolean][] = []
    let can = true
    const s = swipe(main, { can: () => can, begin: () => ({ page, next: document.createElement('div') }), end: (d, go) => { ended.push([d, go]) } })
    const touch = (type: string, x: number, y: number, on: Element = main.querySelector('p')!) => {
      const e = new Event(type, { bubbles: true, cancelable: true })
      Object.defineProperty(e, 'touches', { value: type === 'touchend' ? [] : [{ identifier: 1, clientX: x, clientY: y }] })
      on.dispatchEvent(e)
      return e
    }
    return { page, ended, touch, s, stop: () => (can = false) }
  }
  it('follows the finger and changes tab', async () => {
    const t = setup()
    t.touch('touchstart', 300, 200)
    expect(t.touch('touchmove', 280, 202).defaultPrevented).toBe(true)
    t.touch('touchmove', 60, 205)
    expect(t.page.style.transform).toContain('-220px')
    t.touch('touchend', 60, 205)
    await new Promise((r) => setTimeout(r))
    expect(t.ended).toEqual([[1, true]])
    expect(t.page.style.transform).toBe('')
  })
  it('leaves scrolling, rows, fields and the edge of the screen alone', () => {
    const t = setup('<input>')
    t.touch('touchstart', 300, 200)
    expect(t.touch('touchmove', 295, 170).defaultPrevented).toBe(false)
    expect(t.touch('touchmove', 100, 170).defaultPrevented).toBe(false)
    t.touch('touchend', 0, 0)
    t.touch('touchstart', 300, 200, document.querySelector('input')!)
    expect(t.touch('touchmove', 200, 200).defaultPrevented).toBe(false)
    t.touch('touchstart', 5, 200)
    expect(t.touch('touchmove', 200, 200).defaultPrevented).toBe(false)
    t.stop()
    t.touch('touchstart', 300, 200)
    expect(t.touch('touchmove', 200, 200).defaultPrevented).toBe(false)
    expect(t.ended).toEqual([])
  })
  it('makes a copy nothing can find or press', () => {
    document.body.innerHTML = '<div id="a" data-cover="m/a"><button data-go="m">x</button><video autoplay></video></div>'
    const s = still(document.querySelector<HTMLElement>('#a')!)
    expect(s.inert).toBe(true)
    expect(s.querySelector('[id],[data-cover],[data-go],video')).toBeNull()
    expect(s.textContent).toBe('x')
  })
})
