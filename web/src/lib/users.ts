import { t } from './i18n.svelte'
import { ApiError, call } from './api'

// Accounts (internal/api/users.go).

export type Account = { id: number; username: string; isAdmin: boolean; me?: boolean; limited: boolean; folders: AccountFolder[]; otp?: boolean }
/** A folder a limited account sees; missing: it is not there now. */
export type AccountFolder = { path: string; missing?: boolean }

/** An admin's own password, and code with two-step login, asked again for the powers of an admin. */
export type Again = { currentPassword?: string; currentCode?: string }

export const usersApi = {
  list: () => call<Account[]>('GET', '/api/users'),
  add: (username: string, password: string, isAdmin: boolean, limited = false, folders: string[] = [], again?: Again) =>
    call<Account>('POST', '/api/users', { username, password, isAdmin, limited, folders, ...again }),
  limit: (id: number, limited: boolean, folders: string[]) => call<void>('PUT', `/api/users/${id}/folders`, { limited, folders }),
  reset: (id: number, password: string, again?: Again) => call<void>('PUT', `/api/users/${id}/password`, { password, ...again }),
  remove: (id: number, again?: Again) => call<void>('DELETE', `/api/users/${id}`, again),
  change: (old: string, password: string) => call<void>('PUT', '/api/me/password', { old, password }),
}

// Two-step login (internal/auth/otp.go).
export const otpApi = {
  state: () => call<{ otp: boolean; otpCodes: number }>('GET', '/api/me'),
  start: (password: string) => call<{ secret: string; uri: string }>('POST', '/api/me/otp/start', { password }),
  confirm: (code: string) => call<{ codes: string[] }>('POST', '/api/me/otp/confirm', { code }),
  off: (password: string, code: string) => call<void>('POST', '/api/me/otp/off', { password, code }),
  codes: (password: string, code: string) => call<{ codes: string[] }>('POST', '/api/me/otp/codes', { password, code }),
  remove: (id: number, again: Again) => call<void>('DELETE', `/api/users/${id}/otp`, again),
}

/** A refused password or code, in plain words. */
export function otpFailure(e: unknown): string {
  const raw = e instanceof ApiError ? e.raw.replace(/^auth: /, '') : ''
  if (raw === 'wrong code') return t("Wrong code. Each works only once: wait for the app's next one, or use another spare code.")
  if (raw === 'the current password is wrong') return t('The current password is wrong.')
  if (raw === 'code needed') return t('Type your two-step code too.')
  return failure(e)
}

/** What the server said, as a sentence. */
export function failure(e: unknown): string {
  if (!(e instanceof ApiError)) return t('Could not reach the server. Try again.')
  const text = e.message.replace(/^auth: /, '')
  return text.charAt(0).toUpperCase() + text.slice(1) + '.'
}
