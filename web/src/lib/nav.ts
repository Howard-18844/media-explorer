// Explorer-style navigation history plus URL-hash encoding.

export function createNav(start: string) {
  let stack: string[] = [start]
  let i = 0
  return {
    get current() {
      return stack[i]
    },
    get canBack() {
      return i > 0
    },
    get canForward() {
      return i < stack.length - 1
    },
    peekBack(): string | null {
      return i > 0 ? stack[i - 1] : null
    },
    peekForward(): string | null {
      return i < stack.length - 1 ? stack[i + 1] : null
    },
    peekUp(): string | null {
      return parentOf(stack[i])
    },
    back(): string | null {
      if (i <= 0) return null
      i--
      return stack[i]
    },
    forward(): string | null {
      if (i >= stack.length - 1) return null
      i++
      return stack[i]
    },
    up(): string | null {
      const parent = parentOf(stack[i])
      if (parent === null) return null
      stack = stack.slice(0, i + 1)
      stack.push(parent)
      i++
      return parent
    },
    go(path: string) {
      if (path === stack[i]) return
      stack = stack.slice(0, i + 1)
      stack.push(path)
      i++
    },
  }
}

export function isLibrary(loc: string): boolean {
  return /^lib:\d+$/.test(loc)
}

export function libraryId(loc: string): number | null {
  return isLibrary(loc) ? Number(loc.slice(4)) : null
}

export function parentOf(path: string): string | null {
  if (isLibrary(path)) return null
  const k = path.lastIndexOf('/')
  return k < 0 ? null : path.slice(0, k)
}

// affectsListing reports whether a "dir" event for eventPath changes the listing of current: the
// folder itself changed, or one of its direct children did (e.g. a probe result in a subfolder
// alters that subfolder's item tile, or a scan of the child rewrote its own entry).
export function affectsListing(eventPath: unknown, current: string): boolean {
  if (typeof eventPath !== 'string' || !current) return false
  return eventPath === current || parentOf(eventPath) === current
}

export function toHash(path: string): string {
  const id = libraryId(path)
  if (id !== null) return '#/l/' + id
  return '#/b/' + path.split('/').map(encodeURIComponent).join('/')
}

export function fromHash(hash: string): string {
  const m = /^#\/l\/(\d+)$/.exec(hash)
  if (m) return 'lib:' + m[1]
  const pre = '#/b/'
  if (!hash.startsWith(pre)) return ''
  try {
    return hash.slice(pre.length).split('/').map(decodeURIComponent).join('/')
  } catch {
    return ''
  }
}
