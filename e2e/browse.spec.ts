import { test, expect, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const creds: { username: string; password: string } = JSON.parse(
  readFileSync(join(dirname(fileURLToPath(import.meta.url)), '.auth', 'creds.json'), 'utf8'),
)

const here = dirname(fileURLToPath(import.meta.url))
const statePath = join(here, '.auth', 'state.json')

// Only the "setup then login" test signs in through the UI; the rest reuse its
// session cookies, which keeps the suite fast and independent of the login form.
// (Successful logins no longer count against the per-IP throttle.)
async function login(page: Page) {
  const state = JSON.parse(readFileSync(statePath, 'utf8'))
  await page.context().addCookies(state.cookies)
  await page.goto('/')
  await expect(page.getByRole('listbox').first()).toBeVisible()
}

async function open(page: Page, path: string) {
  await page.goto('/#/b/' + path.split('/').map(encodeURIComponent).join('/'))
  await expect(page.getByRole('listbox')).toBeVisible()
}

const tile = (page: Page, name: string) => page.getByRole('option').filter({ hasText: name }).first()
const status = (page: Page) => page.getByRole('status').filter({ hasText: /items/ })
const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

test('port: app answers on 8750 and health is ok', async ({ request }) => {
  expect(new URL(test.info().project.use.baseURL!).port).toBe('8750')
  const r = await request.get('/api/health')
  expect(r.ok()).toBeTruthy()
  expect((await r.json()).ok).toBe(true)
})

test('setup then login', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Create account' })).toBeVisible()
  await page.getByLabel('Username').fill(creds.username)
  await page.getByLabel('Password').fill(creds.password)
  await page.getByRole('button', { name: 'Create account' }).click()
  await expect(page.getByRole('listbox')).toBeVisible()
  await page.getByRole('button', { name: /^Sign out/ }).click()
  await expect(page.getByRole('button', { name: 'Sign in' })).toBeVisible()
  await page.getByLabel('Username').fill(creds.username)
  await page.getByLabel('Password').fill(creds.password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('listbox')).toBeVisible()
  await page.context().storageState({ path: statePath })
})

test('browse tree and breadcrumb', async ({ page }) => {
  await login(page)
  const tree = page.getByRole('complementary', { name: 'Folders' })
  const expand = tree.getByRole('button', { name: 'Expand media' })
  if (await expand.count()) await expand.click()
  await tree.getByRole('button', { name: 'Movies', exact: true }).click()
  const crumbs = page.locator('.crumbs')
  await expect(crumbs).toHaveText(/media\s*›\s*Movies/)
  await page.keyboard.press('Alt+ArrowLeft')
  await expect(crumbs).not.toHaveText(/Movies/)
})

test('item folder tile uses folder.jpg', async ({ page }) => {
  await login(page)
  const res = await page.request.get('/api/ls?path=' + encodeURIComponent('media/Movies'))
  expect(res.ok()).toBeTruthy()
  const ls = await res.json()
  const entries = ls.entries ?? ls
  const itemA = entries.find((e: { name: string }) => e.name === 'Item A')
  expect(itemA.item.tile).toBeTruthy()
  await open(page, 'media/Movies')
  const img = tile(page, 'Item A').locator('img').first()
  await expect(img).toHaveAttribute('src', new RegExp(escapeRe(itemA.item.tile)))
})

test('hover plays cover muted by default', async ({ page }) => {
  await login(page)
  await open(page, 'media/Movies')
  await tile(page, 'Item A').hover()
  await page.waitForTimeout(400)
  const video = page.locator('video')
  await expect(video).toHaveCount(1)
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.muted === true && !v.paused)).toBe(true)
})

test('sound toggle unmutes after a click', async ({ page }) => {
  await login(page)
  await open(page, 'media/Movies')
  await page.getByRole('button', { name: 'Hover sound off' }).click() // the click is the user activation
  await expect(page.getByRole('button', { name: 'Hover sound on' })).toBeVisible()
  await page.mouse.move(2, 2)
  await tile(page, 'Item A').hover()
  await page.waitForTimeout(400)
  const video = page.locator('video')
  await expect(video).toHaveCount(1)
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.muted)).toBe(false)
  await page.getByRole('button', { name: 'Hover sound on' }).click() // restore default
})

test('audio item embedded art on hover', async ({ page }) => {
  await login(page)
  await open(page, 'media/Music')
  await tile(page, 'Song B').hover()
  await page.waitForTimeout(400)
  await expect(tile(page, 'Song B').locator('img[src^="/api/art/"]')).toHaveCount(1)
})

test('unicode folder', async ({ page }) => {
  await login(page)
  await open(page, 'media/日本 #1')
  const t = tile(page, '写真 100%.jpg')
  await expect(t).toBeVisible()
  await t.dblclick()
  const viewer = page.getByRole('dialog', { name: 'Image viewer' })
  await expect(viewer).toBeVisible()
  await expect(viewer).toContainText('1 / 1')
  await page.keyboard.press('Escape')
  await expect(viewer).toBeHidden()
})

test('broken file shows warning tile', async ({ page }) => {
  await login(page)
  await open(page, 'media/Broken')
  const warn = tile(page, 'truncated.mp4').locator('.broken')
  await expect(warn).toBeVisible()
  await expect(warn).toContainText('⚠')
  expect(((await warn.getAttribute('title')) ?? '').length).toBeGreaterThan(0)
})

test('multi-select', async ({ page }) => {
  await login(page)
  await open(page, 'media/Photos')
  await expect(status(page)).toContainText('9 items')
  await page.getByRole('option').first().click()
  await page.keyboard.press('Control+a')
  await expect(status(page)).toContainText('9 selected')
  await page.getByRole('option').nth(0).click()
  await expect(status(page)).toContainText('1 selected')
  await page.getByRole('option').nth(3).click({ modifiers: ['Shift'] })
  await expect(status(page)).toContainText('4 selected')
})

test('details view sort', async ({ page }) => {
  await login(page)
  await open(page, 'media/Photos')
  await page.getByRole('button', { name: 'Switch to details view' }).click()
  const size = page.getByRole('button', { name: 'Sort by Size' })
  await size.click()
  if (!(await size.textContent())?.includes('▼')) await size.click()
  await expect(size).toContainText('▼')
  const sizes = await page.locator('[role=option] .row').evaluateAll((rows) =>
    rows.map((r) => (r.children[2] as HTMLElement).textContent ?? ''))
  const toBytes = (s: string) => {
    const m = /([\d.]+)\s*(B|KB|MB|GB)/.exec(s)!
    return parseFloat(m[1]) * { B: 1, KB: 1024, MB: 1024 ** 2, GB: 1024 ** 3 }[m[2] as 'B']
  }
  const bytes = sizes.filter(Boolean).map(toBytes)
  expect(bytes.length).toBe(9)
  expect(bytes[0]).toBe(Math.max(...bytes))
  expect(bytes).toEqual([...bytes].sort((a, b) => b - a))
})

test('refresh keeps location', async ({ page }) => {
  await login(page)
  await open(page, 'media/Photos')
  await expect(status(page)).toContainText('9 items')
  await page.reload()
  await expect(page).toHaveURL(/#\/b\/media\/Photos$/)
  await expect(page.locator('.crumbs')).toHaveText(/media\s*›\s*Photos/)
  await expect(status(page)).toContainText('9 items')
})
