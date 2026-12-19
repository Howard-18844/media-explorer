import { afterEach, describe, expect, it } from 'vitest'
import type { PlayInfo } from './api'
import { badge, endedEarly, noPicture, offeredQualities, streamDuration, qualityLabel, readQuality, saveQuality, shouldRetry, shownQuality, snaps, streamed } from './stream'

const info = (mode: PlayInfo['mode'], extra: Partial<PlayInfo> = {}): PlayInfo => ({ mode, url: '/api/x/1', durationMs: 1000, ...extra })

describe('stream kinds', () => {
  it('knows which streams are piped and which snap to keyframes', () => {
    expect(streamed(info('direct'))).toBe(false)
    expect(streamed(info('remux'))).toBe(true)
    expect(streamed(info('transcode', { videoCopy: false }))).toBe(true)
    expect(streamed(null)).toBe(false)
    expect(snaps(info('remux'))).toBe(true)
    expect(snaps(info('transcode', { videoCopy: true }))).toBe(true)
    expect(snaps(info('transcode', { videoCopy: false }))).toBe(false)
    expect(snaps(info('direct'))).toBe(false)
  })
  it('retries a direct or remux stream the browser could not decode, once', () => {
    expect(shouldRetry(info('direct'), false, 4)).toBe(true) // MEDIA_ERR_SRC_NOT_SUPPORTED
    expect(shouldRetry(info('remux'), false, 3)).toBe(true) // MEDIA_ERR_DECODE
    expect(shouldRetry(info('remux'), true, 3)).toBe(false) // already forced
    expect(shouldRetry(info('transcode'), false, 4)).toBe(false)
    expect(shouldRetry(info('unsupported'), false, 4)).toBe(false)
    expect(shouldRetry(null, false, 4)).toBe(false)
  })
  it('converts a video that plays without a picture, once', () => {
    const hevc = { video: 'hevc', qualities: ['original'] }
    expect(noPicture(info('remux', hevc), 0)).toBe('convert')
    expect(noPicture(info('direct', hevc), 0)).toBe('convert')
    expect(noPicture(info('transcode', { ...hevc, videoCopy: true }), 0)).toBe('convert')
    expect(noPicture(info('remux', hevc), 1920)).toBe(null)
    expect(noPicture(info('transcode', { ...hevc, videoCopy: false }), 0)).toBe(null) // converted already: no loop
    expect(noPicture(info('direct'), 0)).toBe(null) // a song, or a file without a picture
    expect(noPicture(info('remux', { video: 'hevc' }), 0)).toBe('never') // converting is turned off
    expect(shouldRetry(info('transcode', { videoCopy: true }), false, 3)).toBe(true)
    expect(shouldRetry(info('transcode', { videoCopy: true }), false, 4)).toBe(false) // a busy server looks like this
  })
  it('does not transcode on network errors, aborts or a busy server', () => {
    expect(shouldRetry(info('remux'), false, 2)).toBe(false) // MEDIA_ERR_NETWORK (e.g. 429)
    expect(shouldRetry(info('direct'), false, 1)).toBe(false) // MEDIA_ERR_ABORTED
    expect(shouldRetry(info('direct'), false, undefined)).toBe(false)
  })
  it('treats a piped stream ending well before the file end as broken', () => {
    expect(endedEarly(info('remux'), 60, 30, 600)).toBe(true)
    expect(endedEarly(info('transcode'), 590, 8, 600)).toBe(false) // within 5 s of the end
    expect(endedEarly(info('transcode'), 0, 600, 600)).toBe(false)
    expect(endedEarly(info('direct'), 0, 30, 600)).toBe(false) // direct play ends for real
    expect(endedEarly(info('remux'), 0, 30, 0)).toBe(false) // unknown length
  })
  it('adds the stream offset to a fallback duration', () => {
    expect(streamDuration(info('remux'), 120, 480)).toBe(0) // only what has arrived: not a length
    expect(streamDuration(info('direct'), 120, 480)).toBe(480)
    expect(streamDuration(info('remux'), 120, Infinity)).toBe(0)
    expect(streamDuration(info('transcode'), 0, NaN)).toBe(0)
  })
})

describe('quality', () => {
  afterEach(() => localStorage.clear())
  it('is remembered per browser, Original by default', () => {
    expect(readQuality()).toBe('original')
    saveQuality('720')
    expect(readQuality()).toBe('720')
    localStorage.setItem('me.quality', 'bogus')
    expect(readQuality()).toBe('original')
  })
  it('offers a menu only when there is a choice', () => {
    expect(offeredQualities(info('direct', { qualities: ['original', '1080', '720'] }))).toEqual(['original', '1080', '720'])
    expect(offeredQualities(info('direct', { qualities: ['original'] }))).toEqual([])
    expect(offeredQualities(info('direct'))).toEqual([])
  })
  it('shows the preference only when this video offers it', () => {
    expect(shownQuality('720', ['original', '720'])).toBe('720')
    expect(shownQuality('1080', ['original', '720'])).toBe('original')
    expect(qualityLabel('original')).toBe('Original')
    expect(qualityLabel('1080')).toBe('1080p')
  })
})

describe('badge', () => {
  it('says what the server is doing', () => {
    expect(badge(info('direct'))).toBe('Direct')
    expect(badge(info('remux'))).toBe('Remux')
    expect(badge(info('transcode', { videoCopy: true, url: '/api/transcode/1?vcopy=1' }))).toBe('Converting audio')
    expect(badge(info('transcode', { videoCopy: false, url: '/api/transcode/1?vcopy=0&q=720' }))).toBe('Transcoding 720p')
    expect(badge(info('transcode', { videoCopy: false, url: '/api/transcode/1?vcopy=0' }))).toBe('Transcoding')
    expect(badge(info('unsupported'))).toBe('')
    expect(badge(null)).toBe('')
  })
})
