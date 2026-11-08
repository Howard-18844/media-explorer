import { expect, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
export const statePath = join(here, '.auth', 'state.json')

export function creds(): { username: string; password: string } {
  return JSON.parse(readFileSync(join(here, '.auth', 'creds.json'), 'utf8'))
}

// Only the "setup then login" test signs in through the UI; the rest reuse its
// session cookies, which keeps the suite fast and independent of the login form.
// (Successful logins no longer count against the per-IP throttle.)
export async function login(page: Page) {
  const state = JSON.parse(readFileSync(statePath, 'utf8'))
  await page.context().addCookies(state.cookies)
  await page.goto('/')
  // The start page is Home (no file list); the sidebar shows once the app is in.
  await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible()
}

export async function open(page: Page, path: string) {
  await page.goto('/#/b/' + path.split('/').map(encodeURIComponent).join('/'))
  await expect(page.getByRole('listbox')).toBeVisible()
}

export const tile = (page: Page, name: string) => page.getByRole('option').filter({ hasText: name }).first()
