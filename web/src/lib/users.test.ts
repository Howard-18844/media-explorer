import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { failure } from './users'

describe('failure', () => {
  it('words the server error as a sentence', () => {
    expect(failure(new ApiError('auth: that name is taken', 409))).toBe('That name is taken.')
    expect(failure(new Error('net'))).toBe('Could not reach the server. Try again.')
  })
})
