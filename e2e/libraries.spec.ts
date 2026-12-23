import { test, expect, type Page } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { login, tile } from './helpers'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')

// The tests build on each other: one library is created, then browsed and edited.
test.describe.configure({ mode: 'serial' })

let libId = 0
const items = (page: Page, name: string) => page.getByRole('option').filter({ hasText: name })
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name })

async function openLibrary(page: Page) {
  await login(page)
  await page.goto('/#/l/' + libId)
  // The browse specs leave the user's saved view on details; tiles need the grid.
  // Ask only once the list is up: before that the saved view may not be on the button yet.
  await expect(items(page, 'Item D')).toHaveCount(1)
  const toGrid = page.getByRole('button', { name: 'Switch to grid view' })
  if (await toGrid.count()) await toGrid.click()
  await expect(page.getByRole('button', { name: 'Switch to details view' })).toBeVisible()
  await expect(items(page, 'Item D')).toHaveCount(1)
}

function compose(...args: string[]) {
  execFileSync('docker', ['compose', '-f', 'docker-compose.test.yml', ...args], { cwd: root, stdio: 'pipe' })
}

test('create library from two folders', async ({ page }) => {
  await login(page)
  await page.getByRole('navigation', { name: 'Libraries' }).getByRole('button', { name: 'Add library' }).click()
  const editor = dialog(page, 'Add library')
  await expect(editor).toBeVisible()
  await editor.getByLabel('Name').fill('Movies')
  await editor.getByLabel('Type').selectOption({ label: 'Movies' })
  await editor.getByRole('button', { name: 'Add folder' }).click()
  const picker = dialog(page, 'Choose folders')
  await expect(picker).toBeVisible()
  await picker.getByRole('button', { name: 'Expand media' }).click()
  await picker.getByRole('checkbox', { name: 'Movies' }).check()
  await picker.getByRole('button', { name: 'Expand drives' }).click()
  await picker.getByRole('button', { name: 'Expand USB1' }).click()
  await picker.getByRole('checkbox', { name: 'Films' }).check()
  await picker.getByRole('button', { name: 'Add 2 folders' }).click()
  await expect(editor.getByText('media/Movies')).toBeVisible()
  await editor.getByRole('button', { name: 'Save' }).click()
  const nav = page.getByRole('navigation', { name: 'Libraries' })
  await expect(nav.getByRole('button', { name: 'Movies', exact: true })).toBeVisible()
  await expect(page).toHaveURL(/#\/l\/(\d+)$/)
  libId = Number(new URL(page.url()).hash.match(/\/l\/(\d+)/)![1])
})

test('items merged with badges', async ({ page }) => {
  await openLibrary(page)
  const itemA = items(page, 'Item A')
  await expect(itemA).toHaveCount(2)
  await expect(itemA.filter({ hasText: 'media' })).toHaveCount(1)
  await expect(itemA.filter({ hasText: 'USB1' })).toHaveCount(1)
  await expect(items(page, 'Item D')).toHaveCount(1)
  // Item D's hover media is its cover.mp4.
  const res = await page.request.get(`/api/libraries/${libId}/items?view=items`)
  const itemD = (await res.json()).entries.find((e: { name: string }) => e.name === 'Item D')
  expect(itemD.item.hover.kind).toBe('video')
  await tile(page, 'Item D').hover()
  await page.waitForTimeout(400)
  const video = page.locator('video')
  await expect(video).toHaveCount(1)
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => !v.paused && v.currentSrc)).toContain(itemD.item.hover.url)
})

