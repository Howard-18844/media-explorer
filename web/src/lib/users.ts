import { t } from './i18n.svelte'
import { ApiError, call } from './api'

// Accounts (internal/api/users.go).

export type Account = { id: number; username: string; isAdmin: boolean; me?: boolean }

export const usersApi = {
  list: () => call<Account[]>('GET', '/api/users'),
  add: (username: string, password: string, isAdmin: boolean) => call<Account>('POST', '/api/users', { username, password, isAdmin }),
  reset: (id: number, password: string) => call<void>('PUT', `/api/users/${id}/password`, { password }),
  remove: (id: number) => call<void>('DELETE', `/api/users/${id}`),
  change: (old: string, password: string) => call<void>('PUT', '/api/me/password', { old, password }),
}

/** What the server said, as a sentence. */
export function failure(e: unknown): string {
  if (!(e instanceof ApiError)) return t('Could not reach the server. Try again.')
  const text = e.message.replace(/^auth: /, '')
  return text.charAt(0).toUpperCase() + text.slice(1) + '.'
}
