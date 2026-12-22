import type { Entry } from './api'

// rowPicture: the address of the small picture of a file or folder ('': it has none). A video's
// frame, a picture itself, a song's art or its folder's cover, a folder's cover.
export function rowPicture(e: Entry): string {
  if (e.kind !== 'dir' && e.broken) return ''
  const u = e.item?.tile || e.cover || e.thumb || (e.mosaic?.length ? `/api/thumb/${e.mosaic[0]}?` : '')
  return u && u + (u.endsWith('?') ? '' : '&') + 'v=256'
}
