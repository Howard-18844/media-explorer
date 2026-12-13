import { test, expect } from '@playwright/test'
import { login, open, tile } from './helpers'

test('single-video item folder plays in the player view', async ({ page }) => {
  await login(page)
  await open(page, 'media/Movies')
  await tile(page, 'Item A').dblclick()
  await expect(page).toHaveURL(/#\/i\/media\/Movies\/Item%20A$/)
  const back = page.getByRole('button', { name: 'Back to folder' })
  await expect(back).toBeVisible()
  await expect(page.getByRole('complementary', { name: 'Playlist' })).toContainText('video.mp4')
  const video = page.locator('section[aria-label="Player"] video')
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.currentSrc)).toMatch(/\/api\/(file|remux)\//)
  const bar = page.getByRole('contentinfo', { name: 'Playback controls' })
  await expect(bar).toContainText('video.mp4')
  await back.click()
  await expect(back).toBeHidden()
  await expect(page.getByRole('heading', { name: 'Item A' })).toBeVisible()
  await bar.getByRole('button', { name: 'Stop and close' }).click()
  await expect(bar).toContainText('Nothing playing')
})

test('audio item folder opens its page, a track plays in the bar', async ({ page }) => {
  await login(page)
  await open(page, 'media/Music')
  await tile(page, 'Song B').dblclick()
  await expect(page.getByRole('heading', { name: 'Song B' })).toBeVisible()
  const tracks = page.getByRole('list', { name: 'Tracks' })
  await tracks.getByRole('button', { name: /audio\.mp3/ }).click()
  const bar = page.getByRole('contentinfo', { name: 'Playback controls' })
  await expect(bar).toContainText('audio.mp3')
  await expect(bar.getByRole('button', { name: 'Pause' })).toBeVisible({ timeout: 10_000 })
  await bar.getByRole('button', { name: 'Stop and close' }).click()
})

test('search finds folders by name and Esc clears it', async ({ page }) => {
  await login(page)
  const box = page.getByRole('searchbox', { name: 'Search' })
  await box.fill('Item')
  await expect(page.getByRole('heading', { name: /Results for/ })).toBeVisible()
  await expect(page.getByRole('option').filter({ hasText: 'Item A' }).first()).toBeVisible()
  await box.press('Escape')
  await expect(page.getByRole('heading', { name: /Results for/ })).toBeHidden()
})

test('opening a found folder keeps the results up until it has loaded', async ({ page }) => {
  await login(page)
  let fail = true
  await page.route(/\/api\/folder\?/, async (route) => {
    await new Promise((r) => setTimeout(r, 1000))
    if (fail) await route.fulfill({ status: 500, json: { error: 'boom' } })
    else await route.continue()
  })
  const results = page.getByRole('heading', { name: /Results for/ })
  await page.getByRole('searchbox', { name: 'Search' }).fill('Song B')
  const found = page.getByRole('option').filter({ hasText: 'Song B' }).first()
  await found.dblclick()
  await expect(page.getByRole('alert')).toBeVisible() // a failed load leaves the results
  await expect(results).toBeVisible()
  fail = false
  await found.dblclick()
  await page.waitForTimeout(300)
  await expect(results).toBeVisible()
  await expect(page).toHaveURL(/#\/i\/media\/Music\/Song%20B$/)
  await expect(results).toBeHidden()
})

test('tags can be added, sorted by and removed', async ({ page }) => {
  await login(page)
  await open(page, 'media/Photos')
  await page.getByRole('option').last().click()
  const pane = page.getByRole('complementary', { name: 'Preview' })
  await pane.getByLabel('Add a tag').fill('e2e-tag')
  await pane.getByLabel('Add a tag').press('Enter')
  await expect(pane.getByRole('list', { name: 'Tags' })).toContainText('e2e-tag')
  await page.getByRole('combobox', { name: 'Sort by' }).selectOption('tag')
  // The tagged entry sorts first; untagged entries go last.
  await expect(page.getByRole('option').first()).toContainText('e2e-tag')
  await pane.getByRole('button', { name: 'Remove tag e2e-tag' }).click()
  await expect(pane.getByRole('list', { name: 'Tags' })).not.toContainText('e2e-tag')
  await page.getByRole('combobox', { name: 'Sort by' }).selectOption('name')
})