test('nested folder refused', async ({ page }) => {
  await login(page)
  // The picker offers no way to pick a folder inside one already in the library.
  await page.goto('/#/l/' + libId)
  // The edit button only shows while the row is hovered.
  await page.getByRole('navigation', { name: 'Libraries' }).getByRole('button', { name: 'Movies', exact: true }).hover()
  await page.getByRole('button', { name: 'Edit Movies' }).click()
  const editor = dialog(page, 'Edit library')
  await editor.getByRole('button', { name: 'Add folder' }).click()
  const picker = dialog(page, 'Choose folders')
  await picker.getByRole('button', { name: 'Expand media' }).click()
  await picker.getByRole('button', { name: 'Expand Movies' }).click()
  const nested = picker.getByRole('checkbox', { name: 'Item A' })
  await expect(nested).toBeChecked()
  await expect(nested).toBeDisabled()
  await picker.getByRole('button', { name: 'Cancel' }).click()
  await editor.getByRole('button', { name: 'Cancel' }).click()

  // The server refuses it too, with the error on the folders field.
  const csrf = (await (await page.request.get('/api/me')).json()).csrf
  const before = await (await page.request.get('/api/libraries')).json()
  const lib = before.find((l: { id: number }) => l.id === libId)
  const paths = lib.folders.map((f: { root: string; rel: string }) => (f.rel ? f.root + '/' + f.rel : f.root))
  const res = await page.request.put('/api/libraries/' + libId, {
    headers: { 'X-CSRF-Token': csrf },
    data: { name: lib.name, type: lib.type, icon: lib.icon, folders: [...paths, 'media/Movies/Item A'] },
  })
  expect(res.status()).toBe(400)
  expect(JSON.stringify(await res.json())).toMatch(/folders/)
  const after = await (await page.request.get('/api/libraries')).json()
  expect(after.find((l: { id: number }) => l.id === libId)).toEqual(lib)
})

test('folders view', async ({ page }) => {
  await openLibrary(page)
  const view = page.getByRole('group', { name: 'Library view' })
  await view.getByRole('button', { name: 'Folders' }).click()
  await expect(view.getByRole('button', { name: 'Folders' })).toHaveAttribute('aria-pressed', 'true')
  await expect(items(page, 'Item A')).toHaveCount(2)
  await expect(items(page, 'Item D')).toHaveCount(1)
  await page.reload()
  await expect(view.getByRole('button', { name: 'Folders' })).toHaveAttribute('aria-pressed', 'true')
  await expect(items(page, 'Item D')).toHaveCount(1)
  await view.getByRole('button', { name: 'Items' }).click()
  await expect(view.getByRole('button', { name: 'Items' })).toHaveAttribute('aria-pressed', 'true')
})

test('open file location', async ({ page }) => {
  await openLibrary(page)
  await tile(page, 'Item D').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'More…' }).click() // a folder's menu keeps it under More
  await page.getByRole('menuitem', { name: 'Open file location' }).click()
  await expect(page.locator('.crumbs')).toHaveText(/drives\s*›\s*USB1\s*›\s*Films/)
  await expect(page.getByRole('option', { name: /Item D/, selected: true })).toBeVisible()
})

test('drive offline and back', async ({ page }) => {
  test.setTimeout(120_000)
  await openLibrary(page)
  const usb = items(page, 'USB1')
  await expect(usb).toHaveCount(2)
  try {
    compose('exec', '-T', 'app-e2e', 'mv', '/drives/USB1', '/drives/.USB1-away')
    for (let i = 0; i < 2; i++) {
      await expect(usb.nth(i)).toHaveAttribute('aria-disabled', 'true', { timeout: 25_000 })
    }
    await expect(usb.first()).toContainText('Offline')
    await expect(usb).toHaveCount(2)
    await usb.first().dblclick({ force: true }) // aria-disabled, but the app still answers with a toast
    await expect(page.locator('.toast').filter({ hasText: 'Drive offline: USB1' })).toBeVisible()
  } finally {
    compose('exec', '-T', 'app-e2e', 'sh', '-c', '[ ! -e /drives/.USB1-away ] || mv /drives/.USB1-away /drives/USB1')
  }
  for (let i = 0; i < 2; i++) {
    await expect(usb.nth(i)).not.toHaveAttribute('aria-disabled', 'true', { timeout: 25_000 })
  }
  await expect(usb.first()).not.toContainText('Offline')
})
